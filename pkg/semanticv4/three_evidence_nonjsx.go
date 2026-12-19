package semanticv4

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// TemplateDialect identifies the template language for B6 static three-evidence inspection.
type TemplateDialect string

const (
	DialectJSX     TemplateDialect = "jsx"
	DialectVue     TemplateDialect = "vue"
	DialectSvelte  TemplateDialect = "svelte"
	DialectHTML    TemplateDialect = "html"
	DialectAstro   TemplateDialect = "astro"
	DialectAngular TemplateDialect = "angular"
)

// DetectTemplateDialect determines the template dialect from a file path extension.
// JSX/TSX/JS/TS and unrecognized paths return DialectJSX so existing JSX alignment is untouched.
func DetectTemplateDialect(filePath string) TemplateDialect {
	low := strings.ToLower(strings.TrimSpace(NormalizeRelPath(filePath)))
	if strings.HasSuffix(low, ".component.html") {
		return DialectAngular
	}
	switch strings.ToLower(path.Ext(low)) {
	case ".vue":
		return DialectVue
	case ".svelte":
		return DialectSvelte
	case ".astro":
		return DialectAstro
	case ".html", ".htm":
		return DialectHTML
	default:
		return DialectJSX
	}
}

type templateTagTier int

const (
	tierNativeOther templateTagTier = iota
	tierNative                      // button, input, select, textarea, summary, option
	tierAnchor                      // a, area
	tierA                           // Known interactive UI components (el-button, el-input, router-link, ...)
	tierB                           // Pure layout containers / passive wrappers (el-container, el-row, el-col, el-form, ...)
	tierC                           // Known components needing runtime verification (el-dropdown-item, el-tab-pane, ...)
	tierUnknownComp                 // Unregistered custom components (kebab-case or PascalCase)
)

type nonJSXTagRule struct {
	tier templateTagTier
	role string
}

// nonJSXTagTable maps known template component tags to their tier and presumed ARIA role.
// Tier A: known interactive components; Tier B: passive layout containers;
// Tier C: known components requiring runtime verification (role "" means unknown).
var nonJSXTagTable = func() map[string]nonJSXTagRule {
	table := make(map[string]nonJSXTagRule)
	add := func(tier templateTagTier, role string, tags ...string) {
		for _, tag := range tags {
			table[tag] = nonJSXTagRule{tier: tier, role: role}
		}
	}
	// ElementUI / Element Plus, Ant Design Vue, Naive UI, Vue Router / Nuxt, custom UI.
	add(tierA, "button", "el-button", "a-button", "n-button", "c-button")
	add(tierA, "textbox",
		"el-input", "el-input-number", "el-color-picker",
		"a-input", "a-textarea", "a-input-number",
		"n-input", "n-input-number", "n-color-picker", "c-input-text")
	add(tierA, "combobox",
		"el-select", "el-cascader", "el-time-picker", "el-time-select", "el-date-picker", "el-autocomplete",
		"a-select", "a-cascader", "a-date-picker", "a-time-picker",
		"n-select", "n-date-picker", "c-select")
	add(tierA, "switch", "el-switch", "a-switch", "n-switch")
	add(tierA, "radio", "el-radio", "el-radio-button", "a-radio", "a-radio-button", "n-radio")
	add(tierA, "checkbox", "el-checkbox", "el-checkbox-button", "a-checkbox", "n-checkbox")
	add(tierA, "slider", "el-slider", "el-rate", "a-slider", "a-rate", "n-slider")
	add(tierA, "link", "el-link", "router-link", "routerlink", "nuxt-link", "nuxtlink", "c-link")
	add(tierB, "",
		"el-container", "el-row", "el-col", "el-form", "el-form-item", "el-header", "el-main",
		"el-aside", "el-footer", "el-radio-group", "el-checkbox-group", "el-button-group",
		"el-card", "el-divider", "el-space",
		"a-layout", "a-layout-header", "a-layout-content", "a-layout-sider", "a-layout-footer",
		"a-row", "a-col", "a-form", "a-form-item", "a-radio-group", "a-checkbox-group",
		"n-layout", "n-grid", "n-gi", "n-form", "n-form-item", "n-space", "n-card",
		"template", "slot", "transition", "transition-group", "keep-alive", "teleport", "suspense")
	add(tierC, "menuitem", "el-dropdown-item", "el-menu-item", "a-menu-item")
	add(tierC, "option", "el-option")
	add(tierC, "",
		"el-dropdown", "el-tabs", "el-tab-pane", "el-submenu", "el-sub-menu", "el-tree",
		"el-table", "el-pagination", "el-upload", "el-dialog", "el-drawer", "el-popover",
		"el-tooltip", "a-dropdown", "a-tab-pane", "a-tabs")
	return table
}()

