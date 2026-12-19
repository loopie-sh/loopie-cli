package semanticv4

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/evidence"
)

func findTagRune(t *testing.T, src, sub string) int {
	t.Helper()
	idx := strings.Index(src, sub)
	if idx < 0 {
		t.Fatalf("substring %q not found in test fixture", sub)
	}
	return NewRuneIndex(src).ByteToRune(idx)
}

func TestNonJSXThreeEvidence_VuePatterns(t *testing.T) {
	vueSrc := `<template>
  <el-container>
    <el-row>
      <el-col :span="12">
        <el-form>
          <div class="plain-box">Plain text</div>
          <el-button @click="handleUpload">Upload</el-button>
          <el-button @click="data.options.defaultValue=0">Clear</el-button>
          <el-button @click="unknownExternal()">External method</el-button>
          <el-button @click="() => {}">No-op</el-button>
          <el-button disabled @click="handleUpload">Disabled button</el-button>
          <el-button :disabled="isBusy" @click="handleUpload">Dynamic disabled state</el-button>
          <el-button v-on:click.prevent="handleUpload">v-on button</el-button>
          <el-button :data-clipboard-text="jsonText">Copy</el-button>
          <el-input v-model.lazy="form.name"></el-input>
          <el-select v-model="form.type"></el-select>
          <el-switch v-model="form.multi" @change="onMultiChange"></el-switch>
          <el-radio v-model="form.gender" label="1">Male</el-radio>
          <el-checkbox v-model="form.agree">Agree</el-checkbox>
          <el-dropdown @command="handleLangCommand">
            <el-dropdown-item command="de">Deutsch</el-dropdown-item>
          </el-dropdown>
          <el-menu-item index="1">Home</el-menu-item>
          <el-tab-pane label="Vue" name="vue">Panel</el-tab-pane>
          <router-link to="/home">Return home</router-link>
          <fm-upload v-model="files" :disabled="elementDisabled"></fm-upload>
          <el-form-item @click.native.stop="handleSelectWidget(index)">
            <el-input v-model="item.val"></el-input>
          </el-form-item>
          <div class="modal-mask" @click.self="handleClose">
            <button @click="handleUpload">Inner button</button>
          </div>
          <div class="clickable-div" @click="handleUpload">Clickable block</div>
          <div role="button" tabindex="0" @keydown="onKey">Keyboard button</div>
        </el-form>
      </el-col>
    </el-row>
  </el-container>
</template>
<script>
export default {
  methods: {
    handleUpload () {
      this.uploadVisible = true
      this.loadList()
    },
    handleSelectWidget (index) {
      this.selectWidget = this.list[index]
    },
    handleClose () {
      this.visible = false
    }
  }
}
</script>
`

	inspect := func(sub string) StaticEvidenceReport {
		off := findTagRune(t, vueSrc, sub)
		ctrl := DraftControl{
			File:         "src/Demo.vue",
			SourceOffset: off,
			Anchor:       sub,
		}
		rep := InspectDraftControlEvidence("src/Demo.vue", vueSrc, ctrl, nil)
		if err := rep.ThreeEvidence.Validate(); err != nil {
			t.Fatalf("ThreeEvidence.Validate() failed for %q: %v (%+v)", sub, err, rep.ThreeEvidence)
		}
		return rep
	}

	// Confirmed interactive cases
	for _, sub := range []string{
		`<el-button @click="handleUpload">`,
		`<el-button @click="data.options.defaultValue=0">`,
		`<el-button :disabled="isBusy" @click="handleUpload">`,
		`<el-button v-on:click.prevent="handleUpload">`,
		`<el-switch v-model="form.multi" @change="onMultiChange">`,
		`<div role="button" tabindex="0" @keydown="onKey">`,
	} {
		rep := inspect(sub)
		if rep.ThreeEvidence.StaticStatus != evidence.StaticStatusConfirmedInteractive || rep.ThreeEvidence.NeedsRuntimeVerify {
			t.Errorf("%q: got status=%q needsRuntime=%v, want confirmed_interactive/false (report=%+v)",
				sub, rep.ThreeEvidence.StaticStatus, rep.ThreeEvidence.NeedsRuntimeVerify, rep)
		}
	}

	// Unknown (must enter runtime_verify_queue, never display_only)
	for _, sub := range []string{
		`<el-button @click="unknownExternal()">`,
		`<el-button :data-clipboard-text="jsonText">`,
		`<el-input v-model.lazy="form.name">`,
		`<el-select v-model="form.type">`,
		`<el-radio v-model="form.gender" label="1">`,
		`<el-checkbox v-model="form.agree">`,
		`<el-dropdown @command="handleLangCommand">`,
		`<el-dropdown-item command="de">`,
		`<el-menu-item index="1">`,
		`<el-tab-pane label="Vue" name="vue">`,
		`<router-link to="/home">`,
		`<fm-upload v-model="files" :disabled="elementDisabled">`,
		`<div class="modal-mask" @click.self="handleClose">`,
		`<div class="clickable-div" @click="handleUpload">`,
	} {
		rep := inspect(sub)
		if rep.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown || !rep.ThreeEvidence.NeedsRuntimeVerify {
			t.Errorf("%q: got status=%q needsRuntime=%v, want unknown/true (report=%+v)",
				sub, rep.ThreeEvidence.StaticStatus, rep.ThreeEvidence.NeedsRuntimeVerify, rep)
		}
		if rep.ThreeEvidence.BubblingContainer {
			t.Errorf("%q: must NOT be marked bubbling_container", sub)
		}
	}

	// Pure layout containers & noop & literal disabled -> display_only
	for _, sub := range []string{
		`<el-container>`,
		`<el-row>`,
		`<el-col :span="12">`,
		`<el-form>`,
		`<div class="plain-box">`,
		`<el-button @click="() => {}">`,
		`<el-button disabled @click="handleUpload">`,
	} {
		rep := inspect(sub)
		if rep.ThreeEvidence.StaticStatus != evidence.StaticStatusDisplayOnly || rep.ThreeEvidence.NeedsRuntimeVerify {
			t.Errorf("%q: got status=%q needsRuntime=%v, want display_only/false (report=%+v)",
				sub, rep.ThreeEvidence.StaticStatus, rep.ThreeEvidence.NeedsRuntimeVerify, rep)
		}
	}

	// Bubbling container iron law: el-form-item @click.native.stop wrapping el-input -> display_only + bubbling_container=true
	rBubble := inspect(`<el-form-item @click.native.stop="handleSelectWidget(index)">`)
	if !rBubble.ThreeEvidence.BubblingContainer || rBubble.ThreeEvidence.StaticStatus != evidence.StaticStatusDisplayOnly {
		t.Errorf("bubbling el-form-item: got %+v, want bubbling_container=true & display_only", rBubble.ThreeEvidence)
	}
}

