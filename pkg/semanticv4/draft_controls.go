package semanticv4

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// vueKindByTag maps native tags and generic tag-shape hints to semantic control kinds.
// Other custom-tag suffixes fall through to ClassifyJSX generic rules.
func vueKindByTag(tag string) string {
	if NativeTags[tag] {
		return NativeKind[tag]
	}
	low := strings.ToLower(tag)
	if strings.HasSuffix(low, "-table") || strings.Contains(low, "draggable") {
		return "interaction"
	}
	return ""
}

// HTMLVoidTags lists HTML5 void elements that have no closing tag.
var HTMLVoidTags = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "link": true, "meta": true,
	"param": true, "source": true, "track": true, "wbr": true,
}

var (
	vueBuiltinStructural = map[string]bool{
		"template": true, "slot": true, "component": true, "transition": true,
		"transition-group": true, "transitiongroup": true, "keep-alive": true,
		"keepalive": true, "teleport": true, "suspense": true,
	}

	vueTagStartRE   = regexp.MustCompile(`^<([A-Za-z][\w.:-]*)\b`)
	vueCloseTagRE   = regexp.MustCompile(`^</([A-Za-z][\w.:-]*)\s*>`)
	vueFirstTplRE   = regexp.MustCompile(`(?i)<template(?:\s[^>]*|/)?>`)
	vueTplTagRE     = regexp.MustCompile(`(?i)<(/?)template(?:\s|>|/>)`)
	vueEventRE      = regexp.MustCompile(`(?:^|\s)(?:@|v-on:)(?:` + eventNameAlternation + `|dblclick|tab-click|click-tab|tab-change|change-tab|touchstart|touchend|select|open)(?:\.[A-Za-z0-9_-]+)*\s*=`)
	vueModelRE      = regexp.MustCompile(`(?:^|\s)v-model(?::[A-Za-z0-9_-]+)?(?:\.[A-Za-z0-9_-]+)*\s*=`)
	vueRoleRE       = regexp.MustCompile(`(?:^|\s):?role\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	vueToRE         = regexp.MustCompile(`(?:^|\s):?to\s*=`)
	vueIsLinkRE     = regexp.MustCompile(`(?:^|\s):?is-link(?:[\s/>=]|$)`)
	vueIdentPathRE  = regexp.MustCompile(`^[A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)*$`)
	vueCodeyNameRE  = regexp.MustCompile(`[();=<>{}\[\]|&]|"\s|\s"\s*$`)
	vueTrailingClRE = regexp.MustCompile(`</[^>]*>\s*$`)
	vueEntityRE     = regexp.MustCompile(`&[a-zA-Z]+;|&#\d+;`)
	vueMustacheRE   = regexp.MustCompile(`(?s)\{\{(.*?)\}\}`)

	vueNameAttrs = []string{
		"aria-label", ":aria-label", "label", ":label", "title", ":title",
		"placeholder", ":placeholder", "input-label", "tooltip", ":tooltip",
	}
)

func blankRunesPreservingNewlines(buf []rune, start, end int) {
	if start < 0 {
		start = 0
	}
	if end > len(buf) {
		end = len(buf)
	}
	for i := start; i < end; i++ {
		if buf[i] != '\n' {
			buf[i] = ' '
		}
	}
}

func vueOpenTagEndRunes(runes []rune, pos int) int {
	end := openTagEndRunes(runes, pos)
	if end > pos && end <= len(runes) && runes[end-1] == '>' {
		return end - 1
	}
	return -1
}

// MaskVueNonTemplate masks <script>, <style>, HTML comments, and everything outside
// the outermost <template>...</template>, preserving exact rune offsets and newlines.
func MaskVueNonTemplate(rawText string) string {
	ridx := NewRuneIndex(rawText)
	buf := make([]rune, len(ridx.Runes()))
	copy(buf, ridx.Runes())

	for _, loc := range markupBlockMaskRE.FindAllStringIndex(rawText, -1) {
		blankRunesPreservingNewlines(buf, ridx.ByteToRune(loc[0]), ridx.ByteToRune(loc[1]))
	}
	masked := string(buf)
	mridx := NewRuneIndex(masked)
	mRunes := mridx.Runes()

	firstTpl := vueFirstTplRE.FindStringIndex(masked)
	if firstTpl == nil {
		return masked
	}
	tplStartRune := mridx.ByteToRune(firstTpl[0])
	openEnd := vueOpenTagEndRunes(mRunes, tplStartRune)
	if openEnd < 0 {
		return masked
	}

	depth := 1
	closeStart := -1
	posByte := mridx.RuneToByte(openEnd + 1)
	for posByte < len(masked) {
		loc := vueTplTagRE.FindStringSubmatchIndex(masked[posByte:])
		if loc == nil {
			break
		}
		mStartByte := posByte + loc[0]
		mEndByte := posByte + loc[1]
		isClose := loc[2] >= 0 && loc[3] > loc[2] && masked[posByte+loc[2]:posByte+loc[3]] == "/"
		if isClose {
			depth--
			if depth == 0 {
				closeStart = mridx.ByteToRune(mStartByte)
				break
			}
			posByte = mEndByte
		} else {
			tagStartRune := mridx.ByteToRune(mStartByte)
			tagEnd := vueOpenTagEndRunes(mRunes, tagStartRune)
			if tagEnd < 0 {
				break
			}
			trimmed := strings.TrimRightFunc(string(mRunes[tagStartRune:tagEnd]), unicode.IsSpace)
			if !strings.HasSuffix(trimmed, "/") {
				depth++
			}
			posByte = mridx.RuneToByte(tagEnd + 1)
		}
	}

	blankRunesPreservingNewlines(buf, 0, openEnd+1)
	if closeStart >= 0 {
		blankRunesPreservingNewlines(buf, closeStart, len(buf))
	}
	return string(buf)
}

// classifyVueNativeInput inspects an HTML <input ...> open tag for a literal `type` attribute.
// Any dynamic Vue binding (`:type`, `v-bind:type`, `v-bind`, `.type`, `:[`, etc.) forces `"input"`.
func classifyVueNativeInput(openTag string) string {
	attrs, _ := parseOpenTagAttrs(openTag)
	for _, a := range attrs {
		key := strings.ToLower(a.name)
		base := key
		if dot := strings.IndexByte(base, '.'); dot >= 0 {
			base = base[:dot]
		}
		if base == ":type" || base == "v-bind:type" || base == "v-bind" ||
			key == ".type" || strings.HasPrefix(key, ":[") ||
			strings.HasPrefix(key, "v-bind:[") || strings.HasPrefix(key, ".[") {
			return "input"
		}
	}
	for _, a := range attrs {
		if strings.ToLower(a.name) == "type" {
			if k, ok := NativeInputKinds[strings.ToLower(a.value)]; ok {
				return k
			}
			return "input"
		}
	}
	return "input"
}

// ClassifyVue classifies a Vue template open tag into a semantic control kind or "".
// Mirrors draft_controls.py _classify_vue().
func ClassifyVue(tag, openTag string) string {
	if tag == "input" {
		return classifyVueNativeInput(openTag)
	}
	if k := vueKindByTag(tag); k != "" {
		return k
	}
	low := strings.ToLower(tag)
	if vueBuiltinStructural[low] {
		return ""
	}
	if low == "select" {
		return "select"
	}
	hasEvent := vueEventRE.MatchString(openTag)
	hasModel := vueModelRE.MatchString(openTag)
	role := ""
	if m := vueRoleRE.FindStringSubmatch(openTag); m != nil {
		raw := m[1]
		if raw == "" {
			raw = m[2]
		}
		role = strings.ToLower(strings.Trim(raw, "'\" "))
	}
	hasRole := isInteractiveRole(role, false)
	hasTo := vueToRE.MatchString(openTag)
	isLinkMarked := vueIsLinkRE.MatchString(openTag)
	isCustom := strings.Contains(tag, "-") || isUpperStart(tag)

	if !isCustom {
		if !(hasEvent || hasModel || hasRole) {
			return ""
		}
		return vueRoleKind(role)
	}

	if kind := ClassifyJSX(tag, openTag, hasEvent || hasModel || hasRole, nil); kind != "" {
		return kind
	}
	if hasRole {
		return vueRoleKind(role)
	}
	if hasTo {
		toks := Words(tag)
		if isLinkMarked || len(toks) == 0 || !StructuralWords[toks[len(toks)-1]] {
			return "link"
		}
	}
	if hasModel {
		return "input"
	}
	if hasEvent {
		return "interaction"
	}
	return ""
}

func vueIdentifierPath(expr string) string {
	text := strings.TrimSpace(expr)
	if text == "" || !vueIdentPathRE.MatchString(text) {
		return ""
	}
	low := strings.ToLower(text)
	for _, pref := range []string{"this.", "props.", "undefined", "null"} {
		if strings.HasPrefix(low, pref) {
			return ""
		}
	}
	rc := utf8.RuneCountInString(text)
	if rc < 2 || rc > 70 {
		return ""
	}
	return text
}

// firstAttrQuotedValue finds the first `attr="value"` occurrence with a
// non-empty value, matching the ordered substring regex behavior.
func firstAttrQuotedValue(text, attr string) (string, bool) {
	needle := attr + `="`
	off := 0
	for {
		idx := strings.Index(text[off:], needle)
		if idx < 0 {
			return "", false
		}
		start := off + idx + len(needle)
		end := strings.IndexByte(text[start:], '"')
		if end > 0 {
			return text[start : start+end], true
		}
		off = off + idx + 1
	}
}

// PickVueNameEx extracts `(name, nameSource)` for a Vue element slice.
func PickVueNameEx(sliceText, tag string, resolver *I18nResolver) (string, string) {
	if resolver == nil {
		resolver = CurrentI18n()
	}
	for _, attr := range vueNameAttrs {
		if m, ok := firstAttrQuotedValue(sliceText, attr); ok {
			if name, src := HumaniseEx(m, resolver); name != "" {
				return name, src
			}
			if ident := vueIdentifierPath(m); ident != "" {
				return ident, ""
			}
		}
	}

	ridx := NewRuneIndex(sliceText)
	openEnd := vueOpenTagEndRunes(ridx.Runes(), 0)
	inner := sliceText
	if openEnd >= 0 {
		inner = ridx.SliceRunes(openEnd+1, ridx.Len())
	}
	inner = vueTrailingClRE.ReplaceAllString(inner, " ")
	inner = tagStripRE.ReplaceAllString(inner, " ")
	inner = vueEntityRE.ReplaceAllString(inner, " ")
	inner = strings.Join(strings.Fields(inner), " ")
	if inner != "" {
		if m := vueMustacheRE.FindStringSubmatch(inner); m != nil {
			if name, src := HumaniseEx(m[1], resolver); name != "" {
				return name, src
			}
			if ident := vueIdentifierPath(m[1]); ident != "" {
				return ident, ""
			}
			return tag, ""
		}
		runes := []rune(inner)
		if len(runes) > 60 {
			runes = runes[:60]
		}
		candidate := string(runes)
		if !vueCodeyNameRE.MatchString(candidate) && !reservedNamePrefix(candidate) {
			return candidate, ""
		}
	}
	return tag, ""
}

func balanceVueElementEndRunes(runes []rune, startRune, limitRune int) int {
	bound := len(runes)
	if limitRune > 0 && limitRune < bound {
		bound = limitRune
	}
	rootEnd := vueOpenTagEndRunes(runes, startRune)
	if rootEnd < 0 || rootEnd >= bound {
		return maxInt(startRune, bound-1)
	}
	openSlice := string(runes[startRune : rootEnd+1])
	m := vueTagStartRE.FindStringSubmatch(openSlice)
	rootTag := ""
	if m != nil {
		rootTag = strings.ToLower(m[1])
	}
	trimmed := strings.TrimRightFunc(string(runes[startRune:rootEnd]), unicode.IsSpace)
	if HTMLVoidTags[rootTag] || strings.HasSuffix(trimmed, "/") {
		return rootEnd
	}

	depth := 1
	pos := rootEnd + 1
	endPos := maxInt(rootEnd, bound-1)
	for pos < bound {
		// HTML comment <!-- ... -->
		if runes[pos] == '<' && pos+3 < bound && runes[pos+1] == '!' && runes[pos+2] == '-' && runes[pos+3] == '-' {
			j := pos + 4
			for j+2 < bound && !(runes[j] == '-' && runes[j+1] == '-' && runes[j+2] == '>') {
				j++
			}
			if j+2 < bound {
				pos = j + 3
			} else {
				pos = bound
			}
			continue
		}
		// Mustache {{ ... }}
		if runes[pos] == '{' && pos+1 < bound && runes[pos+1] == '{' {
			j := pos + 2
			for j+1 < bound && !(runes[j] == '}' && runes[j+1] == '}') {
				j++
			}
			if j+1 < bound {
				pos = j + 2
			} else {
				pos = bound
			}
			continue
		}
		if runes[pos] == '<' {
			rem := string(runes[pos:bound])
			if cm := vueCloseTagRE.FindStringSubmatchIndex(rem); cm != nil {
				closeTag := strings.ToLower(rem[cm[2]:cm[3]])
				closeEndRune := pos + utf8.RuneCountInString(rem[:cm[1]])
				if !HTMLVoidTags[closeTag] {
					depth--
					if depth <= 0 {
						endPos = closeEndRune - 1
						break
					}
				}
				pos = closeEndRune
				continue
			}
			if om := vueTagStartRE.FindStringSubmatch(rem); om != nil {
				tagEnd := vueOpenTagEndRunes(runes, pos)
				if tagEnd < 0 || tagEnd >= bound {
					break
				}
				tagName := strings.ToLower(om[1])
				tTrim := strings.TrimRightFunc(string(runes[pos:tagEnd]), unicode.IsSpace)
				if !HTMLVoidTags[tagName] && !strings.HasSuffix(tTrim, "/") {
					depth++
				}
				pos = tagEnd + 1
				continue
			}
		}
		pos++
	}
	return endPos
}

// DraftVueFile extracts interactive control drafts from one Vue SFC (`.vue`) file.
func DraftVueFile(relPath, text string, resolver *I18nResolver, condHints []ConditionHint) []DraftControl {
	if resolver == nil {
		resolver = CurrentI18n()
	}
	ridx := NewRuneIndex(text)
	origRunes := ridx.Runes()
	masked := MaskVueNonTemplate(text)
	mridx := NewRuneIndex(masked)
	mRunes := mridx.Runes()
	n := len(mRunes)

	var rows []DraftControl
	pos := 0
	for pos < n {
		// Find next '<'
		lt := pos
		for lt < n && mRunes[lt] != '<' {
			lt++
		}
		if lt >= n {
			break
		}
		// Match open tag name at lt
		if lt+1 >= n || !isIdentStartRune(mRunes[lt+1]) {
			pos = lt + 1
			continue
		}
		nameEnd := lt + 2
		for nameEnd < n && isTagNameRune(mRunes[nameEnd]) {
			nameEnd++
		}
		tag := string(mRunes[lt+1 : nameEnd])
		tagEnd := vueOpenTagEndRunes(mRunes, lt)
		if tagEnd < 0 {
			break
		}
		openTag := string(mRunes[lt : tagEnd+1])
		pos = tagEnd + 1

		kind := ClassifyVue(tag, openTag)
		if kind == "" {
			continue
		}

		startLine, _ := ridx.LineColAtRune(lt)
		limitLine := startLine + 61
		limitRune := ridx.LineStartRune(limitLine)
		if limitRune <= lt {
			limitRune = len(origRunes)
		}
		endPos := balanceVueElementEndRunes(origRunes, lt, limitRune)
		sliceText := strings.TrimRight(ridx.SliceRunes(lt, endPos+1), "\n")
		sliceRuneLen := utf8.RuneCountInString(sliceText)
		endRune := lt + sliceRuneLen

		name, nameSource := PickVueNameEx(sliceText, tag, resolver)
		hasEvent := vueEventRE.MatchString(openTag)

		row, ok := newMarkupDraftRow(relPath, ridx, markupDraftSpec{
			tag:              tag,
			kind:             kind,
			name:             name,
			nameSource:       nameSource,
			start:            lt,
			end:              endRune,
			openEnd:          tagEnd + 1,
			hasEvent:         hasEvent,
			anchor:           sliceText,
			applyDisplayHint: true,
			displayHintOpen:  openTag,
		}, condHints)
		if !ok {
			continue
		}
		rows = append(rows, row)
	}
	return rows
}