var (
	// Standard DOM non-click interactive events (otherBinding).
	nonJSXOtherDOMEvents = map[string]bool{
		"change": true, "input": true, "submit": true, "ngsubmit": true, "keydown": true, "keyup": true,
		"keypress": true, "dblclick": true, "doubleclick": true, "mousedown": true, "mouseup": true,
		"pointerdown": true, "touchstart": true,
	}

	// Behavior data-* attributes commonly delegated by third-party libraries (e.g. clipboard.js, Bootstrap).
	nonJSXDataBehaviorAttrs = map[string]bool{
		"data-clipboard-text": true, "data-clipboard-target": true, "data-toggle": true,
		"data-bs-toggle": true, "data-action": true,
	}

	nonJSXMethodsBlockRE  = regexp.MustCompile(`\bmethods\s*:\s*\{`)
	nonJSXMethodDeclRE    = regexp.MustCompile(`(?m)(?:^|[,\n{])\s*(?:async\s+)?([A-Za-z_$][\w$]*)\s*\(`)
	nonJSXMethodPropFnRE  = regexp.MustCompile(`(?m)(?:^|[,\n{])\s*([A-Za-z_$][\w$]*)\s*:\s*`)
	nonJSXTemplateNoopSet = map[string]bool{
		"": true, ";": true, "return": true, "return false": true, "return true": true, "return null": true,
		"return undefined": true, "null": true, "true": true, "false": true, "void(0)": true, "void 0": true,
		"javascript:void(0)": true,
	}
)

type parsedTemplateOpenTag struct {
	tag                 string
	selfClosing         bool
	hasClickBinding     bool
	clickExpr           string
	clickSelfMod        bool
	clickStopMod        bool
	hasOtherDOMBinding  bool
	hasComponentEvent   bool
	hasRoleAttr         bool
	roleLiteral         *string
	hasTabIndexAttr     bool
	tabIndexLiteral     *int
	disabledLiteral     bool
	typeLiteral         string
	hrefLiteral         string
	hasHrefAttr         bool
	hasToAttr           bool
	hasDataBehaviorAttr bool
	hasContentEditable  bool
	hasControls         bool
	hasSpread           bool
}

func classifyTemplateTag(tag string) (templateTagTier, string) {
	low := strings.ToLower(tag)
	if b6NativeTags[low] {
		return tierNative, ""
	}
	if low == "a" || low == "area" {
		return tierAnchor, ""
	}
	if rule, ok := nonJSXTagTable[low]; ok {
		return rule.tier, rule.role
	}
	if !b6FragmentRE.MatchString(tag) && (strings.Contains(tag, "-") || isUpperStart(tag)) {
		return tierUnknownComp, ""
	}
	return tierNativeOther, ""
}

