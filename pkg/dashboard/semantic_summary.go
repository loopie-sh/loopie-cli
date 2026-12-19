package dashboard

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/semanticv4"
)

// ThreeEvidenceSummary is the shared static three-evidence projection.
type ThreeEvidenceSummary = semanticv4.ThreeEvidenceSummary

// DegasSummary is the shared DegasReport projection.
type DegasSummary = semanticv4.DegasSummary

// LegacyUpgradeHintMessage is surfaced whenever a legacy v3 semantic file is
// consumed without the v4-only dimensions.
const LegacyUpgradeHintMessage = "Analyzing a legacy v3 semantic file. Some v4 dimensions (dict_version, conservation ledger, three-evidence accounting, and Degas quality gates) are unavailable; re-run `loopie context generate` with the latest CLI if you need full coverage."

// LegacyV3UnavailableDimensions lists the v4-only dimensions that legacy v3
// files never provide. Never fill these with fabricated zeros.
var LegacyV3UnavailableDimensions = []string{"dict_version", "conservation_ledger", "three_evidence_summary", "degas_summary"}

// SemanticSummary captures the dashboard/status semantic projection.
type SemanticSummary struct {
	SchemaVersion         string                       `json:"schema_version,omitempty"`
	EvidenceSchemaVersion string                       `json:"evidence_schema_version,omitempty"`
	DictVersion           string                       `json:"dict_version,omitempty"`
	DictVersionMatched    bool                         `json:"dict_version_matched"`
	ConservationLedger    *evidence.ConservationLedger `json:"conservation_ledger,omitempty"`
	Accounting            map[string]any               `json:"accounting,omitempty"`
	Balanced              *bool                        `json:"balanced,omitempty"`
	ThreeEvidence         *ThreeEvidenceSummary        `json:"three_evidence_summary,omitempty"`
	Degas                 *DegasSummary                `json:"degas_summary,omitempty"`
	HasRuntimeReconcile   bool                         `json:"has_runtime_reconcile"`
	LegacyV3Detected      bool                         `json:"legacy_v3_detected"`
	LegacyDegraded        bool                         `json:"legacy_degraded,omitempty"`
	AnalysisFeasible      *bool                        `json:"analysis_feasible,omitempty"`
	DegradationMode       string                       `json:"degradation_mode,omitempty"`
	AvailableDimensions   []string                     `json:"available_dimensions,omitempty"`
	UnavailableDimensions []string                     `json:"unavailable_dimensions,omitempty"`
	MissingFields         []string                     `json:"missing_fields,omitempty"`
	InfeasibleReason      string                       `json:"infeasible_reason,omitempty"`
	UpgradeHint           string                       `json:"upgrade_hint,omitempty"`
}

// SemanticAnalysisFeasibility describes whether a requested set of dimensions can be computed
// from the loaded semantic summary without fabricating missing v4 fields.
type SemanticAnalysisFeasibility struct {
	Feasible              bool     `json:"analysis_feasible"`
	LegacyDegraded        bool     `json:"legacy_degraded"`
	DegradationMode       string   `json:"degradation_mode,omitempty"`
	AvailableDimensions   []string `json:"available_dimensions,omitempty"`
	MissingFields         []string `json:"missing_fields,omitempty"`
	UnavailableDimensions []string `json:"unavailable_dimensions,omitempty"`
	InfeasibleReason      string   `json:"infeasible_reason,omitempty"`
	UpgradeHint           string   `json:"upgrade_hint,omitempty"`
}

// IsV4SchemaVersion reports whether a schema_version string identifies v4.
func IsV4SchemaVersion(v string) bool {
	s := strings.TrimSpace(v)
	return s == agentproto.SchemaVersionV4 || s == "semantic/v4"
}

// extractSchemaVersionText recovers schema_version from truncated or otherwise
// malformed JSON so corrupted schema-matching files are still classified.
func extractSchemaVersionText(raw []byte) string {
	key := []byte(`"schema_version"`)
	idx := bytes.Index(raw, key)
	if idx < 0 {
		return ""
	}
	rest := raw[idx+len(key):]
	colon := bytes.IndexByte(rest, ':')
	if colon < 0 {
		return ""
	}
	rest = bytes.TrimLeft(rest[colon+1:], " \t\r\n")
	if len(rest) == 0 || rest[0] != '"' {
		return ""
	}
	rest = rest[1:]
	end := bytes.IndexByte(rest, '"')
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(string(rest[:end]))
}

