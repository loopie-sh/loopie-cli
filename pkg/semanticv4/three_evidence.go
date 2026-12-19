package semanticv4

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/loopie/cli/pkg/evidence"
)

// MaxResolveDepth is the hard recursion limit for barrel re-exports and handler/hook tracing.
const MaxResolveDepth = 16

// LocateDraftAnchor verifies row.SourceOffset (in rune coordinates) or falls back to
// unique line matching when SourceOffset/SourceEnd are both zero.
func LocateDraftAnchor(text string, row DraftControl) (int, string) {
	anchor := row.Anchor
	if anchor == "" {
		return -1, "empty anchor"
	}
	ridx := NewRuneIndex(text)
	anchorRunes := utf8.RuneCountInString(anchor)

	if row.SourceOffset > 0 || row.SourceEnd > 0 {
		if row.SourceOffset >= 0 && row.SourceOffset+anchorRunes <= ridx.Len() {
			if ridx.SliceRunes(row.SourceOffset, row.SourceOffset+anchorRunes) == anchor {
				return row.SourceOffset, ""
			}
		}
		return -1, "source_offset does not hold the anchor"
	}

	var hits []int
	searchFrom := 0
	for searchFrom <= len(text) {
		idx := strings.Index(text[searchFrom:], anchor)
		if idx < 0 {
			break
		}
		bytePos := searchFrom + idx
		runePos := ridx.ByteToRune(bytePos)
		if ridx.LineAtRune(runePos) == row.Line {
			hits = append(hits, runePos)
		}
		searchFrom = bytePos + 1
	}

	if len(hits) == 1 {
		return hits[0], ""
	}
	if len(hits) == 0 {
		return -1, "anchor not found at the stated line"
	}
	return -1, fmt.Sprintf("anchor occurs %d times on the stated line; exact offset required", len(hits))
}

// B6 static-evidence reference sets aligned 1:1 with l2/static-evidence.mjs.
var (
	b6NativeTags = map[string]bool{
		"button":   true,
		"input":    true,
		"select":   true,
		"textarea": true,
		"summary":  true,
		"option":   true,
	}

	b6InteractiveRoles = map[string]bool{
		"button":           true,
		"link":             true,
		"checkbox":         true,
		"radio":            true,
		"switch":           true,
		"tab":              true,
		"option":           true,
		"combobox":         true,
		"slider":           true,
		"menuitem":         true,
		"menuitemcheckbox": true,
		"menuitemradio":    true,
		"textbox":          true,
		"treeitem":         true,
	}

	b6OtherBindingRE = regexp.MustCompile(`^on(?:DoubleClick|Change|Input|KeyDown|KeyUp|PointerDown|MouseDown|TouchStart)$`)
	b6LowerTagRE     = regexp.MustCompile(`^[a-z][\w-]*$`)
	b6FragmentRE     = regexp.MustCompile(`^(?:Fragment|React\.Fragment)$`)
	b6TabIndexIntRE  = regexp.MustCompile(`^-?\d+$`)
	b6UnsignedNumRE  = regexp.MustCompile(`^(?:\d+(?:\.\d+)?|\.\d+)(?:[eE][+-]?\d+)?$`)
	b6SimpleIdentRE  = regexp.MustCompile(`^[A-Za-z_$][\w$]*$`)
	b6ConsoleLogRE   = regexp.MustCompile(`^console\.(?:log|debug|info|warn|error|trace)\s*\(`)
	b6FuncDeclRE     = regexp.MustCompile(`(?m)\b(?:export\s+(?:default\s+)?)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*\(`)
	b6VarDeclRE      = regexp.MustCompile(`(?m)\b(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=\n]+)?=\s*`)
)

// StaticEvidenceLoc holds 1-based source coordinates of a JSX opening element.
type StaticEvidenceLoc struct {
	File      string `json:"file"`
	StartLine int    `json:"start_line"`
	StartCol  int    `json:"start_col"`
	EndLine   int    `json:"end_line"`
	EndCol    int    `json:"end_col"`
}

// ClickBindingDetail mirrors l2/static-evidence.mjs click_binding.
type ClickBindingDetail struct {
	HasOnClick      bool   `json:"has_onclick"`
	HandlerResolved string `json:"handler_resolved"` // "yes", "unknown", "no"
	HandlerKind     string `json:"handler_kind"`     // "noop", "log", "business", "unknown"
}

// InteractiveRoleDetail mirrors l2/static-evidence.mjs interactive_role.
type InteractiveRoleDetail struct {
	Role              *string `json:"role"`
	NativeInteractive bool    `json:"native_interactive"`
	TabIndex          *int    `json:"tabindex"`
}

// KeyboardFocusDetail mirrors l2/static-evidence.mjs keyboard_focus.
type KeyboardFocusDetail struct {
	Focusable *bool  `json:"focusable"`
	Reason    string `json:"reason"` // "disabled_or_hidden", "tabindex", "dynamic_props", "native", "no_focus_signal"
}

// StaticEvidenceReport is the full B6 inspection result for one JSX opening element,
// preserving both the raw R5 static-evidence.mjs fields and the frozen Stage 1 StaticThreeEvidence.
type StaticEvidenceReport struct {
	Loc                 StaticEvidenceLoc            `json:"loc"`
	Tag                 string                       `json:"tag"`
	ClickBinding        ClickBindingDetail           `json:"click_binding"`
	InteractiveRole     InteractiveRoleDetail        `json:"interactive_role"`
	KeyboardFocus       KeyboardFocusDetail          `json:"keyboard_focus"`
	BubbleContainer     bool                         `json:"bubble_container"`
	Verdict             string                       `json:"verdict"`        // "high", "medium", "low", "container"
	ContainerFlag       string                       `json:"container_flag"` // "container_with_bubbling", "layout_only", "leaf"
	RuntimeVerification bool                         `json:"runtime_verification"`
	ThreeEvidence       evidence.StaticThreeEvidence `json:"three_evidence"`
}

// StaticEvidenceContext supplies optional cross-file resolution context for InspectStaticEvidence.
type StaticEvidenceContext struct {
	Root        string
	ImportIndex map[string]map[string]string
	FilesText   map[string]string
	ASTIndex    map[string]*ASTFileIndex
	Aliases     map[string][]string
	KnownFiles  map[string]bool
}

type jsxPropKind int

const (
	jsxPropAbsent jsxPropKind = iota
	jsxPropBool
	jsxPropString
	jsxPropDynamic
)

type jsxPropVal struct {
	kind    jsxPropKind
	strVal  string
	boolVal bool
	rawExpr string
	hasExpr bool
}

type parsedJSXOpenTag struct {
	tag         string
	selfClosing bool
	named       map[string]jsxPropVal
	hasSpread   bool
}

