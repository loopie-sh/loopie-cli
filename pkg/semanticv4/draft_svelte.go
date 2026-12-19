package semanticv4

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	svelteEventRE    = regexp.MustCompile(`\bon:[A-Za-z][\w:|-]*|\bon(?:` + eventNameAlternation + `|pointerdown|pointerup|focus|blur|toggle)\s*=|\bon[A-Z][A-Za-z]*\s*=`)
	svelteThisAttrRE = regexp.MustCompile(`\bthis\s*=\s*`)
)

// MaskMarkupBlocks blanks out <script>, <style>, and <!-- ... --> blocks while preserving
// exact rune offsets and newline characters. Shared by Svelte and HTML adapters.
func MaskMarkupBlocks(text string) string {
	ridx := NewRuneIndex(text)
	buf := make([]rune, len(ridx.Runes()))
	copy(buf, ridx.Runes())

	for _, rx := range []*regexp.Regexp{markupScriptRE, markupStyleRE, markupCommentRE} {
		for _, loc := range rx.FindAllStringIndex(text, -1) {
			blankRunesPreservingNewlines(buf, ridx.ByteToRune(loc[0]), ridx.ByteToRune(loc[1]))
		}
	}
	return string(buf)
}

func nextMarkupTagRune(runes []rune, i int, skipBraces bool) int {
	n := len(runes)
	for i < n {
		ch := runes[i]
		if skipBraces && ch == '{' {
			i = skipBracesRunes(runes, i)
			continue
		}
		if ch == '<' {
			if i+3 < n && runes[i+1] == '!' && runes[i+2] == '-' && runes[i+3] == '-' {
				j := i + 4
				for j+2 < n && !(runes[j] == '-' && runes[j+1] == '-' && runes[j+2] == '>') {
					j++
				}
				if j+2 < n {
					i = j + 3
				} else {
					i = n
				}
				continue
			}
			if !skipBraces && i+1 < n && (runes[i+1] == '!' || runes[i+1] == '?') {
				j := i + 2
				for j < n && runes[j] != '>' {
					j++
				}
				if j < n {
					i = j + 1
				} else {
					i = n
				}
				continue
			}
			return i
		}
		i++
	}
	return -1
}

// MarkupOpenTagRunes parses an open tag starting at rune index `start`.
// Returns (tag, gtRuneIndex, selfClosing).
func MarkupOpenTagRunes(runes []rune, start int) (string, int, bool) {
	n := len(runes)
	i := start + 1
	if i >= n || !unicode.IsLetter(runes[i]) {
		return "", start + 1, false
	}
	nameStart := i
	for i < n && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i]) ||
		runes[i] == '.' || runes[i] == '_' || runes[i] == ':' || runes[i] == '-') {
		i++
	}
	tag := string(runes[nameStart:i])
	end := openTagEndRunes(runes, start)
	if end <= start || end > n || runes[end-1] != '>' {
		return tag, start + 1, false
	}
	return tag, end - 1, selfClosingEndRE.MatchString(string(runes[start:end]))
}

// MarkupElementEndRunes finds the exclusive rune end offset for a markup element whose
// opening '>' is at gtRune.
func MarkupElementEndRunes(masked string, mridx *RuneIndex, tag string, gtRune int, selfClosing bool) int {
	if mridx == nil {
		mridx = NewRuneIndex(masked)
	}
	return markupElementEndRunes(mridx.Runes(), tag, gtRune, selfClosing)
}

// MarkupAttrValue extracts an attribute value from a Svelte/HTML/Astro open tag string.
func MarkupAttrValue(attrText, name string) string {
	return markupAttrValue(attrText, name)
}

func markupChildrenText(masked string, mridx *RuneIndex, gtRune, endRune int, selfClosing bool, resolver *I18nResolver) string {
	if selfClosing {
		return ""
	}
	body := mridx.SliceRunes(gtRune+1, endRune)
	if resolver == nil {
		resolver = CurrentI18n()
	}
	if res := resolver.MarkupText(body); res.Text != "" {
		return res.Text
	}
	cleaned := tagStripRE.ReplaceAllString(body, " ")
	cleaned = braceStripRE.ReplaceAllString(cleaned, " ")
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	runes := []rune(cleaned)
	if len(runes) > 120 {
		return string(runes[:120])
	}
	return cleaned
}

// MarkupNameForEx resolves `(name, nameSource)` for a Svelte/HTML element.
func MarkupNameForEx(tag, openText, masked string, mridx *RuneIndex, gtRune, endRune int, selfClosing bool, resolver *I18nResolver) (string, string) {
	if resolver == nil {
		resolver = CurrentI18n()
	}
	for _, attr := range NameAttrs {
		if val := MarkupAttrValue(openText, attr); val != "" {
			if human, src := HumaniseEx(val, resolver); human != "" {
				return human, src
			}
		}
	}
	if !selfClosing {
		body := mridx.SliceRunes(gtRune+1, endRune)
		if res := resolver.MarkupText(body); res.Text != "" {
			if human, _ := HumaniseEx(res.Text, resolver); human != "" {
				return human, res.Source
			}
		}
	}
	if human := Humanise(markupChildrenText(masked, mridx, gtRune, endRune, selfClosing, resolver)); human != "" {
		return human, ""
	}
	if fb := tagFallbackName(tag); fb != "" {
		if h := Humanise(fb); h != "" {
			return h, ""
		}
	}
	return tag, ""
}

