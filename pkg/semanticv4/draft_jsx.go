package semanticv4

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// NativeTags lists intrinsic HTML and React Native interactive primitives.
var NativeTags = map[string]bool{
	"button": true, "input": true, "select": true, "textarea": true,
	"a": true, "Link": true, "NavLink": true, "summary": true,
	"Pressable": true, "TouchableOpacity": true, "TouchableHighlight": true,
	"TouchableWithoutFeedback": true, "TouchableNativeFeedback": true,
	"TextInput": true, "Switch": true, "CheckBox": true, "Picker": true, "Slider": true,
}

// NativeInputKinds maps HTML <input type="..."> to semantic control kinds.
var NativeInputKinds = map[string]string{
	"checkbox": "switch",
	"radio":    "switch",
	"range":    "slider",
	"file":     "upload",
	"submit":   "button",
	"button":   "button",
	"reset":    "button",
}

// NativeKind maps NativeTags to their default semantic control kind.
var NativeKind = map[string]string{
	"button":                   "button",
	"input":                    "input",
	"select":                   "select",
	"textarea":                 "input",
	"a":                        "link",
	"Link":                     "link",
	"NavLink":                  "link",
	"summary":                  "interaction",
	"Pressable":                "button",
	"TouchableOpacity":         "button",
	"TouchableHighlight":       "button",
	"TouchableWithoutFeedback": "button",
	"TouchableNativeFeedback":  "button",
	"TextInput":                "input",
	"Switch":                   "switch",
	"CheckBox":                 "switch",
	"Picker":                   "select",
	"Slider":                   "slider",
}

// StrongRule pairs a semantic kind with ordered component-name keywords (first match wins).
type StrongRule struct {
	Kind string
	Keys []string
}

// StrongKeywords mirrors draft_jsx.py STRONG in exact priority order.
var StrongKeywords = []StrongRule{
	{Kind: "upload", Keys: []string{"upload", "dropzone", "fileinput", "fileselect"}},
	{Kind: "slider", Keys: []string{"slider", "range", "scrubber"}},
	{Kind: "switch", Keys: []string{"checkbox", "switch", "toggle", "radio", "radiogroup", "radiobutton"}},
	{Kind: "select", Keys: []string{"select", "combobox", "listbox", "picker", "colorpicker", "fontpicker", "iconpicker"}},
	{Kind: "input", Keys: []string{
		"textfield", "textinput", "textarea", "searchinput", "searchfield",
		"numberfield", "numberinput", "nameinput", "renameinput", "field",
		"input", "editor",
	}},
	{Kind: "link", Keys: []string{"link", "hyperlink"}},
	{Kind: "interaction", Keys: []string{
		"dialog", "modal", "menu", "submenu", "popover", "dropdown", "contextmenu", "palette",
		"sidebar", "toolbar", "island", "tabs", "drawer", "sheet", "accordion",
		"popout", "popconfirm", "switcher", "stepper", "form", "preview", "carousel", "table",
	}},
	{Kind: "button", Keys: []string{
		"button", "btn", "iconbutton", "toolbutton", "togglebutton", "actionbutton",
		"action", "icon", "tool", "tab", "chip",
	}},
}

// NameAttrs defines the priority order for extracting human-readable names from attributes.
var NameAttrs = []string{"aria-label", "title", "placeholder", "label", "name", "text"}

// StructuralWords lists passive layout/display component suffixes that must not be classified
// as controls without explicit interaction evidence.
var StructuralWords = map[string]bool{
	"context": true, "provider": true, "heading": true, "content": true, "root": true,
	"group": true, "wrapper": true, "container": true, "list": true, "label": true,
	"text": true, "icon": true, "legend": true, "hidden": true, "portal": true,
	"title": true, "description": true, "footer": true, "header": true, "overlay": true,
	"backdrop": true, "center": true, "error": true, "hint": true, "tooltip": true,
	"cell": true, "row": true, "body": true, "head": true, "separator": true,
	"divider": true, "table": true, "layout": true, "tabbar": true, "card": true,
	"grid": true, "stack": true, "panel": true, "section": true, "column": true,
	"col": true, "avatar": true, "badge": true, "chip": true, "spinner": true,
	"skeleton": true, "empty": true, "banner": true, "toast": true, "chevron": true,
	"right": true, "left": true, "down": true, "up": true, "indicator": true,
	"progress": true, "tablist": true, "menubar": true, "fieldset": true, "caption": true,
	"inset": true, "pane": true, "message": true, "helper": true, "shortcut": true,
	"value": true, "viewport": true, "arrow": true, "anchor": true, "sub": true,
	"example": true, "demo": true, "showcase": true, "playground": true,
}

