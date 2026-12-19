package semanticv4

import (
	"regexp"
	"strings"
)

var (
	astroEventRE = regexp.MustCompile(
		`(?:^|\s)(?:on:[A-Za-z][\w:|-]*` +
			`|on(?:` + eventNameAlternation + `|dblclick|keypress|pointerdown|pointerup|focus|blur|toggle|dragstart)\s*=` +
			`|on[A-Z][A-Za-z]*\s*=` +
			`|@(?:` + eventNameAlternation + `|dblclick|touchstart|touchend)(?:\.[A-Za-z0-9_-]+)*\s*=)`,
	)
)

type astroMasks struct {
	ridx           *RuneIndex
	frontmatterEnd int
	hasFrontmatter bool
	scriptsOnly    string
	masked         string
}

func astroFrontmatterSpanRunes(ridx *RuneIndex) (int, int, bool) {
	text := ridx.text
	openLoc := astroFenceRE.FindStringIndex(text)
	if openLoc == nil {
		return 0, 0, false
	}
	openEndByte := openLoc[1]
	baseRune := ridx.ByteToRune(openEndByte)
	runes := ridx.Runes()
	spans := scanLexSpans(runes[baseRune:])
	posRune := baseRune
	for posRune < len(runes) {
		lineEnd := posRune
		for lineEnd < len(runes) && runes[lineEnd] != '\n' {
			lineEnd++
		}
		if lineEnd < len(runes) {
			lineEnd++
		}
		rel := posRune - baseRune
		inLex := false
		for _, sp := range spans {
			if sp.Start > rel {
				break
			}
			if rel < sp.End {
				inLex = true
				break
			}
		}
		if !inLex && astroFenceRE.MatchString(ridx.SliceRunes(posRune, lineEnd)) {
			return 0, lineEnd, true
		}
		posRune = lineEnd
	}
	return 0, 0, false
}

// AstroFrontmatterSpan returns `(startRune, endRune, ok)` of the top `--- ... ---` frontmatter fence.
// Uses Lexed to avoid matching `---` inside strings or template literals.
func AstroFrontmatterSpan(text string) (int, int, bool) {
	return astroFrontmatterSpanRunes(NewRuneIndex(text))
}

func matchLiteralFold(runes []rune, pos int, lit string) bool {
	if pos < 0 || pos+len(lit) > len(runes) {
		return false
	}
	for j := 0; j < len(lit); j++ {
		if !runeEqualFold(runes[pos+j], rune(lit[j])) {
			return false
		}
	}
	return true
}

func findAstroRawOpen(runes []rune, from int) (int, string, bool) {
	n := len(runes)
	for i := from; i < n; i++ {
		if runes[i] != '<' {
			continue
		}
		for _, tag := range []string{"script", "style"} {
			if matchLiteralFold(runes, i+1, tag) {
				k := i + 1 + len(tag)
				if k < n && (isRegexSpace(runes[k]) || runes[k] == '/' || runes[k] == '>') {
					return i, tag, true
				}
			}
		}
	}
	return 0, "", false
}

func findAstroRawClose(runes []rune, from int, tag string) int {
	n := len(runes)
	for i := from; i < n; i++ {
		if runes[i] != '<' || i+1 >= n || runes[i+1] != '/' {
			continue
		}
		k := i + 2
		if !matchLiteralFold(runes, k, tag) {
			continue
		}
		k += len(tag)
		for k < n && isRegexSpace(runes[k]) {
			k++
		}
		if k < n && runes[k] == '>' {
			return k + 1
		}
	}
	return n
}