func hasSliderRole(openText string) bool {
	for _, a := range TopLevelAttrs(openText) {
		if a.Name == "role" && (a.Value == `"slider"` || a.Value == `'slider'` || a.Value == "slider") {
			return true
		}
	}
	return false
}

func svelteThisExpr(openText string) (string, bool) {
	loc := svelteThisAttrRE.FindStringIndex(openText)
	if loc == nil {
		return "", false
	}
	pos := loc[1]
	if pos < len(openText) && openText[pos] == '{' {
		runes := []rune(openText[pos:])
		end := skipBracesRunes(runes, 0)
		if end > 1 {
			return string(runes[1 : end-1]), true
		}
		return "", true
	}
	return MarkupAttrValue(openText, "this"), false
}

func classifySvelteElement(openText string, hasEvent bool) string {
	thisExpr, isBraced := svelteThisExpr(openText)
	if resolved := ResolveTagExpression(thisExpr); resolved != "" {
		return ClassifyJSX(resolved, openText, hasEvent, nil)
	}
	role := strings.ToLower(MarkupAttrValue(openText, "role"))
	if hasSliderRole(openText) {
		return "slider"
	}
	if isInteractiveRole(role, false) {
		return roleKind(role, false)
	}
	if hrefAttrRE.MatchString(openText) {
		return "link"
	}
	if hasEvent {
		if !isBraced && thisExpr != "" {
			lit := strings.ToLower(strings.TrimSpace(thisExpr))
			if lowerTagLitRE.MatchString(lit) {
				return ClassifyJSX(lit, openText, true, nil)
			}
		}
		if isBraced && thisExpr != "" {
			trimmed := strings.TrimSpace(thisExpr)
			if len(trimmed) >= 3 && (trimmed[0] == '\'' || trimmed[0] == '"') && trimmed[len(trimmed)-1] == trimmed[0] {
				lit := trimmed[1 : len(trimmed)-1]
				if lowerTagLitRE.MatchString(lit) {
					return ClassifyJSX(lit, openText, true, nil)
				}
			}
		}
		return "interaction"
	}
	return ""
}

// draftMarkupFile runs the shared open-tag draft loop for the HTML and Svelte dialects.
func draftMarkupFile(
	relPath string, ridx, mridx *RuneIndex, condHints []ConditionHint,
	skipBraces, lowerNative bool, eventRE *regexp.Regexp,
	build func(tag, openText string, start, gt, endRune int, selfClosing, hasEvent bool) (markupDraftSpec, bool),
) []DraftControl {
	mRunes := mridx.Runes()
	elementEnds := buildMarkupElementEnds(mRunes)
	var rows []DraftControl
	i := 0
	for {
		start := nextMarkupTagRune(mRunes, i, skipBraces)
		if start < 0 {
			break
		}
		if start+1 < len(mRunes) && (mRunes[start+1] == '/' || mRunes[start+1] == '!') {
			i = start + 1
			continue
		}
		tag, gt, selfClosing := MarkupOpenTagRunes(mRunes, start)
		if tag == "" {
			i = start + 1
			continue
		}
		if lowerNative && NativeTags[strings.ToLower(tag)] {
			tag = strings.ToLower(tag)
		}
		end, ok := elementEnds[start]
		if selfClosing || HTMLVoidTags[strings.ToLower(tag)] {
			end = gt + 1
		} else if !ok {
			end = len(mRunes)
		}
		openText := mridx.SliceRunes(start, gt+1)
		hasEvent := eventRE.MatchString(openText)
		spec, ok := build(tag, openText, start, gt, end, selfClosing, hasEvent)
		if !ok {
			i = start + 1
			continue
		}
		row, ok := newMarkupDraftRow(relPath, ridx, spec, condHints)
		if !ok {
			i = start + 1
			continue
		}
		rows = append(rows, row)
		if gt+1 > start {
			i = gt + 1
		} else {
			i = start + 1
		}
	}
	return rows
}

// DraftSvelteFile extracts interactive control drafts from one `.svelte` file.
func DraftSvelteFile(relPath, text string, resolver *I18nResolver, condHints []ConditionHint) []DraftControl {
	if resolver == nil {
		resolver = CurrentI18n()
	}
	ridx := NewRuneIndex(text)
	masked := MaskMarkupBlocks(text)
	mridx := NewRuneIndex(masked)
	return draftMarkupFile(relPath, ridx, mridx, condHints, true, false, svelteEventRE,
		func(tag, openText string, start, gt, end int, selfClosing, hasEvent bool) (markupDraftSpec, bool) {
			var kind string
			switch {
			case tag == "svelte:element":
				kind = classifySvelteElement(openText, hasEvent)
			case isLowerStart(tag) && !NativeTags[tag] && hasSliderRole(openText):
				kind = "slider"
			default:
				if isLowerStart(tag) && !NativeTags[tag] {
					role := strings.ToLower(MarkupAttrValue(openText, "role"))
					focusable := focusableRE.MatchString(openText)
					if !(isInteractiveRole(role, false) || (focusable && hasEvent)) {
						return markupDraftSpec{}, false
					}
				}
				kind = ClassifyJSX(tag, openText, hasEvent, nil)
			}
			if kind == "" {
				return markupDraftSpec{}, false
			}
			name, nameSource := MarkupNameForEx(tag, openText, masked, mridx, gt, end, selfClosing, resolver)
			return markupDraftSpec{tag: tag, kind: kind, name: name, nameSource: nameSource, start: start, end: end, openEnd: gt + 1, hasEvent: hasEvent, maxLines: 400}, true
		})
}
