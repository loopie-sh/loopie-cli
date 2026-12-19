package evidence

import (
	"fmt"
	"slices"
	"strings"

	"github.com/loopie/cli/pkg/assets"
)

const (
	// SchemaVersionV3 is the frozen EvidenceIndex v3 contract version.
	SchemaVersionV3 = "3.0.0"
	// RulesVersionV4 is the static/gate ruleset version anchor for R5 unification.
	RulesVersionV4 = "r5-rules-v1"
)

const (
	// Static three-evidence tri-state values (B6).
	EvidenceStateConfirmed = "confirmed"
	EvidenceStateAbsent    = "absent"
	EvidenceStateUnknown   = "unknown"

	// Static classification statuses derived from three-evidence accounting (B6).
	StaticStatusConfirmedInteractive = "confirmed_interactive"
	StaticStatusDisplayOnly          = "display_only"
	StaticStatusUnknown              = "unknown"

	// Penetration locator types aligned with semantic_dict.v1.json (B1).
	LocatorTypeLoopieID = "loopie_id"
	LocatorTypeRoleName = "role+name"
)

// VersionContentLock pins schema, dictionary, ruleset, and source tree hash
// so downstream artifacts cannot drift silently.
type VersionContentLock struct {
	SchemaVersion  string `json:"schema_version"`
	DictVersion    string `json:"dict_version"`
	RulesVersion   string `json:"rules_version"`
	SourceTreeHash string `json:"source_tree_hash"`
}

// NewVersionContentLock constructs a VersionContentLock pre-populated with
// the embedded single-source semantic dictionary version and ruleset anchor.
func NewVersionContentLock(schemaVersion, sourceTreeHash string) VersionContentLock {
	return VersionContentLock{
		SchemaVersion:  strings.TrimSpace(schemaVersion),
		DictVersion:    assets.DictVersion(),
		RulesVersion:   RulesVersionV4,
		SourceTreeHash: strings.TrimSpace(sourceTreeHash),
	}
}

// Validate checks that all lock fields are populated, schema_version matches
// expectedSchemaVersion (if provided), and dict_version matches the embedded dictionary.
func (v VersionContentLock) Validate(expectedSchemaVersion string) error {
	sv := strings.TrimSpace(v.SchemaVersion)
	if sv == "" {
		return fmt.Errorf("version_lock: schema_version is required")
	}
	if expectedSchemaVersion != "" && sv != expectedSchemaVersion {
		return fmt.Errorf("version_lock: schema_version %q does not match expected %q", sv, expectedSchemaVersion)
	}
	dv := strings.TrimSpace(v.DictVersion)
	expectedDict := assets.DictVersion()
	if dv == "" {
		return fmt.Errorf("version_lock: dict_version is required (expected %q)", expectedDict)
	}
	if dv != expectedDict {
		return fmt.Errorf("version_lock: dict_version %q drifted from embedded %q", dv, expectedDict)
	}
	if strings.TrimSpace(v.RulesVersion) == "" {
		return fmt.Errorf("version_lock: rules_version is required")
	}
	if strings.TrimSpace(v.SourceTreeHash) == "" {
		return fmt.Errorf("version_lock: source_tree_hash is required")
	}
	return nil
}

// ConservationLedger enforces denominator conservation across static and runtime stages.
// Invariant: all counts >= 0, expected == processed + silent_skipped, and silent_skipped == 0.
type ConservationLedger struct {
	Participating    int `json:"participating"`
	Expected         int `json:"expected"`
	Processed        int `json:"processed"`
	SilentSkipped    int `json:"silent_skipped"`
	DisplayOnly      int `json:"display_only"`
	UnreferencedFile int `json:"unreferenced_file"`
	Gated            int `json:"gated"`
}