var (
	uiShellPrefixes = map[string]bool{
		"el": true, "a": true, "n": true, "van": true, "ant": true, "ui": true, "v": true,
	}
	genericIdent = map[string]bool{
		"label": true, "value": true, "options": true, "children": true, "props": true,
		"data": true, "items": true, "name": true, "title": true, "text": true,
		"color": true, "id": true, "key": true, "type": true, "size": true, "state": true,
	}
	displayNameHints = []string{"copyable", "viewer", "output", "result"}
	styledNativeSet  = map[string]bool{
		"a": true, "button": true, "input": true, "select": true, "textarea": true, "summary": true,
	}
	styledPassiveSet = map[string]bool{
		"div": true, "span": true, "section": true, "header": true, "footer": true,
		"main": true, "aside": true, "article": true, "p": true, "ul": true, "ol": true,
		"li": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	}
	interactiveAttrsSet = map[string]bool{
		"onClick": true, "onChange": true, "onInput": true, "onSubmit": true,
		"onKeyDown": true, "onKeyUp": true, "onPointerDown": true, "onPointerUp": true,
		"onMouseDown": true, "onMouseUp": true, "onFocus": true, "onBlur": true,
		"onPress": true, "onSelect": true, "onToggle": true, "onOpenChange": true,
		"onValueChange": true, "onCheckedChange": true, "href": true, "to": true,
		"tabIndex": true, "contentEditable": true,
	}
	disabledTrueSet = map[string]bool{
		"{true}": true, "{!0}": true, "true": true, `"true"`: true, `'true'`: true,
	}

	codeyRE          = regexp.MustCompile(`[();=>{}&|]|^\s*\.`)
	navAttrRE        = regexp.MustCompile(`(?:^|\s)(?:href|to)\s*=`)
	hrefAttrRE       = regexp.MustCompile(`(?:^|\s)href\s*=`)
	tabIndexAttrRE   = regexp.MustCompile(`(?:^|\s)tab[Ii]ndex\s*=`)
	inputPropRE      = regexp.MustCompile(`(?:^|\s)(?:type|placeholder|name|value|defaultValue|as)\s*=`)
	formActionRE     = regexp.MustCompile(`(?:^|\s)action\s*=`)
	readonlyRE       = regexp.MustCompile(`(?i)\breadonly\b|\bread-?only\b|\b:readonly\b|\bv-model:readonly\b`)
	preBlockRE       = regexp.MustCompile(`(?i)<pre[\s>]`)
	jsxSpreadStartRE = regexp.MustCompile(`^\{\s*\.\.\.\s*[A-Za-z_$]`)
	linguiMsgRE      = regexp.MustCompile(`\bmsg\s*\(\s*\{[^{}]*?\bmessage\s*:\s*["'\x60]([^"'\x60]+)["'\x60]`)
	tlCallRE         = regexp.MustCompile(`\b[tl]\s*(?:\x60([^\x60]+)\x60|\(\s*["'\x60]([^"'\x60]+)["'\x60])`)
	childTCallRE     = regexp.MustCompile(`\bt\(\s*["'\x60]([^"'\x60]+)["'\x60]`)
	wordSplitRE      = regexp.MustCompile(`[._:\-\s]+`)
	identFullRE      = regexp.MustCompile(`^[\w.\-]+$`)
	lowerTagLitRE    = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	iconAttrRE       = regexp.MustCompile(`(?:Icons|icons|iconModule)\.([A-Za-z0-9_]+)`)
	iconSnippetRE    = regexp.MustCompile(`Icons\.([A-Za-z0-9_]+)`)
	dynTagDeclRE     = regexp.MustCompile(`(?:^|[\n;{}])\s*(?:export\s+)?(?:const|let|var)\s+([A-Z][A-Za-z0-9_$]*)\b`)
	styledTagDeclRE  = regexp.MustCompile(`(?:^|[\n;{}])\s*(?:export\s+)?(?:const|let|var)\s+([A-Z][A-Za-z0-9_$]*)\s*(?::[^=\n]+)?=\s*styled\s*(?:\.\s*([a-z][a-z0-9]*)|\(\s*['"]([a-z][a-z0-9]*)['"]\s*\))(?:\s*\.attrs\b|\s*<|\s*\x60|\s*\()`)
	customTagRE      = regexp.MustCompile(`^[A-Z]|\.|[-]`)
	containerNameRE  = regexp.MustCompile(`(?i)(?:Dialog|Modal|Menu|Popover|Dropdown|Drawer|Sheet|Accordion|Tabs|Toolbar|Sidebar|Palette|Form|Table|Carousel|Stepper|Switcher)$`)
	dynConstructRE   = regexp.MustCompile(`\b(?:React\.)?createElement\s*\(|\bcloneElement\s*\(|<Component\b`)
	roleInteractRE   = regexp.MustCompile(`button|link|menuitem|option|checkbox|radio|tab|switch`)
)

// Words splits a camelCase / PascalCase / dot / dash / colon identifier into lowercase tokens.
func Words(name string) []string {
	parts := wordSplitRE.Split(name, -1)
	var out []string
	for _, p := range parts {
		if p == "" {
			continue
		}
		out = append(out, splitCamelTokens(p)...)
	}
	return out
}

func splitCamelTokens(s string) []string {
	runes := []rune(s)
	n := len(runes)
	var out []string
	i := 0
	for i < n {
		if unicode.IsUpper(runes[i]) {
			start := i
			for i < n && unicode.IsUpper(runes[i]) {
				i++
			}
			// Acronym followed by Lower: "HTMLInput" -> "HTML", "Input"
			if i < n && unicode.IsLower(runes[i]) {
				if i-start > 1 {
					out = append(out, strings.ToLower(string(runes[start:i-1])))
					start = i - 1
				}
				for i < n && (unicode.IsLower(runes[i]) || unicode.IsDigit(runes[i])) {
					i++
				}
				out = append(out, strings.ToLower(string(runes[start:i])))
			} else {
				out = append(out, strings.ToLower(string(runes[start:i])))
			}
			continue
		}
		if unicode.IsLower(runes[i]) || unicode.IsDigit(runes[i]) {
			start := i
			for i < n && (unicode.IsLower(runes[i]) || unicode.IsDigit(runes[i])) {
				i++
			}
			out = append(out, strings.ToLower(string(runes[start:i])))
			continue
		}
		i++
	}
	return out
}

