package semanticv4

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/loopie/cli/pkg/agentproto"
)

// EngineVersion is the single source of truth for the R4/R5 static semantic engine version.
const EngineVersion = "v3.8.0"

const (
	// D1MinControlCount is the minimum number of purpose-bearing controls before D1 enforces uniqueness.
	D1MinControlCount = 20
	// D1MinUniqueRatio is the minimum template-signature uniqueness ratio for D1.
	D1MinUniqueRatio = 0.85
	// D3MaxGenericRatio is the maximum allowed generic purpose ratio for D3.
	D3MaxGenericRatio = 0.03
	// D3MinHitCount is the minimum generic hit count required before D3 blocks.
	D3MinHitCount = 2
)

var (
	// D1/H4 purpose normalization patterns (shared via NormalizePurpose).
	d1LocationSuffixRE = regexp.MustCompile(`(?i)\(\s*(?:at|in|on)?\s*[^()]{0,24}(?:top|bottom|left|right|header|footer|navbar|sidebar|top-right|top-left|bottom-right|bottom-left)[^()]{0,16}\)\s*$`)
	d1QuotedSpanRE     = regexp.MustCompile(`"[^"]*"`)
	d1DigitsRE         = regexp.MustCompile(`\d[\d,]*(?:\.\d+)?`)
	d1PunctRE          = regexp.MustCompile(`[\s,.;:!?()\[\]/\\\-_"'` + "`" + `]+`)

	// D2 quoted symbol & component suffix patterns.
	d2QuotedCaptureRE = regexp.MustCompile(`"([^"]*)"`)
	d2SymbolShapeRE   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)
	d2CamelShapeRE    = regexp.MustCompile(`^[a-z][a-z0-9]*[A-Z][A-Za-z0-9]*$`)
	d2InternalCamelRE = regexp.MustCompile(`[a-z][A-Z]`)

	// ComponentSuffixes is the morphological suffix family used by D2 (not an app-specific list).
	ComponentSuffixes = []string{
		"Trigger", "Item", "Items", "Icon", "Button", "Provider", "Content", "Value",
		"Group", "List", "Menu", "Select", "Dialog", "Popover", "Dropdown", "Panel",
		"Field", "Toggle", "Switch", "Slot", "Portal", "Fragment", "Root", "Wrapper",
		"Container", "Label", "Input", "Checkbox", "Radio", "Tab", "Tabs", "Tooltip",
		"Sheet", "Drawer", "Accordion", "Breadcrumb", "Pagination", "Table", "Row",
		"Cell", "Column", "Header", "Footer", "Sidebar", "Navbar", "Avatar", "Badge",
		"Card", "Chip", "Alert", "Toast", "Spinner", "Loader", "Skeleton",
	}

	// D3 language-independent anti-fluff rules.
	d3GenericFluffPhrases = []string{
		"perform action",
		"click button",
		"handle user request",
		"handle action",
		"provide convenient service",
	}

	// D3 placeholder marker / phrase patterns (language-agnostic English markers).
	d3PlaceholderMarkerRE = regexp.MustCompile(`(?i)\b(?:todo|tbd|tba)\b|\blorem\s+ipsum\b`)
	d3PlaceholderPhraseRE = regexp.MustCompile(`^(?:a\s+|the\s+)?placeholder(?:\s+(?:text|description|purpose|value|label|copy))?\.?$`)

	d3VagueOnlyTokens = map[string]bool{
		"action": true, "operation": true, "function": true, "feature": true,
		"button": true, "link": true, "icon": true, "content": true,
		"item": true, "thing": true, "stuff": true, "misc": true,
		"ok": true, "yes": true, "no": true,
	}

	d3GenericPatterns = []*regexp.Regexp{
		// English vague action templates: perform action / handle user request / provide convenient service.
		regexp.MustCompile(`^(?:perform|execute|trigger|handle|provide|do(?:es)?)\s+(?:an?\s+|the\s+|this\s+|some\s+)?(?:[\w-]+\s+){0,2}(?:action|operation|function|feature|request|service|task|content|something)\s*\.?$`),
		// English bare control click templates.
		regexp.MustCompile(`^(?:click|clicking|press|pressing|tap)\s+(?:this\s+|the\s+)?(?:button|link|icon)\b(?:.*\b(?:perform|execute|trigger|action|operation|function|do)\b)?\s*\.?$`),
		// English used-to / modify-this generic templates.
		regexp.MustCompile(`^(?:used\s+to\s+(?:perform|execute|trigger|handle|do)\s+|(?:modify|change|update|edit)s?\s+(?:this\s+|the\s+)?)(?:[\w-]+\s+){0,3}(?:content|setting|item|feature|action|operation|function|data|thing)\s*\.?$`),
		// English related/corresponding placeholder phrases.
		regexp.MustCompile(`^(?:corresponding|related|relevant|appropriate|current|this|the)\s+(?:feature|field|area|entry|action|operation|content|item|component|state)\s*\.?$`),
		// English bound-to-item placeholder phrases.
		regexp.MustCompile(`^(?:.*\s)?bound\s+to\s+(?:this|the)\s+(?:item|component)\s*\.?$`),
		// English state display placeholder.
		regexp.MustCompile(`^(?:used\s+to\s+)?(?:display|show|handle|represent)s?\s+(?:the\s+)?(?:current|this|sample)\s+(?:state|content|message|data)\s*\.?$`),
	}
)