// LoadEvidenceIndexV3 reads an EvidenceIndexV3 file. The bool reports whether
// the file schema matched v3; a schema match with a parse error returns
// (nil, true, err) so callers can surface corruption explicitly.
func LoadEvidenceIndexV3(path string) (*evidence.EvidenceIndexV3, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	var probe struct {
		SchemaVersion string `json:"schema_version"`
	}
	probeErr := json.Unmarshal(raw, &probe)
	schema := strings.TrimSpace(probe.SchemaVersion)
	if probeErr != nil {
		schema = extractSchemaVersionText(raw)
	}
	if schema != evidence.SchemaVersionV3 {
		if probeErr != nil && schema == "" {
			return nil, false, probeErr
		}
		return nil, false, nil
	}
	var idx evidence.EvidenceIndexV3
	if err := json.Unmarshal(raw, &idx); err != nil {
		return nil, true, err
	}
	return &idx, true, nil
}

// LoadSemanticV4Document reads a local v4 semantic document. The bool reports
// whether the file schema matched v4; a schema match with a parse error returns
// (nil, true, err) so callers can surface corruption explicitly.
func LoadSemanticV4Document(wd, appID string) (*agentproto.SemanticV4Document, bool, error) {
	semanticPath := filepath.Join(wd, ".loopie", "contexts", fmt.Sprintf("%s.semantic.json", appID))
	raw, err := os.ReadFile(semanticPath)
	if err != nil {
		return nil, false, err
	}
	var probe struct {
		SchemaVersion string `json:"schema_version"`
	}
	probeErr := json.Unmarshal(raw, &probe)
	schema := strings.TrimSpace(probe.SchemaVersion)
	if probeErr != nil {
		schema = extractSchemaVersionText(raw)
	}
	if !IsV4SchemaVersion(schema) {
		if probeErr != nil && schema == "" {
			return nil, false, probeErr
		}
		return nil, false, nil
	}
	var doc agentproto.SemanticV4Document
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, true, err
	}
	return &doc, true, nil
}

// LoadSemanticV3Document reads a local v3 semantic document. The bool reports
// whether the file schema matched v3; a schema match with a parse error returns
// (nil, true, err) so callers can surface corruption explicitly.
func LoadSemanticV3Document(wd, appID string) (*agentproto.AgentSemanticInput, bool, error) {
	semanticPath := filepath.Join(wd, ".loopie", "contexts", fmt.Sprintf("%s.semantic.json", appID))
	raw, err := os.ReadFile(semanticPath)
	if err != nil {
		return nil, false, err
	}
	var probe struct {
		SchemaVersion string `json:"schema_version"`
	}
	probeErr := json.Unmarshal(raw, &probe)
	schema := strings.TrimSpace(probe.SchemaVersion)
	if probeErr != nil {
		schema = extractSchemaVersionText(raw)
	}
	if !agentproto.IsV3Schema(schema) {
		if probeErr != nil && schema == "" {
			return nil, false, probeErr
		}
		return nil, false, nil
	}
	var doc agentproto.AgentSemanticInput
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, true, err
	}
	return &doc, true, nil
}

// ContextArtifacts is the shared read-only snapshot of local context files.
type ContextArtifacts struct {
	EvidenceV3        *evidence.EvidenceIndexV3
	EvidenceV3Matched bool
	EvidenceV3Err     error
	LegacyEvidence    *evidence.EvidenceIndex
	LegacyEvidenceErr error

	SemanticV4        *agentproto.SemanticV4Document
	SemanticV4Matched bool
	SemanticV4Err     error
	SemanticV3        *agentproto.AgentSemanticInput
	SemanticV3Matched bool
	SemanticV3Err     error
	LegacySemantic    *agentproto.AgentSemanticInput
	LegacySemanticErr error
}