// Validate enforces non-negative counts, denominator conservation, and zero silent skips.
func (c ConservationLedger) Validate() error {
	checks := []struct {
		name string
		val  int
	}{
		{"participating", c.Participating},
		{"expected", c.Expected},
		{"processed", c.Processed},
		{"silent_skipped", c.SilentSkipped},
		{"display_only", c.DisplayOnly},
		{"unreferenced_file", c.UnreferencedFile},
		{"gated", c.Gated},
	}
	for _, item := range checks {
		if item.val < 0 {
			return fmt.Errorf("conservation_ledger: %s cannot be negative (%d)", item.name, item.val)
		}
	}
	if c.Expected != c.Processed+c.SilentSkipped {
		return fmt.Errorf(
			"conservation_ledger: expected (%d) != processed (%d) + silent_skipped (%d)",
			c.Expected, c.Processed, c.SilentSkipped,
		)
	}
	if c.SilentSkipped != 0 {
		return fmt.Errorf("conservation_ledger: silent_skipped must be 0 (got %d)", c.SilentSkipped)
	}
	return nil
}

// StaticThreeEvidence records independent B6 static interactivity evidence for a control.
type StaticThreeEvidence struct {
	ClickBinding       string `json:"click_binding"`
	InteractiveRole    string `json:"interactive_role"`
	KeyboardFocusable  string `json:"keyboard_focusable"`
	BubblingContainer  bool   `json:"bubbling_container"`
	StaticStatus       string `json:"static_status"`
	NeedsRuntimeVerify bool   `json:"needs_runtime_verify"`
}

// Validate checks that each evidence field and static_status use canonical values.
func (e StaticThreeEvidence) Validate() error {
	for _, item := range []struct {
		name string
		val  string
	}{
		{"click_binding", e.ClickBinding},
		{"interactive_role", e.InteractiveRole},
		{"keyboard_focusable", e.KeyboardFocusable},
	} {
		if !isValidEvidenceState(item.val) {
			return fmt.Errorf("three_evidence: invalid %s %q (must be confirmed/absent/unknown)", item.name, item.val)
		}
	}
	switch e.StaticStatus {
	case StaticStatusConfirmedInteractive, StaticStatusDisplayOnly, StaticStatusUnknown:
	default:
		return fmt.Errorf("three_evidence: invalid static_status %q", e.StaticStatus)
	}
	if e.StaticStatus == StaticStatusUnknown && !e.NeedsRuntimeVerify {
		return fmt.Errorf("three_evidence: static_status unknown must set needs_runtime_verify=true")
	}
	if e.BubblingContainer && e.StaticStatus == StaticStatusConfirmedInteractive {
		return fmt.Errorf("three_evidence: bubbling_container=true cannot coexist with static_status=%q", StaticStatusConfirmedInteractive)
	}
	return nil
}

func isValidEvidenceState(s string) bool {
	return s == EvidenceStateConfirmed || s == EvidenceStateAbsent || s == EvidenceStateUnknown
}

// SourceLocation pinpoints a file and line (with optional column/end_line) in source code.
type SourceLocation struct {
	FilePath string `json:"file_path"`
	Line     int    `json:"line"`
	Column   int    `json:"column,omitempty"`
	EndLine  int    `json:"end_line,omitempty"`
}

// PenetrationLocator captures B1 identity and dual-location (call site + render site)
// tracking, preserving legacy manual IDs and marking passthrough fallbacks as approximate.
type PenetrationLocator struct {
	LoopieID  string          `json:"loopie_id,omitempty"`
	LegacyID    string          `json:"legacy_id,omitempty"`
	CallSite    *SourceLocation `json:"call_site,omitempty"`
	RenderSite  *SourceLocation `json:"render_site,omitempty"`
	Approximate bool            `json:"approximate"`
	LocatorType string          `json:"locator_type"`
}