func TestNonJSXThreeEvidence_SveltePatterns(t *testing.T) {
	svelteSrc := `<script>
  let name = '';
  let checked = false;
  let choice = 'a';
  function handleSave() {
    saveData(name);
    notifySaved();
  }
</script>
<main>
  <button on:click={handleSave}>Save</button>
  <input type="text" bind:value={name} />
  <input type="checkbox" bind:checked={checked} on:change={handleSave} />
  <input type="radio" bind:group={choice} value="a" />
  <form on:submit|preventDefault={handleSave}></form>
  <Modal on:close={handleSave} />
  <div class="box">Display only</div>
</main>
`
	inspect := func(sub string) StaticEvidenceReport {
		off := findTagRune(t, svelteSrc, sub)
		ctrl := DraftControl{File: "src/App.svelte", SourceOffset: off, Anchor: sub}
		rep := InspectDraftControlEvidence("src/App.svelte", svelteSrc, ctrl, nil)
		if err := rep.ThreeEvidence.Validate(); err != nil {
			t.Fatalf("Validate failed for %q: %v", sub, err)
		}
		return rep
	}

	if rep := inspect(`<button on:click={handleSave}>`); rep.ThreeEvidence.StaticStatus != evidence.StaticStatusConfirmedInteractive {
		t.Errorf("svelte button on:click: got %+v, want confirmed_interactive", rep.ThreeEvidence)
	}
	if rep := inspect(`<input type="checkbox" bind:checked={checked} on:change={handleSave} />`); rep.ThreeEvidence.StaticStatus != evidence.StaticStatusConfirmedInteractive {
		t.Errorf("svelte checkbox on:change: got %+v, want confirmed_interactive", rep.ThreeEvidence)
	}
	if rep := inspect(`<input type="text" bind:value={name} />`); rep.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown {
		t.Errorf("svelte input bind:value: got %+v, want unknown", rep.ThreeEvidence)
	}
	if rep := inspect(`<input type="radio" bind:group={choice} value="a" />`); rep.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown {
		t.Errorf("svelte radio bind:group: got %+v, want unknown", rep.ThreeEvidence)
	}
	if rep := inspect(`<form on:submit|preventDefault={handleSave}>`); rep.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown {
		t.Errorf("svelte form on:submit: got %+v, want unknown", rep.ThreeEvidence)
	}
	if rep := inspect(`<Modal on:close={handleSave} />`); rep.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown {
		t.Errorf("svelte custom component on:close: got %+v, want unknown", rep.ThreeEvidence)
	}
	if rep := inspect(`<div class="box">`); rep.ThreeEvidence.StaticStatus != evidence.StaticStatusDisplayOnly {
		t.Errorf("svelte plain div: got %+v, want display_only", rep.ThreeEvidence)
	}
}