// LoadContextArtifacts loads the local evidence and semantic artifacts without
// modifying disk. Missing files yield nil artifacts; schema-matched but corrupt
// files expose a non-nil error and Matched=true.
func LoadContextArtifacts(dir, appID string) ContextArtifacts {
	var a ContextArtifacts
	contextsDir := filepath.Join(dir, ".loopie", "contexts")
	evidencePath := filepath.Join(contextsDir, fmt.Sprintf("%s.evidence.json", appID))

	idxV3, isV3, v3Err := LoadEvidenceIndexV3(evidencePath)
	a.EvidenceV3Matched = isV3
	if isV3 {
		a.EvidenceV3Err = v3Err
		if v3Err == nil {
			a.EvidenceV3 = idxV3
		}
	} else if idx, lerr := evidence.LoadEvidenceIndex(evidencePath); lerr == nil {
		a.LegacyEvidence = idx
	} else {
		a.LegacyEvidenceErr = lerr
	}

	docV4, isV4, v4Err := LoadSemanticV4Document(dir, appID)
	a.SemanticV4Matched = isV4
	if isV4 {
		a.SemanticV4Err = v4Err
		if v4Err == nil {
			a.SemanticV4 = docV4
		}
		return a
	}

	docV3, isV3Sem, v3SemErr := LoadSemanticV3Document(dir, appID)
	a.SemanticV3Matched = isV3Sem
	if isV3Sem {
		a.SemanticV3Err = v3SemErr
		if v3SemErr == nil {
			a.SemanticV3 = docV3
		}
		return a
	}

	if legacy, lerr := agentproto.LoadSemanticOutput(dir, appID); lerr == nil {
		a.LegacySemantic = legacy
	} else {
		a.LegacySemanticErr = lerr
	}
	return a
}

// BuildAccountingMap renders the conservation ledger accounting view.
func BuildAccountingMap(ledger evidence.ConservationLedger) (map[string]any, bool) {
	return semanticv4.BuildAccountingMap(ledger)
}

// SummarizeThreeEvidenceFromControls counts three-evidence states over V3 controls.
func SummarizeThreeEvidenceFromControls(controls []evidence.ControlEvidenceV3, queueLen int) ThreeEvidenceSummary {
	return semanticv4.SummarizeThreeEvidenceFromControls(controls, queueLen)
}

// SummarizeThreeEvidenceFromV4Controls counts three-evidence states over V4 controls.
func SummarizeThreeEvidenceFromV4Controls(controls []agentproto.SemanticV4Control) ThreeEvidenceSummary {
	var s ThreeEvidenceSummary
	for _, c := range controls {
		if c.ThreeEvidence.BubblingContainer {
			s.BubblingContainer++
		}
		switch c.ThreeEvidence.StaticStatus {
		case evidence.StaticStatusConfirmedInteractive:
			s.ConfirmedInteractive++
		case evidence.StaticStatusUnknown:
			s.Unknown++
			s.RuntimeVerifyQueueCount++
		case evidence.StaticStatusDisplayOnly:
			s.DisplayOnly++
		}
	}
	return s
}

// SummarizeDegasReport projects a DegasReport into its summary.
func SummarizeDegasReport(rep semanticv4.DegasReport) *DegasSummary {
	return semanticv4.SummarizeDegasReport(rep)
}

// LegacyDegradedUnavailableDimensions computes the unavailable v4 dimensions
// for a legacy semantic file in canonical order.
func LegacyDegradedUnavailableDimensions(dictVersion string, hasLedger, hasThreeEvidence, hasDegas bool) []string {
	unavailable := make([]string, 0, len(LegacyV3UnavailableDimensions))
	if strings.TrimSpace(dictVersion) == "" {
		unavailable = append(unavailable, "dict_version")
	}
	if !hasLedger {
		unavailable = append(unavailable, "conservation_ledger")
	}
	if !hasThreeEvidence {
		unavailable = append(unavailable, "three_evidence_summary")
	}
	if !hasDegas {
		unavailable = append(unavailable, "degas_summary")
	}
	return unavailable
}

