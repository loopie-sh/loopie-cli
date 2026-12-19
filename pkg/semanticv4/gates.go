package semanticv4

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/exitcode"
)

const (
	// PurposeLocationMaxRatio is the H4 anti-paraphrase threshold for mechanical location suffixes.
	PurposeLocationMaxRatio = 0.20
	// PurposeNormalizedMinRatio is the H4 anti-paraphrase threshold for post-strip uniqueness,
	// aligned with D1MinUniqueRatio so H4 and D1 never disagree on the same sample.
	PurposeNormalizedMinRatio = D1MinUniqueRatio
	// H6DowngradeAnchorMinRatio is the minimum runtime probe anchor ratio allowing H6 grade B/C downgrade.
	H6DowngradeAnchorMinRatio = 0.80
)

var (
	// H1 fake-route detection patterns.
	h1SourceExtRE = regexp.MustCompile(`(?i)\.(?:tsx|jsx|vue|svelte|astro|ts|js|mjs|cjs|mts|cts)$`)
	h1PascalSegRE = regexp.MustCompile(`^[A-Z][a-zA-Z0-9]*[a-z][a-zA-Z0-9]*$`)

	// H4 anti-paraphrase location suffix patterns (stripped up to 3 times).
	h4LocationSuffixPatterns = []*regexp.Regexp{
		d1LocationSuffixRE,
		regexp.MustCompile(`(?i)\([^()]{0,60}line\s*:?\s*\d+[^()]{0,30}\)\s*\.?\s*$`),
		regexp.MustCompile(`(?i)\(\s*(?:located\s+in|see|in\s+file|source\s+at)\b[^()]{0,60}(?:component|file|module|directory|section)[^()]{0,20}\)\s*\.?\s*$`),
		regexp.MustCompile(`(?i)\(\s*(?:line|ln)\s*:?\s*\d+\s*\)\s*$`),
	}

	// H5 verbatim quote capture.
	h5QuotePattern = regexp.MustCompile(`"([^"]*)"`)

	// H6 container merge detection (Go hard gate per cli_contract_v4_and_lab.md §2.6).
	h6OpenTagRE        = regexp.MustCompile(`(?i)<\s*([a-zA-Z][a-zA-Z0-9:_-]*)`)
	h6ClickableChildRE = regexp.MustCompile(`(?i)<(?:a|button|summary)(?:[\s/>])|\brole\s*=\s*["'](?:button|link|menuitem)["']`)

	h6StandardInteractiveHosts = map[string]bool{
		"button": true, "a": true, "input": true, "select": true,
		"textarea": true, "summary": true, "form": true, "label": true,
	}

	h6ExclusionReasonCodes = map[string]bool{
		"delegated":           true,
		"out_of_scope":        true,
		"text_false_positive": true,
		"non_interactive":     true,
	}

	h6ContainerTags = map[string]bool{
		"div": true, "section": true, "nav": true, "ul": true, "ol": true,
		"menu": true, "dropdown": true, "select": true, "combobox": true,
		"dialog": true, "modal": true, "popover": true, "header": true,
		"footer": true, "aside": true, "main": true, "form": true,
		"toolbar": true, "menubar": true, "listbox": true, "tablist": true,
	}
)

// SourceEvidenceRef describes a source evidence citation verified by H1.
type SourceEvidenceRef struct {
	EvidenceID   string `json:"evidence_id,omitempty"`
	ControlRef   string `json:"control_ref,omitempty"`
	Path         string `json:"path"`
	SHA256       string `json:"sha256,omitempty"`
	StartLine    int    `json:"start_line"`
	EndLine      int    `json:"end_line"`
	Snippet      string `json:"snippet"`
	HasNodeRange bool   `json:"has_node_range,omitempty"`
	NodeOffset   int    `json:"node_offset,omitempty"`
	NodeEnd      int    `json:"node_end,omitempty"`
	HasByteRange bool   `json:"has_byte_range,omitempty"`
	StartOffset  int    `json:"start_offset,omitempty"`
	EndOffset    int    `json:"end_offset,omitempty"`
	Role         string `json:"role,omitempty"` // "support" cannot ground target controls
	Grounded     bool   `json:"grounded,omitempty"`
}

// ReadQueueFile is one file entry in the H2 read queue.
type ReadQueueFile struct {
	Path   string `json:"path"`
	Status string `json:"status"` // "read" or "excluded" (never "pending")
	Reason string `json:"reason,omitempty"`
}

// ReadQueuePage is one page entry in the H2 read queue.
type ReadQueuePage struct {
	PageID string `json:"page_id"`
	Status string `json:"status"` // "read" or "excluded" (never "pending")
	Reason string `json:"reason,omitempty"`
}

// ReadQueue holds H2 completeness tracking for discovered files and pages.
type ReadQueue struct {
	Files           []ReadQueueFile `json:"files"`
	Pages           []ReadQueuePage `json:"pages"`
	DiscoveredFiles []string        `json:"discovered_files,omitempty"`
	DiscoveredPages []string        `json:"discovered_pages,omitempty"`
}

// EventBindingRecord represents one event_binding candidate audited by H6.
type EventBindingRecord struct {
	CandidateID     string              `json:"candidate_id"`
	Path            string              `json:"path,omitempty"`
	SHA256          string              `json:"sha256,omitempty"`
	Line            int                 `json:"line,omitempty"`
	Offset          int                 `json:"offset,omitempty"`
	Match           string              `json:"match,omitempty"`
	HostTag         string              `json:"host_tag"`
	StructureAnchor string              `json:"structure_anchor,omitempty"`
	Disposition     string              `json:"disposition"` // "included", "merged", "excluded", "unresolved"
	ControlID       string              `json:"control_id,omitempty"`
	ReasonCode      string              `json:"reason_code,omitempty"`
	DelegatesTo     []string            `json:"delegates_to,omitempty"`
	ReviewedSources []SourceEvidenceRef `json:"reviewed_sources,omitempty"`
	ExactGrounding  bool                `json:"exact_grounding,omitempty"`
}

