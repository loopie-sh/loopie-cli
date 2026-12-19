package semanticv4

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/exitcode"
)

// BuildAccountingMap renders the conservation ledger accounting view shared by
// CLI outputs and dashboard summaries.
func BuildAccountingMap(ledger evidence.ConservationLedger) (map[string]any, bool) {
	balanced := ledger.Validate() == nil
	return map[string]any{
		"participating":     ledger.Participating,
		"expected":          ledger.Expected,
		"processed":         ledger.Processed,
		"silent_skipped":    ledger.SilentSkipped,
		"display_only":      ledger.DisplayOnly,
		"unreferenced_file": ledger.UnreferencedFile,
		"gated":             ledger.Gated,
		"balanced":          balanced,
	}, balanced
}

// DegasSummary is the stable JSON projection of a DegasReport.
type DegasSummary struct {
	Passed   bool `json:"passed"`
	D1Passed bool `json:"d1_passed"`
	D1Count  int  `json:"d1_count"`
	D2Passed bool `json:"d2_passed"`
	D2Hits   int  `json:"d2_hits"`
	D3Passed bool `json:"d3_passed"`
	D3Hits   int  `json:"d3_hits"`
	D4Hits   int  `json:"d4_hits"`
}

// SummarizeDegasReport projects a DegasReport into its dashboard/CLI summary.
func SummarizeDegasReport(rep DegasReport) *DegasSummary {
	d2Hits := rep.D2.HitCount
	if len(rep.D2.Hits) > d2Hits {
		d2Hits = len(rep.D2.Hits)
	}
	d3Hits := rep.D3.GenericCount
	if len(rep.D3.Hits) > d3Hits {
		d3Hits = len(rep.D3.Hits)
	}
	return &DegasSummary{
		Passed:   rep.Passed,
		D1Passed: rep.D1.Passed,
		D1Count:  rep.D1.Denominator,
		D2Passed: rep.D2.Passed,
		D2Hits:   d2Hits,
		D3Passed: rep.D3.Passed,
		D3Hits:   d3Hits,
		// d4_hits stays in the JSON contract for backward compatibility; D4 stats-only check was removed.
		D4Hits: 0,
	}
}

// readLineWindow returns a normalized slice of source lines for gate inspection.
func readLineWindow(projectRoot, relPath string, startLine, endLine int) string {
	full := relPath
	if !filepath.IsAbs(full) {
		full = filepath.Join(projectRoot, filepath.FromSlash(relPath))
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		return ""
	}
	lines := strings.Split(NormalizeText(raw), "\n")
	if startLine < 1 {
		startLine = 1
	}
	if endLine < startLine {
		endLine = startLine + 10
	}
	if startLine > len(lines) {
		return ""
	}
	if endLine > len(lines) {
		endLine = len(lines)
	}
	return strings.Join(lines[startLine-1:endLine], "\n")
}