// parseTemplateOpenTag extracts normalized interactive evidence channels from a non-JSX open tag.
func parseTemplateOpenTag(openTag string, dialect TemplateDialect) parsedTemplateOpenTag {
	tok := tokenizeOpenTag(openTag, tagModeTemplate)
	res := parsedTemplateOpenTag{tag: tok.tag, selfClosing: tok.selfClosing, hasSpread: tok.hasSpread}

	recordEvent := func(rawEvent string, mods []string, expr string) {
		ev := strings.ToLower(strings.TrimSpace(rawEvent))
		if ev == "" {
			return
		}
		if ev == "click" || ev == "clickcapture" {
			res.hasClickBinding = true
			if res.clickExpr == "" {
				res.clickExpr = strings.TrimSpace(expr)
			}
			for _, m := range mods {
				switch strings.ToLower(m) {
				case "self":
					res.clickSelfMod = true
				case "stop", "stoppropagation":
					res.clickStopMod = true
				}
			}
			return
		}
		if nonJSXOtherDOMEvents[ev] {
			res.hasOtherDOMBinding = true
		} else {
			res.hasComponentEvent = true
		}
	}

	for _, attr := range tok.attrs {
		rawName := attr.name
		lowName := strings.ToLower(rawName)
		val := strings.TrimSpace(attr.val)
		hasVal := attr.kind != attrShorthand
		braced := attr.kind == attrBraced

		// 1. Vue / Alpine shorthand events: `@click`, `@click.stop`, `@command`, `@input-change`
		if strings.HasPrefix(rawName, "@") && len(rawName) > 1 {
			parts := strings.Split(rawName[1:], ".")
			recordEvent(parts[0], parts[1:], val)
			continue
		}
		// 2. Vue `v-on:*` and Alpine `x-on:*`
		if strings.HasPrefix(lowName, "v-on:") || strings.HasPrefix(lowName, "x-on:") {
			parts := strings.Split(rawName[5:], ".")
			recordEvent(parts[0], parts[1:], val)
			continue
		}
		if lowName == "v-on" || lowName == "v-bind" {
			res.hasSpread = true
			continue
		}
		// 3. Svelte `on:click|preventDefault={fn}`
		if strings.HasPrefix(lowName, "on:") && len(rawName) > 3 {
			parts := strings.Split(rawName[3:], "|")
			recordEvent(parts[0], parts[1:], val)
			continue
		}
		// 4. Angular two-way binding `[(ngModel)]="x"`
		if strings.HasPrefix(rawName, "[(") && strings.HasSuffix(rawName, ")]") && len(rawName) > 4 {
			continue
		}
		// 5. Angular event binding `(click)="save()"`, `(ngSubmit)="onSubmit()"`, `(keyup.enter)="go()"`
		if strings.HasPrefix(rawName, "(") && strings.HasSuffix(rawName, ")") && len(rawName) > 2 {
			parts := strings.Split(rawName[1:len(rawName)-1], ".")
			recordEvent(parts[0], parts[1:], val)
			continue
		}
		// 6. Vue `v-model*` / Alpine `x-model*` / Svelte `bind:*`
		if lowName == "v-model" || strings.HasPrefix(lowName, "v-model.") || strings.HasPrefix(lowName, "v-model:") ||
			lowName == "x-model" || strings.HasPrefix(lowName, "x-model.") || strings.HasPrefix(lowName, "bind:") {
			continue
		}

		// 7. Dynamic bound attributes: Vue `:attr` / `v-bind:attr`, Angular `[attr]` / `[attr.x]`
		isDynamicBind := false
		boundName := lowName
		switch {
		case strings.HasPrefix(lowName, ":") && len(lowName) > 1:
			isDynamicBind = true
			boundName = strings.Split(lowName[1:], ".")[0]
		case strings.HasPrefix(lowName, "v-bind:") && len(lowName) > 7:
			isDynamicBind = true
			boundName = strings.Split(lowName[7:], ".")[0]
		case strings.HasPrefix(lowName, "[") && strings.HasSuffix(lowName, "]") && len(lowName) > 2:
			isDynamicBind = true
			inner := strings.TrimPrefix(lowName[1:len(lowName)-1], "attr.")
			boundName = strings.Split(inner, ".")[0]
		}
		if isDynamicBind {
			switch boundName {
			case "disabled":
				if val == "true" {
					res.disabledLiteral = true
				}
			case "role":
				res.hasRoleAttr = true
				res.roleLiteral = nil
				if s, ok := unquoteJSStringLiteral(val); ok {
					res.roleLiteral = &s
				}
			case "tabindex":
				res.hasTabIndexAttr = true
				res.tabIndexLiteral = nil
				if n, err := strconv.Atoi(val); err == nil && b6TabIndexIntRE.MatchString(val) {
					res.tabIndexLiteral = &n
				}
			case "href":
				res.hasHrefAttr = true
				if s, ok := unquoteJSStringLiteral(val); ok {
					res.hrefLiteral = s
				}
			case "to", "routerlink":
				res.hasToAttr = true
			default:
				if nonJSXDataBehaviorAttrs[boundName] {
					res.hasDataBehaviorAttr = true
				}
			}
			continue
		}

		// 8. Standard HTML / Svelte 5 / Astro `on*` event attributes (`onclick`, `onchange`, `onsubmit`, `onClick`)
		if strings.HasPrefix(lowName, "on") && len(lowName) > 2 && hasVal {
			evName := lowName[2:]
			if evName == "click" || evName == "clickcapture" || nonJSXOtherDOMEvents[evName] {
				recordEvent(evName, nil, val)
				continue
			}
		}

		// 9. Standard HTML attributes
		switch lowName {
		case "disabled":
			if !hasVal {
				res.disabledLiteral = true
			} else if braced {
				if val == "true" {
					res.disabledLiteral = true
				}
			} else {
				lv := strings.ToLower(val)
				if lv == "" || lv == "true" || lv == "disabled" {
					res.disabledLiteral = true
				}
			}
		case "type":
			if !braced {
				res.typeLiteral = strings.ToLower(val)
			} else if s, ok := unquoteJSStringLiteral(val); ok {
				res.typeLiteral = strings.ToLower(s)
			}
		case "href":
			res.hasHrefAttr = true
			if !braced {
				res.hrefLiteral = val
			} else if s, ok := unquoteJSStringLiteral(val); ok {
				res.hrefLiteral = s
			}
		case "to", "routerlink":
			res.hasToAttr = true
		case "role":
			res.hasRoleAttr = true
			if !braced && hasVal {
				s := strings.ToLower(val)
				res.roleLiteral = &s
			} else if braced {
				res.roleLiteral = nil
				if s, ok := unquoteJSStringLiteral(val); ok {
					ls := strings.ToLower(s)
					res.roleLiteral = &ls
				}
			}
		case "tabindex":
			res.hasTabIndexAttr = true
			cleanVal := val
			if braced {
				if s, ok := unquoteJSStringLiteral(val); ok {
					cleanVal = s
				}
				res.tabIndexLiteral = nil
			}
			if b6TabIndexIntRE.MatchString(cleanVal) {
				if n, err := strconv.Atoi(cleanVal); err == nil {
					res.tabIndexLiteral = &n
				}
			}
		case "contenteditable":
			if !hasVal || strings.ToLower(val) == "true" || val == "" {
				res.hasContentEditable = true
			}
		case "controls":
			if !hasVal || strings.ToLower(val) != "false" {
				res.hasControls = true
			}
		default:
			if nonJSXDataBehaviorAttrs[lowName] {
				res.hasDataBehaviorAttr = true
			}
		}
	}

	_ = dialect
	return res
}