// JSXAttrValue extracts the value of attribute `name` from a JSX open tag string.
func JSXAttrValue(tagText, name string) string {
	return jsxAttrValue(tagText, name)
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func reservedNamePrefix(low string) bool {
	for _, pref := range []string{"undefined", "null", "true", "false", "props", "this."} {
		if strings.HasPrefix(low, pref) {
			return true
		}
	}
	return false
}

func validateIdentName(s string, maxRunes int) string {
	if s == "" {
		return ""
	}
	rc := utf8.RuneCountInString(s)
	if rc > maxRunes || (rc < 2 && isASCIIString(s)) || reservedNamePrefix(strings.ToLower(s)) {
		return ""
	}
	return s
}

func acceptableName(s string) string {
	if s == "" || codeyRE.MatchString(s) || genericIdent[strings.ToLower(s)] {
		return ""
	}
	return validateIdentName(s, 70)
}

// HumaniseEx cleans an attribute or text value into a human-readable control name,
// resolving i18n calls via resolver when provided.
// Returns (name, nameSource); nameSource is only set for i18n_inline / i18n_dict / i18n_key.
func HumaniseEx(raw string, resolver *I18nResolver) (string, string) {
	if raw == "" {
		return "", ""
	}
	s := strings.Join(strings.Fields(raw), " ")
	if s == "" {
		return "", ""
	}
	if resolver == nil {
		resolver = CurrentI18n()
	}
	res := resolver.ResolveExpression(s)
	if res.Text != "" && res.Source != "" {
		if name := acceptableName(res.Text); name != "" {
			if res.Source == "literal" {
				return name, ""
			}
			return name, res.Source
		}
	}
	if mm := linguiMsgRE.FindStringSubmatch(s); mm != nil {
		s = mm[1]
	}
	if m := tlCallRE.FindStringSubmatch(s); m != nil {
		key := m[1]
		if key == "" {
			key = m[2]
		}
		var parts []string
		for _, x := range strings.Split(key, ".") {
			if x != "" {
				parts = append(parts, x)
			}
		}
		for len(parts) > 1 {
			last := strings.ToLower(parts[len(parts)-1])
			if last == "title" || last == "label" || last == "placeholder" ||
				last == "description" || last == "text" || last == "tooltip" || last == "shortcut" {
				parts = parts[:len(parts)-1]
			} else {
				break
			}
		}
		s = strings.Join(parts, ".")
	}
	if identFullRE.MatchString(s) && strings.ContainsAny(s, "._-") {
		parts := strings.Split(s, ".")
		last := parts[len(parts)-1]
		s = strings.NewReplacer("_", " ", "-", " ").Replace(last)
	}
	return acceptableName(s), ""
}

// Humanise returns only the cleaned human-readable name.
func Humanise(raw string) string {
	name, _ := HumaniseEx(raw, nil)
	return name
}

// DisplayHint returns coarse read-only display clues (`pre_block`, `readonly`, `name_*`).
// It never overrides kind; callers mark KindNeedsReview + NeedsAIConfirm.
func DisplayHint(openText, tag, name, bodyText string) []string {
	var reasons []string
	body := bodyText
	if body == "" {
		body = openText
	}
	if strings.EqualFold(tag, "pre") || preBlockRE.MatchString(body) {
		reasons = append(reasons, "pre_block")
	}
	if readonlyRE.MatchString(openText) {
		reasons = append(reasons, "readonly")
	}
	low := strings.ToLower(name)
	for _, key := range displayNameHints {
		if strings.Contains(low, key) {
			reasons = append(reasons, "name_"+key)
			break
		}
	}
	return reasons
}

// HasJSXSpread reports whether openTag contains a top-level `{...expr}` spread outside strings/comments.
func HasJSXSpread(openTag string, lexed *Lexed, baseRuneOffset int) bool {
	if !strings.Contains(openTag, "...") {
		return false
	}
	if lexed == nil {
		lexed = NewLexed(openTag)
		baseRuneOffset = 0
	}
	runes := []rune(openTag)
	brace := 0
	for i := 0; i < len(runes); i++ {
		if lexed.KindAt(baseRuneOffset+i) != "" {
			continue
		}
		ch := runes[i]
		if ch == '{' {
			if brace == 0 && jsxSpreadStartRE.MatchString(string(runes[i:])) {
				return true
			}
			brace++
		} else if ch == '}' {
			if brace > 0 {
				brace--
			}
		}
	}
	return false
}

func hasExplicitInteraction(attrText string, hasEvent bool) bool {
	if hasEvent {
		return true
	}
	if navAttrRE.MatchString(attrText) || tabIndexAttrRE.MatchString(attrText) {
		return true
	}
	role := strings.ToLower(strings.Trim(JSXAttrValue(attrText, "role"), "'\" "))
	return interactiveTriggerRoles[role]
}

func isPassiveWrapper(toks []string, attrText string) bool {
	n := len(toks)
	if n == 0 {
		return false
	}
	hasTok := func(w string) bool {
		for _, t := range toks {
			if t == w {
				return true
			}
		}
		return false
	}
	last := toks[n-1]
	if (hasTok("form") || hasTok("field")) && last == "item" {
		return true
	}
	if n >= 2 && toks[n-2] == "form" && last == "control" && !inputPropRE.MatchString(attrText) {
		return true
	}
	if ((n == 1 && toks[0] == "form") || (n == 2 && uiShellPrefixes[toks[0]] && toks[1] == "form")) &&
		!formActionRE.MatchString(attrText) {
		return true
	}
	if last == "tabs" {
		return true
	}
	if hasTok("sidebar") && (last == "menu" || last == "item") {
		return true
	}
	if hasTok("navigation") && hasTok("menu") && last == "item" {
		return true
	}
	if n == 2 && uiShellPrefixes[toks[0]] && toks[1] == "menu" {
		return true
	}
	return false
}

func isUpperStart(s string) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsUpper(r)
}