// Validate checks that locator_type is allowed by the embedded semantic dictionary
// and that loopie_id (when present or required) matches the dictionary short-ID format.
func (p PenetrationLocator) Validate() error {
	allowedTypes := assets.GetSemanticDictionary().Locators.Types
	if !slices.Contains(allowedTypes, p.LocatorType) {
		return fmt.Errorf("locator: invalid locator_type %q (allowed: %v)", p.LocatorType, allowedTypes)
	}
	if p.LocatorType == LocatorTypeLoopieID && strings.TrimSpace(p.LoopieID) == "" {
		return fmt.Errorf("locator: locator_type %q requires non-empty loopie_id", LocatorTypeLoopieID)
	}
	if strings.TrimSpace(p.LoopieID) != "" && !assets.IsValidShortID(p.LoopieID) {
		return fmt.Errorf("locator: invalid loopie_id format %q", p.LoopieID)
	}
	if p.CallSite != nil {
		if strings.TrimSpace(p.CallSite.FilePath) == "" || p.CallSite.Line <= 0 {
			return fmt.Errorf("locator: call_site requires non-empty file_path and line > 0 (got file_path=%q, line=%d)", p.CallSite.FilePath, p.CallSite.Line)
		}
	}
	if p.RenderSite != nil {
		if strings.TrimSpace(p.RenderSite.FilePath) == "" || p.RenderSite.Line <= 0 {
			return fmt.Errorf("locator: render_site requires non-empty file_path and line > 0 (got file_path=%q, line=%d)", p.RenderSite.FilePath, p.RenderSite.Line)
		}
	}
	return nil
}

// WriteGateReceipt records write-request guard metrics collected during runtime lab runs.
type WriteGateReceipt struct {
	Blocked           int `json:"blocked"`
	MistakenlyAllowed int `json:"mistakenly_allowed"`
	DestructiveClicks int `json:"destructive_clicks"`
}

// Validate ensures write gate counts are non-negative.
func (w WriteGateReceipt) Validate() error {
	if w.Blocked < 0 || w.MistakenlyAllowed < 0 || w.DestructiveClicks < 0 {
		return fmt.Errorf(
			"write_gate: counts cannot be negative (blocked=%d, mistakenly_allowed=%d, destructive_clicks=%d)",
			w.Blocked, w.MistakenlyAllowed, w.DestructiveClicks,
		)
	}
	return nil
}

// RuntimeReconcile holds optional runtime reconciliation and acceptance artifacts
// (omitted in production static-only runs, required in semantic lab runs).
type RuntimeReconcile struct {
	GreenConfirmedCount int              `json:"green_confirmed_count"`
	OrangeInferredCount int              `json:"orange_inferred_count"`
	GatedRoutes         []string         `json:"gated_routes,omitempty"`
	WriteGate           WriteGateReceipt `json:"write_gate"`
	DenoisedStates      int              `json:"denoised_states"`
	LieDetectorReceipt  string           `json:"lie_detector_receipt,omitempty"`
	Screenshots         []string         `json:"screenshots,omitempty"`
	HTMLGalleryIndex    string           `json:"html_gallery_index,omitempty"`
}

// Validate checks structural invariants on runtime reconciliation metrics.
func (r *RuntimeReconcile) Validate() error {
	if r == nil {
		return nil
	}
	if r.GreenConfirmedCount < 0 {
		return fmt.Errorf("runtime_reconcile: green_confirmed_count cannot be negative (%d)", r.GreenConfirmedCount)
	}
	if r.OrangeInferredCount < 0 {
		return fmt.Errorf("runtime_reconcile: orange_inferred_count cannot be negative (%d)", r.OrangeInferredCount)
	}
	if r.DenoisedStates < 0 {
		return fmt.Errorf("runtime_reconcile: denoised_states cannot be negative (%d)", r.DenoisedStates)
	}
	return r.WriteGate.Validate()
}

