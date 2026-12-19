package semanticv4

import (
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/evidence"
)

func TestUnifiedTokenizerOpenTags(t *testing.T) {
	tok := tokenizeOpenTag(`<Select<Option> value={x} {...props} disabled onClick={() => save(a > b)} />`, tagModeJSX)
	if tok.tag != "Select" || !tok.selfClosing || !tok.hasSpread {
		t.Fatalf("jsx generic tag: got tag=%q selfClosing=%v hasSpread=%v", tok.tag, tok.selfClosing, tok.hasSpread)
	}
	byName := map[string]openTagAttr{}
	for _, a := range tok.attrs {
		byName[a.name] = a
	}
	if a, ok := byName["value"]; !ok || a.kind != attrBraced || a.val != "x" {
		t.Fatalf("jsx value attr: got %+v", byName["value"])
	}
	if a, ok := byName["disabled"]; !ok || a.kind != attrShorthand {
		t.Fatalf("jsx disabled shorthand: got %+v", byName["disabled"])
	}
	if a, ok := byName["onClick"]; !ok || a.kind != attrBraced || a.val != "() => save(a > b)" {
		t.Fatalf("jsx onClick expr: got %+v", byName["onClick"])
	}

	jsxComment := tokenizeOpenTag(`<div /* note */ title="a > b" data-x='q' onClick={handle}>`, tagModeJSX)
	cm := map[string]openTagAttr{}
	for _, a := range jsxComment.attrs {
		cm[a.name] = a
	}
	if cm["title"].val != "a > b" || cm["data-x"].val != "q" || cm["onClick"].val != "handle" {
		t.Fatalf("jsx comment/quoted attrs: got %+v", cm)
	}

	void := tokenizeOpenTag(`<input type="text" disabled>`, tagModeTemplate)
	if void.tag != "input" || !void.selfClosing {
		t.Fatalf("template void tag: got tag=%q selfClosing=%v", void.tag, void.selfClosing)
	}

	vue := tokenizeOpenTag(`<el-button v-bind="attrs" :disabled="isBusy" @click.stop="save">`, tagModeTemplate)
	vm := map[string]openTagAttr{}
	for _, a := range vue.attrs {
		vm[a.name] = a
	}
	if vue.selfClosing || vm["v-bind"].val != "attrs" || vm[":disabled"].val != "isBusy" || vm["@click.stop"].val != "save" {
		t.Fatalf("template vue attrs: got %+v", vm)
	}

	svelte := tokenizeOpenTag(`<Button {...props} {shorthand} on:click|preventDefault={save}>`, tagModeTemplate)
	if !svelte.hasSpread {
		t.Fatalf("template spread: expected hasSpread=true")
	}
	sm := map[string]openTagAttr{}
	for _, a := range svelte.attrs {
		sm[a.name] = a
	}
	if a, ok := sm["shorthand"]; !ok || a.kind != attrBraced || a.val != "shorthand" {
		t.Fatalf("template braced shorthand: got %+v", sm["shorthand"])
	}
	if a, ok := sm["on:click|preventDefault"]; !ok || a.kind != attrBraced || a.val != "save" {
		t.Fatalf("template svelte event: got %+v", sm["on:click|preventDefault"])
	}
}

func TestUnifiedHandlerClassification(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		isBlock bool
		extra   map[string]bool
		want    string
	}{
		{"empty block", "", true, nil, "noop"},
		{"bare return", "return", true, nil, "noop"},
		{"return false jsx", "return false", true, nil, "business"},
		{"return false template", "return false", true, nonJSXTemplateNoopSet, "noop"},
		{"console log", "console.log(1)", true, nil, "log"},
		{"log plus return", "console.log(1); return;", true, nil, "log"},
		{"business", "saveItem(); openDrawer();", true, nil, "business"},
		{"single ident call", "handleSave()", false, nil, "unknown"},
		{"assignment template", "this.loading = false", true, nonJSXTemplateNoopSet, "business"},
		{"javascript void template", "javascript:void(0)", false, nonJSXTemplateNoopSet, "noop"},
		{"javascript void jsx", "javascript:void(0)", false, nil, "business"},
	}
	for _, tc := range cases {
		if got := classifyHandlerBody(tc.body, tc.isBlock, tc.extra); got != tc.want {
			t.Errorf("%s: classifyHandlerBody(%q, %v) = %q, want %q", tc.name, tc.body, tc.isBlock, got, tc.want)
		}
	}
}