// LegacyAvailableDimensions lists the usable dimensions of a legacy semantic file.
func LegacyAvailableDimensions(semLegacy *agentproto.AgentSemanticInput) []string {
	if semLegacy == nil {
		return nil
	}
	var available []string
	if strings.TrimSpace(semLegacy.ProductProfile.CoreValueProp) != "" ||
		strings.TrimSpace(semLegacy.ProductProfile.TargetAudience) != "" ||
		strings.TrimSpace(semLegacy.ProductProfile.AppType) != "" ||
		strings.TrimSpace(semLegacy.ProductProfile.AhaMoment) != "" {
		available = append(available, "product_profile")
	}
	if len(semLegacy.Pages) > 0 {
		available = append(available, "pages")
	}
	if len(semLegacy.Controls) > 0 || len(semLegacy.ControlSemantics) > 0 {
		available = append(available, "controls")
	}
	if len(semLegacy.CoreTasks) > 0 {
		available = append(available, "core_tasks")
	}
	return available
}

// EvaluateSemanticAnalysisFeasibility checks whether requiredDimensions are present in summary.
// Missing v4 fields are NEVER coerced to zero; callers receive a structured degradation verdict.
func EvaluateSemanticAnalysisFeasibility(summary *SemanticSummary, requiredDimensions []string) SemanticAnalysisFeasibility {
	if summary == nil {
		return SemanticAnalysisFeasibility{
			Feasible:         false,
			DegradationMode:  "infeasible",
			MissingFields:    append([]string(nil), requiredDimensions...),
			InfeasibleReason: "Local semantic file not found; cannot run the requested semantic analysis without guessing. Run `loopie context generate` and `loopie context apply` first.",
			UpgradeHint:      LegacyUpgradeHintMessage,
		}
	}

	hasDim := func(dim string) bool {
		switch strings.ToLower(strings.TrimSpace(dim)) {
		case "dict_version":
			return strings.TrimSpace(summary.DictVersion) != ""
		case "conservation_ledger", "accounting", "balanced":
			return summary.ConservationLedger != nil
		case "three_evidence", "three_evidence_summary":
			return summary.ThreeEvidence != nil
		case "degas", "degas_summary":
			return summary.Degas != nil
		case "runtime_reconcile":
			return summary.HasRuntimeReconcile
		default:
			for _, avail := range summary.AvailableDimensions {
				if strings.EqualFold(avail, dim) {
					return true
				}
			}
			return !summary.LegacyDegraded
		}
	}

	var missing []string
	for _, req := range requiredDimensions {
		if !hasDim(req) {
			missing = append(missing, req)
		}
	}

	if len(missing) == 0 {
		mode := ""
		if summary.LegacyDegraded {
			mode = "partial"
		}
		return SemanticAnalysisFeasibility{
			Feasible:              true,
			LegacyDegraded:        summary.LegacyDegraded,
			DegradationMode:       mode,
			AvailableDimensions:   append([]string(nil), summary.AvailableDimensions...),
			UnavailableDimensions: append([]string(nil), summary.UnavailableDimensions...),
			UpgradeHint:           summary.UpgradeHint,
		}
	}

	return SemanticAnalysisFeasibility{
		Feasible:              false,
		LegacyDegraded:        summary.LegacyDegraded || summary.LegacyV3Detected,
		DegradationMode:       "infeasible",
		AvailableDimensions:   append([]string(nil), summary.AvailableDimensions...),
		MissingFields:         missing,
		UnavailableDimensions: missing,
		InfeasibleReason:      fmt.Sprintf("Legacy semantic file is missing required v4 fields (%s); this analysis cannot be performed without guessing. Re-run with the latest CLI or compare only available dimensions.", strings.Join(missing, ", ")),
		UpgradeHint:           LegacyUpgradeHintMessage,
	}
}