func isLowerStart(s string) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLower(r)
}

// ClassifyJSX classifies a JSX/custom/native element into a semantic control kind or "".
// Mirrors draft_jsx.py classify() in exact rule priority order.
func ClassifyJSX(tag, attrText string, hasEvent bool, hasSpread *bool) string {
	toks := Words(tag)
	if NativeTags[tag] {
		kind := NativeKind[tag]
		if tag == "input" {
			typ := strings.ToLower(JSXAttrValue(attrText, "type"))
			if typ == "" {
				typ = "text"
			}
			if mapped, ok := NativeInputKinds[typ]; ok {
				kind = mapped
			} else {
				kind = "input"
			}
		}
		return kind
	}

	explicitSignal := hasExplicitInteraction(attrText, hasEvent)
	if !explicitSignal && isPassiveWrapper(toks, attrText) {
		return ""
	}

	if hrefAttrRE.MatchString(attrText) && (isUpperStart(tag) || strings.Contains(tag, "-")) {
		return "link"
	}

	stems := make([]string, len(toks))
	for i, t := range toks {
		if strings.HasSuffix(t, "s") && len(t) > 3 {
			stems[i] = t[:len(t)-1]
		} else {
			stems[i] = t
		}
	}

	if len(toks) > 0 {
		last := toks[len(toks)-1]
		if last == "trigger" || last == "tab" || last == "tabtrigger" || last == "menuitem" {
			return "button"
		}
		hasMenu, hasItem := false, false
		for _, t := range toks {
			if t == "menu" {
				hasMenu = true
			}
			if t == "item" {
				hasItem = true
			}
		}
		if hasMenu && hasItem && !StructuralWords[last] {
			return "button"
		}
	}

	if len(stems) > 0 {
		lastStem := stems[len(stems)-1]
		switch lastStem {
		case "button", "btn", "iconbutton", "toolbutton", "togglebutton", "actionbutton":
			for _, prev := range stems[:len(stems)-1] {
				if prev == "radio" || prev == "checkbox" || prev == "switch" || prev == "toggle" {
					return "switch"
				}
			}
			return "button"
		}
	}

	structural := len(toks) > 0 && StructuralWords[toks[len(toks)-1]]
	if !structural {
		compound := strings.Join(stems, "")
		for _, rule := range StrongKeywords {
			matched := false
			for _, k := range rule.Keys {
				for _, st := range stems {
					if st == k {
						matched = true
						break
					}
				}
				if matched {
					break
				}
				if len(k) >= 6 && strings.Contains(compound, k) {
					matched = true
					break
				}
			}
			if matched {
				return rule.Kind
			}
		}
	}

	if hasEvent {
		role := strings.ToLower(JSXAttrValue(attrText, "role"))
		typ := strings.ToLower(JSXAttrValue(attrText, "type"))
		spread := false
		if hasSpread != nil {
			spread = *hasSpread
		} else {
			spread = HasJSXSpread(attrText, nil, 0)
		}
		addressable := role != "" ||
			JSXAttrValue(attrText, "aria-label") != "" ||
			JSXAttrValue(attrText, "aria-labelledby") != "" ||
			JSXAttrValue(attrText, "tabindex") != "" ||
			JSXAttrValue(attrText, "tabIndex") != "" ||
			JSXAttrValue(attrText, "data-testid") != "" ||
			spread
		if role == "switch" || role == "checkbox" || role == "radio" || typ == "checkbox" || typ == "radio" {
			return "switch"
		}
		if !addressable && !((isUpperStart(tag) || strings.Contains(tag, "-")) && role != "presentation" && role != "none") {
			return ""
		}
		return "interaction"
	}
	return ""
}

// --- Dynamic native tag & styled component resolution ---

type tagBinding struct {
	declRune int
	tag      string
}

func stripOuterParens(expr string) string {
	return stripOuterDelims(expr, '(', ')', func(s string) bool {
		runes := []rune(s)
		return matchDelimitersRunes(runes, 0) == len(runes)
	}, true)
}

func parseTagLit(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 3 || (s[0] != '\'' && s[0] != '"') || s[len(s)-1] != s[0] {
		return ""
	}
	inner := s[1 : len(s)-1]
	if lowerTagLitRE.MatchString(inner) {
		return inner
	}
	return ""
}