// InspectStaticEvidence evaluates a single JSX opening (or self-closing) element at openStartRune
// inside LF-normalized fileText, aligned 1:1 with R5 l2/static-evidence.mjs.
func InspectStaticEvidence(filePath, fileText string, openStartRune int, ctx *StaticEvidenceContext) StaticEvidenceReport {
	ridx := NewRuneIndex(fileText)
	lexed := NewLexed(fileText)
	return inspectStaticEvidenceWithIndex(filePath, fileText, openStartRune, ridx, lexed, ctx)
}

// InspectDraftControlEvidence locates a DraftControl's opening tag in fileText and runs
// B6 static three-evidence inspection on it.
// JSX/TSX/JS/TS files use the 1:1 static-evidence.mjs JSX inspector;
// Vue/Svelte/HTML/Astro/Angular templates dispatch to the non-JSX template adapter.
func InspectDraftControlEvidence(filePath, fileText string, ctrl DraftControl, ctx *StaticEvidenceContext) StaticEvidenceReport {
	dialect := DetectTemplateDialect(filePath)
	if dialect == DialectJSX && ctrl.File != "" {
		dialect = DetectTemplateDialect(ctrl.File)
	}

	if fileText != "" {
		ridx := NewRuneIndex(fileText)
		runes := ridx.Runes()
		off := -1
		if o, errMsg := LocateDraftAnchor(fileText, ctrl); errMsg == "" && o >= 0 && o < ridx.Len() && runes[o] == '<' {
			off = o
		} else if ctrl.SourceOffset >= 0 && ctrl.SourceOffset < ridx.Len() && runes[ctrl.SourceOffset] == '<' {
			off = ctrl.SourceOffset
		}
		if off >= 0 {
			if dialect != DialectJSX {
				return inspectNonJSXStaticEvidenceWithIndex(dialect, filePath, fileText, off, ridx, ctx)
			}
			return inspectStaticEvidenceWithIndex(filePath, fileText, off, ridx, NewLexed(fileText), ctx)
		}
	}
	// Fallback: inspect ctrl.Anchor standalone if source offset was unavailable.
	anchor := strings.TrimSpace(ctrl.Anchor)
	if strings.HasPrefix(anchor, "<") {
		if dialect != DialectJSX {
			return InspectTemplateStaticEvidence(dialect, filePath, anchor, 0, ctx)
		}
		return InspectStaticEvidence(filePath, anchor, 0, ctx)
	}
	// Non-tag fallback (e.g. non-JSX call-site fact): mark unknown so runtime verifies it.
	return StaticEvidenceReport{
		Loc:                 StaticEvidenceLoc{File: NormalizeRelPath(filePath), StartLine: ctrl.Line, StartCol: 1, EndLine: ctrl.EndLine, EndCol: 1},
		Tag:                 ctrl.Tag,
		ClickBinding:        ClickBindingDetail{HasOnClick: ctrl.HasEvent, HandlerResolved: "unknown", HandlerKind: "unknown"},
		InteractiveRole:     InteractiveRoleDetail{},
		KeyboardFocus:       KeyboardFocusDetail{Reason: "dynamic_props"},
		Verdict:             "medium",
		ContainerFlag:       "leaf",
		RuntimeVerification: true,
		ThreeEvidence: evidence.StaticThreeEvidence{
			ClickBinding:       evidence.EvidenceStateUnknown,
			InteractiveRole:    evidence.EvidenceStateUnknown,
			KeyboardFocusable:  evidence.EvidenceStateUnknown,
			BubblingContainer:  false,
			StaticStatus:       evidence.StaticStatusUnknown,
			NeedsRuntimeVerify: true,
		},
	}
}

// InspectFileStaticEvidence inspects all JSX opening/self-closing elements in a JSX/TSX source file.
func InspectFileStaticEvidence(filePath, fileText string, ctx *StaticEvidenceContext) []StaticEvidenceReport {
	ridx := NewRuneIndex(fileText)
	lexed := NewLexed(fileText)
	tags := IterOpenTags(fileText, 0, lexed)
	out := make([]StaticEvidenceReport, 0, len(tags))
	for _, tok := range tags {
		if !b6LowerTagRE.MatchString(tok.Tag) && UnclosedTagIsTypeParameters(fileText, tok.Start) {
			continue
		}
		out = append(out, inspectStaticEvidenceWithIndex(filePath, fileText, tok.Start, ridx, lexed, ctx))
	}
	return out
}

// staticEvidenceFacts carries normalized dialect facts consumed by finalizeStaticEvidence.
type staticEvidenceFacts struct {
	tag                 string
	nativeInteractive   bool
	inactive            bool
	rolePtr             *string
	roleStr             string
	hasInteractiveRole  bool
	focusablePtr        *bool
	tabIndexPtr         *int
	hasOnClick          bool
	handlerResolved     string
	handlerKind         string
	otherBinding        bool
	bubbleContainer     bool
	customOrUnknownComp bool
	hasSpread           bool
	hasComponentEvent   bool
	hasDataBehaviorAttr bool
	hasRoleAttr         bool
	forceUnknown        bool
}

func handlerOutcome(hasBody bool, body string, isBlock bool, extraNoopSet map[string]bool, unresolved bool) (string, string) {
	if hasBody {
		return classifyHandlerBody(body, isBlock, extraNoopSet), "yes"
	}
	if unresolved {
		return "unknown", "unknown"
	}
	return "unknown", "no"
}

func computeFocusablePtr(inactive, nativeInteractive bool, tabIndexPtr *int, hasTabIndexAttr, anchorLinkNonNative, unknownComp bool) *bool {
	if inactive {
		f := false
		return &f
	}
	if tabIndexPtr != nil {
		f := *tabIndexPtr >= 0
		return &f
	}
	if hasTabIndexAttr || anchorLinkNonNative || unknownComp {
		return nil
	}
	f := nativeInteractive
	return &f
}