// InspectTemplateStaticEvidence evaluates a single non-JSX template opening element at openStartRune.
func InspectTemplateStaticEvidence(
	dialect TemplateDialect,
	filePath, fileText string,
	openStartRune int,
	ctx *StaticEvidenceContext,
) StaticEvidenceReport {
	ridx := NewRuneIndex(fileText)
	return inspectNonJSXStaticEvidenceWithIndex(dialect, filePath, fileText, openStartRune, ridx, ctx)
}

func inspectNonJSXStaticEvidenceWithIndex(
	dialect TemplateDialect,
	filePath, fileText string,
	openStartRune int,
	ridx *RuneIndex,
	ctx *StaticEvidenceContext,
) StaticEvidenceReport {
	runes := ridx.Runes()
	openEndRune := openStartRune
	if dialect == DialectVue {
		if gt := vueOpenTagEndRunes(runes, openStartRune); gt >= 0 {
			openEndRune = gt + 1
		} else {
			openEndRune = openTagEndRunes(runes, openStartRune)
		}
	} else {
		_, gt, _ := MarkupOpenTagRunes(runes, openStartRune)
		if gt > openStartRune && gt < len(runes) {
			openEndRune = gt + 1
		} else {
			openEndRune = openTagEndRunes(runes, openStartRune)
		}
	}

	openText := ridx.SliceRunes(openStartRune, openEndRune)
	parsed := parseTemplateOpenTag(openText, dialect)

	startLine, startCol := ridx.LineColAtRune(openStartRune)
	endLine, endCol := ridx.LineColAtRune(openEndRune)
	loc := StaticEvidenceLoc{File: NormalizeRelPath(filePath), StartLine: startLine, StartCol: startCol, EndLine: endLine, EndCol: endCol}

	tag := parsed.tag
	lowTag := strings.ToLower(tag)
	tier, tierRole := classifyTemplateTag(tag)
	isTierCOrUnknown := tier == tierC || tier == tierUnknownComp

	inactive := (lowTag == "input" && parsed.typeLiteral == "hidden") || parsed.disabledLiteral
	nativeInteractive := !inactive && (tier == tierNative ||
		tier == tierA ||
		(tier == tierAnchor && (parsed.hrefLiteral != "" || parsed.hasToAttr)) ||
		parsed.hasContentEditable ||
		((lowTag == "audio" || lowTag == "video") && parsed.hasControls))

	// Interactive role resolution
	var rolePtr *string
	roleStr := ""
	if parsed.hasRoleAttr && parsed.roleLiteral != nil {
		s := *parsed.roleLiteral
		rolePtr, roleStr = &s, s
	} else if !parsed.hasRoleAttr {
		switch {
		case (tier == tierA || tier == tierC) && tierRole != "":
			s := tierRole
			rolePtr, roleStr = &s, s
		case tier == tierAnchor && (nativeInteractive || parsed.hasHrefAttr || parsed.hasToAttr || parsed.hasSpread):
			s := "link"
			rolePtr, roleStr = &s, s
		}
	}
	hasInteractiveRole := rolePtr != nil && b6InteractiveRoles[roleStr]

	// Keyboard focusable resolution
	tabIndexPtr := parsed.tabIndexLiteral
	focusablePtr := computeFocusablePtr(inactive, nativeInteractive, tabIndexPtr,
		parsed.hasTabIndexAttr, tier == tierAnchor && roleStr == "link" && !nativeInteractive, isTierCOrUnknown)

	// Click / DOM event binding resolution
	hasOnClick := parsed.hasClickBinding
	bodyText, isBlockBody, hasBody := resolveTemplateHandlerBody(parsed.clickExpr, dialect, filePath, fileText, ctx)
	unresolved := hasOnClick || parsed.hasComponentEvent || parsed.hasDataBehaviorAttr || parsed.hasSpread || isTierCOrUnknown
	handlerKind, handlerResolved := handlerOutcome(hasBody, bodyText, isBlockBody, nonJSXTemplateNoopSet, unresolved)

	// Bubbling container check:
	// Only non-interactive native tags or Tier B containers with a DOM click binding (not .self),
	// not self-closing, and containing at least one interactive descendant.
	bubbleContainer := false
	if !nativeInteractive && !hasInteractiveRole && !isTierCOrUnknown &&
		hasOnClick && !parsed.clickSelfMod && !parsed.selfClosing {
		elemEndRune := findTemplateElementEndRune(dialect, fileText, ridx, tag, openStartRune, openEndRune)
		if elemEndRune > openEndRune &&
			hasInteractiveDescendant(dialect, ridx, nil, openEndRune, elemEndRune) {
			bubbleContainer = true
		}
	}

	return finalizeStaticEvidence(staticEvidenceFacts{
		tag: tag, nativeInteractive: nativeInteractive, inactive: inactive,
		rolePtr: rolePtr, roleStr: roleStr, focusablePtr: focusablePtr, tabIndexPtr: tabIndexPtr,
		hasOnClick: hasOnClick, handlerResolved: handlerResolved, handlerKind: handlerKind,
		otherBinding: parsed.hasOtherDOMBinding, bubbleContainer: bubbleContainer,
		customOrUnknownComp: isTierCOrUnknown, hasSpread: parsed.hasSpread,
		hasComponentEvent: parsed.hasComponentEvent, hasDataBehaviorAttr: parsed.hasDataBehaviorAttr,
		hasRoleAttr: parsed.hasRoleAttr, forceUnknown: isTierCOrUnknown,
	}, loc)
}