func TestBubblingContainerRuntimeVerificationInvariant(t *testing.T) {
	jsxSrc := `export function Row(props: any) {
  return (
    <section>
      <div onClick={props.onAction}><button>Edit2</button></div>
      <div onClick={props.onAction}>Plain</div>
    </section>
  );
}
`
	find := func(src, sub string) int {
		return findTagRune(t, src, sub)
	}
	bubble := InspectStaticEvidence("src/Row.tsx", jsxSrc, find(jsxSrc, `<div onClick={props.onAction}><button>`), nil)
	if !bubble.BubbleContainer || bubble.Verdict != "container" || bubble.ContainerFlag != "container_with_bubbling" {
		t.Fatalf("jsx bubbling container: got bubble=%v verdict=%q flag=%q", bubble.BubbleContainer, bubble.Verdict, bubble.ContainerFlag)
	}
	if bubble.RuntimeVerification || bubble.ThreeEvidence.NeedsRuntimeVerify ||
		bubble.ThreeEvidence.StaticStatus != evidence.StaticStatusDisplayOnly {
		t.Fatalf("jsx bubbling container invariant violated: runtime_verification=%v three=%+v", bubble.RuntimeVerification, bubble.ThreeEvidence)
	}

	plain := InspectStaticEvidence("src/Row.tsx", jsxSrc, find(jsxSrc, `<div onClick={props.onAction}>Plain</div>`), nil)
	if plain.BubbleContainer || !plain.RuntimeVerification || !plain.ThreeEvidence.NeedsRuntimeVerify {
		t.Fatalf("jsx unresolved non-container: bubble=%v runtime_verification=%v three=%+v",
			plain.BubbleContainer, plain.RuntimeVerification, plain.ThreeEvidence)
	}
	if plain.RuntimeVerification != plain.ThreeEvidence.NeedsRuntimeVerify {
		t.Fatalf("jsx runtime_verification=%v must equal NeedsRuntimeVerify=%v", plain.RuntimeVerification, plain.ThreeEvidence.NeedsRuntimeVerify)
	}

	vueSrc := `<template>
  <div>
    <div class="row" @click="handleRow"><button @click="handleSave">Save</button></div>
    <div class="unresolved-row" @click="externalFn"><button @click="handleSave">Save</button></div>
    <div class="plain" @click="handleRow">Plain</div>
  </div>
</template>
<script>
export default {
  methods: {
    handleRow () { this.openRow() },
    handleSave () { this.save() }
  }
}
</script>
`
	for _, sub := range []string{`<div class="row" @click="handleRow">`, `<div class="unresolved-row" @click="externalFn">`} {
		rep := InspectTemplateStaticEvidence(DialectVue, "src/Row.vue", vueSrc, find(vueSrc, sub), nil)
		if !rep.BubbleContainer || rep.Verdict != "container" {
			t.Fatalf("vue bubbling container %q: got bubble=%v verdict=%q", sub, rep.BubbleContainer, rep.Verdict)
		}
		if rep.RuntimeVerification || rep.ThreeEvidence.NeedsRuntimeVerify ||
			rep.ThreeEvidence.StaticStatus != evidence.StaticStatusDisplayOnly {
			t.Fatalf("vue bubbling container invariant violated %q: runtime_verification=%v three=%+v", sub, rep.RuntimeVerification, rep.ThreeEvidence)
		}
	}

	vuePlain := InspectTemplateStaticEvidence(DialectVue, "src/Row.vue", vueSrc, find(vueSrc, `<div class="plain" @click="handleRow">`), nil)
	if vuePlain.BubbleContainer || !vuePlain.RuntimeVerification || !vuePlain.ThreeEvidence.NeedsRuntimeVerify {
		t.Fatalf("vue plain container: bubble=%v runtime_verification=%v three=%+v",
			vuePlain.BubbleContainer, vuePlain.RuntimeVerification, vuePlain.ThreeEvidence)
	}

	htmlSrc := `<div onclick="openRow(); closeRow()"><button>Edit</button></div>`
	htmlBubble := InspectTemplateStaticEvidence(DialectHTML, "src/row.html", htmlSrc, 0, nil)
	if !htmlBubble.BubbleContainer || htmlBubble.RuntimeVerification || htmlBubble.ThreeEvidence.NeedsRuntimeVerify {
		t.Fatalf("html bubbling container invariant violated: %+v", htmlBubble)
	}

	angularSrc := `<div (click)="openRow(); closeRow()"><button (click)="saveItem(); closeItem()">Save</button></div>`
	angularBubble := InspectTemplateStaticEvidence(DialectAngular, "src/row.component.html", angularSrc, 0, nil)
	if !angularBubble.BubbleContainer || angularBubble.RuntimeVerification || angularBubble.ThreeEvidence.NeedsRuntimeVerify {
		t.Fatalf("angular bubbling container invariant violated: %+v", angularBubble)
	}

	svelteSrc := `<div on:click={openRow}><button on:click={saveItem}>Save</button></div>
<script>
function openRow() { select() }
function saveItem() { save() }
</script>
`
	svelteBubble := InspectTemplateStaticEvidence(DialectSvelte, "src/Row.svelte", svelteSrc, 0, nil)
	if !svelteBubble.BubbleContainer || svelteBubble.RuntimeVerification || svelteBubble.ThreeEvidence.NeedsRuntimeVerify {
		t.Fatalf("svelte bubbling container invariant violated: %+v", svelteBubble)
	}
}