// finalizeStaticEvidence is the single decision state machine shared by the JSX and template dialects.
func finalizeStaticEvidence(facts staticEvidenceFacts, loc StaticEvidenceLoc) StaticEvidenceReport {
	hasInteractiveRole := facts.rolePtr != nil && b6InteractiveRoles[facts.roleStr]
	facts.hasInteractiveRole = hasInteractiveRole
	focusTrue := facts.focusablePtr != nil && *facts.focusablePtr
	usableBinding := (facts.hasOnClick && facts.handlerKind != "noop" && facts.handlerKind != "log") || facts.otherBinding
	isUnknown := facts.focusablePtr == nil || facts.handlerResolved == "unknown" ||
		(facts.hasOnClick && facts.handlerKind == "unknown") ||
		(facts.hasRoleAttr && facts.rolePtr == nil) ||
		facts.hasComponentEvent || facts.hasDataBehaviorAttr || facts.forceUnknown
	noEffect := !facts.otherBinding && !facts.hasComponentEvent && (facts.handlerKind == "log" || facts.handlerKind == "noop")

	verdict := "low"
	switch {
	case facts.bubbleContainer:
		verdict = "container"
	case facts.inactive || (noEffect && !isUnknown):
		verdict = "low"
	case usableBinding && (facts.nativeInteractive || (hasInteractiveRole && focusTrue)):
		verdict = "high"
	case usableBinding || isUnknown || facts.nativeInteractive || hasInteractiveRole || focusTrue:
		verdict = "medium"
	}
	containerFlag := "leaf"
	if facts.bubbleContainer {
		containerFlag = "container_with_bubbling"
	} else if verdict == "low" {
		containerFlag = "layout_only"
	}
	runtimeVerification := !facts.bubbleContainer && (isUnknown || verdict == "medium")

	focusReason := "no_focus_signal"
	switch {
	case facts.inactive:
		focusReason = "disabled_or_hidden"
	case facts.tabIndexPtr != nil:
		focusReason = "tabindex"
	case facts.focusablePtr == nil:
		focusReason = "dynamic_props"
	case focusTrue:
		focusReason = "native"
	}

	clickState := evidence.EvidenceStateAbsent
	switch {
	case usableBinding && (facts.otherBinding || facts.handlerKind == "business"):
		clickState = evidence.EvidenceStateConfirmed
	case facts.hasComponentEvent || facts.hasDataBehaviorAttr ||
		(facts.hasOnClick && facts.handlerKind == "unknown") ||
		(facts.handlerResolved == "unknown" && (facts.hasSpread || facts.customOrUnknownComp)):
		clickState = evidence.EvidenceStateUnknown
	}
	roleState := evidence.EvidenceStateAbsent
	switch {
	case facts.nativeInteractive || hasInteractiveRole:
		roleState = evidence.EvidenceStateConfirmed
	case (facts.hasRoleAttr && facts.rolePtr == nil) || facts.hasSpread || facts.customOrUnknownComp:
		roleState = evidence.EvidenceStateUnknown
	}
	focusState := evidence.EvidenceStateAbsent
	switch {
	case focusTrue:
		focusState = evidence.EvidenceStateConfirmed
	case facts.focusablePtr == nil || ((facts.hasSpread || facts.customOrUnknownComp) && !facts.inactive && facts.tabIndexPtr == nil):
		focusState = evidence.EvidenceStateUnknown
	}

	// Iron law: bubbling_container MUST be display_only and NEVER confirmed_interactive.
	staticStatus, needsRuntime := evidence.StaticStatusDisplayOnly, false
	switch {
	case facts.bubbleContainer, verdict == "low":
	case verdict == "high" && !isUnknown:
		staticStatus, needsRuntime = evidence.StaticStatusConfirmedInteractive, false
	default: // verdict == "medium" or verdict == "high" with unresolved/unknown evidence
		staticStatus, needsRuntime = evidence.StaticStatusUnknown, true
	}

	return StaticEvidenceReport{
		Loc: loc, Tag: facts.tag,
		ClickBinding:    ClickBindingDetail{HasOnClick: facts.hasOnClick, HandlerResolved: facts.handlerResolved, HandlerKind: facts.handlerKind},
		InteractiveRole: InteractiveRoleDetail{Role: facts.rolePtr, NativeInteractive: facts.nativeInteractive, TabIndex: facts.tabIndexPtr},
		KeyboardFocus:   KeyboardFocusDetail{Focusable: facts.focusablePtr, Reason: focusReason},
		BubbleContainer: facts.bubbleContainer, Verdict: verdict, ContainerFlag: containerFlag,
		RuntimeVerification: runtimeVerification,
		ThreeEvidence: evidence.StaticThreeEvidence{
			ClickBinding: clickState, InteractiveRole: roleState, KeyboardFocusable: focusState,
			BubblingContainer: facts.bubbleContainer, StaticStatus: staticStatus, NeedsRuntimeVerify: needsRuntime,
		},
	}
}

func inspectStaticEvidenceWithIndex(
	filePath, fileText string,
	openStartRune int,
	ridx *RuneIndex,
	lexed *Lexed,
	ctx *StaticEvidenceContext,
) StaticEvidenceReport {
	openEndRune := openTagEndRunes(ridx.Runes(), openStartRune)
	parsed := parseJSXOpenTagDetailed(ridx.SliceRunes(openStartRune, openEndRune))

	startLine, startCol := ridx.LineColAtRune(openStartRune)
	endLine, endCol := ridx.LineColAtRune(openEndRune)
	loc := StaticEvidenceLoc{File: NormalizeRelPath(filePath), StartLine: startLine, StartCol: startCol, EndLine: endLine, EndCol: endCol}

	tag := parsed.tag
	named := parsed.named
	spread := parsed.hasSpread
	custom := !b6LowerTagRE.MatchString(tag) && !b6FragmentRE.MatchString(tag)
	linked := tag == "a" || tag == "area"

	propStr := func(name string) (string, bool) {
		if v, ok := named[name]; ok && v.kind == jsxPropString {
			return v.strVal, true
		}
		return "", false
	}
	propBoolTrue := func(name string) bool {
		v, ok := named[name]
		return ok && v.kind == jsxPropBool && v.boolVal
	}
	hasProp := func(name string) bool {
		_, ok := named[name]
		return ok
	}

	hrefStr, hrefIsStr := propStr("href")
	typeStr, _ := propStr("type")
	inactive := (tag == "input" && typeStr == "hidden") || propBoolTrue("disabled")
	nativeInteractive := !inactive && (b6NativeTags[tag] ||
		(linked && hrefIsStr && hrefStr != "") ||
		propBoolTrue("contentEditable") ||
		((tag == "audio" || tag == "video") && propBoolTrue("controls")))

	var rolePtr *string
	roleStr := ""
	if rv, ok := named["role"]; ok {
		switch rv.kind {
		case jsxPropString:
			s := rv.strVal
			rolePtr, roleStr = &s, s
		case jsxPropBool:
			// Boolean shorthand role (not a valid interactive role string, not nil/undefined in JS)
			s := "true"
			if !rv.boolVal {
				s = "false"
			}
			rolePtr, roleStr = &s, s
		}
	}
	if rolePtr == nil && linked && (nativeInteractive || spread || hasProp("href")) {
		s := "link"
		rolePtr, roleStr = &s, s
	}

	var tabIndexPtr *int
	if rawTab, ok := propStr("tabIndex"); ok && b6TabIndexIntRE.MatchString(rawTab) {
		if n, err := strconv.Atoi(rawTab); err == nil {
			tabIndexPtr = &n
		}
	}
	focusablePtr := computeFocusablePtr(inactive, nativeInteractive, tabIndexPtr,
		hasProp("tabIndex"), linked && roleStr == "link" && !nativeInteractive, false)

	// onClick / onClickCapture resolution (static-evidence.mjs L23-L25, L38-L61)
	hasOnClick := hasProp("onClick") || hasProp("onClickCapture")
	onClickExpr := ""
	if v, ok := named["onClick"]; ok && v.hasExpr {
		onClickExpr = strings.TrimSpace(v.rawExpr)
	} else if v, ok := named["onClickCapture"]; ok && v.hasExpr {
		onClickExpr = strings.TrimSpace(v.rawExpr)
	}
	bodyText, isBlockBody, hasBody := resolveHandlerFunctionBody(onClickExpr, filePath, fileText, ctx)
	handlerKind, handlerResolved := handlerOutcome(hasBody, bodyText, isBlockBody, nil, hasOnClick || spread || custom)

	otherBinding := false
	for name := range named {
		if b6OtherBindingRE.MatchString(name) {
			otherBinding = true
			break
		}
	}

	// bubbling_container 5-condition check (static-evidence.mjs L65-L76)
	bubbleContainer := false
	if !nativeInteractive && !b6InteractiveRoles[roleStr] && !custom && hasOnClick && !parsed.selfClosing {
		_, elemEnd, selfClosed, _ := ElementBounds(fileText, openStartRune, lexed)
		if !selfClosed && elemEnd > openEndRune &&
			hasInteractiveDescendant(DialectJSX, ridx, lexed, openEndRune, elemEnd) {
			bubbleContainer = true
		}
	}

	return finalizeStaticEvidence(staticEvidenceFacts{
		tag: tag, nativeInteractive: nativeInteractive, inactive: inactive,
		rolePtr: rolePtr, roleStr: roleStr, focusablePtr: focusablePtr, tabIndexPtr: tabIndexPtr,
		hasOnClick: hasOnClick, handlerResolved: handlerResolved, handlerKind: handlerKind,
		otherBinding: otherBinding, bubbleContainer: bubbleContainer,
		customOrUnknownComp: custom, hasSpread: spread, hasRoleAttr: hasProp("role"),
	}, loc)
}