func findTemplateElementEndRune(dialect TemplateDialect, fileText string, ridx *RuneIndex, tag string, openStartRune, openEndRune int) int {
	if dialect == DialectVue {
		if endPos := balanceVueElementEndRunes(ridx.Runes(), openStartRune, ridx.Len()); endPos >= openEndRune {
			return endPos + 1
		}
		return openEndRune
	}
	masked := MaskMarkupBlocks(fileText)
	gtRune := openEndRune - 1
	if gtRune < openStartRune {
		gtRune = openStartRune
	}
	return MarkupElementEndRunes(masked, NewRuneIndex(masked), tag, gtRune, false)
}

// extractScriptBlocks returns concatenated contents of all <script>...</script> blocks in fileText.
func extractScriptBlocks(fileText string) string {
	var parts []string
	for _, m := range markupScriptRE.FindAllStringSubmatch(fileText, -1) {
		if len(m) >= 2 && strings.TrimSpace(m[1]) != "" {
			parts = append(parts, m[1])
		}
	}
	return strings.Join(parts, "\n")
}

// findVueMethodInScript locates a method named `name` inside a Vue Options API `methods: { ... }` block.
func findVueMethodInScript(scriptText, name string) (string, bool, bool) {
	if scriptText == "" || name == "" {
		return "", false, false
	}
	ridx := NewRuneIndex(scriptText)
	runes := ridx.Runes()
	for _, loc := range nonJSXMethodsBlockRE.FindAllStringIndex(scriptText, -1) {
		braceRune := ridx.ByteToRune(loc[1] - 1)
		endRune := matchDelimitersRunes(runes, braceRune)
		if endRune > braceRune+1 {
			if b, blk, ok := findDeclInText(string(runes[braceRune+1:endRune-1]), name, declLookupObject); ok {
				return b, blk, true
			}
		}
	}
	return "", false, false
}

