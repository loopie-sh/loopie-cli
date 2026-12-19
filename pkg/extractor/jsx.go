package extractor

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	tagRegex               = regexp.MustCompile(`<([A-Za-z0-9_.:-]+)((?:\s+[^>]*?)?)(?:/>|>())`)
	attrRegex              = regexp.MustCompile(`([@A-Za-z0-9_.:-]+)(?:=(?:"([^"]*)"|'([^']*)'|\{([^}]*)\}))?`)
	stripTagRe             = regexp.MustCompile(`<[^>]+>`)
	customActionSuffixRe   = regexp.MustCompile(`(?i)(Button|Btn|Link|Action|Tab|MenuItem|ToolbarItem)$`)
	nonAlnumSpaceRe        = regexp.MustCompile(`[^a-zA-Z0-9]+`)
	iconTagRe              = regexp.MustCompile(`<([A-Za-z0-9_-]*(?:Icon|icon|Svg|svg)[A-Za-z0-9_-]*)`)
	classIconRe            = regexp.MustCompile(`class=["'][^"']*(?:fa-|icon-|glyphicon-)([a-zA-Z0-9_-]+)`)
	handlerPrefixCleanRe   = regexp.MustCompile(`^(?:\(\)\s*=>\s*|function\s*\(\)\s*\{\s*return\s*|this\.)`)
	handlerCallTailCleanRe = regexp.MustCompile(`\(.*$`)
	classActionIntentRe    = regexp.MustCompile(`\b(?:btn-|button-|action-)([a-zA-Z0-9_-]+)`)
	slugLowerNonAlnumRe    = regexp.MustCompile(`[^a-z0-9]+`)
	attrArtifactRe         = regexp.MustCompile(`^(?:@[a-zA-Z0-9_.:-]+|v-[a-zA-Z0-9_.:-]+|:[a-zA-Z0-9_.:-]+|onClick|onclick|class|style)=(?:"[^"]*"|'[^']*'|\{[^}]*\})\s*>??\s*`)
	vueMustacheRe          = regexp.MustCompile(`\{\{\s*(.*?)\s*\}\}`)
	i18nCallRe             = regexp.MustCompile(`(?i)(?:\$t|t)\s*\(\s*['"]([^'"]+)['"]\s*\)`)
	testIDSuffixRe         = regexp.MustCompile(`-(button|btn|link)$`)
	tplPlaceholderRe       = regexp.MustCompile(`\$\{[^}]+\}:?`)
	camelSplitRe           = regexp.MustCompile(`([A-Z])`)
	slugSplitRe            = regexp.MustCompile(`[_\s-]+`)
	headingTagRe           = regexp.MustCompile(`(?i)<h[1-6]\b[^>]*>([\s\S]*?)</h[1-6]>`)
	mdHeadingRe            = regexp.MustCompile(`(?m)^#{1,6}\s+(.*)$`)
	cardTagRe              = regexp.MustCompile(`(?i)<(?:[a-z0-9-]+-)?card\b([^>]*?)>`)
	cardInnerRe            = regexp.MustCompile(`(?i)<[^>]+class="[^"]*(?:card-title|card-header|n-card-header__main)[^"]*"[^>]*>([\s\S]*?)</[^>]+>`)
	labelTagRe             = regexp.MustCompile(`(?i)<label\b[^>]*>([\s\S]*?)</label>`)
	labelAttrRe            = regexp.MustCompile(`(?i)\b(?:label|:label)="([^"]*)"`)
	configLabelRe          = regexp.MustCompile(`\blabel\s*:\s*['"]([^'"]+)['"]`)
	placeholderAttrRe      = regexp.MustCompile(`(?i)\b(?:placeholder|:placeholder)="([^"]*)"`)
	configPlaceholderRe    = regexp.MustCompile(`\bplaceholder\s*:\s*['"]([^'"]+)['"]`)
	networkActivityRe      = regexp.MustCompile(`\b(fetch\(|axios\.|useFetch\(|\$fetch\(|http\.|https\.|useQuery\(|useMutation\(|api\.|client\.|apiClient\.|trpc\.|apollo|gql|XMLHttpRequest|WebSocket)`)
	offlineCapabilityRe    = regexp.MustCompile(`(?i)\b(offline_only|pure_client|local_only|no_server)\b`)
)