// DegasControl is the minimal control projection needed by D1-D3 checks.
type DegasControl struct {
	ElementID string `json:"element_id"`
	PageID    string `json:"page_id"`
	Name      string `json:"name,omitempty"`
	Title     string `json:"title,omitempty"`
	Purpose   string `json:"purpose,omitempty"`
}

// DegasContext carries optional source-level context used by D2.
type DegasContext struct {
	SourceSymbols map[string]bool `json:"source_symbols,omitempty"`
	VisibleCorpus []string        `json:"visible_corpus,omitempty"`
}

// D1Cluster records a repeated template signature group.
type D1Cluster struct {
	Signature     string   `json:"signature"`
	Count         int      `json:"count"`
	Sample        string   `json:"sample"`
	DistinctTexts []string `json:"distinct_texts"`
	ElementIDs    []string `json:"element_ids"`
	PageIDs       []string `json:"page_ids"`
}

// D1Result holds the result of D1 template uniqueness detection.
type D1Result struct {
	Code             string      `json:"code"`
	Passed           bool        `json:"passed"`
	Denominator      int         `json:"denominator"`
	UniqueSignatures int         `json:"unique_signatures"`
	UniqueRatio      float64     `json:"unique_ratio"`
	Threshold        string      `json:"threshold"`
	Clusters         []D1Cluster `json:"clusters,omitempty"`
}

// D2Hit records one quoted source symbol or component-shaped token found in title/purpose.
type D2Hit struct {
	ElementID string `json:"element_id"`
	PageID    string `json:"page_id,omitempty"`
	Field     string `json:"field"`
	Token     string `json:"token"`
	Reason    string `json:"reason"` // "source_symbol" or "component_shape"
	Text      string `json:"text"`
}

// D2Result holds the result of D2 quoted symbol / component name detection.
type D2Result struct {
	Code      string  `json:"code"`
	Passed    bool    `json:"passed"`
	HitCount  int     `json:"hit_count"`
	Threshold string  `json:"threshold"`
	Hits      []D2Hit `json:"hits,omitempty"`
}

// D3Hit records one generic/placeholder purpose hit.
type D3Hit struct {
	ElementID string `json:"element_id"`
	PageID    string `json:"page_id,omitempty"`
	Purpose   string `json:"purpose"`
	Reason    string `json:"reason"`
}