// BuildDashboardSemanticSummary reads local EvidenceIndexV3 and SemanticV4Document (or legacy v3)
// to provide dict_version, conservation ledger, three-evidence counts, and DegasReport.D2 sub-dimension.
func BuildDashboardSemanticSummary(dir, appID string) *SemanticSummary {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(appID) == "" {
		return nil
	}
	contextsDir := filepath.Join(dir, ".loopie", "contexts")
	gateReportPath := filepath.Join(contextsDir, fmt.Sprintf("%s.semantic-gate-report.json", appID))

	artifacts := LoadContextArtifacts(dir, appID)
	var summary SemanticSummary
	hasAny := false

	if idxV3 := artifacts.EvidenceV3; idxV3 != nil {
		hasAny = true
		summary.EvidenceSchemaVersion = idxV3.SchemaVersion
		summary.DictVersion = idxV3.DictVersion
		summary.DictVersionMatched = idxV3.DictVersion == assets.DictVersion()
		ledger := idxV3.ConservationLedger
		summary.ConservationLedger = &ledger
		acc, bal := BuildAccountingMap(ledger)
		summary.Accounting = acc
		summary.Balanced = &bal
		te := SummarizeThreeEvidenceFromControls(idxV3.Controls, len(idxV3.RuntimeVerifyQueue))
		summary.ThreeEvidence = &te
		if idxV3.RuntimeReconcile != nil {
			summary.HasRuntimeReconcile = true
		}
	}

	legacySem := artifacts.SemanticV3
	if legacySem == nil {
		legacySem = artifacts.LegacySemantic
	}

	if docV4 := artifacts.SemanticV4; docV4 != nil {
		hasAny = true
		summary.SchemaVersion = docV4.SchemaVersion
		summary.DictVersion = docV4.DictVersion
		summary.DictVersionMatched = docV4.DictVersion == assets.DictVersion()
		ledger := docV4.ConservationLedger
		summary.ConservationLedger = &ledger
		acc, bal := BuildAccountingMap(ledger)
		summary.Accounting = acc
		summary.Balanced = &bal
		if summary.ThreeEvidence == nil {
			te := SummarizeThreeEvidenceFromV4Controls(docV4.Controls)
			summary.ThreeEvidence = &te
		}
		if docV4.RuntimeReconcile != nil {
			summary.HasRuntimeReconcile = true
		}

		// Prefer saved gate report's DegasReport (including D2 sub-dimension); otherwise compute live.
		var gateRes semanticv4.GateCheckResult
		if raw, rerr := os.ReadFile(gateReportPath); rerr == nil && json.Unmarshal(raw, &gateRes) == nil && (gateRes.Degas.D1.Denominator > 0 || gateRes.Degas.D2.Passed || len(gateRes.Degas.D2.Hits) > 0) {
			summary.Degas = SummarizeDegasReport(gateRes.Degas)
		} else {
			degasControls := make([]semanticv4.DegasControl, 0, len(docV4.Controls))
			for _, ctrl := range docV4.Controls {
				degasControls = append(degasControls, semanticv4.DegasControl{
					ElementID: ctrl.Identify(),
					PageID:    ctrl.PageIdentify(),
					Name:      ctrl.Title,
					Title:     ctrl.Title,
					Purpose:   ctrl.Purpose,
				})
			}
			rep := semanticv4.RunDegasChecks(degasControls, semanticv4.DegasContext{})
			summary.Degas = SummarizeDegasReport(rep)
		}
	} else if legacySem != nil {
		hasAny = true
		summary.SchemaVersion = legacySem.SchemaVersion
		summary.LegacyV3Detected = agentproto.IsV3Schema(legacySem.SchemaVersion)
		summary.LegacyDegraded = true

		// Identify which v4-only dimensions are genuinely absent (never fill with 0)
		unavailable := LegacyDegradedUnavailableDimensions(
			summary.DictVersion,
			summary.ConservationLedger != nil,
			summary.ThreeEvidence != nil,
			summary.Degas != nil,
		)
		summary.UnavailableDimensions = unavailable
		summary.MissingFields = append([]string(nil), unavailable...)

		// Identify usable legacy dimensions
		available := LegacyAvailableDimensions(legacySem)
		summary.AvailableDimensions = available
		summary.UpgradeHint = LegacyUpgradeHintMessage

		if len(available) > 0 {
			feasible := true
			summary.AnalysisFeasible = &feasible
			summary.DegradationMode = "partial"
		} else {
			feasible := false
			summary.AnalysisFeasible = &feasible
			summary.DegradationMode = "infeasible"
			summary.InfeasibleReason = fmt.Sprintf(
				"Legacy semantic file lacks usable product profile, pages, or controls and is missing v4 fields (%s); analysis is infeasible without guessing. Re-run with the latest CLI or compare only available dimensions.",
				strings.Join(unavailable, ", "),
			)
		}
	}

	if !hasAny {
		return nil
	}
	return &summary
}