// BuildRuntimeVerifyQueue collects every control's EvidenceID that requires runtime verification
// (StaticStatus == "unknown" || NeedsRuntimeVerify == true) in deterministic order without duplicates.
func BuildRuntimeVerifyQueue(controls []evidence.ControlEvidenceV3) []string {
	queue := make([]string, 0)
	seen := make(map[string]bool)
	for _, c := range controls {
		if c.ThreeEvidence.StaticStatus == evidence.StaticStatusUnknown || c.ThreeEvidence.NeedsRuntimeVerify {
			id := strings.TrimSpace(c.EvidenceID)
			if id != "" && !seen[id] {
				seen[id] = true
				queue = append(queue, id)
			}
		}
	}
	return queue
}

// BuildControlEvidenceV3 converts a DraftControl + StaticEvidenceReport + optional PenetrationLocator
// into a Stage 1 frozen evidence.ControlEvidenceV3.
func BuildControlEvidenceV3(
	ctrl DraftControl,
	report StaticEvidenceReport,
	locator *evidence.PenetrationLocator,
) evidence.ControlEvidenceV3 {
	payload := fmt.Sprintf("%s\x00%d\x00%d\x00%s\x00%s\x00%s",
		NormalizeRelPath(ctrl.File), ctrl.Line, ctrl.SourceOffset, ctrl.Tag, ctrl.Kind, ctrl.Name)
	sum := sha256.Sum256([]byte(payload))
	evID := "ctrl:" + hex.EncodeToString(sum[:8])

	loc := evidence.PenetrationLocator{
		CallSite: &evidence.SourceLocation{
			FilePath: NormalizeRelPath(ctrl.File),
			Line:     ctrl.Line,
			Column:   ctrl.Column,
			EndLine:  ctrl.EndLine,
		},
		LocatorType: evidence.LocatorTypeRoleName,
	}
	if locator != nil {
		loc = *locator
	}

	lineRange := [2]int{ctrl.Line, ctrl.EndLine}
	if lineRange[1] < lineRange[0] {
		lineRange[1] = lineRange[0]
	}

	status := "verified_positive"
	if report.ThreeEvidence.StaticStatus == evidence.StaticStatusUnknown {
		status = "gap_present"
	}
	contentSum := sha256.Sum256([]byte(ctrl.Anchor))

	return evidence.ControlEvidenceV3{
		ControlEvidence: evidence.ControlEvidence{
			EvidenceID:  evID,
			Tag:         ctrl.Tag,
			RawSnippet:  ctrl.Anchor,
			SourceLoc:   fmt.Sprintf("%s:%d", NormalizeRelPath(ctrl.File), ctrl.Line),
			LineRange:   lineRange,
			StaticText:  ctrl.Name,
			StaticAttrs: ctrl.Attributes,
			Status:      status,
			ContentHash: hex.EncodeToString(contentSum[:8]),
		},
		ThreeEvidence: report.ThreeEvidence,
		Locator:       loc,
	}
}

// AssembleEvidenceIndexV3 builds and contract-validates an EvidenceIndexV3 from static controls,
// automatically populating RuntimeVerifyQueue and calling ValidateContract().
func AssembleEvidenceIndexV3(
	appID string,
	appName string,
	generatedAt string,
	sourceTreeHash string,
	ledger evidence.ConservationLedger,
	identity evidence.ProjectIdentity,
	routes []evidence.RouteEvidence,
	controls []evidence.ControlEvidenceV3,
) (*evidence.EvidenceIndexV3, error) {
	if routes == nil {
		routes = make([]evidence.RouteEvidence, 0)
	}
	if controls == nil {
		controls = make([]evidence.ControlEvidenceV3, 0)
	}
	idx := &evidence.EvidenceIndexV3{
		VersionContentLock: evidence.NewVersionContentLock(evidence.SchemaVersionV3, sourceTreeHash),
		AppID:              appID,
		AppName:            appName,
		GeneratedAt:        generatedAt,
		ConservationLedger: ledger,
		ProjectIdentity:    identity,
		Routes:             routes,
		Controls:           controls,
		RuntimeVerifyQueue: BuildRuntimeVerifyQueue(controls),
	}
	if err := idx.ValidateContract(); err != nil {
		return nil, err
	}
	return idx, nil
}

type tagTokenizeMode int

const (
	tagModeJSX tagTokenizeMode = iota
	tagModeTemplate
)

type openTagAttrKind int

const (
	attrShorthand openTagAttrKind = iota
	attrString
	attrBraced
	attrDangling
)

type openTagAttr struct {
	name string
	val  string
	kind openTagAttrKind
}

type tokenizedOpenTag struct {
	tag         string
	selfClosing bool
	hasSpread   bool
	attrs       []openTagAttr
}

