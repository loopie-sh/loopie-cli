package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/dashboard"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/loopie/cli/pkg/semanticv4"
)

type threeEvidenceSummary = dashboard.ThreeEvidenceSummary

type dashboardDegasSummary = dashboard.DegasSummary

const legacyUpgradeHintMessage = dashboard.LegacyUpgradeHintMessage

type dashboardSemanticSummary = dashboard.SemanticSummary

type SemanticAnalysisFeasibility = dashboard.SemanticAnalysisFeasibility

// EvaluateSemanticAnalysisFeasibility checks whether requiredDimensions are present in summary.
// Missing v4 fields are NEVER coerced to zero; callers receive a structured degradation verdict.
func EvaluateSemanticAnalysisFeasibility(summary *dashboardSemanticSummary, requiredDimensions []string) SemanticAnalysisFeasibility {
	return dashboard.EvaluateSemanticAnalysisFeasibility(summary, requiredDimensions)
}

func buildAccountingMap(ledger evidence.ConservationLedger) (map[string]any, bool) {
	return dashboard.BuildAccountingMap(ledger)
}

func summarizeThreeEvidenceFromControls(controls []evidence.ControlEvidenceV3, queueLen int) threeEvidenceSummary {
	return dashboard.SummarizeThreeEvidenceFromControls(controls, queueLen)
}

func summarizeThreeEvidenceFromV4Controls(controls []agentproto.SemanticV4Control) threeEvidenceSummary {
	return dashboard.SummarizeThreeEvidenceFromV4Controls(controls)
}

func summarizeDegasReport(rep semanticv4.DegasReport) *dashboardDegasSummary {
	return dashboard.SummarizeDegasReport(rep)
}

// generateEvidenceIndexV3 runs the pure Go semanticv4 static pipeline read-only on scanDir
// and assembles a contract-validated EvidenceIndexV3.
func generateEvidenceIndexV3(scanDir, appID, appName, framework string) (*evidence.EvidenceIndexV3, *semanticv4.ScanResult, threeEvidenceSummary, error) {
	return semanticv4.BuildEvidenceIndexV3(scanDir, appID, appName, framework)
}

func saveEvidenceIndexV3(idx *evidence.EvidenceIndexV3, targetPath string) error {
	if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(targetPath, data, 0644)
}

func loadEvidenceIndexV3(path string) (*evidence.EvidenceIndexV3, bool, error) {
	return dashboard.LoadEvidenceIndexV3(path)
}

func loadSemanticV4Document(wd, appID string) (*agentproto.SemanticV4Document, bool, error) {
	return dashboard.LoadSemanticV4Document(wd, appID)
}

func isV4SchemaVersion(v string) bool {
	return dashboard.IsV4SchemaVersion(v)
}

// isV4Payload identifies a structured v4 payload even when the schema version
// is absent, using the v4-only top-level markers.
func isV4Payload(schema string, raw map[string]any) bool {
	return isV4SchemaVersion(schema) || raw["dict_version"] != nil || raw["conservation_ledger"] != nil
}

type semanticSourceKind string

const (
	semanticSourceNone semanticSourceKind = ""
	semanticSourceV4   semanticSourceKind = "v4"
	semanticSourceV3   semanticSourceKind = "v3"
)

type semanticSource struct {
	Kind     semanticSourceKind
	V4       *agentproto.SemanticV4Document
	V3       *agentproto.AgentSemanticInput
	Markdown string
	FilePath string
}