func TestNonJSXThreeEvidence_HTMLAngularAstroPatterns(t *testing.T) {
	htmlSrc := `<!doctype html>
<html>
<body>
  <button onclick="submitForm(); closeDialog()">Submit</button>
  <button onclick="return false">Empty return</button>
  <select onchange="reloadList()"><option value="1">A</option></select>
  <form onsubmit="handleSubmit()"></form>
  <a href="/docs">Docs</a>
  <a routerLink="/dashboard">Dashboard</a>
  <button (click)="saveItem()">AngularSave</button>
  <form (ngSubmit)="onSubmit()"></form>
  <input [(ngModel)]="username" />
  <div role="button" tabindex="0" onclick="openPanel(); trackClick()">Custom button</div>
  <div tabindex="0">Focus only</div>
  <div tabindex="-1">Not focusable</div>
  <section class="layout">Layout</section>
</body>
</html>
`
	inspect := func(filePath, sub string) StaticEvidenceReport {
		off := findTagRune(t, htmlSrc, sub)
		ctrl := DraftControl{File: filePath, SourceOffset: off, Anchor: sub}
		rep := InspectDraftControlEvidence(filePath, htmlSrc, ctrl, nil)
		if err := rep.ThreeEvidence.Validate(); err != nil {
			t.Fatalf("Validate failed for %q: %v", sub, err)
		}
		return rep
	}

	// Confirmed interactive
	for _, sub := range []string{
		`<button onclick="submitForm(); closeDialog()">`,
		`<select onchange="reloadList()">`,
		`<div role="button" tabindex="0" onclick="openPanel(); trackClick()">`,
	} {
		if rep := inspect("src/index.html", sub); rep.ThreeEvidence.StaticStatus != evidence.StaticStatusConfirmedInteractive {
			t.Errorf("html %q: got %+v, want confirmed_interactive", sub, rep.ThreeEvidence)
		}
	}

	// Unknown (runtime_verify_queue)
	for _, sub := range []string{
		`<form onsubmit="handleSubmit()">`,
		`<a href="/docs">`,
		`<a routerLink="/dashboard">`,
		`<button (click)="saveItem()">`,
		`<form (ngSubmit)="onSubmit()">`,
		`<input [(ngModel)]="username" />`,
		`<div tabindex="0">`,
	} {
		if rep := inspect("src/app.component.html", sub); rep.ThreeEvidence.StaticStatus != evidence.StaticStatusUnknown {
			t.Errorf("angular/html %q: got %+v, want unknown", sub, rep.ThreeEvidence)
		}
	}

	// Display only
	for _, sub := range []string{
		`<button onclick="return false">`,
		`<div tabindex="-1">`,
		`<section class="layout">`,
	} {
		if rep := inspect("src/index.html", sub); rep.ThreeEvidence.StaticStatus != evidence.StaticStatusDisplayOnly {
			t.Errorf("html %q: got %+v, want display_only", sub, rep.ThreeEvidence)
		}
	}

	// Astro dispatch check
	astroSrc := `---
const title = "Home";
---
<button onclick="openMenu(); logNav()">Menu</button>
<a href="/about">About</a>
`
	if rep := InspectDraftControlEvidence("src/pages/index.astro", astroSrc, DraftControl{
		File:         "src/pages/index.astro",
		SourceOffset: findTagRune(t, astroSrc, `<button onclick="openMenu(); logNav()">`),
	}, nil); rep.ThreeEvidence.StaticStatus != evidence.StaticStatusConfirmedInteractive {
		t.Errorf("astro button: got %+v, want confirmed_interactive", rep.ThreeEvidence)
	}
}