// tokenizeOpenTag is the shared open-tag tokenizer for JSX and non-JSX templates.
// JSX mode adds TS generic skipping, comments, and identifier-only attribute names;
// template mode adds HTML void-tag self-closing and braced shorthand attributes.
func tokenizeOpenTag(openTag string, mode tagTokenizeMode) tokenizedOpenTag {
	var res tokenizedOpenTag
	runes := []rune(openTag)
	n := len(runes)
	if n == 0 || runes[0] != '<' {
		return res
	}
	i := 1
	skipSpace := func(pos, limit int) int {
		for pos < limit && unicode.IsSpace(runes[pos]) {
			pos++
		}
		return pos
	}
	trimEnd := func(end int) int {
		for end > i && unicode.IsSpace(runes[end-1]) {
			end--
		}
		return end
	}
	i = skipSpace(1, n)
	if i < n && runes[i] == '/' {
		return res
	}
	tagStart := i
	if mode == tagModeJSX {
		for i < n && isTagNameRune(runes[i]) {
			i++
		}
	} else {
		for i < n && !unicode.IsSpace(runes[i]) && runes[i] != '>' && runes[i] != '/' {
			i++
		}
	}
	res.tag = string(runes[tagStart:i])

	end := trimEnd(n)
	if end > i && runes[end-1] == '>' {
		end = trimEnd(end - 1)
		if end > i && runes[end-1] == '/' {
			res.selfClosing = true
			end--
		}
	}
	if mode == tagModeTemplate && HTMLVoidTags[strings.ToLower(res.tag)] {
		res.selfClosing = true
	}

	if mode == tagModeJSX {
		for { // Skip TS generic type arguments on JSX tag: `<Select<Option> ...>`
			j := skipSpace(i, end)
			if j >= end || runes[j] != '<' {
				break
			}
			depth, k := 0, j
			for k < end {
				if runes[k] == '<' {
					depth++
				} else if runes[k] == '>' && !(k > 0 && runes[k-1] == '=') {
					depth--
					if depth == 0 {
						k++
						break
					}
				}
				k++
			}
			i = k
		}
	}

	for i < end {
		if unicode.IsSpace(runes[i]) {
			i++
			continue
		}
		if mode == tagModeJSX {
			if runes[i] == '/' && i+1 < end && runes[i+1] == '/' {
				for i < end && runes[i] != '\n' {
					i++
				}
				continue
			}
			if runes[i] == '/' && i+1 < end && runes[i+1] == '*' {
				i += 2
				for i+1 < end && !(runes[i] == '*' && runes[i+1] == '/') {
					i++
				}
				if i+1 < end {
					i += 2
				}
				continue
			}
		}

		// Braced spread or shorthand `{...props}` / `{onclick}`
		if runes[i] == '{' {
			closePos := matchDelimitersRunes(runes, i)
			innerEnd := closePos - 1
			if innerEnd > end {
				innerEnd = end
			}
			if mode == tagModeJSX {
				if innerEnd < i+1 {
					innerEnd = i + 1
				}
				if strings.HasPrefix(strings.TrimSpace(string(runes[i+1:innerEnd])), "...") {
					res.hasSpread = true
				}
			} else if innerEnd > i+1 {
				inner := strings.TrimSpace(string(runes[i+1 : innerEnd]))
				if strings.HasPrefix(inner, "...") {
					res.hasSpread = true
				} else if b6SimpleIdentRE.MatchString(inner) {
					res.attrs = append(res.attrs, openTagAttr{name: inner, val: inner, kind: attrBraced})
				}
			}
			if closePos > i {
				i = closePos
			} else {
				i++
			}
			continue
		}

		nameStart := i
		if mode == tagModeJSX {
			if !isIdentStartRune(runes[i]) && runes[i] != ':' {
				i++
				continue
			}
			for i < end && (isTagNameRune(runes[i]) || runes[i] == '-') {
				i++
			}
		} else {
			for i < end && !unicode.IsSpace(runes[i]) && runes[i] != '=' && runes[i] != '>' && runes[i] != '/' {
				i++
			}
			if i == nameStart {
				i++
				continue
			}
		}
		attrName := string(runes[nameStart:i])

		j := skipSpace(i, end)
		if j >= end || runes[j] != '=' {
			// Boolean shorthand attribute (e.g. `disabled`, `controls`, `contentEditable`)
			res.attrs = append(res.attrs, openTagAttr{name: attrName, kind: attrShorthand})
			i = j
			continue
		}
		i = skipSpace(j+1, end)
		if i >= end {
			res.attrs = append(res.attrs, openTagAttr{name: attrName, kind: attrDangling})
			break
		}

		switch ch := runes[i]; ch {
		case '"', '\'':
			valStart := i + 1
			for i++; i < end && runes[i] != ch; {
				if runes[i] == '\\' && i+1 < end {
					i += 2
					continue
				}
				i++
			}
			val := string(runes[valStart:minInt(i, end)])
			if i < end && runes[i] == ch {
				i++
			}
			res.attrs = append(res.attrs, openTagAttr{name: attrName, val: val, kind: attrString})
		case '{':
			closePos := matchDelimitersRunes(runes, i)
			innerEnd := closePos - 1
			if innerEnd < i+1 {
				innerEnd = i + 1
			}
			if innerEnd > end {
				innerEnd = end
			}
			res.attrs = append(res.attrs, openTagAttr{name: attrName, val: strings.TrimSpace(string(runes[i+1 : innerEnd])), kind: attrBraced})
			if closePos > i {
				i = closePos
			} else {
				i++
			}
		default:
			// Bare unquoted value (rare in HTML/Vue templates)
			valStart := i
			for i < end && !unicode.IsSpace(runes[i]) && (mode == tagModeJSX || runes[i] != '>') {
				i++
			}
			res.attrs = append(res.attrs, openTagAttr{name: attrName, val: string(runes[valStart:i]), kind: attrString})
		}
	}

	return res
}

// parseJSXOpenTagDetailed parses a JSX opening or self-closing tag string into tag name,
// selfClosing flag, spread presence, and named attributes with typed literal/expression values.
func parseJSXOpenTagDetailed(openTag string) parsedJSXOpenTag {
	res := parsedJSXOpenTag{
		named: make(map[string]jsxPropVal),
	}
	tok := tokenizeOpenTag(openTag, tagModeJSX)
	res.tag = tok.tag
	res.selfClosing = tok.selfClosing
	res.hasSpread = tok.hasSpread
	for _, attr := range tok.attrs {
		switch attr.kind {
		case attrShorthand:
			res.named[attr.name] = jsxPropVal{kind: jsxPropBool, boolVal: true}
		case attrString:
			res.named[attr.name] = jsxPropVal{kind: jsxPropString, strVal: attr.val}
		case attrBraced:
			res.named[attr.name] = classifyJSXBraceExpr(attr.val)
		case attrDangling:
			res.named[attr.name] = jsxPropVal{kind: jsxPropDynamic}
		}
	}
	return res
}