func TestDraftControlEvidenceAllDialects(t *testing.T) {
	cases := []struct {
		file    string
		dialect TemplateDialect
		src     string
		anchor  string
		tag     string
	}{
		{"src/App.tsx", DialectJSX,
			"export const App = () => <button onClick={() => { saveItem(); closeItem(); }}>Save</button>;\n",
			"<button onClick={() => { saveItem(); closeItem(); }}>", "button"},
		{"src/App.vue", DialectVue,
			"<template>\n  <el-button @click=\"handleUpload\">Upload</el-button>\n</template>\n<script>\nexport default {\n  methods: {\n    handleUpload () { this.upload() }\n  }\n}\n</script>\n",
			`<el-button @click="handleUpload">`, "el-button"},
		{"src/App.svelte", DialectSvelte,
			"<script>\nfunction handleSave() { save(); close(); }\n</script>\n<button on:click={handleSave}>Save</button>\n",
			"<button on:click={handleSave}>", "button"},
		{"src/index.html", DialectHTML,
			"<button onclick=\"saveItem(); closeItem()\">Save</button>\n",
			"<button onclick=", "button"},
		{"src/Page.astro", DialectAstro,
			"<button onclick=\"saveItem(); closeItem()\">Save</button>\n",
			"<button onclick=", "button"},
		{"src/app.component.html", DialectAngular,
			"<button (click)=\"saveItem(); closeItem()\">Save</button>\n",
			"<button (click)=", "button"},
	}
	for _, tc := range cases {
		if got := DetectTemplateDialect(tc.file); got != tc.dialect {
			t.Fatalf("%s: DetectTemplateDialect = %q, want %q", tc.file, got, tc.dialect)
		}
		off := findTagRune(t, tc.src, tc.anchor)
		ctrl := DraftControl{File: tc.file, Line: 1, Tag: tc.tag, Kind: "button", Name: tc.tag, SourceOffset: off}
		rep := InspectDraftControlEvidence(tc.file, tc.src, ctrl, nil)
		if rep.Tag != tc.tag || rep.ThreeEvidence.StaticStatus != evidence.StaticStatusConfirmedInteractive {
			t.Fatalf("%s: draft evidence got tag=%q status=%q verdict=%q (want confirmed_interactive)",
				tc.file, rep.Tag, rep.ThreeEvidence.StaticStatus, rep.Verdict)
		}
		if rep.ClickBinding.HandlerKind != "business" || rep.ClickBinding.HandlerResolved != "yes" {
			t.Fatalf("%s: draft evidence handler got %+v", tc.file, rep.ClickBinding)
		}
	}
}