// RuntimeProbeSummary carries optional runtime listener coverage for H6 grade B/C downgrade.
type RuntimeProbeSummary struct {
	WithListener int `json:"with_listener"`
	Anchored     int `json:"anchored"`
}

// ControlGateMeta carries optional per-control metadata for H4/H6 checks.
type ControlGateMeta struct {
	PurposeStatus     string `json:"purpose_status,omitempty"`     // "declared" | "not_produced"
	RuntimeStatus     string `json:"runtime_status,omitempty"`     // must be "not_checked" at build time
	InitialVisibility string `json:"initial_visibility,omitempty"` // must be "unknown" at build time
	StructureAnchor   string `json:"structure_anchor,omitempty"`
	NodeSnippet       string `json:"node_snippet,omitempty"`
	SourcePath        string `json:"source_path,omitempty"`
	NodeOffset        int    `json:"node_offset,omitempty"`
	NodeEnd           int    `json:"node_end,omitempty"`
	HasNodeOffset     bool   `json:"has_node_offset,omitempty"`
}

// GateCheckInput configures the full H1-H7 + D1-D3 + conservation + version-lock gate engine.
type GateCheckInput struct {
	Document                *agentproto.SemanticV4Document
	ProjectRoot             string
	ExpectedSourceTreeHash  string
	Inventory               *InventoryResult
	InventoryComponentStems []string
	RouteDirs               []string
	EvidenceSources         []SourceEvidenceRef
	FileRouting             map[string]string
	FactsSHA256Expected     map[string]string
	FactsSHA256Actual       map[string]string
	ReadQueue               *ReadQueue
	TitleCorpus             []string
	DegasCtx                DegasContext
	EventBindings           []EventBindingRecord
	H6Grade                 string
	RuntimeProbe            *RuntimeProbeSummary
	ControlMeta             map[string]ControlGateMeta
	RuntimeVerifyQueue      []string
}

// GateCheckResult is the unified structured verdict returned by RunHardGates.
type GateCheckResult struct {
	Passed   bool                         `json:"passed"`
	ExitCode int                          `json:"exit_code"`
	Errors   []agentproto.ValidationError `json:"errors,omitempty"`
	Warnings []string                     `json:"warnings,omitempty"`
	Degas    DegasReport                  `json:"degas"`
	Stats    map[string]any               `json:"stats,omitempty"`
}

// gateErr appends one structured hard-gate validation error.
func gateErr(errs *[]agentproto.ValidationError, field, evidenceID string, code agentproto.HardGateCode, message string) {
	*errs = append(*errs, agentproto.ValidationError{
		Field: field, EvidenceID: evidenceID, Code: string(code), Message: message,
	})
}

// IsPathSandboxError reports whether err is or wraps a *PathSandboxError.
func IsPathSandboxError(err error) bool {
	if err == nil {
		return false
	}
	var pse *PathSandboxError
	return errors.As(err, &pse)
}

// RecommendExitCode maps a validation error slice (and optional path sandbox error)
// to the canonical CLI exit code in strict priority order:
// 11 (dict/version drift) -> 13 (write guard) -> 10 (conservation imbalance) -> 12 (hard gates) -> 0.
func RecommendExitCode(errs []agentproto.ValidationError, pathErr error) int {
	if IsPathSandboxError(pathErr) {
		return exitcode.WriteGuardBlocked
	}
	hasDictDrift := false
	hasConservation := false
	hasHardGate := false
	for _, e := range errs {
		switch agentproto.HardGateCode(e.Code) {
		case agentproto.GateDictVersionDrift:
			hasDictDrift = true
		case agentproto.GateConservationImbalance:
			hasConservation = true
		default:
			if strings.TrimSpace(e.Code) != "" {
				hasHardGate = true
			}
		}
	}
	if hasDictDrift {
		return exitcode.DictVersionDrift
	}
	if hasConservation {
		return exitcode.ConservationImbalance
	}
	if hasHardGate {
		return exitcode.HardGateBlocked
	}
	if pathErr != nil {
		return exitcode.ExitInvalidArgs
	}
	return exitcode.ExitSuccess
}