// classifyJSXBraceExpr mirrors static-evidence.mjs propValue(name) on a JSX expression `{expr}`.
func classifyJSXBraceExpr(rawExpr string) jsxPropVal {
	expr := strings.TrimSpace(stripOuterComments(rawExpr))
	pv := jsxPropVal{
		kind:    jsxPropDynamic,
		rawExpr: expr,
		hasExpr: expr != "",
	}
	if expr == "" {
		return pv
	}
	if expr == "true" {
		pv.kind = jsxPropBool
		pv.boolVal = true
		return pv
	}
	if expr == "false" {
		pv.kind = jsxPropBool
		pv.boolVal = false
		return pv
	}
	if s, ok := unquoteJSStringLiteral(expr); ok {
		pv.kind = jsxPropString
		pv.strVal = s
		return pv
	}
	// TS NumericLiteral is unsigned (e.g. `0`, `1`; `-1` is PrefixUnaryExpression -> undefined in static-evidence.mjs)
	if b6UnsignedNumRE.MatchString(expr) {
		pv.kind = jsxPropString
		pv.strVal = expr
		return pv
	}
	return pv
}

func unquoteJSStringLiteral(s string) (string, bool) {
	if len(s) < 2 {
		return "", false
	}
	q := s[0]
	if (q != '"' && q != '\'') || s[len(s)-1] != q {
		return "", false
	}
	// Ensure no unescaped matching quote before the end
	for i := 1; i < len(s)-1; i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == q {
			return "", false
		}
	}
	return s[1 : len(s)-1], true
}

// hasInteractiveDescendant checks whether any descendant element inside (openEndRune, elemEndRune)
// is interactive for the given dialect. JSX uses the lexer tag stream; templates scan markup.
func hasInteractiveDescendant(dialect TemplateDialect, ridx *RuneIndex, lexed *Lexed, openEndRune, elemEndRune int) bool {
	runes := ridx.Runes()
	if elemEndRune > len(runes) {
		elemEndRune = len(runes)
	}
	if dialect == DialectJSX {
		for _, tok := range iterTagsRunes(runes[:elemEndRune], openEndRune, lexed) {
			if tok.Kind != "open" || tok.Start < openEndRune || tok.Start >= elemEndRune {
				continue
			}
			if b6NativeTags[tok.Tag] || tok.Tag == "a" || tok.Tag == "area" {
				return true
			}
			childParsed := parseJSXOpenTagDetailed(ridx.SliceRunes(tok.Start, tok.End))
			if _, ok := childParsed.named["onClick"]; ok {
				return true
			}
			if rv, ok := childParsed.named["role"]; ok && rv.kind == jsxPropString && b6InteractiveRoles[rv.strVal] {
				return true
			}
		}
		return false
	}
	for pos := openEndRune; pos < elemEndRune; {
		// Skip HTML comments <!-- ... -->
		if runes[pos] == '<' && pos+3 < elemEndRune && runes[pos+1] == '!' && runes[pos+2] == '-' && runes[pos+3] == '-' {
			j := pos + 4
			for j+2 < elemEndRune && !(runes[j] == '-' && runes[j+1] == '-' && runes[j+2] == '>') {
				j++
			}
			if j+2 >= elemEndRune {
				break
			}
			pos = j + 3
			continue
		}
		if runes[pos] != '<' || pos+1 >= elemEndRune || !isIdentStartRune(runes[pos+1]) {
			pos++
			continue
		}
		gt := -1
		if dialect == DialectVue {
			gt = vueOpenTagEndRunes(runes, pos)
		} else if _, g, _ := MarkupOpenTagRunes(runes, pos); g > pos {
			gt = g
		}
		if gt < 0 || gt >= elemEndRune {
			break
		}
		childParsed := parseTemplateOpenTag(string(runes[pos:gt+1]), dialect)
		childTier, _ := classifyTemplateTag(childParsed.tag)
		childLowTag := strings.ToLower(childParsed.tag)
		childInactive := (childLowTag == "input" && childParsed.typeLiteral == "hidden") || childParsed.disabledLiteral
		if !childInactive && (childTier == tierNative || childTier == tierA ||
			(childTier == tierAnchor && (childParsed.hrefLiteral != "" || childParsed.hasToAttr)) ||
			(childParsed.hasRoleAttr && childParsed.roleLiteral != nil && b6InteractiveRoles[*childParsed.roleLiteral]) ||
			(childParsed.hasClickBinding && !childParsed.clickStopMod)) {
			return true
		}
		pos = gt + 1
	}
	return false
}

// resolveHandlerFunctionBody resolves an onClick expression (inline arrow/function or identifier
// declared in current or imported file) to its function body, mirroring static-evidence.mjs L38-L47.
func resolveHandlerFunctionBody(
	expr, filePath, fileText string,
	ctx *StaticEvidenceContext,
) (body string, isBlock bool, ok bool) {
	expr = strings.TrimSpace(stripOuterComments(expr))
	if expr == "" {
		return "", false, false
	}

	// Inline function / arrow expression
	if b, blk, found := extractInlineFunctionBody(expr); found {
		return b, blk, true
	}

	// Identifier referencing a function declaration or function-valued variable
	if b6SimpleIdentRE.MatchString(expr) {
		visited := make(map[string]bool)
		return resolveIdentFunctionBody(expr, filePath, fileText, ctx, visited, 0)
	}

	return "", false, false
}

func resolveIdentFunctionBody(
	name, filePath, fileText string,
	ctx *StaticEvidenceContext,
	visited map[string]bool,
	depth int,
) (string, bool, bool) {
	if name == "" || depth > MaxResolveDepth {
		return "", false, false
	}
	norm := NormalizeRelPath(filePath)
	visitKey := norm + "\x00" + name
	if visited[visitKey] {
		return "", false, false
	}
	visited[visitKey] = true

	// Search in current fileText
	if b, blk, found := findFunctionLikeDeclInText(fileText, name); found {
		return b, blk, true
	}

	// Follow imports if context is available
	if ctx == nil || ctx.Root == "" {
		return "", false, false
	}
	targetFile := ""
	importedName := name
	if ctx.ImportIndex != nil && ctx.ImportIndex[norm] != nil {
		targetFile = ctx.ImportIndex[norm][name]
	}
	if targetFile == "" && ctx.ASTIndex != nil {
		if fi := ctx.ASTIndex[norm]; fi != nil {
			for _, imp := range fi.Imports {
				if imp.Local == name && !imp.IsType {
					if imp.Imported != "" && imp.Imported != "*" && imp.Imported != "default" {
						importedName = imp.Imported
					}
					if resolved := ResolveSpecifier(imp.Module, norm, ctx.KnownFiles, ctx.Aliases); resolved != "" {
						targetFile = resolved
					}
					break
				}
			}
		}
	}
	if targetFile == "" {
		return "", false, false
	}
	targetText := ""
	if ctx.FilesText != nil {
		targetText = ctx.FilesText[targetFile]
	}
	if targetText == "" {
		if raw, err := os.ReadFile(filepath.Join(ctx.Root, filepath.FromSlash(targetFile))); err == nil {
			targetText = NormalizeText(raw)
			if ctx.FilesText != nil {
				ctx.FilesText[targetFile] = targetText
			}
		}
	}
	if targetText == "" {
		return "", false, false
	}
	return resolveIdentFunctionBody(importedName, targetFile, targetText, ctx, visited, depth+1)
}

type declLookupMode int

const (
	declLookupFile declLookupMode = iota
	declLookupObject
)