// simpleTagBranches extracts tag literals from a string literal or a single-level ternary.
func simpleTagBranches(expr string) []string {
	s := stripOuterParens(strings.TrimSpace(expr))
	if t := parseTagLit(s); t != "" {
		return []string{t}
	}
	q := strings.IndexByte(s, '?')
	if q <= 0 {
		return nil
	}
	rest := s[q+1:]
	c := strings.IndexByte(rest, ':')
	if c < 0 {
		return nil
	}
	var out []string
	if t := parseTagLit(rest[:c]); t != "" {
		out = append(out, t)
	}
	if t := parseTagLit(rest[c+1:]); t != "" {
		out = append(out, t)
	}
	return out
}

// DynamicNativeTags maps local PascalCase tag variables bound on a single line to a
// native interactive tag literal or a single-level ternary of two tag literals.
func DynamicNativeTags(text string, lexed *Lexed, ridx *RuneIndex) map[string][]tagBinding {
	if lexed == nil {
		lexed = NewLexed(text)
	}
	if ridx == nil {
		ridx = NewRuneIndex(text)
	}
	bindings := make(map[string][]tagBinding)
	for _, loc := range dynTagDeclRE.FindAllStringSubmatchIndex(text, -1) {
		name := text[loc[2]:loc[3]]
		declRune := ridx.ByteToRune(loc[2])
		if lexed.KindAt(declRune) != "" {
			continue
		}
		lineEnd := strings.IndexByte(text[loc[3]:], '\n')
		if lineEnd < 0 {
			lineEnd = len(text)
		} else {
			lineEnd += loc[3]
		}
		stmt := text[loc[3]:lineEnd]
		eq := strings.IndexByte(stmt, '=')
		if eq < 0 {
			continue
		}
		rhs := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(stmt[eq+1:]), ";"))
		for _, t := range simpleTagBranches(rhs) {
			if styledNativeSet[t] {
				bindings[name] = append(bindings[name], tagBinding{declRune: declRune, tag: t})
				break
			}
		}
	}
	return bindings
}

// StyledTagBindings maps local PascalCase `styled.<tag>` / `styled('tag')` declarations.
func StyledTagBindings(text string, lexed *Lexed, ridx *RuneIndex) map[string][]tagBinding {
	if lexed == nil {
		lexed = NewLexed(text)
	}
	if ridx == nil {
		ridx = NewRuneIndex(text)
	}
	bindings := make(map[string][]tagBinding)
	for _, loc := range styledTagDeclRE.FindAllStringSubmatchIndex(text, -1) {
		name := text[loc[2]:loc[3]]
		declRune := ridx.ByteToRune(loc[2])
		if lexed.KindAt(declRune) != "" {
			continue
		}
		tagName := ""
		if loc[4] >= 0 && loc[5] > loc[4] {
			tagName = strings.ToLower(text[loc[4]:loc[5]])
		} else if loc[6] >= 0 && loc[7] > loc[6] {
			tagName = strings.ToLower(text[loc[6]:loc[7]])
		}
		if styledNativeSet[tagName] || styledPassiveSet[tagName] {
			bindings[name] = append(bindings[name], tagBinding{declRune: declRune, tag: tagName})
		}
	}
	return bindings
}

// ResolveDynamicNativeTag returns the nearest preceding dynamic/styled tag binding for tag at runeOff.
func ResolveDynamicNativeTag(bindings map[string][]tagBinding, tag string, runeOff int) string {
	entries := bindings[tag]
	if len(entries) == 0 {
		return ""
	}
	best := ""
	for _, e := range entries {
		if e.declRune < runeOff {
			best = e.tag
		}
	}
	if best != "" {
		return best
	}
	if len(entries) == 1 {
		return entries[0].tag
	}
	return ""
}

// ResolveTagExpression resolves an inline tag-choice expression (e.g. `cond ? 'a' : 'span'`)
// into a native interactive tag name, or "".
func ResolveTagExpression(expr string) string {
	raw := strings.TrimSpace(expr)
	if raw == "" {
		return ""
	}
	if lowerTagLitRE.MatchString(raw) {
		if NativeTags[raw] {
			return raw
		}
		return ""
	}
	for _, t := range simpleTagBranches(raw) {
		if styledNativeSet[t] {
			return t
		}
	}
	return ""
}

// --- Definition-level R4 Presentational Judge ---

// MarkupAttr is one top-level markup attribute token.
type MarkupAttr struct {
	Name     string
	Value    string
	HasValue bool
}

// TopLevelAttrs parses `(name, rawValue, hasValue)` outside quotes and braces in an open tag.
func TopLevelAttrs(openTag string) []MarkupAttr {
	var tokens []string
	var buf strings.Builder
	depth := 0
	var quote rune
	for _, ch := range openTag {
		if quote != 0 {
			buf.WriteRune(ch)
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			buf.WriteRune(ch)
			continue
		}
		if ch == '{' {
			depth++
		} else if ch == '}' && depth > 0 {
			depth--
		}
		if depth == 0 && unicode.IsSpace(ch) {
			if buf.Len() > 0 {
				tokens = append(tokens, buf.String())
				buf.Reset()
			}
			continue
		}
		buf.WriteRune(ch)
	}
	if buf.Len() > 0 {
		tokens = append(tokens, buf.String())
	}
	if len(tokens) > 0 && strings.HasPrefix(tokens[0], "<") {
		tokens = tokens[1:]
	}
	var out []MarkupAttr
	for _, tok := range tokens {
		tok = strings.TrimRight(strings.TrimRight(tok, ">"), "/")
		if tok == "" || tok == ">" || tok == "/>" {
			continue
		}
		name, val, hasEq := strings.Cut(tok, "=")
		name = strings.TrimSpace(name)
		if name == "" || strings.HasPrefix(name, "{") {
			continue
		}
		out = append(out, MarkupAttr{Name: name, Value: strings.TrimSpace(val), HasValue: hasEq})
	}
	return out
}