func TestTSGenericsSpreadsAndOpenTagVariants(t *testing.T) {
	jsxSrc := `export function Picker(props: any) {
  return (
    <section>
      <Select<Option> value={x} />
      <Select<Option> {...props} />
    </section>
  );
}
`
	generic := InspectStaticEvidence("src/Picker.tsx", jsxSrc, findTagRune(t, jsxSrc, `<Select<Option> value={x} />`), nil)
	if generic.Tag != "Select" || generic.ClickBinding.HandlerResolved != "unknown" ||
		generic.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown || !generic.RuntimeVerification {
		t.Fatalf("jsx generic component: got tag=%q handler=%+v three=%+v runtime=%v",
			generic.Tag, generic.ClickBinding, generic.ThreeEvidence, generic.RuntimeVerification)
	}
	genericSpread := InspectStaticEvidence("src/Picker.tsx", jsxSrc, findTagRune(t, jsxSrc, `<Select<Option> {...props} />`), nil)
	if genericSpread.Tag != "Select" || genericSpread.ClickBinding.HandlerResolved != "unknown" ||
		genericSpread.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown {
		t.Fatalf("jsx generic spread component: got %+v", genericSpread)
	}

	vueSrc := `<template>
  <div>
    <el-button v-bind="attrs">Bound</el-button>
    <el-button v-on="listeners">Listen</el-button>
  </div>
</template>
`
	for _, sub := range []string{`<el-button v-bind="attrs">`, `<el-button v-on="listeners">`} {
		rep := InspectTemplateStaticEvidence(DialectVue, "src/P.vue", vueSrc, findTagRune(t, vueSrc, sub), nil)
		if rep.ClickBinding.HandlerResolved != "unknown" || rep.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown {
			t.Fatalf("vue spread %q: got handler=%+v three=%+v", sub, rep.ClickBinding, rep.ThreeEvidence)
		}
	}

	svelteSrc := `<Button {...props}>Forward</Button>`
	svelteSpread := InspectTemplateStaticEvidence(DialectSvelte, "src/P.svelte", svelteSrc, 0, nil)
	if svelteSpread.Tag != "Button" || svelteSpread.ClickBinding.HandlerResolved != "unknown" ||
		svelteSpread.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown {
		t.Fatalf("svelte spread component: got %+v", svelteSpread)
	}

	angularSrc := `<button [tabindex]="idx" (click)="saveItem(); closeItem()">Save</button>`
	angular := InspectTemplateStaticEvidence(DialectAngular, "src/p.component.html", angularSrc, 0, nil)
	if angular.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown || !angular.RuntimeVerification {
		t.Fatalf("angular dynamic tabindex: got three=%+v runtime=%v", angular.ThreeEvidence, angular.RuntimeVerification)
	}

	astroSrc := `<button onclick="saveItem(); closeItem()" role="button">Save</button>`
	astro := InspectTemplateStaticEvidence(DialectAstro, "src/p.astro", astroSrc, 0, nil)
	if astro.ThreeEvidence.StaticStatus != evidence.StaticStatusConfirmedInteractive {
		t.Fatalf("astro inline click: got three=%+v", astro.ThreeEvidence)
	}

	if strings.TrimSpace(astro.Tag) != "button" {
		t.Fatalf("astro tag: got %q", astro.Tag)
	}
}