// findFunctionLikeDeclInText finds `function name(...) { ... }` or `const/let/var name = <arrow/function>`
// in fileText. Deliberately returns false for non-function initializers like `useCallback(...)`
// so behavior matches static-evidence.mjs (`ts.isFunctionLike(handler)`).
func findFunctionLikeDeclInText(text, name string) (string, bool, bool) {
	return findDeclInText(text, name, declLookupFile)
}

func braceBlockBody(runes []rune, braceRune int) (string, bool, bool) {
	if closePos := matchDelimitersRunes(runes, braceRune); closePos > braceRune+1 {
		return string(runes[braceRune+1 : closePos-1]), true, true
	}
	return "", true, true
}

func extractParenBody(runes []rune, parenRune int) (string, bool, bool) {
	k := matchDelimitersRunes(runes, parenRune)
	for k < len(runes) && runes[k] != '{' && runes[k] != ';' && runes[k] != '\n' {
		k++
	}
	if k < len(runes) && runes[k] == '{' {
		return braceBlockBody(runes, k)
	}
	return "", false, false
}

// findDeclInText locates a named function-like declaration. declLookupObject restricts matches to
// top-level shorthand/property methods inside an object-literal body (Vue Options API `methods: {}`).
func findDeclInText(text, name string, mode declLookupMode) (string, bool, bool) {
	if mode == declLookupObject {
		ridx := NewRuneIndex(text)
		runes := ridx.Runes()
		for _, loc := range nonJSXMethodDeclRE.FindAllStringSubmatchIndex(text, -1) {
			if text[loc[2]:loc[3]] != name || braceDepthAtRune(runes, ridx.ByteToRune(loc[2])) != 0 {
				continue
			}
			if b, blk, ok := extractParenBody(runes, ridx.ByteToRune(loc[1]-1)); ok {
				return b, blk, true
			}
		}
		for _, loc := range nonJSXMethodPropFnRE.FindAllStringSubmatchIndex(text, -1) {
			if text[loc[2]:loc[3]] != name || braceDepthAtRune(runes, ridx.ByteToRune(loc[2])) != 0 {
				continue
			}
			if b, blk, ok := extractInlineFunctionBody(strings.TrimSpace(text[loc[1]:])); ok {
				return b, blk, true
			}
		}
		return "", false, false
	}

	for _, loc := range b6FuncDeclRE.FindAllStringSubmatchIndex(text, -1) {
		if text[loc[2]:loc[3]] != name {
			continue
		}
		parenIdx := loc[1] - 1
		if parenIdx < 0 || parenIdx >= len(text) || text[parenIdx] != '(' {
			continue
		}
		runes := []rune(text)
		ridx := NewRuneIndex(text)
		if b, blk, ok := extractParenBody(runes, ridx.ByteToRune(parenIdx)); ok {
			return b, blk, true
		}
	}
	for _, loc := range b6VarDeclRE.FindAllStringSubmatchIndex(text, -1) {
		if text[loc[2]:loc[3]] != name {
			continue
		}
		if b, blk, ok := extractInlineFunctionBody(strings.TrimSpace(text[loc[1]:])); ok {
			return b, blk, true
		}
	}
	return "", false, false
}

// extractInlineFunctionBody extracts the body of an arrow function or function expression
// at the start of expr. Returns (bodyInner, isBlock, ok).
func extractInlineFunctionBody(expr string) (string, bool, bool) {
	s := strings.TrimSpace(stripOuterComments(expr))
	if s == "" {
		return "", false, false
	}
	// Strip outer parens only if the entire expr is wrapped, e.g. `(() => {})`
	// Skip `async` prefix
	work := s
	if strings.HasPrefix(work, "async") && len(work) > 5 && (unicode.IsSpace(rune(work[5])) || work[5] == '(') {
		work = strings.TrimSpace(work[5:])
	}

	runes := []rune(work)
	n := len(runes)
	if n == 0 {
		return "", false, false
	}

	// Case A: `function [name](...) { ... }`
	if strings.HasPrefix(work, "function") && (len(work) == 8 || !isIdentContinueRune(runes[8])) {
		i := 8
		for i < n && runes[i] != '(' {
			if runes[i] == '{' || runes[i] == ';' {
				return "", false, false
			}
			i++
		}
		if i >= n {
			return "", false, false
		}
		afterParen := matchDelimitersRunes(runes, i)
		k := afterParen
		for k < n && runes[k] != '{' {
			k++
		}
		if k < n && runes[k] == '{' {
			return braceBlockBody(runes, k)
		}
		return "", false, false
	}

	// Case B: Arrow function `(...) => ...` or `<T>(...) => ...` or `ident => ...`
	arrowPos := -1
	switch {
	case runes[0] == '(':
		afterParen := matchDelimitersRunes(runes, 0)
		arrowPos = findArrowAfterParams(runes, afterParen)
	case runes[0] == '<':
		// Generic arrow `<T>(...) => ...`
		depth := 0
		k := 0
		for k < n {
			if runes[k] == '<' {
				depth++
			} else if runes[k] == '>' {
				depth--
				if depth == 0 {
					k++
					break
				}
			}
			k++
		}
		for k < n && unicode.IsSpace(runes[k]) {
			k++
		}
		if k < n && runes[k] == '(' {
			afterParen := matchDelimitersRunes(runes, k)
			arrowPos = findArrowAfterParams(runes, afterParen)
		}
	case isIdentStartRune(runes[0]):
		k := 1
		for k < n && isIdentContinueRune(runes[k]) {
			k++
		}
		for k < n && unicode.IsSpace(runes[k]) {
			k++
		}
		if k+1 < n && runes[k] == '=' && runes[k+1] == '>' {
			arrowPos = k
		}
	}

	if arrowPos < 0 {
		return "", false, false
	}

	k := arrowPos + 2
	for k < n && unicode.IsSpace(runes[k]) {
		k++
	}
	if k >= n {
		return "", false, false
	}
	if runes[k] == '{' {
		return braceBlockBody(runes, k)
	}

	// Concise arrow expression body: read until top-level `;` or `,` or newline end of statement
	bodyEnd := scanConciseExprEnd(runes, k)
	return strings.TrimSpace(string(runes[k:bodyEnd])), false, true
}

func findArrowAfterParams(runes []rune, start int) int {
	n := len(runes)
	i := start
	for i < n && unicode.IsSpace(runes[i]) {
		i++
	}
	if i+1 < n && runes[i] == '=' && runes[i+1] == '>' {
		return i
	}
	// Optional TypeScript return type `: ReturnType =>`
	if i < n && runes[i] == ':' {
		i++
		depth := 0
		for i < n {
			ch := runes[i]
			if ch == '(' || ch == '[' || ch == '{' || ch == '<' {
				depth++
			} else if ch == ')' || ch == ']' || ch == '}' || ch == '>' {
				if ch == '>' && i > 0 && runes[i-1] == '=' && depth == 0 {
					return i - 1
				}
				if depth > 0 {
					depth--
				}
			} else if ch == '=' && i+1 < n && runes[i+1] == '>' && depth == 0 {
				return i
			} else if ch == ';' && depth == 0 {
				return -1
			}
			i++
		}
	}
	return -1
}