// RunHardGates executes the full v4 gate pipeline in canonical order:
// JSON/Schema & basic contract -> Version/Dict lock (11) -> Conservation (10) -> H1-H7 & D1-D3 (12).
func RunHardGates(in GateCheckInput) GateCheckResult {
	res := GateCheckResult{
		Stats: make(map[string]any),
	}

	if in.Document == nil {
		res.Errors = append(res.Errors, agentproto.ValidationError{
			Field:   "root",
			Code:    string(agentproto.GateH7SchemaContract),
			Message: "semantic v4 document cannot be nil",
		})
		res.ExitCode = exitcode.HardGateBlocked
		return res
	}

	// Stage 1: Baseline v4 contract (Schema, DictVersion, ConservationLedger, required fields, baseline D1).
	res.Errors = append(res.Errors, in.Document.ValidateBasic()...)
	// Stage 1 schema contract: ControlMeta enum fields are validated here, not inside H4.
	res.Errors = append(res.Errors, CheckControlMetaSchema(in.ControlMeta)...)

	// Version/SourceTreeHash lock check.
	if expectedHash := strings.TrimSpace(in.ExpectedSourceTreeHash); expectedHash != "" {
		if strings.TrimSpace(in.Document.SourceTreeHash) != expectedHash {
			res.Errors = append(res.Errors, agentproto.ValidationError{
				Field:   "source_tree_hash",
				Code:    string(agentproto.GateDictVersionDrift),
				Message: fmt.Sprintf("source_tree_hash %q drifted from expected %q", in.Document.SourceTreeHash, expectedHash),
			})
		}
	}

	// H7 Stage-1 memo hardening: runtime_verify_queue dangling ID check + bubbling_container/confirmed_interactive mutex.
	res.Errors = append(res.Errors, CheckH7Hardening(in.Document, in.RuntimeVerifyQueue)...)

	// H1: Evidence truth, fake routes, fake file paths / facts / file_routing.
	if len(in.EvidenceSources) > 0 {
		res.Errors = append(res.Errors, CheckSourceEvidence(in.ProjectRoot, in.EvidenceSources)...)
	}
	res.Errors = append(res.Errors, CheckPageRoutes(in.Document.Pages, in.Inventory, in.InventoryComponentStems, in.RouteDirs)...)
	res.Errors = append(res.Errors, CheckFileRoutingAndFacts(in.Inventory, in.FileRouting, in.FactsSHA256Expected, in.FactsSHA256Actual)...)

	// H2: Read queue completeness.
	if in.ReadQueue != nil {
		res.Errors = append(res.Errors, CheckReadQueue(in.ReadQueue, in.Document.Pages, in.Inventory)...)
	}

	// H3: Page coverage (natural-language description quality beyond ValidateBasic).
	res.Errors = append(res.Errors, CheckPageCoverageQuality(in.Document)...)

	// H4: Purpose quality + anti-paraphrase.
	h4Errs, h4Stats := CheckPurposeQualityAndAntiParaphrase(in.Document.Controls, in.ControlMeta)
	res.Errors = append(res.Errors, h4Errs...)
	res.Stats["h4"] = h4Stats

	// H5: Title verbatim quotes.
	res.Errors = append(res.Errors, CheckTitleVerbatim(in.Document.Controls, in.TitleCorpus)...)

	// H6: High-suspicion event_binding disposal + container merge hard gate.
	h6Errs, h6Warnings, h6Stats := CheckH6(in)
	res.Errors = append(res.Errors, h6Errs...)
	res.Warnings = append(res.Warnings, h6Warnings...)
	res.Stats["h6"] = h6Stats

	// D1-D3: Degas checks (hard block).
	degasControls := make([]DegasControl, 0, len(in.Document.Controls))
	for _, ctrl := range in.Document.Controls {
		degasControls = append(degasControls, DegasControl{
			ElementID: ctrl.Identify(),
			PageID:    ctrl.PageIdentify(),
			Name:      ctrl.Title,
			Title:     ctrl.Title,
			Purpose:   ctrl.Purpose,
		})
	}
	res.Degas = RunDegasChecks(degasControls, in.DegasCtx)
	res.Errors = append(res.Errors, res.Degas.ToValidationErrors()...)

	res.ExitCode = RecommendExitCode(res.Errors, nil)
	res.Passed = len(res.Errors) == 0 && res.ExitCode == exitcode.ExitSuccess
	return res
}