// D3Result holds the result of D3 vague/generic purpose ratio detection.
type D3Result struct {
	Code         string  `json:"code"`
	Passed       bool    `json:"passed"`
	Denominator  int     `json:"denominator"`
	GenericCount int     `json:"generic_count"`
	GenericRatio float64 `json:"generic_ratio"`
	Threshold    string  `json:"threshold"`
	Hits         []D3Hit `json:"hits,omitempty"`
}

// DegasReport aggregates D1-D3 check outputs anchored to EngineVersion.
type DegasReport struct {
	EngineVersion string   `json:"engine_version"`
	D1            D1Result `json:"D1"`
	D2            D2Result `json:"D2"`
	D3            D3Result `json:"D3"`
	Passed        bool     `json:"passed"`
}

// NormalizePurpose produces the single canonical purpose signature shared by D1 and H4:
// strips mechanical location suffixes, normalizes quoted spans, digits, case, punctuation and whitespace.
func NormalizePurpose(text string) string {
	s := strings.TrimSpace(text)
	if s == "" {
		return ""
	}
	s, _ = StripLocationSuffixes(s)
	s = strings.TrimSpace(s)
	s = d1QuotedSpanRE.ReplaceAllString(s, " q ")
	s = d1DigitsRE.ReplaceAllString(s, " # ")
	s = strings.ToLower(s)
	s = d1PunctRE.ReplaceAllString(s, "")
	return s
}

// TemplateSignature normalizes a control purpose into its structural template signature (D1).
func TemplateSignature(text string) string {
	return NormalizePurpose(text)
}

// CheckTemplateUniqueness executes D1 over purpose-bearing controls.
func CheckTemplateUniqueness(controls []DegasControl) D1Result {
	type group struct {
		sample        string
		distinctTexts map[string]bool
		elementIDs    []string
		pageIDSet     map[string]bool
	}
	groups := make(map[string]*group)
	denominator := 0

	for _, c := range controls {
		purpose := strings.TrimSpace(c.Purpose)
		if purpose == "" {
			continue
		}
		denominator++
		sig := TemplateSignature(purpose)
		g, ok := groups[sig]
		if !ok {
			g = &group{
				sample:        purpose,
				distinctTexts: make(map[string]bool),
				pageIDSet:     make(map[string]bool),
			}
			groups[sig] = g
		}
		g.distinctTexts[purpose] = true
		g.elementIDs = append(g.elementIDs, c.ElementID)
		if c.PageID != "" {
			g.pageIDSet[c.PageID] = true
		}
	}

	uniqueCount := len(groups)
	ratio := 1.0
	if denominator > 0 {
		ratio = float64(uniqueCount) / float64(denominator)
	}

	var clusters []D1Cluster
	for sig, g := range groups {
		if len(g.elementIDs) <= 1 {
			continue
		}
		distinct := make([]string, 0, len(g.distinctTexts))
		for t := range g.distinctTexts {
			distinct = append(distinct, t)
		}
		sort.Strings(distinct)
		pages := make([]string, 0, len(g.pageIDSet))
		for p := range g.pageIDSet {
			pages = append(pages, p)
		}
		sort.Strings(pages)
		clusters = append(clusters, D1Cluster{
			Signature:     sig,
			Count:         len(g.elementIDs),
			Sample:        g.sample,
			DistinctTexts: distinct,
			ElementIDs:    g.elementIDs,
			PageIDs:       pages,
		})
	}
	sort.Slice(clusters, func(i, j int) bool {
		if clusters[i].Count != clusters[j].Count {
			return clusters[i].Count > clusters[j].Count
		}
		return clusters[i].Signature < clusters[j].Signature
	})

	passed := true
	if denominator >= D1MinControlCount && ratio < D1MinUniqueRatio {
		passed = false
	}

	return D1Result{
		Code:             "D1",
		Passed:           passed,
		Denominator:      denominator,
		UniqueSignatures: uniqueCount,
		UniqueRatio:      math.Round(ratio*10000) / 10000,
		Threshold:        ">=0.85",
		Clusters:         clusters,
	}
}