// ControlEvidenceV3 extends ControlEvidence with B6 three-evidence accounting
// and B1 penetration locator metadata.
type ControlEvidenceV3 struct {
	ControlEvidence
	ThreeEvidence StaticThreeEvidence `json:"three_evidence"`
	Locator       PenetrationLocator  `json:"locator"`
}

// EvidenceIndexV3 is the frozen v3.0.0 evidence index contract.
type EvidenceIndexV3 struct {
	VersionContentLock
	AppID              string              `json:"app_id"`
	AppName            string              `json:"app_name,omitempty"`
	GeneratedAt        string              `json:"generated_at"`
	SourceCommit       string              `json:"source_commit,omitempty"`
	ConservationLedger ConservationLedger  `json:"conservation_ledger"`
	ProjectIdentity    ProjectIdentity     `json:"project_identity"`
	Routes             []RouteEvidence     `json:"routes"`
	Components         []ComponentEvidence `json:"components,omitempty"`
	Controls           []ControlEvidenceV3 `json:"controls"`
	RuntimeVerifyQueue []string            `json:"runtime_verify_queue"`
	RuntimeReconcile   *RuntimeReconcile   `json:"runtime_reconcile,omitempty"`
}

// ValidateContract enforces the EvidenceIndex v3 data contract:
// 1. VersionContentLock valid with SchemaVersionV3 and embedded DictVersion.
// 2. AppID non-empty.
// 3. ConservationLedger balanced with silent_skipped == 0.
// 4. Every control has valid ThreeEvidence and Locator; every static unknown control
//    is explicitly listed in RuntimeVerifyQueue (never silently dropped).
// 5. RuntimeReconcile (when present) has valid non-negative metrics.
func (idx *EvidenceIndexV3) ValidateContract() error {
	if idx == nil {
		return fmt.Errorf("evidence_index_v3: index cannot be nil")
	}
	if err := idx.VersionContentLock.Validate(SchemaVersionV3); err != nil {
		return err
	}
	if strings.TrimSpace(idx.AppID) == "" {
		return fmt.Errorf("evidence_index_v3: app_id is required")
	}
	if err := idx.ConservationLedger.Validate(); err != nil {
		return err
	}

	queueSet := make(map[string]bool, len(idx.RuntimeVerifyQueue))
	for _, id := range idx.RuntimeVerifyQueue {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			return fmt.Errorf("evidence_index_v3: runtime_verify_queue contains empty control id")
		}
		queueSet[trimmed] = true
	}

	seenControls := make(map[string]bool, len(idx.Controls))
	for i, ctrl := range idx.Controls {
		id := strings.TrimSpace(ctrl.EvidenceID)
		if id == "" {
			return fmt.Errorf("evidence_index_v3: controls[%d] missing evidence_id", i)
		}
		if seenControls[id] {
			return fmt.Errorf("evidence_index_v3: duplicate control evidence_id %q", id)
		}
		seenControls[id] = true

		if err := ctrl.ThreeEvidence.Validate(); err != nil {
			return fmt.Errorf("evidence_index_v3: control %q: %w", id, err)
		}
		if err := ctrl.Locator.Validate(); err != nil {
			return fmt.Errorf("evidence_index_v3: control %q: %w", id, err)
		}
		if ctrl.ThreeEvidence.StaticStatus == StaticStatusUnknown || ctrl.ThreeEvidence.NeedsRuntimeVerify {
			if !queueSet[id] {
				return fmt.Errorf("evidence_index_v3: unknown/verify-needed control %q must be listed in runtime_verify_queue", id)
			}
		}
	}

	for _, id := range idx.RuntimeVerifyQueue {
		trimmed := strings.TrimSpace(id)
		if !seenControls[trimmed] {
			return fmt.Errorf("evidence_index_v3: runtime_verify_queue contains dangling control id %q not present in controls", trimmed)
		}
	}

	if idx.RuntimeReconcile != nil {
		if err := idx.RuntimeReconcile.Validate(); err != nil {
			return err
		}
	}
	return nil
}