// UnconditionalDisabled returns "bare" / "literal_true" when disabled is unconditionally set, else "".
func UnconditionalDisabled(openTag string) string {
	for _, a := range TopLevelAttrs(openTag) {
		if a.Name != "disabled" {
			continue
		}
		if !a.HasValue || a.Value == "" {
			return "bare"
		}
		compact := strings.ReplaceAll(a.Value, " ", "")
		if disabledTrueSet[compact] {
			return "literal_true"
		}
		return ""
	}
	return ""
}

// NodeJudgement holds the static verdict for one JSX component call site.
type NodeJudgement struct {
	Status       string // "interactive", "presentational", "unknown"
	Reason       string
	DisabledFact string
}

// ComponentJudge resolves local component definitions to perform R4 presentational proofs.
type ComponentJudge struct {
	Root     string
	ASTIndex map[string]*ASTFileIndex
	Known    map[string]bool
	Aliases  map[string][]string
	texts    map[string]string
	verdicts map[string]string // "path\x00name" -> "interactive"|"presentational"|"unknown"
}

// NewComponentJudge builds a ComponentJudge from scanned AST index and path aliases.
func NewComponentJudge(root string, astIdx map[string]*ASTFileIndex, known map[string]bool, aliases map[string][]string) *ComponentJudge {
	return &ComponentJudge{
		Root:     root,
		ASTIndex: astIdx,
		Known:    known,
		Aliases:  aliases,
		texts:    make(map[string]string),
		verdicts: make(map[string]string),
	}
}

func (cj *ComponentJudge) fileText(rel string) string {
	if t, ok := cj.texts[rel]; ok {
		return t
	}
	if cj.Root == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(cj.Root, filepath.FromSlash(rel)))
	if err != nil {
		cj.texts[rel] = ""
		return ""
	}
	t := NormalizeText(raw)
	cj.texts[rel] = t
	return t
}

// SetFileText caches already-read file text to avoid redundant disk reads.
func (cj *ComponentJudge) SetFileText(rel, text string) {
	if cj != nil {
		cj.texts[NormalizeRelPath(rel)] = text
	}
}

// JudgeNode evaluates whether a JSX call site is interactive, presentational (R4), or unknown.
func (cj *ComponentJudge) JudgeNode(relPath, tag, openTag string) NodeJudgement {
	if !customTagRE.MatchString(tag) {
		return NodeJudgement{Status: "interactive", Reason: "native_or_dom_tag"}
	}
	values, spreads := ParseAttrs(openTag)
	disabled := UnconditionalDisabled(openTag)
	for attrName := range values {
		if interactiveAttrsSet[attrName] {
			return NodeJudgement{Status: "interactive", Reason: "call_site_has_interaction_attribute", DisabledFact: disabled}
		}
	}
	if role := values["role"]; role != "" && roleInteractRE.MatchString(role) {
		return NodeJudgement{Status: "interactive", Reason: "call_site_has_interaction_attribute", DisabledFact: disabled}
	}
	if len(spreads) > 0 {
		return NodeJudgement{Status: "unknown", Reason: "call_site_spreads_unresolved_props", DisabledFact: disabled}
	}
	parts := strings.Split(tag, ".")
	if containerNameRE.MatchString(parts[len(parts)-1]) {
		return NodeJudgement{Status: "unknown", Reason: "interactive_container_name_requires_review", DisabledFact: disabled}
	}
	if cj == nil || cj.ASTIndex == nil {
		return NodeJudgement{Status: "unknown", Reason: "definition_unresolved_third_party_or_dynamic", DisabledFact: disabled}
	}

	resolvedPath, _ := ResolveSymbol(cj.ASTIndex, relPath, tag, cj.Known, cj.Aliases)
	if resolvedPath == "" {
		return NodeJudgement{Status: "unknown", Reason: "definition_unresolved_third_party_or_dynamic", DisabledFact: disabled}
	}
	cacheKey := resolvedPath + "\x00" + tag
	if cached, ok := cj.verdicts[cacheKey]; ok {
		return NodeJudgement{Status: cached, Reason: "cached_definition_verdict", DisabledFact: disabled}
	}
	verdict := cj.evaluateDefinition(resolvedPath, tag)
	cj.verdicts[cacheKey] = verdict
	return NodeJudgement{Status: verdict, Reason: "definition_verdict_" + verdict, DisabledFact: disabled}
}

func (cj *ComponentJudge) evaluateDefinition(relPath, symbolName string) string {
	fileIdx := cj.ASTIndex[relPath]
	if fileIdx == nil {
		return "unknown"
	}
	lookupName := symbolName
	if dot := strings.LastIndex(symbolName, "."); dot >= 0 {
		lookupName = symbolName[dot+1:]
	}
	var def *SymbolDefinition
	for i := range fileIdx.Definitions {
		if fileIdx.Definitions[i].Name == lookupName {
			def = &fileIdx.Definitions[i]
			break
		}
	}
	if def == nil || def.Kind == "class" || def.Kind == "const" || def.End <= def.Start {
		return "unknown"
	}
	text := cj.fileText(relPath)
	if text == "" {
		return "unknown"
	}
	ridx := NewRuneIndex(text)
	body := ridx.SliceRunes(def.Start, def.End)
	if strings.TrimSpace(body) == "" {
		return "unknown"
	}
	return bodyVerdict(body)
}