func scanConciseExprEnd(runes []rune, start int) int {
	n := len(runes)
	depth := 0
	var quote rune
	i := start
	for i < n {
		ch := runes[i]
		if quote != 0 {
			if ch == '\\' {
				i += 2
				continue
			}
			if ch == quote {
				quote = 0
			}
			i++
			continue
		}
		if (ch == '"' || ch == '\'' || ch == '`') && QuoteStartsString(runes, i) {
			quote = ch
			i++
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
			if i+1 < n {
				i += 2
			}
			continue
		}
		if ch == '(' || ch == '[' || ch == '{' {
			depth++
		} else if ch == ')' || ch == ']' || ch == '}' {
			if depth == 0 {
				return i
			}
			depth--
		} else if depth == 0 && (ch == ';' || ch == '\n') {
			return i
		}
		i++
	}
	return n
}

// classifyHandlerBody mirrors static-evidence.mjs L46-L60 exactly; extraNoopSet adds
// dialect-specific noop statements (nil for JSX, nonJSXTemplateNoopSet for templates).
func classifyHandlerBody(body string, isBlock bool, extraNoopSet map[string]bool) string {
	var exprs []string
	if isBlock {
		exprs = splitBlockStatements(body)
	} else {
		trimmed := strings.TrimSpace(stripOuterComments(body))
		if trimmed != "" {
			exprs = []string{trimmed}
		}
	}
	isNoop := func(e string) bool {
		if isNoopExpr(e) {
			return true
		}
		if extraNoopSet == nil {
			return false
		}
		norm := strings.ToLower(strings.Join(strings.Fields(strings.TrimSuffix(strings.TrimSpace(e), ";")), " "))
		return extraNoopSet[norm]
	}

	allMatch := func(fn func(string) bool) bool {
		for _, e := range exprs {
			if !fn(e) {
				return false
			}
		}
		return true
	}
	if allMatch(isNoop) {
		return "noop"
	}
	if allMatch(func(e string) bool { return isLogExpr(e) || isNoop(e) }) {
		return "log"
	}
	if len(exprs) == 1 && isSimpleIdentCallExpr(exprs[0]) {
		return "unknown"
	}
	return "business"
}

func splitBlockStatements(body string) []string {
	runes := []rune(body)
	n := len(runes)
	var stmts []string
	depth := 0
	var quote rune
	start := 0

	flush := func(end int) {
		seg := strings.TrimSpace(stripOuterComments(string(runes[start:end])))
		if seg != "" {
			stmts = append(stmts, seg)
		}
	}

	i := 0
	for i < n {
		ch := runes[i]
		if quote != 0 {
			if ch == '\\' {
				i += 2
				continue
			}
			if ch == quote {
				quote = 0
			}
			i++
			continue
		}
		if (ch == '"' || ch == '\'' || ch == '`') && QuoteStartsString(runes, i) {
			quote = ch
			i++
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
			if i+1 < n {
				i += 2
			}
			continue
		}
		if ch == '(' || ch == '[' || ch == '{' {
			depth++
		} else if ch == ')' || ch == ']' || ch == '}' {
			if depth > 0 {
				depth--
			}
		} else if depth == 0 && (ch == ';' || ch == '\n') {
			// Split on ';' or newline when the current fragment looks complete
			if ch == ';' {
				flush(i)
				start = i + 1
			} else {
				seg := strings.TrimSpace(stripOuterComments(string(runes[start:i])))
				if seg != "" && !endsWithContinuationToken(seg) {
					nextNonSpace := nextNonSpaceRune(runes, i+1)
					if nextNonSpace != '.' && nextNonSpace != '?' && nextNonSpace != ':' && nextNonSpace != '+' && nextNonSpace != '&' && nextNonSpace != '|' {
						stmts = append(stmts, seg)
						start = i + 1
					}
				}
			}
		}
		i++
	}
	if start < n {
		flush(n)
	}
	return stmts
}

func endsWithContinuationToken(s string) bool {
	if s == "" {
		return false
	}
	last := s[len(s)-1]
	switch last {
	case '=', ',', '+', '-', '*', '/', '&', '|', '?', ':', '.', '(':
		return true
	}
	return strings.HasSuffix(s, "=>") || strings.HasSuffix(s, "return")
}

func nextNonSpaceRune(runes []rune, start int) rune {
	for i := start; i < len(runes); i++ {
		if !unicode.IsSpace(runes[i]) {
			return runes[i]
		}
	}
	return 0
}

func isNoopExpr(expr string) bool {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ";"))
	if s == "" || s == ";" || s == "return" || s == "null" || s == "true" || s == "false" {
		return true
	}
	if b6SimpleIdentRE.MatchString(s) {
		return true
	}
	if _, ok := unquoteJSStringLiteral(s); ok {
		return true
	}
	if b6UnsignedNumRE.MatchString(s) {
		return true
	}
	return false
}

func isLogExpr(expr string) bool {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ";"))
	loc := b6ConsoleLogRE.FindStringIndex(s)
	if loc == nil {
		return false
	}
	parenByte := loc[1] - 1
	runes := []rune(s)
	ridx := NewRuneIndex(s)
	endRune := matchDelimitersRunes(runes, ridx.ByteToRune(parenByte))
	return endRune == len(runes)
}

func isSimpleIdentCallExpr(expr string) bool {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(expr), ";"))
	runes := []rune(s)
	n := len(runes)
	if n == 0 || !isIdentStartRune(runes[0]) {
		return false
	}
	i := 1
	for i < n && isIdentContinueRune(runes[i]) {
		i++
	}
	name := string(runes[:i])
	if name == "return" || name == "if" || name == "for" || name == "while" || name == "switch" || name == "throw" || name == "new" || name == "typeof" || name == "void" || name == "await" {
		return false
	}
	for i < n && unicode.IsSpace(runes[i]) {
		i++
	}
	if i >= n || runes[i] != '(' {
		return false
	}
	endRune := matchDelimitersRunes(runes, i)
	return endRune == n
}

func isIdentContinueRune(r rune) bool {
	return isIdentStartRune(r) || (r >= '0' && r <= '9')
}

func stripOuterComments(s string) string {
	for {
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "//") {
			if nl := strings.IndexByte(s, '\n'); nl >= 0 {
				s = s[nl+1:]
				continue
			}
			return ""
		}
		if strings.HasPrefix(s, "/*") {
			if end := strings.Index(s[2:], "*/"); end >= 0 {
				s = s[2+end+2:]
				continue
			}
			return ""
		}
		break
	}
	return strings.TrimSpace(s)
}

// SortedStaticEvidenceKeys returns deterministic sorted keys for reporting.
func SortedStaticEvidenceKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
