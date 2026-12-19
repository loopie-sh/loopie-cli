package semanticv4

import (
	"html"
	"regexp"
	"strings"
)

var (
	htmlEventRE = regexp.MustCompile(
		`@[A-Za-z][\w:.-]*` +
			`|(?:x-on|v-on)[:.]?[A-Za-z][\w:.-]*` +
			`|(?:x-model|v-model)(?:[.:][\w.-]+)?\s*=` +
			`|\bon[a-z]+\s*=` +
			`|\bon[A-Z][A-Za-z]*\s*=` +
			`|\([A-Za-z][\w.:-]*\)\s*=` +
			`|\[\([A-Za-z][\w.:-]*\)\]`,
	)
	htmlTableRowRE   = regexp.MustCompile(`(?is)<tr\b[^>]*>([\s\S]*?)</tr\s*>`)
	htmlInputTagRE   = regexp.MustCompile(`(?i)<input[\s/>]`)
	htmlHrefOrBindRE = regexp.MustCompile(`(?i)(?:^|\s)(?:href|\[href\])\s*=`)
)

// TableFieldNames associates visible row text with an unambiguous single `<input>` inside `<tr>...</tr>`.
// Keys are 0-based rune offsets of `<input` in `masked`.
func TableFieldNames(masked string, mridx *RuneIndex) map[int]string {
	if mridx == nil {
		mridx = NewRuneIndex(masked)
	}
	names := make(map[int]string)
	for _, loc := range htmlTableRowRE.FindAllStringSubmatchIndex(masked, -1) {
		bodyStartByte, bodyEndByte := loc[2], loc[3]
		body := masked[bodyStartByte:bodyEndByte]
		fields := htmlInputTagRE.FindAllStringIndex(body, -1)
		if len(fields) != 1 {
			continue
		}
		inputStartRune := mridx.ByteToRune(bodyStartByte + fields[0][0])
		plain := html.UnescapeString(tagStripRE.ReplaceAllString(body, " "))
		plain = strings.Join(strings.Fields(plain), " ")
		if plain != "" {
			runes := []rune(plain)
			if len(runes) > 120 {
				plain = string(runes[:120])
			}
			names[inputStartRune] = plain
		}
	}
	return names
}

// DraftHTMLFile extracts interactive control drafts from one `.html` / `.htm` / `.component.html` file.
func DraftHTMLFile(relPath, text string, resolver *I18nResolver, condHints []ConditionHint) []DraftControl {
	if resolver == nil {
		resolver = CurrentI18n()
	}
	ridx := NewRuneIndex(text)
	masked := MaskMarkupBlocks(text)
	mridx := NewRuneIndex(masked)
	fieldNames := TableFieldNames(masked, mridx)
	return draftMarkupFile(relPath, ridx, mridx, condHints, false, true, htmlEventRE,
		func(tag, openText string, start, gt, end int, selfClosing, hasEvent bool) (markupDraftSpec, bool) {
			if isLowerStart(tag) && !strings.Contains(tag, "-") && !NativeTags[tag] {
				role := strings.ToLower(MarkupAttrValue(openText, "role"))
				focusable := focusableRE.MatchString(openText)
				if !(isInteractiveRole(role, true) || (focusable && hasEvent)) {
					return markupDraftSpec{}, false
				}
			}
			kind := ClassifyJSX(tag, openText, hasEvent, nil)
			inputType := ""
			if tag == "input" {
				inputType = strings.ToLower(MarkupAttrValue(openText, "type"))
			}
			switch {
			case inputType == "hidden":
				kind = ""
			case inputType == "image":
				kind = "button"
			case tag == "a" && !htmlHrefOrBindRE.MatchString(openText):
				kind = ""
				if hasEvent {
					kind = "button"
				}
			}
			if kind == "" {
				return markupDraftSpec{}, false
			}
			name, nameSource := MarkupNameForEx(tag, openText, masked, mridx, gt, end, selfClosing, resolver)
			if tag == "input" && name == tag {
				if inputType == "button" || inputType == "submit" || inputType == "reset" {
					if val := MarkupAttrValue(openText, "value"); val != "" {
						name = val
					}
				} else if (kind == "switch" || kind == "slider") && fieldNames[start] != "" {
					name = fieldNames[start]
					nameSource = "table_row_text"
				}
				if idVal := MarkupAttrValue(openText, "id"); name == tag && idVal != "" {
					name = idVal
				}
			}
			return markupDraftSpec{tag: tag, kind: kind, name: name, nameSource: nameSource, start: start, end: end, openEnd: gt + 1, hasEvent: hasEvent, maxLines: 400}, true
		})
}