func isInVisibleCorpus(token string, corpus []string) bool {
	if len(corpus) == 0 || token == "" {
		return false
	}
	// PascalCase tokens (starts uppercase + contains [a-z][A-Z]) are never whitelisted by corpus.
	if len(token) > 0 && token[0] >= 'A' && token[0] <= 'Z' && d2InternalCamelRE.MatchString(token) {
		return false
	}
	wordRE := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(token) + `\b`)
	for _, entry := range corpus {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			continue
		}
		if trimmed == token || wordRE.MatchString(trimmed) {
			return true
		}
	}
	return false
}

func hasComponentSuffix(token string) bool {
	if len(token) <= len("Icon") {
		return false
	}
	if token[0] < 'A' || token[0] > 'Z' {
		return false
	}
	for _, suffix := range ComponentSuffixes {
		if strings.HasSuffix(token, suffix) && len(token) > len(suffix) {
			return true
		}
	}
	return false
}

func classifyQuotedSymbol(token string, ctx DegasContext) string {
	tok := strings.TrimSpace(token)
	if tok == "" {
		return ""
	}
	if !d2SymbolShapeRE.MatchString(tok) {
		return ""
	}
	if isInVisibleCorpus(tok, ctx.VisibleCorpus) {
		return ""
	}
	if ctx.SourceSymbols != nil && ctx.SourceSymbols[tok] {
		return "source_symbol"
	}
	if hasComponentSuffix(tok) {
		return "component_shape"
	}
	// Lower camelCase (e.g. "iPhone") without a matching source symbol is allowed.
	if d2CamelShapeRE.MatchString(tok) {
		return ""
	}
	return ""
}

// CheckQuotedSymbols executes D2 across title and purpose fields of controls.
func CheckQuotedSymbols(controls []DegasControl, ctx DegasContext) D2Result {
	var hits []D2Hit
	scanField := func(ctrl DegasControl, field, text string) {
		if strings.TrimSpace(text) == "" {
			return
		}
		matches := d2QuotedCaptureRE.FindAllStringSubmatch(text, -1)
		for _, m := range matches {
			tok := m[1]
			if reason := classifyQuotedSymbol(tok, ctx); reason != "" {
				hits = append(hits, D2Hit{
					ElementID: ctrl.ElementID,
					PageID:    ctrl.PageID,
					Field:     field,
					Token:     tok,
					Reason:    reason,
					Text:      text,
				})
			}
		}
	}

	for _, ctrl := range controls {
		scanField(ctrl, "title", ctrl.Title)
		scanField(ctrl, "purpose", ctrl.Purpose)
	}

	return D2Result{
		Code:      "D2",
		Passed:    len(hits) == 0,
		HitCount:  len(hits),
		Threshold: "==0",
		Hits:      hits,
	}
}

func normalizeD3Text(text string) string {
	s := strings.ToLower(strings.TrimSpace(text))
	return strings.Join(strings.Fields(s), " ")
}

// IsGenericPurpose determines whether a single purpose string is generic/vague under D3.
func IsGenericPurpose(text string) (bool, string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false, ""
	}
	norm := normalizeD3Text(trimmed)
	if d3PlaceholderMarkerRE.MatchString(norm) || d3PlaceholderPhraseRE.MatchString(norm) {
		return true, "explicit_placeholder"
	}
	compact := strings.TrimSpace(d1PunctRE.ReplaceAllString(norm, " "))
	compact = strings.Join(strings.Fields(compact), " ")
	runeLen := utf8.RuneCountInString(strings.ReplaceAll(compact, " ", ""))
	if runeLen <= 1 {
		return true, "short_no_info"
	}
	if d3VagueOnlyTokens[norm] || d3VagueOnlyTokens[compact] {
		return true, "short_no_info"
	}
	for _, phrase := range d3GenericFluffPhrases {
		if norm == phrase || (runeLen <= 20 && strings.Contains(norm, phrase)) {
			return true, "generic_fluff"
		}
	}
	for _, re := range d3GenericPatterns {
		if re.MatchString(norm) {
			return true, "d3_generic_pattern"
		}
	}
	return false, ""
}