func braceDepthAtRune(runes []rune, target int) int {
	depth := 0
	var quote rune
	n := minInt(target, len(runes))
	for i := 0; i < n; i++ {
		ch := runes[i]
		if quote != 0 {
			if ch == '\\' {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '/' && i+1 < n && runes[i+1] == '/' {
			for i < n && runes[i] != '\n' {
				i++
			}
			continue
		}
		if ch == '/' && i+1 < n && runes[i+1] == '*' {
			i += 2
			for i+1 < n && !(runes[i] == '*' && runes[i+1] == '/') {
				i++
			}
			i++
			continue
		}
		if (ch == '"' || ch == '\'' || ch == '`') && QuoteStartsString(runes, i) {
			quote = ch
			continue
		}
		if ch == '{' || ch == '(' || ch == '[' {
			depth++
		} else if ch == '}' || ch == ')' || ch == ']' {
			if depth > 0 {
				depth--
			}
		}
	}
	return depth
}

func resolveTemplateHandlerBody(
	expr string,
	dialect TemplateDialect,
	filePath, fileText string,
	ctx *StaticEvidenceContext,
) (body string, isBlock bool, ok bool) {
	expr = strings.TrimSpace(stripOuterComments(expr))
	if expr == "" {
		return "", false, false
	}

	// 1. Inline arrow or function expression: `() => ...`, `function() { ... }`
	if b, blk, found := extractInlineFunctionBody(expr); found {
		return b, blk, true
	}

	scriptText := extractScriptBlocks(fileText)
	resolveByName := func(name string) (string, bool, bool) {
		if scriptText != "" {
			if b, blk, found := findFunctionLikeDeclInText(scriptText, name); found {
				return b, blk, true
			}
			if b, blk, found := findVueMethodInScript(scriptText, name); found {
				return b, blk, true
			}
		}
		return resolveIdentFunctionBody(name, filePath, fileText, ctx, map[string]bool{}, 0)
	}

	// 2. Simple identifier reference (e.g. `@click="handleUpload"`, `on:click={handleSave}`)
	if b6SimpleIdentRE.MatchString(expr) {
		return resolveByName(expr)
	}

	// 3. Single simple call expression `callee(args...)` (e.g. `@click="handleOptionsRemove(index)"`, `(click)="save()"`)
	trimmedNoSemi := strings.TrimSpace(strings.TrimSuffix(expr, ";"))
	if isSimpleIdentCallExpr(trimmedNoSemi) {
		parenIdx := strings.IndexByte(trimmedNoSemi, '(')
		callee := strings.TrimSpace(trimmedNoSemi[:parenIdx])
		if callee != "console" && callee != "return" && callee != "if" && callee != "void" {
			if b, blk, found := resolveByName(callee); found {
				return b, blk, true
			}
			// Unresolved external/class method call -> stays unknown (matches M03 / H04).
			return "", false, false
		}
	}

	// 4. Inline template statement/expression (e.g. `data.options.defaultValue=0`, `return false`, `console.log(1)`, `a(); b()`)
	// In Vue/HTML/Angular/Astro attributes, inline JS statements execute directly as a handler body.
	if dialect != DialectSvelte {
		return expr, true, true
	}

	return "", false, false
}