func bodyVerdict(body string) string {
	lexed := NewLexed(body)
	ridx := NewRuneIndex(body)
	for _, loc := range InteractiveSignalRE.FindAllStringIndex(body, -1) {
		if lexed.KindAt(ridx.ByteToRune(loc[0])) == "" {
			return "interactive"
		}
	}
	if dynConstructRE.MatchString(body) {
		return "unknown"
	}
	tags := IterOpenTags(body, 0, lexed)
	if len(tags) == 0 {
		return "unknown"
	}
	for _, t := range tags {
		if isUpperStart(t.Tag) || strings.ContainsAny(t.Tag, ".-") {
			return "unknown"
		}
	}
	// Check dynamic child expressions calling functions: `{renderStuff()}` or `{() => ...}`
	maskedRunes := []rune(body)
	for _, t := range tags {
		for k := t.Start; k < t.End && k < len(maskedRunes); k++ {
			maskedRunes[k] = ' '
		}
	}
	masked := string(maskedRunes)
	for _, m := range braceExprRE.FindAllStringSubmatch(masked, -1) {
		if strings.Contains(m[1], "(") || strings.Contains(m[1], "=>") {
			return "unknown"
		}
	}
	return "presentational"
}

// --- Children text extraction ---

func jsxChildrenTextEx(snippet string, selfClosing bool, resolver *I18nResolver) (string, string) {
	if selfClosing {
		return "", ""
	}
	ridx := NewRuneIndex(snippet)
	openEndRune := OpenTagEnd(snippet, 0)
	openEndByte := ridx.RuneToByte(openEndRune)
	if openEndByte >= len(snippet) {
		return "", ""
	}
	body := snippet[openEndByte:]
	if resolver == nil {
		resolver = CurrentI18n()
	}
	res := resolver.MarkupText(body)
	if res.Text != "" {
		return res.Text, res.Source
	}
	if m := childTCallRE.FindStringSubmatch(body); m != nil {
		parts := strings.Split(m[1], ".")
		key := strings.NewReplacer("_", " ", "-", " ").Replace(parts[len(parts)-1])
		key = strings.Join(strings.Fields(key), " ")
		rc := utf8.RuneCountInString(key)
		if rc >= 2 && rc <= 70 {
			return key, ""
		}
	}
	cleaned := tagStripRE.ReplaceAllString(body, " ")
	cleaned = braceStripRE.ReplaceAllString(cleaned, " ")
	cleaned = strings.NewReplacer("{", " ", "}", " ", `"`, " ", `'`, " ").Replace(cleaned)
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	rc := utf8.RuneCountInString(cleaned)
	if rc == 0 || rc > 90 {
		return "", ""
	}
	letters := 0
	for _, r := range cleaned {
		if unicode.IsLetter(r) || unicode.IsSpace(r) {
			letters++
		}
	}
	if float64(letters)/float64(rc) < 0.75 {
		return "", ""
	}
	runes := []rune(cleaned)
	if len(runes) > 60 {
		return string(runes[:60]), ""
	}
	return cleaned, ""
}