// ActionText normalizes a label for keyword matching only.
func ActionText(label string) string {
	return strings.ToLower(label)
}

func isASCIITagStartChar(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

// tagScanCode masks '>' bytes inside JSX/HTML tag attributes (quotes or {...} expressions)
// without touching apostrophes or quotes in JSX/HTML text content outside tags.
// Offsets remain byte-identical to the original code.
func tagScanCode(code string) string {
	scanBytes := []byte(code)
	inTag := false
	inClosingTag := false
	braceDepth := 0
	var quote byte = 0

	for i := 0; i < len(scanBytes); i++ {
		c := scanBytes[i]

		if !inTag && !inClosingTag {
			if c == '<' && i+1 < len(scanBytes) {
				next := scanBytes[i+1]
				if next == '/' {
					inClosingTag = true
				} else if isASCIITagStartChar(next) && !isTypeParameterTag(code, i) {
					inTag = true
					braceDepth = 0
					quote = 0
				}
			}
			continue
		}

		if inClosingTag {
			if c == '>' {
				inClosingTag = false
			}
			continue
		}

		// Inside an opening <Tag ...> attribute list
		if quote != 0 {
			if c == '\\' && i+1 < len(scanBytes) {
				i++ // skip escaped character
				continue
			}
			if c == quote {
				quote = 0
			} else if c == '>' {
				scanBytes[i] = 0x01
			}
			continue
		}

		switch c {
		case '"', '\'', '`':
			quote = c
		case '{':
			braceDepth++
		case '}':
			if braceDepth > 0 {
				braceDepth--
			}
		case '>':
			if braceDepth > 0 {
				scanBytes[i] = 0x01
			} else {
				inTag = false
			}
		}
	}
	return string(scanBytes)
}

func tagInnerContent(code, rawTag string, end int) string {
	lowerCode := strings.ToLower(code)
	lowerRaw := strings.ToLower(rawTag)
	openPrefix := "<" + lowerRaw
	closeTag := "</" + lowerRaw + ">"

	depth := 1
	pos := end
	for pos < len(lowerCode) {
		nextClose := strings.Index(lowerCode[pos:], closeTag)
		if nextClose < 0 {
			return ""
		}
		absClose := pos + nextClose
		nextOpen := strings.Index(lowerCode[pos:absClose], openPrefix)
		if nextOpen >= 0 {
			absOpen := pos + nextOpen
			afterIdx := absOpen + len(openPrefix)
			if afterIdx < len(lowerCode) {
				ch := lowerCode[afterIdx]
				if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '>' || ch == '/' {
					// Check whether this nested tag is self-closing
					tagEnd := strings.IndexByte(lowerCode[afterIdx:], '>')
					if tagEnd >= 0 {
						absTagEnd := afterIdx + tagEnd
						if absTagEnd > 0 && lowerCode[absTagEnd-1] != '/' {
							depth++
						}
						pos = absTagEnd + 1
						continue
					}
				}
			}
			pos = afterIdx
			continue
		}

		depth--
		if depth == 0 {
			return code[end:absClose]
		}
		pos = absClose + len(closeTag)
	}
	return ""
}

func isTypeParameterTag(code string, start int) bool {
	if start <= 0 {
		return false
	}
	i := start - 1
	for i >= 0 && (code[i] == ' ' || code[i] == '\t' || code[i] == '\r' || code[i] == '\n') {
		i--
	}
	if i < 0 {
		return false
	}
	if (code[i] >= 'a' && code[i] <= 'z') || (code[i] >= 'A' && code[i] <= 'Z') || (code[i] >= '0' && code[i] <= '9') || code[i] == '_' {
		end := i + 1
		for i >= 0 && ((code[i] >= 'a' && code[i] <= 'z') || (code[i] >= 'A' && code[i] <= 'Z') || (code[i] >= '0' && code[i] <= '9') || code[i] == '_') {
			i--
		}
		word := code[i+1 : end]
		if word == "return" || word == "yield" {
			return false
		}
		return true
	}
	return false
}

// ExtractInteractiveElementsWithCatalog extracts interactive controls using an isolated per-scan I18nCatalog.
func ExtractInteractiveElementsWithCatalog(code string, filePath string, catalog *I18nCatalog) []InteractiveElement {
	var elements []InteractiveElement
	seenKeys := make(map[string]bool)

	lines := strings.Split(code, "\n")
	getLineNum := func(offset int) int {
		curr := 0
		for i, l := range lines {
			curr += len(l) + 1
			if curr > offset {
				return i + 1
			}
		}
		return len(lines)
	}

	matches := tagRegex.FindAllStringSubmatchIndex(tagScanCode(code), -1)
	elementIndex := 1

	for _, idxs := range matches {
		rawTag := code[idxs[2]:idxs[3]]
		if len(rawTag) > 0 && rawTag[0] >= 'A' && rawTag[0] <= 'Z' && isTypeParameterTag(code, idxs[0]) {
			continue
		}
		lowerTag := strings.ToLower(rawTag)

		if lowerTag == "script" || lowerTag == "style" || lowerTag == "head" || lowerTag == "meta" {
			continue
		}

		attrStr := ""
		if idxs[4] != -1 && idxs[5] != -1 {
			attrStr = code[idxs[4]:idxs[5]]
		}

		isSelfClosing := strings.HasSuffix(strings.TrimSpace(code[idxs[0]:idxs[1]]), "/>")
		innerContent := ""
		if !isSelfClosing {
			if idxs[6] != -1 && idxs[7] != -1 && idxs[6] != idxs[7] {
				innerContent = code[idxs[6]:idxs[7]]
			} else {
				innerContent = tagInnerContent(code, rawTag, idxs[1])
			}
		}

		attrs := parseAttributes(attrStr)

		// Ignore stylesheet link or head links
		if lowerTag == "link" {
			rel := strings.ToLower(attrs["rel"])
			if rel == "stylesheet" || strings.Contains(rel, "icon") || (attrs["href"] == "" && attrs["to"] == "" && attrs[":to"] == "") {
				if attrs["onClick"] == "" && attrs["onclick"] == "" && attrs["@click"] == "" {
					continue
				}
			}
		}

		isNative := lowerTag == "button" || lowerTag == "a" || lowerTag == "input" || lowerTag == "textarea" || lowerTag == "select"
		isCustomAction := customActionSuffixRe.MatchString(rawTag)
		if strings.EqualFold(rawTag, "Item") || strings.Contains(strings.ToLower(rawTag), "skeleton") {
			isCustomAction = false
		}
		if attrs["role"] == "button" || attrs["role"] == "link" || attrs["role"] == "tab" || attrs["role"] == "menuitem" || attrs["role"] == "toolbar" {
			isCustomAction = true
		}
		if attrs["data-action"] != "" || attrs["data-tool"] != "" || attrs["data-command"] != "" {
			isCustomAction = true
		}

		isCustom := isCustomAction || (len(rawTag) > 0 && rawTag[0] >= 'A' && rawTag[0] <= 'Z') || strings.HasPrefix(rawTag, "c-") || strings.HasPrefix(rawTag, "v-") || strings.HasPrefix(rawTag, "el-") || strings.HasPrefix(rawTag, "ant-") || strings.HasPrefix(rawTag, "n-")
		hasClick := attrs["onClick"] != "" || attrs["onclick"] != "" || attrs["@click"] != "" || attrs["v-on:click"] != "" || attrs["@change"] != ""
		hasNav := attrs["href"] != "" || attrs["to"] != "" || attrs[":to"] != "" || attrs["v-bind:to"] != ""
		isSubmit := attrs["type"] == "submit" || attrs["type"] == "button"

		hasVModel := false
		vModelVal := ""
		for k, v := range attrs {
			if k == "v-model" || strings.HasPrefix(k, "v-model:") {
				hasVModel = true
				vModelVal = v
				break
			}
		}
		hasLabel := attrs["data-loopie-label"] != ""
		isControlComponent := strings.Contains(lowerTag, "checkbox") || strings.Contains(lowerTag, "switch") || strings.Contains(lowerTag, "copyable") || strings.Contains(lowerTag, "picker") || strings.Contains(lowerTag, "upload") || strings.Contains(lowerTag, "select") || strings.Contains(lowerTag, "input")

		isInteractive := isNative || isCustomAction || hasClick || hasNav || isSubmit || hasVModel || hasLabel || isControlComponent
		if !isInteractive {
			continue
		}

		// Clean inner text
		innerText := stripTagRe.ReplaceAllString(innerContent, "")
		innerText = strings.TrimSpace(innerText)
		if innerText != "" {
			innerText = cleanSemanticTextWithCatalog(innerText, catalog)
		}

		// Waterfall text extraction for custom / wrapped components
		if innerText == "" {
			labelAttr := getAttr(attrs, "data-loopie-label", "label", ":label", "v-bind:label")
			titleAttr := getAttr(attrs, "title", ":title", "tooltip", ":tooltip", "aria-label", ":aria-label")
			inputAttr := getAttr(attrs, "value", ":value", "placeholder", ":placeholder", "alt")
			actionAttr := getAttr(attrs, "data-action", "data-tool", "data-command")
			testIdAttr := getAttr(attrs, "data-testid", "data-test")
			iconAttr := getAttr(attrs, "icon", ":icon")

			if labelAttr != "" {
				innerText = cleanSemanticTextWithCatalog(labelAttr, catalog)
			} else if titleAttr != "" {
				innerText = cleanSemanticTextWithCatalog(titleAttr, catalog)
			} else if inputAttr != "" {
				innerText = cleanSemanticTextWithCatalog(inputAttr, catalog)
			} else if actionAttr != "" {
				innerText = cleanSemanticTextWithCatalog(actionAttr, catalog)
			} else if testIdAttr != "" {
				innerText = cleanSemanticTextWithCatalog(testIdAttr, catalog)
			} else if iconAttr != "" {
				innerText = cleanSemanticTextWithCatalog(iconAttr, catalog)
			} else if isCustomAction && rawTag != "" && !strings.EqualFold(rawTag, "button") && !strings.EqualFold(rawTag, "div") && !strings.EqualFold(rawTag, "span") {
				innerText = formatSlugToText(rawTag)
			}
		}

		if innerText == "" {
			if p := getAttr(attrs, "placeholder", ":placeholder", "aria-label", ":aria-label", "title", ":title", "tooltip", ":tooltip"); p != "" {
				innerText = cleanSemanticTextWithCatalog(p, catalog)
			}
		}

		if innerText == "" && vModelVal != "" {
			cleanVal := nonAlnumSpaceRe.ReplaceAllString(vModelVal, " ")
			cleanVal = strings.TrimSpace(cleanVal)
			if cleanVal != "" {
				parts := strings.Fields(cleanVal)
				if len(parts) > 0 {
					innerText = formatSlugToText(parts[0])
				}
			}
		}

		roleType := "button"
		if strings.Contains(lowerTag, "upload") {
			roleType = "upload"
		} else if strings.Contains(lowerTag, "checkbox") {
			roleType = "checkbox"
		} else if strings.Contains(lowerTag, "switch") {
			roleType = "switch"
		} else if strings.Contains(lowerTag, "picker") {
			roleType = "picker"
		} else if strings.Contains(lowerTag, "input") || lowerTag == "input" || strings.Contains(lowerTag, "textarea") || strings.Contains(lowerTag, "copyable") {
			roleType = "input"
		} else if strings.Contains(lowerTag, "select") {
			roleType = "select"
		} else if hasNav || lowerTag == "a" || strings.Contains(lowerTag, "link") {
			roleType = "link"
		}

		if innerText == "" {
			if innerContent != "" {
				if m := iconTagRe.FindStringSubmatch(innerContent); len(m) > 1 {
					cleanIcon := strings.TrimPrefix(m[1], "Icon")
					cleanIcon = strings.TrimPrefix(cleanIcon, "icon")
					cleanIcon = strings.TrimSuffix(cleanIcon, "Icon")
					cleanIcon = strings.TrimSuffix(cleanIcon, "icon")
					if cleanIcon != "" {
						innerText = formatSlugToText(cleanIcon)
					}
				}
				if innerText == "" {
					if m := classIconRe.FindStringSubmatch(innerContent); len(m) > 1 {
						innerText = formatSlugToText(m[1])
					}
				}
			}

			if innerText == "" && hasClick {
				h := getAttr(attrs, "onClick", "onclick", "@click", "v-on:click", "@change")
				if h != "" {
					cleanH := handlerPrefixCleanRe.ReplaceAllString(h, "")
					cleanH = handlerCallTailCleanRe.ReplaceAllString(cleanH, "")
					cleanH = strings.TrimSpace(cleanH)
					if cleanH != "" {
						innerText = formatSlugToText(cleanH)
					}
				}
			}

			if innerText == "" {
				if cls := getAttr(attrs, "class", "className"); cls != "" {
					if m := classActionIntentRe.FindStringSubmatch(cls); len(m) > 1 {
						cand := m[1]
						if cand != "primary" && cand != "secondary" && cand != "default" && cand != "sm" && cand != "lg" && cand != "btn" {
							innerText = formatSlugToText(cand)
						}
					}
				}
			}
			if innerText == "" {
				if idAttr := getAttr(attrs, "id", "name"); idAttr != "" {
					cleanId := strings.TrimPrefix(idAttr, "btn-")
					cleanId = strings.TrimPrefix(cleanId, "btn_")
					if cleanId != "" {
						innerText = formatSlugToText(cleanId)
					}
				}
			}

			if innerText == "" {
				if hasNav {
					innerText = "Navigation Link"
				} else if isSubmit {
					innerText = "Submit Button"
				} else if hasClick {
					innerText = "Action Button"
				}
			}
		}

		if innerText == "" {
			if roleType == "checkbox" {
				innerText = "Option Toggle"
			} else if roleType == "switch" {
				innerText = "Switch Toggle"
			} else if roleType == "picker" {
				innerText = "Color Picker"
			} else if strings.Contains(lowerTag, "copyable") {
				innerText = "Copyable Value"
			}
		}

		if innerText == "" && roleType != "input" && roleType != "upload" && roleType != "checkbox" && roleType != "switch" && roleType != "picker" && attrs["data-loopie-label"] == "" && !hasClick && !hasNav && !isSubmit && attrs["aria-label"] == "" && attrs[":aria-label"] == "" {
			continue
		}

		lineNum := getLineNum(idxs[0])
		sourceLoc := ""
		if filePath != "" {
			sourceLoc = fmt.Sprintf("%s:%d", filePath, lineNum)
		}

		navTarget := getAttr(attrs, "href", "to", ":to")
		actionHint := ""
		if navTarget != "" {
			actionHint = fmt.Sprintf("navigate to %s", navTarget)
		} else if hasClick {
			h := getAttr(attrs, "onClick", "onclick", "@click", "v-on:click")
			actionHint = fmt.Sprintf("calls %s", h)
		} else if isSubmit {
			actionHint = "submit form"
		} else if innerText != "" {
			actionHint = fmt.Sprintf("trigger %s", innerText)
		}

		stableId := attrs["data-loopie-label"]
		if stableId == "" {
			stableId = attrs["id"]
		}
		if stableId == "" {
			if attrs["value"] != "" && lowerTag == "input" {
				stableId = fmt.Sprintf("input_%d", elementIndex)
			} else if innerText != "" {
				slug := strings.ToLower(innerText)
				slug = slugLowerNonAlnumRe.ReplaceAllString(slug, "_")
				slug = strings.Trim(slug, "_")
				if slug != "" {
					stableId = fmt.Sprintf("btn_%s", slug)
				}
			}
		}
		if stableId == "" {
			stableId = fmt.Sprintf("btn_%s_%d", lowerTag, elementIndex)
		}

		clickHandler := getAttr(attrs, "onClick", "onclick", "@click", "v-on:click")

		elem := InteractiveElement{
			Tag:               rawTag,
			ID:                stableId,
			Label:             attrs["data-loopie-label"],
			Text:              innerText,
			RoleType:          roleType,
			IsCustomComponent: isCustom,
			SourceLoc:         sourceLoc,
			ActionHint:        actionHint,
			ClickHandler:      clickHandler,
			VModel:            attrs["v-model"],
			Placeholder:       attrs["placeholder"],
			Section:           attrs["section"],
			CardTitle:         getAttr(attrs, "title", ":title"),
		}

		// Include lineNum in dedupKey so two distinct buttons with identical tag/text and no explicit id are preserved.
		dedupKey := fmt.Sprintf("%s_%s_%s_%d", elem.Tag, elem.ID, elem.Text, lineNum)
		if !seenKeys[dedupKey] {
			seenKeys[dedupKey] = true
			elements = append(elements, elem)
			elementIndex++
		}
	}

	return elements
}

func parseAttributes(attrStr string) map[string]string {
	attrs := make(map[string]string)
	matches := attrRegex.FindAllStringSubmatch(attrStr, -1)
	for _, m := range matches {
		name := m[1]
		val := ""
		if m[2] != "" {
			val = m[2]
		} else if m[3] != "" {
			val = m[3]
		} else if m[4] != "" {
			val = m[4]
		}
		attrs[name] = val
	}
	return attrs
}

func getAttr(attrs map[string]string, keys ...string) string {
	for _, k := range keys {
		if val, ok := attrs[k]; ok && val != "" {
			return val
		}
	}
	return ""
}

func cleanSemanticTextWithCatalog(raw string, catalog *I18nCatalog) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}

	for attrArtifactRe.MatchString(raw) {
		raw = strings.TrimSpace(attrArtifactRe.ReplaceAllString(raw, ""))
	}

	if m := vueMustacheRe.FindStringSubmatch(raw); len(m) > 1 {
		inner := m[1]
		if i18nSub := i18nCallRe.FindStringSubmatch(inner); len(i18nSub) > 1 {
			resolved := catalog.ResolveI18nKey(i18nSub[1])
			if resolved != "" {
				return resolved
			}
		}
		return formatSlugToText(inner)
	}

	if m := i18nCallRe.FindStringSubmatch(raw); len(m) > 1 {
		key := m[1]
		resolved := catalog.ResolveI18nKey(key)
		if resolved != "" {
			return resolved
		}
		parts := strings.Split(key, ".")
		last := parts[len(parts)-1]
		return formatSlugToText(last)
	}

	if strings.HasSuffix(raw, "-button") || strings.HasSuffix(raw, "-btn") || strings.HasSuffix(raw, "-link") {
		clean := testIDSuffixRe.ReplaceAllString(raw, "")
		return formatSlugToText(clean)
	}

	if strings.HasPrefix(raw, "Icon") && len(raw) > 4 {
		return formatSlugToText(strings.TrimPrefix(raw, "Icon"))
	}

	if strings.HasPrefix(raw, "${") && strings.HasSuffix(strings.TrimRight(raw, ": "), "}") {
		return ""
	}
	if strings.Contains(raw, "${") {
		cleanTpl := strings.TrimSpace(tplPlaceholderRe.ReplaceAllString(raw, ""))
		if cleanTpl == "" {
			return ""
		}
		raw = cleanTpl
	}

	return strings.Trim(raw, "\"`'")
}