// loadLocalSemanticSource loads the local semantic file read-only, preferring v4
// over legacy v3. Missing files return Kind=none; schema-matched but corrupt
// files return an explicit INVALID_SCHEMA error instead of silently falling back.
func loadLocalSemanticSource(wd, appID string) (semanticSource, error) {
	semanticPath := filepath.Join(wd, ".loopie", "contexts", fmt.Sprintf("%s.semantic.json", appID))

	docV4, isV4, v4Err := loadSemanticV4Document(wd, appID)
	if isV4 {
		if v4Err != nil {
			return semanticSource{}, exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse Semantic v4 file %s: %v", semanticPath, v4Err), exitcode.ExitInvalidArgs)
		}
		if docV4 != nil {
			return semanticSource{
				Kind:     semanticSourceV4,
				V4:       docV4,
				Markdown: renderSemanticV4Markdown(docV4),
				FilePath: semanticPath,
			}, nil
		}
	}
	if v4Err != nil && !os.IsNotExist(v4Err) {
		return semanticSource{}, exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse semantic file %s: %v", semanticPath, v4Err), exitcode.ExitInvalidArgs)
	}

	docV3, isV3, v3Err := dashboard.LoadSemanticV3Document(wd, appID)
	if isV3 {
		if v3Err != nil {
			return semanticSource{}, exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse legacy Semantic v3 file %s: %v", semanticPath, v3Err), exitcode.ExitInvalidArgs)
		}
		if docV3 != nil {
			return semanticSource{
				Kind:     semanticSourceV3,
				V3:       docV3,
				Markdown: agentproto.RenderSemanticMarkdown(docV3),
				FilePath: semanticPath,
			}, nil
		}
	}
	if v3Err != nil && !os.IsNotExist(v3Err) {
		return semanticSource{}, exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse legacy Semantic v3 file %s: %v", semanticPath, v3Err), exitcode.ExitInvalidArgs)
	}

	return semanticSource{}, nil
}

func evidenceV3Summary(idx *evidence.EvidenceIndexV3) evidence.EvidenceSummary {
	if idx == nil {
		return evidence.EvidenceSummary{}
	}
	return evidence.EvidenceSummary{
		TotalPages:      len(idx.Routes),
		TotalComponents: len(idx.Components),
		TotalControls:   len(idx.Controls),
		TotalGaps:       len(idx.RuntimeVerifyQueue),
	}
}