func splitCamelSpace(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		if i > 0 && unicode.IsUpper(r) {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func filterConditionHints(all []ConditionHint, relPath string, startLine, endLine int) []ConditionHint {
	var out []ConditionHint
	for _, h := range all {
		if h.Path == relPath && h.StartLine >= startLine && h.StartLine <= endLine {
			out = append(out, h)
			if len(out) >= 4 {
				break
			}
		}
	}
	return out
}

// JSXNodeInfo records one analyzed JSX open-tag node for auditing/reconciliation.
type JSXNodeInfo struct {
	Tag       string
	Kind      string
	StartRune int
	OpenEnd   int
	ElemEnd   int
	Drafted   bool
	Judgement NodeJudgement
}

// DraftJSXFile extracts interactive control drafts from one JSX/TSX/JS source file.
func DraftJSXFile(
	relPath, text string,
	lexed *Lexed,
	resolver *I18nResolver,
	judge *ComponentJudge,
	condHints []ConditionHint,
) ([]DraftControl, []JSXNodeInfo, [][2]int, [][2]int) {
	if lexed == nil {
		lexed = NewLexed(text)
	}
	if resolver == nil {
		resolver = CurrentI18n()
	}
	ridx := NewRuneIndex(text)
	dynBindings := DynamicNativeTags(text, lexed, ridx)
	styledBindings := StyledTagBindings(text, lexed, ridx)

	var rows []DraftControl
	var nodes []JSXNodeInfo
	var tagSpans [][2]int
	var unclosedSpans [][2]int

	for _, tok := range IterOpenTags(text, 0, lexed) {
		tstart := tok.Start
		tag := tok.Tag
		openEnd, elemEnd, selfClosing, closed := ElementBounds(text, tstart, lexed)
		tagSpans = append(tagSpans, [2]int{tstart, openEnd})
		if !closed {
			unclosedSpans = append(unclosedSpans, [2]int{tstart, openEnd})
			continue
		}

		openTag := ridx.SliceRunes(tstart, openEnd)
		hasEvent := InteractiveHintRE.MatchString(openTag)
		hasSpread := HasJSXSpread(openTag, lexed, tstart)

		if isLowerStart(tag) && !NativeTags[tag] && !strings.Contains(tag, "-") {
			roleVal := strings.ToLower(strings.Trim(JSXAttrValue(openTag, "role"), "'\" "))
			focusable := jsxFocusableRE.MatchString(openTag)
			if !(isInteractiveRole(roleVal, false) || ((focusable || hasSpread) && hasEvent)) {
				continue
			}
		}

		styledTag := ""
		if isUpperStart(tag) {
			styledTag = ResolveDynamicNativeTag(styledBindings, tag, tstart)
		}
		isStyledNative := styledNativeSet[styledTag]

		var kind string
		switch {
		case isStyledNative:
			kind = ClassifyJSX(styledTag, openTag, hasEvent, &hasSpread)
		case styledPassiveSet[styledTag]:
			hasSignal := hasExplicitInteraction(openTag, hasEvent) || hasSpread
			if hasSignal {
				kind = ClassifyJSX(tag, openTag, hasEvent, &hasSpread)
				if kind == "" && (navAttrRE.MatchString(openTag) || hasEvent) {
					if navAttrRE.MatchString(openTag) {
						kind = "link"
					} else {
						kind = "interaction"
					}
				}
			}
		default:
			kind = ClassifyJSX(tag, openTag, hasEvent, &hasSpread)
			if kind == "" && isUpperStart(tag) {
				if dynTag := ResolveDynamicNativeTag(dynBindings, tag, tstart); dynTag != "" {
					kind = ClassifyJSX(dynTag, openTag, hasEvent, &hasSpread)
				}
			}
		}

		judgement := NodeJudgement{Status: "unknown", Reason: "no_judge"}
		if judge != nil {
			judgement = judge.JudgeNode(relPath, tag, openTag)
		} else if !customTagRE.MatchString(tag) {
			judgement = NodeJudgement{Status: "interactive", Reason: "native_or_dom_tag"}
		} else {
			judgement.DisabledFact = UnconditionalDisabled(openTag)
		}

		startLine, startCol := ridx.LineColAtRune(tstart)
		endLine := ridx.LineAtRune(maxInt(elemEnd-1, tstart))

		node := JSXNodeInfo{
			Tag:       tag,
			Kind:      kind,
			StartRune: tstart,
			OpenEnd:   openEnd,
			ElemEnd:   elemEnd,
			Judgement: judgement,
		}

		if kind == "" || endLine-startLine > 400 {
			nodes = append(nodes, node)
			continue
		}
		if judgement.Status == "presentational" && !isStyledNative {
			nodes = append(nodes, node)
			continue
		}

		snippet := strings.TrimRight(ridx.SliceRunes(tstart, elemEnd), "\n")
		name, nameSource := "", ""
		for _, a := range NameAttrs {
			name, nameSource = HumaniseEx(JSXAttrValue(openTag, a), resolver)
			if name != "" {
				break
			}
		}
		if name == "" {
			childText, childSrc := jsxChildrenTextEx(snippet, selfClosing, resolver)
			name, nameSource = HumaniseEx(childText, resolver)
			if name != "" && nameSource == "" {
				nameSource = childSrc
			}
		}
		if name == "" {
			nameSource = ""
			for _, a := range []string{"src", "icon"} {
				raw := JSXAttrValue(openTag, a)
				if m := iconAttrRE.FindStringSubmatch(raw); m != nil {
					name = Humanise(splitCamelSpace(m[1]))
					if name != "" {
						break
					}
				}
			}
		}
		if name == "" && strings.Contains(strings.ToLower(tag), "icon") {
			nameSource = ""
			if m := iconSnippetRE.FindStringSubmatch(snippet); m != nil {
				name = Humanise(splitCamelSpace(m[1]))
			}
		}
		if name == "" {
			nameSource = ""
			name = Humanise(JSXAttrValue(openTag, "aria-labelledby"))
			if name == "" {
				name = tagFallbackName(tag)
			}
		}

		row := DraftControl{
			File:           relPath,
			Line:           startLine,
			EndLine:        endLine,
			Column:         startCol,
			Tag:            tag,
			Kind:           kind,
			Name:           name,
			NameSource:     nameSource,
			Anchor:         snippet,
			HasEvent:       hasEvent,
			NeedsAIConfirm: judgement.Status == "unknown",
			SourceOffset:   tstart,
			SourceEnd:      elemEnd,
			DisabledFact:   judgement.DisabledFact != "",
			NodeStart:      tstart,
			NodeEnd:        elemEnd,
			NodeOpenEnd:    openEnd,
		}
		if hints := DisplayHint(openTag, tag, name, snippet); len(hints) > 0 {
			row.KindNeedsReview = true
			row.DisplayHint = strings.Join(hints, ", ")
			row.NeedsAIConfirm = true
		}
		if ch := filterConditionHints(condHints, relPath, startLine, endLine); len(ch) > 0 {
			row.ConditionHints = ch
		}
		rows = append(rows, row)
		node.Drafted = true
		nodes = append(nodes, node)
	}

	return rows, nodes, tagSpans, unclosedSpans
}