func buildAstroMasks(text string) astroMasks {
	ridx := NewRuneIndex(text)
	runes := ridx.Runes()
	n := len(runes)
	bufFull := append([]rune(nil), runes...)
	bufScripts := append([]rune(nil), runes...)

	_, fmEnd, hasFM := astroFrontmatterSpanRunes(ridx)
	startRune := 0
	if hasFM {
		blankRunesPreservingNewlines(bufFull, 0, fmEnd)
		startRune = fmEnd
	}

	startByte := ridx.RuneToByte(startRune)
	for _, loc := range markupCommentRE.FindAllStringIndex(text[startByte:], -1) {
		s := ridx.ByteToRune(startByte + loc[0])
		e := ridx.ByteToRune(startByte + loc[1])
		blankRunesPreservingNewlines(bufFull, s, e)
		blankRunesPreservingNewlines(bufScripts, s, e)
	}

	pos := startRune
	for pos < n {
		mStart, tag, ok := findAstroRawOpen(bufScripts, pos)
		if !ok {
			break
		}
		openEnd := openTagEndRunes(bufScripts, mStart)
		if openEnd >= 2 && openEnd <= n && bufScripts[openEnd-2] == '/' && bufScripts[openEnd-1] == '>' {
			blankRunesPreservingNewlines(bufFull, mStart, openEnd)
			blankRunesPreservingNewlines(bufScripts, mStart, openEnd)
			pos = openEnd
			continue
		}
		end := findAstroRawClose(bufScripts, openEnd, tag)
		blankRunesPreservingNewlines(bufFull, mStart, end)
		blankRunesPreservingNewlines(bufScripts, mStart, end)
		pos = end
	}

	preJSX := string(bufFull)
	lexed := NewLexed(preJSX)
	for i := 0; i < n; {
		if bufFull[i] != '{' || i+2 >= n || bufFull[i+1] != '/' || bufFull[i+2] != '*' {
			i++
			continue
		}
		end := -1
		for j := i + 3; j+2 < n; j++ {
			if bufFull[j] == '*' && bufFull[j+1] == '/' && bufFull[j+2] == '}' {
				end = j + 3
				break
			}
		}
		if end < 0 {
			break
		}
		if lexed.KindAt(i) == "" {
			blankRunesPreservingNewlines(bufFull, i, end)
		}
		i = end
	}

	return astroMasks{
		ridx:           ridx,
		frontmatterEnd: fmEnd,
		hasFrontmatter: hasFM,
		scriptsOnly:    string(bufScripts),
		masked:         string(bufFull),
	}
}

// MaskAstroBlocks blanks out frontmatter, <script>/<style>, HTML comments, and JSX comments
// while preserving exact rune offsets and newlines.
func MaskAstroBlocks(text string) string {
	return buildAstroMasks(text).masked
}

func isAstroVoid(tag string) bool {
	return tag != "" && !isUpperStart(tag) && HTMLVoidTags[strings.ToLower(tag)]
}

// DraftAstroFile extracts interactive control drafts from one `.astro` file.
func DraftAstroFile(relPath, text string, resolver *I18nResolver, condHints []ConditionHint) []DraftControl {
	if resolver == nil {
		resolver = CurrentI18n()
	}
	masks := buildAstroMasks(text)
	ridx := masks.ridx
	dynBindings := DynamicNativeTags(masks.scriptsOnly, nil, nil)

	masked := masks.masked
	mridx := NewRuneIndex(masked)
	lexed := NewLexed(masked)

	var rows []DraftControl
	for _, tok := range IterOpenTags(masked, 0, lexed) {
		tstart := tok.Start
		tag := tok.Tag
		openEnd, elemEnd, selfClosing, closed := elementBoundsRunes(lexed.runes, tstart, lexed, isAstroVoid, true)
		if !closed {
			continue
		}
		openText := mridx.SliceRunes(tstart, openEnd)
		hasEvent := astroEventRE.MatchString(openText)
		hasSpread := HasJSXSpread(openText, lexed, tstart)
		role := strings.ToLower(strings.Trim(MarkupAttrValue(openText, "role"), "'\" "))

		var kind string
		if isLowerStart(tag) && !NativeTags[tag] {
			if isInteractiveRole(role, true) {
				kind = roleKind(role, true)
			} else if hasEvent {
				typ := strings.ToLower(MarkupAttrValue(openText, "type"))
				if typ == "checkbox" || typ == "radio" {
					kind = "switch"
				} else {
					kind = "interaction"
				}
			} else {
				continue
			}
		} else {
			kind = ClassifyJSX(tag, openText, hasEvent, &hasSpread)
			if kind == "" && isUpperStart(tag) {
				if dynTag := ResolveDynamicNativeTag(dynBindings, tag, tstart); dynTag != "" {
					kind = ClassifyJSX(dynTag, openText, hasEvent, &hasSpread)
				}
			}
			if kind == "" && isInteractiveRole(role, true) {
				kind = roleKind(role, true)
			}
			if kind == "" {
				continue
			}
		}

		name, nameSource := MarkupNameForEx(tag, openText, masked, mridx, openEnd-1, elemEnd, selfClosing, resolver)
		row, ok := newMarkupDraftRow(relPath, ridx, markupDraftSpec{
			tag: tag, kind: kind, name: name, nameSource: nameSource,
			start: tstart, end: elemEnd, openEnd: openEnd, hasEvent: hasEvent, maxLines: 400,
		}, condHints)
		if !ok {
			continue
		}
		rows = append(rows, row)
	}
	return rows
}