func renderSemanticV4Markdown(doc *agentproto.SemanticV4Document) string {
	if doc == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("# %s App Semantic Spec (Schema %s)\n\n", doc.AppID, doc.SchemaVersion))
	b.WriteString(fmt.Sprintf("- app_id: %s\n", doc.AppID))
	b.WriteString(fmt.Sprintf("- dict_version: %s\n", doc.DictVersion))
	b.WriteString(fmt.Sprintf("- rules_version: %s\n", doc.RulesVersion))
	b.WriteString(fmt.Sprintf("- source_tree_hash: %s\n", doc.SourceTreeHash))
	b.WriteString(fmt.Sprintf("- conservation_ledger: participating=%d expected=%d processed=%d silent_skipped=%d display_only=%d\n\n",
		doc.ConservationLedger.Participating,
		doc.ConservationLedger.Expected,
		doc.ConservationLedger.Processed,
		doc.ConservationLedger.SilentSkipped,
		doc.ConservationLedger.DisplayOnly,
	))

	if doc.ProductProfile.CoreValueProp != "" || doc.ProductProfile.TargetAudience != "" {
		b.WriteString("## Product Profile\n\n")
		if doc.ProductProfile.AppType != "" {
			b.WriteString(fmt.Sprintf("- App Type: %s\n", doc.ProductProfile.AppType))
		}
		if doc.ProductProfile.TargetAudience != "" {
			b.WriteString(fmt.Sprintf("- Target Users: %s\n", doc.ProductProfile.TargetAudience))
		}
		if doc.ProductProfile.CoreValueProp != "" {
			b.WriteString(fmt.Sprintf("- Core Value: %s\n", doc.ProductProfile.CoreValueProp))
		}
		if doc.ProductProfile.AhaMoment != "" {
			b.WriteString(fmt.Sprintf("- Aha Moment: %s\n", doc.ProductProfile.AhaMoment))
		}
		b.WriteString("\n")
	}

	ctrlByPage := make(map[string][]agentproto.SemanticV4Control)
	for _, c := range doc.Controls {
		ctrlByPage[c.PageIdentify()] = append(ctrlByPage[c.PageIdentify()], c)
	}

	b.WriteString("## Pages & Controls\n\n")
	for _, p := range doc.Pages {
		key := p.Identify()
		b.WriteString(fmt.Sprintf("### %s (%s)\n\n", p.Name, strings.Join(p.Paths, ", ")))
		if p.UserNeed != "" {
			b.WriteString(fmt.Sprintf("- User Need: %s\n", p.UserNeed))
		}
		if p.Description != "" {
			b.WriteString(fmt.Sprintf("- Page Description: %s\n", p.Description))
		}
		if ctrls := ctrlByPage[key]; len(ctrls) > 0 {
			b.WriteString("\n| Control | Evidence ID | Static Status | Purpose |\n")
			b.WriteString("| :--- | :--- | :--- | :--- |\n")
			for _, c := range ctrls {
				purpose := c.Purpose
				if purpose == "" {
					purpose = "unknown: " + c.Unknown
				}
				b.WriteString(fmt.Sprintf("| %s | `%s` | `%s` | %s |\n",
					strings.ReplaceAll(c.Title, "|", "\\|"),
					c.Identify(),
					c.ThreeEvidence.StaticStatus,
					strings.ReplaceAll(purpose, "|", "\\|"),
				))
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

func syncV4EventsContract(wd, appID string, doc *agentproto.SemanticV4Document, idxV3 *evidence.EvidenceIndexV3) (string, error) {
	pagePathByKey := make(map[string]string, len(doc.Pages))
	for _, p := range doc.Pages {
		if k := p.Identify(); k != "" && len(p.Paths) > 0 {
			pagePathByKey[k] = p.Paths[0]
		}
	}
	ctrlByID := make(map[string]evidence.ControlEvidenceV3)
	if idxV3 != nil {
		for _, c := range idxV3.Controls {
			ctrlByID[c.EvidenceID] = c
		}
	}
	defs := make([]contextgen.EventDefinition, 0, len(doc.Controls))
	for _, sc := range doc.Controls {
		if sc.ThreeEvidence.StaticStatus == evidence.StaticStatusDisplayOnly || sc.ThreeEvidence.BubblingContainer || strings.EqualFold(sc.Kind, "display") {
			continue
		}
		eid := sc.Identify()
		routePath := pagePathByKey[sc.PageIdentify()]
		var srcRef, tag string
		var domCandidates []string
		if ec, ok := ctrlByID[eid]; ok {
			if routePath == "" {
				routePath = ec.RoutePath
			}
			srcRef = ec.SourceLoc
			tag = strings.ToLower(strings.TrimSpace(ec.Tag))
			if tag != "" {
				domCandidates = append(domCandidates, tag)
			}
		} else if sc.Locator.CallSite != nil {
			srcRef = fmt.Sprintf("%s:%d", sc.Locator.CallSite.FilePath, sc.Locator.CallSite.Line)
		}
		if routePath == "" {
			routePath = "/"
		}
		defs = append(defs, newEventDefinition(
			deriveSemanticEventID(eid, routePath),
			semanticEventKind(sc.Kind),
			routePath,
			sc.Title,
			sc.Kind,
			"semantic_v4",
			srcRef,
			contextgen.EventBinding{DOMCandidates: domCandidates},
		))
	}
	return contextgen.WriteEventContractDefinitions(wd, appID, defs)
}

func runContextApplyV4(wd, appId string, fileData []byte, targetPathOverride string) error {
	var doc agentproto.SemanticV4Document
	if err := json.Unmarshal(fileData, &doc); err != nil {
		return exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse Semantic v4 JSON: %v", err), exitcode.ExitInvalidArgs)
	}

	if appId == "" && strings.TrimSpace(doc.AppID) != "" {
		appId = strings.TrimSpace(doc.AppID)
	}
	if appId == "" {
		appId, _ = ResolveAppID()
	}
	if appId == "" {
		return exitcode.NewInvalidArgs("Unable to determine target app_id (specify --app-id or include in semantic input)")
	}
	if err := evidence.ValidateAppID(appId); err != nil {
		return exitcode.NewInvalidArgs(err.Error())
	}
	if strings.TrimSpace(doc.AppID) == "" {
		doc.AppID = appId
	}

	contextsDir := filepath.Join(wd, ".loopie", "contexts")
	targetPath := filepath.Join(contextsDir, fmt.Sprintf("%s.semantic.json", appId))
	if strings.TrimSpace(targetPathOverride) != "" {
		targetPath = targetPathOverride
	}

	// Build PathGuard restricting writes strictly to .loopie/contexts
	guard := semanticv4.NewPathGuard(nil, []string{contextsDir}, nil, "context-apply")

	// Load local EvidenceIndexV3 if present to supply source_tree_hash, runtime_verify_queue, title corpus, and control snippets
	evidencePath := filepath.Join(contextsDir, fmt.Sprintf("%s.evidence.json", appId))
	idxV3, isV3Ev, _ := loadEvidenceIndexV3(evidencePath)
	var idxForGate *evidence.EvidenceIndexV3
	if isV3Ev && idxV3 != nil {
		idxForGate = idxV3
	}

	applyRes := semanticv4.ApplySemantics(semanticv4.ApplySemanticsOptions{
		TargetPath: targetPath,
		Guard:      guard,
		GateInput:  semanticv4.BuildGateCheckInput(wd, &doc, idxForGate),
	})

	if applyRes.ExitCode != exitcode.ExitSuccess || applyRes.Err != nil || !applyRes.Written {
		return semanticv4.MapApplyFailure(applyRes, &doc, appId)
	}

	// Persist gate report sidecar (non-fatal if write fails) so downstream dashboard can read DegasReport.D2
	gateReportPath := filepath.Join(contextsDir, fmt.Sprintf("%s.semantic-gate-report.json", appId))
	if reportBytes, mErr := json.MarshalIndent(applyRes.GateResult, "", "  "); mErr == nil {
		_ = os.WriteFile(gateReportPath, reportBytes, 0644)
	}

	// Render authoritative Markdown & sync events contract
	mdSavedPath := contextgen.GetContextFilePath(appId, "", wd)
	mdBaselinePath := filepath.Join(contextsDir, fmt.Sprintf(".%s.md.sha256", appId))
	renderedMD := renderSemanticV4Markdown(&doc)
	if err := contextgen.WriteContextMarkdownWithBaseline(mdSavedPath, mdBaselinePath, []byte(renderedMD)); err != nil {
		return fmt.Errorf("failed to render authoritative v4 context markdown: %w", err)
	}
	eventsSavedPath, err := syncV4EventsContract(wd, appId, &doc, idxV3)
	if err != nil {
		return fmt.Errorf("failed to sync events contract from v4 semantic: %w", err)
	}

	// Update local onboarding state
	updateLocalOnboarding(wd, true)

	relSaved, _ := filepath.Rel(wd, targetPath)
	relMD, _ := filepath.Rel(wd, mdSavedPath)
	relEv, _ := filepath.Rel(wd, eventsSavedPath)
	accounting, balanced := buildAccountingMap(doc.ConservationLedger)
	degasSummary := summarizeDegasReport(applyRes.GateResult.Degas)

	res := map[string]interface{}{
		"ok":                    true,
		"action":                "apply",
		"app_id":                appId,
		"schema_version":        doc.SchemaVersion,
		"dict_version":          doc.DictVersion,
		"rules_version":         doc.RulesVersion,
		"source_tree_hash":      doc.SourceTreeHash,
		"conservation_ledger":   doc.ConservationLedger,
		"accounting":            accounting,
		"balanced":              balanced,
		"has_runtime_reconcile": doc.RuntimeReconcile != nil,
		"semantic_file":         targetPath,
		"rel_semantic_file":     filepath.ToSlash(relSaved),
		"md_file":               mdSavedPath,
		"rel_md_file":           filepath.ToSlash(relMD),
		"events_file":           eventsSavedPath,
		"rel_events_file":       filepath.ToSlash(relEv),
		"pages_count":           len(doc.Pages),
		"controls_count":        len(doc.Controls),
		"gates":                 applyRes.GateResult.Errors,
		"stats":                 applyRes.GateResult.Stats,
		"degas_summary":         degasSummary,
		"report":                applyRes.GateResult,
		"message":               fmt.Sprintf("Successfully validated and applied semantic v4 context for app %s (%d pages, %d controls, dict_version=%s).", appId, len(doc.Pages), len(doc.Controls), doc.DictVersion),
	}

	if isJSONOutput {
		return output.PrintJSON(res)
	}
	fmt.Printf("✅ %s\n", res["message"])
	return nil
}

// buildDashboardSemanticSummary reads local EvidenceIndexV3 and SemanticV4Document (or legacy v3)
// to provide dict_version, conservation ledger, three-evidence counts, and DegasReport.D2 sub-dimension.
func buildDashboardSemanticSummary(dir, appID string) *dashboardSemanticSummary {
	return dashboard.BuildDashboardSemanticSummary(dir, appID)
}