func TestNonJSXThreeEvidence_VueFormMakingSample(t *testing.T) {
	sampleRoot := strings.TrimSpace(os.Getenv("LOOPIE_VUE_SAMPLE_DIR"))
	if sampleRoot == "" {
		t.Skip("LOOPIE_VUE_SAMPLE_DIR not set; skipping local read-only Vue sample integration test")
	}
	if _, err := os.Stat(sampleRoot); err != nil {
		t.Skipf("read-only sample 8_vue-form-making not available: %v", err)
	}

	scanRes, err := ScanProject(sampleRoot, ScanOptions{})
	if err != nil {
		t.Fatalf("ScanProject failed: %v", err)
	}
	if scanRes.PureContainerMislabeled != 0 {
		t.Fatalf("expected 0 pure container mislabels, got %d", scanRes.PureContainerMislabeled)
	}

	fileTexts := make(map[string]string)
	controls := make([]evidence.ControlEvidenceV3, 0, len(scanRes.Controls))
	confirmedCnt, unknownCnt, displayCnt, bubbleCnt := 0, 0, 0, 0

	for _, dc := range scanRes.Controls {
		rel := NormalizeRelPath(dc.File)
		text, ok := fileTexts[rel]
		if !ok {
			raw, rerr := os.ReadFile(filepath.Join(sampleRoot, filepath.FromSlash(rel)))
			if rerr != nil {
				t.Fatalf("read %s: %v", rel, rerr)
			}
			text = NormalizeText(raw)
			fileTexts[rel] = text
		}
		rep := InspectDraftControlEvidence(rel, text, dc, nil)
		if err := rep.ThreeEvidence.Validate(); err != nil {
			t.Fatalf("ThreeEvidence.Validate() failed on %s:%d <%s>: %v", rel, dc.Line, dc.Tag, err)
		}
		ctrl := BuildControlEvidenceV3(dc, rep, nil)
		controls = append(controls, ctrl)

		if rep.ThreeEvidence.BubblingContainer {
			bubbleCnt++
		}
		switch rep.ThreeEvidence.StaticStatus {
		case evidence.StaticStatusConfirmedInteractive:
			confirmedCnt++
		case evidence.StaticStatusUnknown:
			unknownCnt++
		case evidence.StaticStatusDisplayOnly:
			displayCnt++
		}
	}

	ledger, err := BuildConservationLedger(ConservationLedgerInput{
		ConfirmedInteractive: confirmedCnt,
		UnknownQueued:        unknownCnt,
		DisplayOnly:          displayCnt,
	})
	if err != nil {
		t.Fatalf("BuildConservationLedger failed: %v", err)
	}

	idx, err := AssembleEvidenceIndexV3(
		"8_vue-form-making",
		"vue-form-making",
		"2026-12-07T00:00:00Z",
		scanRes.VersionLock.SourceTreeHash,
		ledger,
		evidence.ProjectIdentity{Framework: string(scanRes.Inventory.Framework)},
		nil,
		controls,
	)
	if err != nil {
		t.Fatalf("AssembleEvidenceIndexV3 ValidateContract failed: %v", err)
	}

	t.Logf("8_vue-form-making summary: total=%d confirmed_interactive=%d unknown=%d display_only=%d bubbling=%d queue=%d pure_container_mislabeled=%d ledger=%+v",
		len(controls), confirmedCnt, unknownCnt, displayCnt, bubbleCnt, len(idx.RuntimeVerifyQueue), scanRes.PureContainerMislabeled, idx.ConservationLedger)

	if confirmedCnt < 15 {
		t.Errorf("expected significant confirmed_interactive controls on 8_vue-form-making (>=15), got %d", confirmedCnt)
	}
	if unknownCnt < 100 {
		t.Errorf("expected significant unknown controls queued on 8_vue-form-making (>=100), got %d", unknownCnt)
	}
	if displayCnt > 20 {
		t.Errorf("expected display_only drastically reduced from 180/188 (<=20), got %d", displayCnt)
	}
	if len(idx.RuntimeVerifyQueue) != unknownCnt {
		t.Errorf("runtime_verify_queue len=%d != unknown count=%d", len(idx.RuntimeVerifyQueue), unknownCnt)
	}
	if idx.ConservationLedger.SilentSkipped != 0 || idx.ConservationLedger.Expected != idx.ConservationLedger.Processed {
		t.Errorf("conservation ledger imbalanced: %+v", idx.ConservationLedger)
	}
}