// lineStartsLF computes 0-based byte offsets of each line using ONLY '\n' (never Unicode splitlines).
func lineStartsLF(text string) []int {
	starts := []int{0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// CheckSourceEvidence implements H1 source_errors verification (blueprint_2C.md §3.1).
func CheckSourceEvidence(projectRoot string, refs []SourceEvidenceRef) []agentproto.ValidationError {
	var errs []agentproto.ValidationError
	hasRoot := strings.TrimSpace(projectRoot) != ""

	for i, ref := range refs {
		field := fmt.Sprintf("evidence[%d]", i)
		evID := ref.EvidenceID
		if evID == "" {
			evID = ref.ControlRef
		}

		rawPath := strings.TrimSpace(ref.Path)
		if rawPath == "" {
			gateErr(&errs, field+".path", evID, agentproto.GateH1FakeFilePath, "source missing/outside root: empty path")
			continue
		}

		// Reject obvious traversal when no project root is set, or resolve under root.
		fullPath := rawPath
		if hasRoot {
			resolved, ok := ResolveUnderRoot(projectRoot, rawPath)
			if !ok {
				gateErr(&errs, field+".path", evID, agentproto.GateH1FakeFilePath, fmt.Sprintf("source missing/outside root: %s", ref.Path))
				continue
			}
			fullPath = resolved
		} else {
			clean := path.Clean(strings.ReplaceAll(rawPath, `\`, "/"))
			if clean == ".." || strings.HasPrefix(clean, "../") || filepath.IsAbs(rawPath) {
				gateErr(&errs, field+".path", evID, agentproto.GateH1FakeFilePath, fmt.Sprintf("source missing/outside root: %s", ref.Path))
				continue
			}
			continue
		}

		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() {
			gateErr(&errs, field+".path", evID, agentproto.GateH1FakeFilePath, fmt.Sprintf("source missing/outside root: %s", ref.Path))
			continue
		}

		rawBytes, err := os.ReadFile(fullPath)
		if err != nil {
			gateErr(&errs, field+".path", evID, agentproto.GateH1FakeFilePath, fmt.Sprintf("cannot read source %s: %v", ref.Path, err))
			continue
		}

		if expectedSHA := strings.TrimSpace(ref.SHA256); expectedSHA != "" {
			actualSHA := DigestBytes(rawBytes)
			if !strings.EqualFold(actualSHA, expectedSHA) {
				gateErr(&errs, field+".sha256", evID, agentproto.GateH1EvidenceTruth, fmt.Sprintf("source evidence mismatch for %s: sha256 %s != %s", ref.Path, expectedSHA, actualSHA))
				continue
			}
		}

		text := NormalizeText(rawBytes)
		starts := lineStartsLF(text)
		lineCount := len(starts)

		if strings.TrimSpace(ref.Snippet) == "" {
			gateErr(&errs, field+".snippet", evID, agentproto.GateH1EvidenceTruth, "evidence snippet must not be empty")
			continue
		}

		if ref.StartLine < 1 || ref.EndLine < ref.StartLine || ref.EndLine > lineCount {
			gateErr(&errs, field+".lines", evID, agentproto.GateH1EvidenceTruth, fmt.Sprintf("invalid line range [%d, %d] for %s (total lines %d)", ref.StartLine, ref.EndLine, ref.Path, lineCount))
			continue
		}

		if ref.HasNodeRange {
			ridx := NewRuneIndex(text)
			if ref.NodeOffset < 0 || ref.NodeEnd <= ref.NodeOffset || ref.NodeEnd > ridx.Len() {
				gateErr(&errs, field+".node_offset", evID, agentproto.GateH1EvidenceTruth, fmt.Sprintf("invalid node range [%d, %d) for %s", ref.NodeOffset, ref.NodeEnd, ref.Path))
				continue
			}
			if ridx.SliceRunes(ref.NodeOffset, ref.NodeEnd) != ref.Snippet {
				gateErr(&errs, field+".snippet", evID, agentproto.GateH1EvidenceTruth, "node_offset slice does not match snippet verbatim")
				continue
			}
			wantStartLine := ridx.LineAtRune(ref.NodeOffset)
			wantEndLine := wantStartLine + strings.Count(ref.Snippet, "\n")
			if ref.StartLine != wantStartLine || ref.EndLine != wantEndLine {
				gateErr(&errs, field+".lines", evID, agentproto.GateH1EvidenceTruth, fmt.Sprintf("line range [%d,%d] disagrees with node_offset [%d,%d]", ref.StartLine, ref.EndLine, wantStartLine, wantEndLine))
				continue
			}
			continue
		}

		windowStart := starts[ref.StartLine-1]
		windowEnd := len(text)
		if ref.EndLine < lineCount {
			windowEnd = starts[ref.EndLine]
		}

		if ref.HasByteRange {
			if ref.StartOffset < 0 || ref.EndOffset < ref.StartOffset || ref.EndOffset > len(text) {
				gateErr(&errs, field+".offset", evID, agentproto.GateH1EvidenceTruth, fmt.Sprintf("invalid byte range [%d, %d)", ref.StartOffset, ref.EndOffset))
				continue
			}
			if ref.StartOffset != windowStart || ref.EndOffset != windowEnd {
				gateErr(&errs, field+".offset", evID, agentproto.GateH1EvidenceTruth, fmt.Sprintf("byte range [%d,%d) does not match line window [%d,%d)", ref.StartOffset, ref.EndOffset, windowStart, windowEnd))
				continue
			}
		}

		window := text[windowStart:windowEnd]
		if !strings.Contains(window, ref.Snippet) {
			gateErr(&errs, field+".snippet", evID, agentproto.GateH1EvidenceTruth, fmt.Sprintf("snippet not found verbatim in lines [%d, %d] of %s", ref.StartLine, ref.EndLine, ref.Path))
		}
	}

	return errs
}

// IsGrounded checks whether a reference grounds a candidate signal (blueprint_2C.md §3.1).
func IsGrounded(cand EventBindingRecord, ref SourceEvidenceRef, exact bool) bool {
	if strings.EqualFold(strings.TrimSpace(ref.Role), "support") {
		return false
	}
	if ref.Grounded && !exact && cand.Path == "" {
		return true
	}
	if cand.Path != "" && NormalizeRelPath(cand.Path) != NormalizeRelPath(ref.Path) {
		return false
	}
	if cand.SHA256 != "" && ref.SHA256 != "" && !strings.EqualFold(cand.SHA256, ref.SHA256) {
		return false
	}
	if cand.Line > 0 && (cand.Line < ref.StartLine || cand.Line > ref.EndLine) {
		return false
	}
	if ref.HasNodeRange {
		candEnd := cand.Offset + utf8.RuneCountInString(cand.Match)
		return cand.Offset >= ref.NodeOffset && candEnd <= ref.NodeEnd
	}
	if ref.HasByteRange {
		candEnd := cand.Offset + len(cand.Match)
		return cand.Offset >= ref.StartOffset && candEnd <= ref.EndOffset
	}
	if exact {
		return false
	}
	return ref.Grounded || (ref.Path != "" && strings.TrimSpace(ref.Snippet) != "")
}

func stripQueryAndFragment(route string) string {
	s := strings.TrimSpace(route)
	if idx := strings.IndexByte(s, '?'); idx >= 0 {
		s = s[:idx]
	}
	// Preserve hash-router prefixes like "/#/settings" while stripping normal "#anchor".
	if !strings.HasPrefix(s, "/#/") && !strings.HasPrefix(s, "#/") {
		if idx := strings.IndexByte(s, '#'); idx >= 0 {
			s = s[:idx]
		}
	}
	return s
}

func segmentSupportedByRoute(segs []string, routeDirs []string) bool {
	for _, rd := range routeDirs {
		rdClean := strings.Trim(strings.ReplaceAll(strings.TrimSpace(rd), `\`, "/"), "/")
		if rdClean == "" {
			continue
		}
		rdSegs := strings.Split(rdClean, "/")
		if len(rdSegs) != len(segs) {
			continue
		}
		matched := true
		for i := range segs {
			if strings.HasPrefix(rdSegs[i], "[") || strings.HasPrefix(segs[i], ":") || strings.HasPrefix(segs[i], "[") {
				continue
			}
			if rdSegs[i] != segs[i] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

// CheckPageRoutes implements H1 page_path_sanity (blueprint_2C.md §3.1).
func CheckPageRoutes(pages []agentproto.SemanticPage, inv *InventoryResult, extraCompStems []string, routeDirs []string) []agentproto.ValidationError {
	var errs []agentproto.ValidationError

	compStems := make(map[string]bool)
	for _, stem := range extraCompStems {
		if s := strings.TrimSpace(stem); s != "" {
			compStems[s] = true
		}
	}
	if inv != nil {
		for _, f := range inv.Files {
			norm := strings.ToLower(NormalizeRelPath(f.Path))
			if strings.Contains(norm, "component") {
				base := path.Base(NormalizeRelPath(f.Path))
				stem := strings.TrimSuffix(base, path.Ext(base))
				lowerStem := strings.ToLower(stem)
				if stem != "" && lowerStem != "index" && lowerStem != "page" {
					compStems[stem] = true
				}
			}
		}
	}

	for _, page := range pages {
		pageKey := page.Identify()

		for idx, raw := range page.Paths {
			cleaned := stripQueryAndFragment(raw)
			field := fmt.Sprintf("pages.%s.paths[%d]", pageKey, idx)
			if cleaned == "" {
				gateErr(&errs, field, pageKey, agentproto.GateH1FakeRoute, "empty page route path")
				continue
			}
			if h1SourceExtRE.MatchString(cleaned) {
				gateErr(&errs, field, pageKey, agentproto.GateH1FakeRoute, fmt.Sprintf("fake route with source file extension: %q", raw))
				continue
			}

			trimmed := strings.Trim(cleaned, "/")
			if trimmed == "" {
				continue
			}
			segs := strings.Split(trimmed, "/")

			hasPrivate := false
			for _, seg := range segs {
				if strings.HasPrefix(seg, "_") {
					hasPrivate = true
					break
				}
			}
			if hasPrivate {
				gateErr(&errs, field, pageKey, agentproto.GateH1FakeRoute, fmt.Sprintf("fake route with private '_' segment: %q", raw))
				continue
			}

			hasComponentDir := false
			if len(segs) > 1 {
				for _, seg := range segs {
					lowerSeg := strings.ToLower(seg)
					if lowerSeg == "components" || lowerSeg == "component" {
						hasComponentDir = true
						break
					}
				}
			}
			if hasComponentDir {
				gateErr(&errs, field, pageKey, agentproto.GateH1FakeRoute, fmt.Sprintf("fake route with component directory segment: %q", raw))
				continue
			}

			last := strings.ToLower(segs[len(segs)-1])
			if len(segs) > 1 && (last == "index" || last == "route") {
				gateErr(&errs, field, pageKey, agentproto.GateH1FakeRoute, fmt.Sprintf("fake route ending with internal entry segment %q: %q", last, raw))
				continue
			}

			unsupportedByRouteDirs := len(routeDirs) > 0 && !segmentSupportedByRoute(segs, routeDirs)
			if unsupportedByRouteDirs {
				compHit := ""
				for _, seg := range segs {
					if compStems[seg] {
						compHit = seg
						break
					}
				}
				if compHit != "" {
					gateErr(&errs, field, pageKey, agentproto.GateH1FakeRoute, fmt.Sprintf("fake route matches component stem %q: %q", compHit, raw))
					continue
				}
			}

			// Component-shaped PascalCase segments are only treated as fake routes when routeDirs exist
			// and do not support the route, so legitimate pages such as /UserList are not rejected.
			if unsupportedByRouteDirs {
				for _, seg := range segs {
					if !h1PascalSegRE.MatchString(seg) {
						continue
					}
					hasLowerSibling := false
					for _, other := range page.Paths {
						oc := stripQueryAndFragment(other)
						if oc != cleaned && strings.EqualFold(oc, cleaned) && oc == strings.ToLower(oc) {
							hasLowerSibling = true
							break
						}
					}
					if hasLowerSibling || hasComponentSuffix(seg) {
						gateErr(&errs, field, pageKey, agentproto.GateH1FakeRoute, fmt.Sprintf("fake route contains PascalCase component symbol %q: %q", seg, raw))
						break
					}
				}
			}
		}
	}

	return errs
}

// CheckFileRoutingAndFacts validates file_routing membership and facts_sha256 integrity (H1).
func CheckFileRoutingAndFacts(inv *InventoryResult, fileRouting map[string]string, expectedFacts, actualFacts map[string]string) []agentproto.ValidationError {
	var errs []agentproto.ValidationError
	for key, want := range expectedFacts {
		got := actualFacts[key]
		if !strings.EqualFold(strings.TrimSpace(want), strings.TrimSpace(got)) {
			gateErr(&errs, "facts_sha256."+key, "", agentproto.GateH1FakeFilePath, fmt.Sprintf("facts_sha256 mismatch for %s: got %q, want %q", key, got, want))
		}
	}
	if inv != nil && len(fileRouting) > 0 {
		invFiles := make(map[string]bool, len(inv.Files))
		for _, f := range inv.Files {
			invFiles[NormalizeRelPath(f.Path)] = true
		}
		for filePath, status := range fileRouting {
			norm := NormalizeRelPath(filePath)
			if !invFiles[norm] {
				gateErr(&errs, "file_routing."+norm, "", agentproto.GateH1FakeFilePath, fmt.Sprintf("file_routing references non-inventory file %q", filePath))
				continue
			}
			if strings.EqualFold(strings.TrimSpace(status), "not_applicable") {
				gateErr(&errs, "file_routing."+norm, "", agentproto.GateH1FakeFilePath, fmt.Sprintf("file_routing cannot mark inventory file %q as not_applicable", filePath))
			}
		}
	}
	return errs
}

// CheckReadQueue implements H2 read_queue completeness validation (blueprint_2C.md §3.2).
func CheckReadQueue(rq *ReadQueue, pages []agentproto.SemanticPage, inv *InventoryResult) []agentproto.ValidationError {
	var errs []agentproto.ValidationError
	if rq == nil {
		return errs
	}

	discoveredFiles := make([]string, 0, len(rq.DiscoveredFiles))
	if len(rq.DiscoveredFiles) > 0 {
		for _, f := range rq.DiscoveredFiles {
			discoveredFiles = append(discoveredFiles, NormalizeRelPath(f))
		}
	} else if inv != nil {
		for _, f := range inv.Files {
			discoveredFiles = append(discoveredFiles, NormalizeRelPath(f.Path))
		}
	}

	seenFiles := make(map[string]bool, len(rq.Files))
	for i, item := range rq.Files {
		norm := NormalizeRelPath(item.Path)
		field := fmt.Sprintf("read_queue.files[%d]", i)
		if norm == "" {
			gateErr(&errs, field, "", agentproto.GateH2ReadQueueIncomplete, "read_queue.files entry has empty path")
			continue
		}
		if seenFiles[norm] {
			gateErr(&errs, field, "", agentproto.GateH2ReadQueueIncomplete, fmt.Sprintf("duplicate read_queue.files entry: %s", norm))
			continue
		}
		seenFiles[norm] = true
		switch strings.TrimSpace(item.Status) {
		case "read":
		case "excluded":
			if strings.TrimSpace(item.Reason) == "" {
				gateErr(&errs, field+".reason", "", agentproto.GateH2ReadQueueIncomplete, fmt.Sprintf("excluded file %q must provide a non-empty reason", norm))
			}
		default:
			gateErr(&errs, field+".status", "", agentproto.GateH2ReadQueueIncomplete, fmt.Sprintf("file %q has disallowed status %q (must be read or excluded)", norm, item.Status))
		}
	}
	for _, df := range discoveredFiles {
		if !seenFiles[df] {
			gateErr(&errs, "read_queue.files", "", agentproto.GateH2ReadQueueIncomplete, fmt.Sprintf("discovered file missing from read_queue.files: %s", df))
		}
	}

	pageSet := make(map[string]bool, len(pages))
	for _, p := range pages {
		if id := p.Identify(); id != "" {
			pageSet[id] = true
		}
	}
	discoveredPages := rq.DiscoveredPages
	if len(discoveredPages) == 0 {
		for id := range pageSet {
			discoveredPages = append(discoveredPages, id)
		}
	}

	seenPages := make(map[string]bool, len(rq.Pages))
	for i, item := range rq.Pages {
		pid := strings.TrimSpace(item.PageID)
		field := fmt.Sprintf("read_queue.pages[%d]", i)
		if pid == "" {
			gateErr(&errs, field, "", agentproto.GateH2ReadQueueIncomplete, "read_queue.pages entry has empty page_id")
			continue
		}
		if seenPages[pid] {
			gateErr(&errs, field, "", agentproto.GateH2ReadQueueIncomplete, fmt.Sprintf("duplicate read_queue.pages entry: %s", pid))
			continue
		}
		seenPages[pid] = true
		switch strings.TrimSpace(item.Status) {
		case "read":
			if len(pageSet) > 0 && !pageSet[pid] {
				gateErr(&errs, field+".page_id", pid, agentproto.GateH2ReadQueueIncomplete, fmt.Sprintf("read_queue page %q marked read does not exist in semantics.pages", pid))
			}
		case "excluded":
			if strings.TrimSpace(item.Reason) == "" {
				gateErr(&errs, field+".reason", pid, agentproto.GateH2ReadQueueIncomplete, fmt.Sprintf("excluded page %q must provide a non-empty reason", pid))
			}
		default:
			gateErr(&errs, field+".status", pid, agentproto.GateH2ReadQueueIncomplete, fmt.Sprintf("page %q has disallowed status %q (must be read or excluded)", pid, item.Status))
		}
	}
	for _, dp := range discoveredPages {
		if !seenPages[strings.TrimSpace(dp)] {
			gateErr(&errs, "read_queue.pages", dp, agentproto.GateH2ReadQueueIncomplete, fmt.Sprintf("discovered page missing from read_queue.pages: %s", dp))
		}
	}

	return errs
}

// CheckPageCoverageQuality enforces H3 natural-language page description quality.
func CheckPageCoverageQuality(doc *agentproto.SemanticV4Document) []agentproto.ValidationError {
	var errs []agentproto.ValidationError
	for _, page := range doc.Pages {
		key := page.Identify()
		desc := strings.TrimSpace(page.Description)
		if desc == "" {
			continue // already reported by ValidateBasic
		}
		name := strings.TrimSpace(page.Name)
		if strings.EqualFold(desc, name) || utf8.RuneCountInString(desc) < 8 {
			gateErr(&errs, "pages."+key+".description", key, agentproto.GateH3PageCoverage, fmt.Sprintf("page description %q is too brief or merely repeats the page name", desc))
		}
	}
	return errs
}

// StripLocationSuffixes removes up to 3 trailing mechanical location suffixes for H4 anti-paraphrase.
func StripLocationSuffixes(text string) (cleaned string, stripped bool) {
	s := strings.TrimSpace(text)
	for pass := 0; pass < 3; pass++ {
		changed := false
		for _, re := range h4LocationSuffixPatterns {
			next := strings.TrimSpace(re.ReplaceAllString(s, ""))
			if next != s {
				s = next
				stripped = true
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return s, stripped
}

// CheckControlMetaSchema validates ControlMeta enum fields as part of the Stage-1 schema contract.
func CheckControlMetaSchema(meta map[string]ControlGateMeta) []agentproto.ValidationError {
	var errs []agentproto.ValidationError
	ids := make([]string, 0, len(meta))
	for eid := range meta {
		ids = append(ids, eid)
	}
	sort.Strings(ids)
	for _, eid := range ids {
		m := meta[eid]
		if m.PurposeStatus != "" && m.PurposeStatus != "declared" && m.PurposeStatus != "not_produced" {
			gateErr(&errs, "controls."+eid+".purpose_status", eid, agentproto.GateH7SchemaContract, fmt.Sprintf("invalid purpose_status %q (must be declared or not_produced)", m.PurposeStatus))
		}
		if m.RuntimeStatus != "" && m.RuntimeStatus != "not_checked" {
			gateErr(&errs, "controls."+eid+".runtime_status", eid, agentproto.GateH7SchemaContract, fmt.Sprintf("build-stage runtime_status must be not_checked (got %q)", m.RuntimeStatus))
		}
		if m.InitialVisibility != "" && m.InitialVisibility != "unknown" {
			gateErr(&errs, "controls."+eid+".initial_visibility", eid, agentproto.GateH7SchemaContract, fmt.Sprintf("build-stage initial_visibility must be unknown (got %q)", m.InitialVisibility))
		}
	}
	return errs
}

// CheckPurposeQualityAndAntiParaphrase implements H4 purpose coverage & anti-paraphrase (blueprint_2C.md §3.4).
func CheckPurposeQualityAndAntiParaphrase(controls []agentproto.SemanticV4Control, meta map[string]ControlGateMeta) ([]agentproto.ValidationError, map[string]any) {
	_ = meta
	var errs []agentproto.ValidationError
	purposeCount := 0
	unknownCount := 0
	locationHits := 0
	uniqueNorm := make(map[string]bool)

	for _, ctrl := range controls {
		purpose := strings.TrimSpace(ctrl.Purpose)
		unknown := strings.TrimSpace(ctrl.Unknown)
		if purpose != "" {
			purposeCount++
			if _, hit := StripLocationSuffixes(purpose); hit {
				locationHits++
			}
			uniqueNorm[NormalizePurpose(purpose)] = true
		} else if unknown != "" {
			unknownCount++
		}
	}

	declaredCount := purposeCount + unknownCount
	if len(controls) > 0 && declaredCount == 0 {
		gateErr(&errs, "controls", "", agentproto.GateH4PurposeQuality, "all controls lack both purpose and unknown declarations")
	}

	locationRatio := 0.0
	normUniqueRatio := 1.0
	if purposeCount > 0 {
		locationRatio = float64(locationHits) / float64(purposeCount)
		normUniqueRatio = float64(len(uniqueNorm)) / float64(purposeCount)
		if locationRatio > PurposeLocationMaxRatio {
			gateErr(&errs, "controls.purpose", "", agentproto.GateH4AntiParaphrase, fmt.Sprintf("H4 anti-paraphrase: location suffix ratio %.4f > %.2f (%d/%d)", locationRatio, PurposeLocationMaxRatio, locationHits, purposeCount))
		}
		if purposeCount >= D1MinControlCount && normUniqueRatio < PurposeNormalizedMinRatio {
			gateErr(&errs, "controls.purpose", "", agentproto.GateH4AntiParaphrase, fmt.Sprintf("H4 anti-paraphrase: post-strip unique ratio %.4f < %.2f (%d/%d)", normUniqueRatio, PurposeNormalizedMinRatio, len(uniqueNorm), purposeCount))
		}
	}

	stats := map[string]any{
		"total_controls":          len(controls),
		"purpose_count":           purposeCount,
		"unknown_count":           unknownCount,
		"declared_count":          declaredCount,
		"location_suffix_hits":    locationHits,
		"location_ratio":          math.Round(locationRatio*10000) / 10000,
		"normalized_unique_ratio": math.Round(normUniqueRatio*10000) / 10000,
	}
	return errs, stats
}

func collapseSpaces(s string) string {
	var b strings.Builder
	for _, r := range s {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// CheckTitleVerbatim implements H5 quoted UI text verbatim verification (blueprint_2C.md §3.5).
func CheckTitleVerbatim(controls []agentproto.SemanticV4Control, corpus []string) []agentproto.ValidationError {
	var errs []agentproto.ValidationError
	collapsedCorpus := make([]string, 0, len(corpus))
	for _, entry := range corpus {
		if c := collapseSpaces(entry); c != "" {
			collapsedCorpus = append(collapsedCorpus, c)
		}
	}

	for _, ctrl := range controls {
		eid := ctrl.Identify()
		title := strings.TrimSpace(ctrl.Title)
		if title == "" {
			continue // already reported by ValidateBasic
		}
		matches := h5QuotePattern.FindAllStringSubmatch(title, -1)
		for _, m := range matches {
			inner := strings.TrimSpace(m[1])
			if inner == "" {
				gateErr(&errs, "controls."+eid+".title", eid, agentproto.GateH5TitleVerbatim, "control title contains empty \"\" quote")
				continue
			}
			if len(collapsedCorpus) == 0 {
				continue
			}
			needle := collapseSpaces(inner)
			found := false
			for _, hay := range collapsedCorpus {
				if strings.Contains(hay, needle) {
					found = true
					break
				}
			}
			if !found {
				gateErr(&errs, "controls."+eid+".title", eid, agentproto.GateH5TitleVerbatim, fmt.Sprintf("quoted title text %q not found verbatim in source/locale corpus", inner))
			}
		}
	}
	return errs
}

func isContainerTagOrAnchor(kind, anchor string) bool {
	if strings.EqualFold(strings.TrimSpace(kind), "container") {
		return true
	}
	m := h6OpenTagRE.FindStringSubmatch(anchor)
	if len(m) < 2 {
		return false
	}
	tag := strings.ToLower(m[1])
	if h6ContainerTags[tag] {
		return true
	}
	for _, kw := range []string{"menu", "dropdown", "dialog", "modal", "popover", "container"} {
		if strings.Contains(tag, kw) {
			return true
		}
	}
	return false
}

// CheckH6 implements H6 high-suspicion event_binding disposal and H6_CONTAINER_MERGE hard gate.
// Note: R4 prototype container_merge_check only recorded stats ([DEV-MEASURE]); per cli_contract_v4_and_lab.md §2.6,
// Go enforces H6_CONTAINER_MERGE as a blocking hard gate.
func CheckH6(in GateCheckInput) ([]agentproto.ValidationError, []string, map[string]any) {
	var errs []agentproto.ValidationError
	var warnings []string

	controlIDs := make(map[string]bool, len(in.Document.Controls))
	for _, c := range in.Document.Controls {
		controlIDs[c.Identify()] = true
	}

	// Independent recomputation of high-suspicion event_binding candidates (never trust self-reported ledger flag).
	highSuspicionCount := 0
	undisposedCount := 0
	canDowngradeHTML := func(filePath string) bool {
		grade := strings.ToUpper(strings.TrimSpace(in.H6Grade))
		if grade != "B" && grade != "C" {
			return false
		}
		ext := strings.ToLower(path.Ext(filePath))
		if ext != ".html" && ext != ".htm" {
			return false
		}
		if in.RuntimeProbe == nil || in.RuntimeProbe.WithListener <= 0 {
			return false
		}
		return float64(in.RuntimeProbe.Anchored)/float64(in.RuntimeProbe.WithListener) >= H6DowngradeAnchorMinRatio
	}

	for _, eb := range in.EventBindings {
		host := strings.ToLower(strings.TrimSpace(eb.HostTag))
		if host == "" {
			if m := h6OpenTagRE.FindStringSubmatch(eb.StructureAnchor); len(m) >= 2 {
				host = strings.ToLower(m[1])
			}
		}
		if host == "" || h6StandardInteractiveHosts[host] {
			continue
		}
		highSuspicionCount++

		disp := strings.ToLower(strings.TrimSpace(eb.Disposition))
		disposed := false
		failReason := ""

		switch disp {
		case "included", "merged":
			disposed = true
		case "excluded":
			rc := strings.ToLower(strings.TrimSpace(eb.ReasonCode))
			if !h6ExclusionReasonCodes[rc] {
				failReason = fmt.Sprintf("excluded event_binding %q has invalid/missing reason_code %q", eb.CandidateID, eb.ReasonCode)
			} else {
				hasGrounded := false
				for _, ref := range eb.ReviewedSources {
					if IsGrounded(eb, ref, eb.ExactGrounding) {
						hasGrounded = true
						break
					}
				}
				if !hasGrounded {
					failReason = fmt.Sprintf("excluded event_binding %q lacks grounded reviewed_sources", eb.CandidateID)
				} else if rc == "delegated" {
					if len(eb.DelegatesTo) == 0 {
						failReason = fmt.Sprintf("delegated event_binding %q requires non-empty delegates_to", eb.CandidateID)
					} else {
						for _, targetID := range eb.DelegatesTo {
							if !controlIDs[targetID] {
								failReason = fmt.Sprintf("delegated event_binding %q references unknown control_id %q", eb.CandidateID, targetID)
								break
							}
						}
						if failReason == "" {
							disposed = true
						}
					}
				} else {
					disposed = true
				}
			}
		default:
			failReason = fmt.Sprintf("high-suspicion event_binding %q on <%s> has undisposed status %q", eb.CandidateID, host, eb.Disposition)
		}

		if !disposed {
			undisposedCount++
			if canDowngradeHTML(eb.Path) {
				warnings = append(warnings, "H6 downgraded to warning (grade "+in.H6Grade+" html with >=80% probe anchor): "+failReason)
			} else {
				gateErr(&errs, "event_bindings."+eb.CandidateID, eb.CandidateID, agentproto.GateH6HighSuspicionUndisposed, failReason)
			}
		}
	}

	// Container merge hard gate (H6_CONTAINER_MERGE).
	containerMergeHits := 0
	uncheckedContainers := 0
	for _, ctrl := range in.Document.Controls {
		eid := ctrl.Identify()
		m, hasMeta := in.ControlMeta[eid]
		if !hasMeta {
			continue
		}
		if !isContainerTagOrAnchor(ctrl.Kind, m.StructureAnchor) {
			continue
		}
		if ctrl.ThreeEvidence.BubblingContainer &&
			strings.TrimSpace(ctrl.Purpose) == "" &&
			strings.TrimSpace(ctrl.Unknown) != "" {
			continue
		}

		snippet := m.NodeSnippet
		if snippet == "" && m.SourcePath != "" && m.HasNodeOffset && in.ProjectRoot != "" {
			fullPath, ok := ResolveUnderRoot(in.ProjectRoot, m.SourcePath)
			if !ok {
				uncheckedContainers++
				continue
			}
			raw, err := os.ReadFile(fullPath)
			if err != nil {
				uncheckedContainers++
				continue
			}
			text := NormalizeText(raw)
			ridx := NewRuneIndex(text)
			if m.NodeOffset >= 0 && m.NodeEnd > m.NodeOffset && m.NodeEnd <= ridx.Len() {
				snippet = ridx.SliceRunes(m.NodeOffset, m.NodeEnd)
			} else {
				uncheckedContainers++
				continue
			}
		}
		if snippet == "" {
			uncheckedContainers++
			continue
		}

		// Strip the container's own opening tag before counting clickable child elements inside its body.
		body := snippet
		if gt := strings.IndexByte(body, '>'); gt >= 0 {
			body = body[gt+1:]
		}
		clickable := h6ClickableChildRE.FindAllStringIndex(body, -1)
		if len(clickable) >= 2 {
			containerMergeHits++
			gateErr(&errs, "controls."+eid, eid, agentproto.GateH6ContainerMerge, fmt.Sprintf("container control %q merges %d independent clickable child elements", eid, len(clickable)))
		}
	}

	stats := map[string]any{
		"high_suspicion_count": highSuspicionCount,
		"undisposed_count":     undisposedCount,
		"container_merge_hits": containerMergeHits,
		"unchecked_containers": uncheckedContainers,
	}
	return errs, warnings, stats
}

// CheckH7Hardening enforces Stage-1 memo H7 extensions:
// 1. runtime_verify_queue must not contain dangling IDs missing from controls.
// 2. bubbling_container=true is mutually exclusive with static_status=confirmed_interactive.
func CheckH7Hardening(doc *agentproto.SemanticV4Document, runtimeVerifyQueue []string) []agentproto.ValidationError {
	var errs []agentproto.ValidationError
	if doc == nil {
		return errs
	}

	controlIDs := make(map[string]bool, len(doc.Controls))
	for _, ctrl := range doc.Controls {
		eid := ctrl.Identify()
		if eid != "" {
			controlIDs[eid] = true
		}
		if ctrl.ThreeEvidence.BubblingContainer && ctrl.ThreeEvidence.StaticStatus == evidence.StaticStatusConfirmedInteractive {
			gateErr(&errs, "controls."+eid+".three_evidence", eid, agentproto.GateH7SchemaContract, fmt.Sprintf("control %q cannot set both bubbling_container=true and static_status=confirmed_interactive", eid))
		}
	}

	for i, qid := range runtimeVerifyQueue {
		trimmed := strings.TrimSpace(qid)
		if trimmed == "" || !controlIDs[trimmed] {
			gateErr(&errs, fmt.Sprintf("runtime_verify_queue[%d]", i), trimmed, agentproto.GateH7SchemaContract, fmt.Sprintf("runtime_verify_queue contains dangling control id %q not present in controls", trimmed))
		}
	}

	return errs
}