// BuildGateCheckInput assembles the gate input for a v4 semantic document from
// the project root, the document, and an optional local EvidenceIndexV3.
func BuildGateCheckInput(wd string, doc *agentproto.SemanticV4Document, idxV3 *evidence.EvidenceIndexV3) GateCheckInput {
	gateInput := GateCheckInput{
		Document:    doc,
		ProjectRoot: wd,
		ControlMeta: make(map[string]ControlGateMeta),
	}

	if idxV3 != nil {
		gateInput.ExpectedSourceTreeHash = idxV3.SourceTreeHash
		gateInput.RuntimeVerifyQueue = idxV3.RuntimeVerifyQueue
		for _, ec := range idxV3.Controls {
			if strings.TrimSpace(ec.StaticText) != "" {
				gateInput.TitleCorpus = append(gateInput.TitleCorpus, ec.StaticText)
			}
			srcPath := ""
			if ec.Locator.CallSite != nil {
				srcPath = ec.Locator.CallSite.FilePath
			}
			anchor := ec.RawSnippet
			if anchor == "" && ec.Tag != "" {
				anchor = "<" + ec.Tag + ">"
			}
			gateInput.ControlMeta[ec.EvidenceID] = ControlGateMeta{
				StructureAnchor: anchor,
				NodeSnippet:     ec.RawSnippet,
				SourcePath:      srcPath,
			}
		}
	}

	// Enrich ControlMeta from doc controls' CallSite when not already present (enables H6_CONTAINER_MERGE inspection)
	if doc != nil {
		for _, ctrl := range doc.Controls {
			eid := ctrl.Identify()
			if m, exists := gateInput.ControlMeta[eid]; exists && m.NodeSnippet != "" {
				continue
			}
			if ctrl.Locator.CallSite != nil && strings.TrimSpace(ctrl.Locator.CallSite.FilePath) != "" {
				snippet := readLineWindow(wd, ctrl.Locator.CallSite.FilePath, ctrl.Locator.CallSite.Line, ctrl.Locator.CallSite.EndLine)
				if snippet != "" {
					anchor := snippet
					if !strings.Contains(anchor, "<") && ctrl.Kind != "" {
						anchor = "<" + ctrl.Kind + ">"
					}
					gateInput.ControlMeta[eid] = ControlGateMeta{
						StructureAnchor: anchor,
						NodeSnippet:     snippet,
						SourcePath:      ctrl.Locator.CallSite.FilePath,
					}
				}
			}
		}
	}
	return gateInput
}

// MapApplyFailure converts a failed ApplySemanticsResult into the canonical
// exit-code error with its structured details.
func MapApplyFailure(applyRes ApplySemanticsResult, doc *agentproto.SemanticV4Document, appId string) error {
	accounting, _ := BuildAccountingMap(doc.ConservationLedger)
	details := map[string]interface{}{
		"app_id":                appId,
		"schema_version":        doc.SchemaVersion,
		"expected_dict_version": assets.DictVersion(),
		"actual_dict_version":   doc.DictVersion,
		"accounting":            accounting,
		"conservation_ledger":   doc.ConservationLedger,
		"report":                applyRes.GateResult,
		"degas_summary":         SummarizeDegasReport(applyRes.GateResult.Degas),
		"written":               applyRes.Written,
	}
	switch applyRes.ExitCode {
	case exitcode.DictVersionDrift:
		return exitcode.NewDictVersionDrift(
			fmt.Sprintf("Semantic v4 version lock drift: expected dict_version %q, got %q", assets.DictVersion(), doc.DictVersion),
			details,
		)
	case exitcode.ConservationImbalance:
		return exitcode.NewConservationImbalance(
			fmt.Sprintf("Semantic v4 conservation ledger imbalanced (expected=%d, processed=%d, silent_skipped=%d)",
				doc.ConservationLedger.Expected, doc.ConservationLedger.Processed, doc.ConservationLedger.SilentSkipped),
			details,
		)
	case exitcode.WriteGuardBlocked:
		return exitcode.NewWriteGuardBlocked(
			fmt.Sprintf("Semantic v4 write blocked by path guard: %v", applyRes.Err),
			details,
		)
	case exitcode.HardGateBlocked:
		firstMsg := ""
		if len(applyRes.GateResult.Errors) > 0 {
			firstMsg = fmt.Sprintf(": [%s] %s", applyRes.GateResult.Errors[0].Code, applyRes.GateResult.Errors[0].Message)
		}
		return exitcode.NewHardGateBlocked(
			fmt.Sprintf("Semantic v4 hard gate failed: %d violation(s)%s", len(applyRes.GateResult.Errors), firstMsg),
			details,
		)
	default:
		return exitcode.New("cli", "VALIDATION_FAILED", fmt.Sprintf("Semantic v4 apply failed: %v", applyRes.Err), exitcode.ExitInvalidArgs)
	}
}