func formatSlugToText(slug string) string {
	slug = camelSplitRe.ReplaceAllString(slug, " $1")
	parts := slugSplitRe.Split(slug, -1)
	var words []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			runes := []rune(p)
			words = append(words, strings.ToUpper(string(runes[:1]))+strings.ToLower(string(runes[1:])))
		}
	}
	return strings.Join(words, " ")
}

// ExtractPageSkeletonWithCatalog extracts the structural skeleton of a page with an isolated per-scan I18nCatalog.
func ExtractPageSkeletonWithCatalog(code string, filePath string, catalog *I18nCatalog) PageSkeleton {
	var skel PageSkeleton
	skel.ToolMeta = make(map[string]string)
	headingSeen := make(map[string]bool)
	cardSeen := make(map[string]bool)
	labelSeen := make(map[string]bool)
	placeholderSeen := make(map[string]bool)

	for _, m := range headingTagRe.FindAllStringSubmatch(code, -1) {
		hText := strings.TrimSpace(stripTagRe.ReplaceAllString(m[1], ""))
		hText = cleanSemanticTextWithCatalog(hText, catalog)
		if hText != "" && !headingSeen[hText] {
			headingSeen[hText] = true
			skel.Headings = append(skel.Headings, hText)
		}
	}

	for _, m := range mdHeadingRe.FindAllStringSubmatch(code, -1) {
		hText := strings.TrimSpace(m[1])
		hText = cleanSemanticTextWithCatalog(hText, catalog)
		if hText != "" && !headingSeen[hText] {
			headingSeen[hText] = true
			skel.Headings = append(skel.Headings, hText)
		}
	}

	for _, m := range cardTagRe.FindAllStringSubmatch(code, -1) {
		attrs := parseAttributes(m[1])
		cardTitle := getAttr(attrs, "title", ":title", "header", ":header")
		if cardTitle != "" {
			cardTitle = cleanSemanticTextWithCatalog(cardTitle, catalog)
			if cardTitle != "" && !cardSeen[cardTitle] {
				cardSeen[cardTitle] = true
				skel.CardTitles = append(skel.CardTitles, cardTitle)
			}
		}
	}

	for _, m := range cardInnerRe.FindAllStringSubmatch(code, -1) {
		t := strings.TrimSpace(stripTagRe.ReplaceAllString(m[1], ""))
		t = cleanSemanticTextWithCatalog(t, catalog)
		if t != "" && !cardSeen[t] {
			cardSeen[t] = true
			skel.CardTitles = append(skel.CardTitles, t)
		}
	}

	for _, m := range labelTagRe.FindAllStringSubmatch(code, -1) {
		lText := strings.TrimSpace(stripTagRe.ReplaceAllString(m[1], ""))
		lText = cleanSemanticTextWithCatalog(lText, catalog)
		if lText != "" && !labelSeen[lText] {
			labelSeen[lText] = true
			skel.FormLabels = append(skel.FormLabels, lText)
		}
	}

	for _, m := range labelAttrRe.FindAllStringSubmatch(code, -1) {
		lText := cleanSemanticTextWithCatalog(m[1], catalog)
		if lText != "" && !labelSeen[lText] {
			labelSeen[lText] = true
			skel.FormLabels = append(skel.FormLabels, lText)
		}
	}

	for _, m := range configLabelRe.FindAllStringSubmatch(code, -1) {
		lText := cleanSemanticTextWithCatalog(m[1], catalog)
		if lText != "" && !labelSeen[lText] && len([]rune(lText)) <= 40 {
			labelSeen[lText] = true
			skel.FormLabels = append(skel.FormLabels, lText)
		}
	}

	for _, m := range placeholderAttrRe.FindAllStringSubmatch(code, -1) {
		pText := cleanSemanticTextWithCatalog(m[1], catalog)
		if pText != "" && !placeholderSeen[pText] {
			placeholderSeen[pText] = true
			skel.Placeholders = append(skel.Placeholders, pText)
		}
	}

	for _, m := range configPlaceholderRe.FindAllStringSubmatch(code, -1) {
		pText := cleanSemanticTextWithCatalog(m[1], catalog)
		if pText != "" && !placeholderSeen[pText] && len([]rune(pText)) <= 80 {
			placeholderSeen[pText] = true
			skel.Placeholders = append(skel.Placeholders, pText)
		}
	}

	if networkActivityRe.MatchString(code) {
		skel.ToolMeta["network"] = "network_required"
	} else if offlineCapabilityRe.MatchString(code) {
		skel.ToolMeta["network"] = "offline_only"
	} else {
		skel.ToolMeta["network"] = "unknown"
	}

	return skel
}