// CheckGenericPurposes executes D3 over purpose-bearing controls.
func CheckGenericPurposes(controls []DegasControl) D3Result {
	denominator := 0
	var hits []D3Hit

	for _, ctrl := range controls {
		purpose := strings.TrimSpace(ctrl.Purpose)
		if purpose == "" {
			continue
		}
		denominator++
		generic, reason := IsGenericPurpose(purpose)
		if !generic {
			label := strings.TrimSpace(ctrl.Title)
			if label == "" {
				label = strings.TrimSpace(ctrl.Name)
			}
			if label != "" {
				purposeNorm := NormalizePurpose(strings.Trim(strings.TrimSpace(purpose), "\"'"))
				labelNorm := NormalizePurpose(strings.Trim(strings.TrimSpace(label), "\"'"))
				if purposeNorm != "" && purposeNorm == labelNorm {
					generic = true
					reason = "copies_control_label"
				}
			}
		}
		if generic {
			hits = append(hits, D3Hit{
				ElementID: ctrl.ElementID,
				PageID:    ctrl.PageID,
				Purpose:   purpose,
				Reason:    reason,
			})
		}
	}

	ratio := 0.0
	if denominator > 0 {
		ratio = float64(len(hits)) / float64(denominator)
	}
	passed := true
	if denominator > 0 && len(hits) >= D3MinHitCount && ratio > D3MaxGenericRatio {
		passed = false
	}

	return D3Result{
		Code:         "D3",
		Passed:       passed,
		Denominator:  denominator,
		GenericCount: len(hits),
		GenericRatio: math.Round(ratio*10000) / 10000,
		Threshold:    "<=0.03",
		Hits:         hits,
	}
}

// RunDegasChecks executes D1-D3 and returns the structured report anchored to EngineVersion.
func RunDegasChecks(controls []DegasControl, ctx DegasContext) DegasReport {
	d1 := CheckTemplateUniqueness(controls)
	d2 := CheckQuotedSymbols(controls, ctx)
	d3 := CheckGenericPurposes(controls)
	return DegasReport{
		EngineVersion: EngineVersion,
		D1:            d1,
		D2:            d2,
		D3:            d3,
		Passed:        d1.Passed && d2.Passed && d3.Passed,
	}
}

// ToValidationErrors converts hard-blocking D1-D3 failures into canonical agentproto.ValidationError entries.
func (r DegasReport) ToValidationErrors() []agentproto.ValidationError {
	var errs []agentproto.ValidationError
	if !r.D1.Passed {
		gateErr(&errs, "controls.purpose", "", agentproto.GateD1GenericFluff, fmt.Sprintf("D1 template uniqueness ratio %.4f < %.2f (%d unique / %d controls)", r.D1.UniqueRatio, D1MinUniqueRatio, r.D1.UniqueSignatures, r.D1.Denominator))
	}
	if !r.D2.Passed {
		for _, hit := range r.D2.Hits {
			gateErr(&errs, fmt.Sprintf("controls.%s.%s", hit.ElementID, hit.Field), hit.ElementID, agentproto.GateD1GenericFluff, fmt.Sprintf("D2 quoted symbol %q (%s) must not masquerade as visible UI text", hit.Token, hit.Reason))
		}
	}
	if !r.D3.Passed {
		for _, hit := range r.D3.Hits {
			gateErr(&errs, fmt.Sprintf("controls.%s.purpose", hit.ElementID), hit.ElementID, agentproto.GateD3VagueOutcome, fmt.Sprintf("D3 vague/generic purpose (%s, ratio %.4f > %.2f): %s", hit.Reason, r.D3.GenericRatio, D3MaxGenericRatio, hit.Purpose))
		}
	}
	return errs
}
