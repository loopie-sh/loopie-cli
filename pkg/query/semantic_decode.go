package query

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/loopie/cli/pkg/contextgen"
)

const (
	// DriftAlertMessage is the canonical UI redesign warning surfaced when unresolved clicks spike.
	DriftAlertMessage = "UI may have changed; re-run loopie to refresh the semantic dictionary."
	// DriftSuggestedCommand is the recommended CLI command to refresh the semantic dictionary.
	DriftSuggestedCommand = "loopie context generate && loopie context export --source bundle"

	// Default drift detection thresholds (deterministic and testable).
	DefaultDriftMinSampleSize   = 20.0
	DefaultDriftAbsThreshold    = 0.20 // 20% unresolved ratio
	DefaultDriftDeltaThreshold  = 0.15 // +15 percentage points over baseline
	DefaultDriftRatioMultiplier = 2.0  // >= 2.0x baseline unresolved ratio
	DefaultDriftBaselineRatio   = 0.05 // 5% default baseline when no historical baseline is provided
)

// SemanticEventRecord represents one cloud event/click aggregate row carrying semantic metadata.
type SemanticEventRecord struct {
	SemanticEventID string  `json:"semantic_event_id,omitempty"`
	BindingSource   string  `json:"binding_source,omitempty"`
	ContextVersion  string  `json:"context_version,omitempty"`
	PolicyStatus    string  `json:"policy_status,omitempty"` // active | disabled | policy_dropped | dropped | sampled_out
	DropReason      string  `json:"drop_reason,omitempty"`
	Route           string  `json:"route,omitempty"`
	Count           float64 `json:"count"`
	Timestamp       string  `json:"timestamp,omitempty"`
}

// DecodedSemanticEvent is the version-aware interpretation of one cloud event record.
type DecodedSemanticEvent struct {
	SemanticEventID  string   `json:"semantic_event_id,omitempty"`
	CanonicalEventID string   `json:"canonical_event_id,omitempty"`
	BindingSource    string   `json:"binding_source,omitempty"`
	ContextVersion   string   `json:"context_version,omitempty"`
	ResolvedVersion  string   `json:"resolved_version,omitempty"`
	MatchedVersions  []string `json:"matched_versions,omitempty"`
	Classification   string   `json:"classification"`    // semantic_bound | unbound_native | policy_gap | ambiguous_version | unresolved
	ResolutionStatus string   `json:"resolution_status"` // resolved | resolved_alias | resolved_unversioned_unique | ambiguous_version | unknown_version | unresolved | policy_gap
	Label            string   `json:"label,omitempty"`
	RouteTemplate    string   `json:"route_template,omitempty"`
	PolicyStatus     string   `json:"policy_status,omitempty"`
	DropReason       string   `json:"drop_reason,omitempty"`
	Count            float64  `json:"count"`
	Note             string   `json:"note,omitempty"`
}

// ThreeStateBreakdown explicitly separates bound semantic controls, unbound native clicks,
// and data disabled/dropped by cloud policy so missing data is never misread as "users didn't click".
type ThreeStateBreakdown struct {
	SemanticBoundClicks    float64 `json:"semantic_bound_clicks"`
	UnboundNativeClicks    float64 `json:"unbound_native_clicks"`
	PolicyGapClicks        float64 `json:"policy_gap_clicks"`
	AmbiguousVersionClicks float64 `json:"ambiguous_version_clicks,omitempty"`
	TotalObservedClicks    float64 `json:"total_observed_clicks"`
}

// UnresolvedDriftAlert captures the UI redesign / dictionary staleness alert when unresolved clicks surge.
type UnresolvedDriftAlert struct {
	Triggered               bool    `json:"triggered"`
	Message                 string  `json:"message,omitempty"`
	SuggestedCommand        string  `json:"suggested_command,omitempty"`
	CurrentUnresolvedRatio  float64 `json:"current_unresolved_ratio"`
	BaselineUnresolvedRatio float64 `json:"baseline_unresolved_ratio"`
	DeltaRatio              float64 `json:"delta_ratio"`
	UnresolvedClicks        float64 `json:"unresolved_clicks"`
	EvaluableClicks         float64 `json:"evaluable_clicks"`
}

// DriftDetectionConfig controls unresolved surge detection thresholds.
type DriftDetectionConfig struct {
	BaselineUnresolvedRatio float64
	HasBaseline             bool
	MinSampleSize           float64
	AbsThreshold            float64
	DeltaThreshold          float64
	RatioMultiplier         float64
}

// SemanticDiagnostics summarizes version-aware event decoding, policy gap transparency, and drift alerts.
type SemanticDiagnostics struct {
	ThreeState            ThreeStateBreakdown    `json:"three_state_breakdown"`
	HasPolicyGap          bool                   `json:"has_policy_gap"`
	PolicyGapNotice       string                 `json:"policy_gap_notice,omitempty"`
	AmbiguousVersionCount int                    `json:"ambiguous_version_count,omitempty"`
	DriftAlert            *UnresolvedDriftAlert  `json:"drift_alert,omitempty"`
	DecodedEvents         []DecodedSemanticEvent `json:"decoded_events,omitempty"`
}

func isPolicyGapRecord(rec SemanticEventRecord) bool {
	ps := strings.ToLower(strings.TrimSpace(rec.PolicyStatus))
	switch ps {
	case "disabled", "policy_dropped", "dropped", "sampled_out", "policy_gap", "blocked":
		return true
	}
	bs := strings.ToLower(strings.TrimSpace(rec.BindingSource))
	switch bs {
	case "disabled", "policy_dropped", "dropped", "policy_gap":
		return true
	}
	return strings.TrimSpace(rec.DropReason) != ""
}

func isUnboundNativeSource(bindingSource string) bool {
	bs := strings.ToLower(strings.TrimSpace(bindingSource))
	switch bs {
	case "native", "unbound", "unresolved", "auto_click", "raw_click":
		return true
	}
	return false
}

type bundleLookupHit struct {
	ContextVersion   string
	CanonicalEventID string
	Label            string
	RouteTemplate    string
	MatchedVia       string // "direct" | "alias"
}

func lookupInBundle(b *contextgen.SemanticBundle, eventID string) (bundleLookupHit, bool) {
	if b == nil || strings.TrimSpace(eventID) == "" {
		return bundleLookupHit{}, false
	}
	target := strings.TrimSpace(eventID)

	// 1. Direct match on semantic_event_id
	for _, bd := range b.Bindings {
		if bd.SemanticEventID == target {
			return bundleLookupHit{
				ContextVersion:   b.ContextVersion,
				CanonicalEventID: bd.SemanticEventID,
				Label:            bd.Label,
				RouteTemplate:    bd.RouteTemplate,
				MatchedVia:       "direct",
			}, true
		}
	}

	// 2. Match via binding-level aliases / replaces
	for _, bd := range b.Bindings {
		for _, al := range bd.Aliases {
			if al == target {
				return bundleLookupHit{
					ContextVersion:   b.ContextVersion,
					CanonicalEventID: bd.SemanticEventID,
					Label:            bd.Label,
					RouteTemplate:    bd.RouteTemplate,
					MatchedVia:       "alias",
				}, true
			}
		}
		for _, rep := range bd.Replaces {
			if rep == target {
				return bundleLookupHit{
					ContextVersion:   b.ContextVersion,
					CanonicalEventID: bd.SemanticEventID,
					Label:            bd.Label,
					RouteTemplate:    bd.RouteTemplate,
					MatchedVia:       "alias",
				}, true
			}
		}
	}

	// 3. Match via top-level Aliases map
	if mapped, ok := b.Aliases[target]; ok && strings.TrimSpace(mapped) != "" {
		for _, bd := range b.Bindings {
			if bd.SemanticEventID == mapped {
				return bundleLookupHit{
					ContextVersion:   b.ContextVersion,
					CanonicalEventID: bd.SemanticEventID,
					Label:            bd.Label,
					RouteTemplate:    bd.RouteTemplate,
					MatchedVia:       "alias",
				}, true
			}
		}
	}

	return bundleLookupHit{}, false
}

// DecodeSemanticEvent decodes one cloud event strictly by context_version when present.
// When context_version is absent (legacy events), it ONLY returns a mapping if historical
// dictionaries yield a unique, non-conflicting semantic definition; it never guesses by timestamp.
func DecodeSemanticEvent(rec SemanticEventRecord, bundles []*contextgen.SemanticBundle) DecodedSemanticEvent {
	out := DecodedSemanticEvent{
		SemanticEventID: strings.TrimSpace(rec.SemanticEventID),
		BindingSource:   strings.TrimSpace(rec.BindingSource),
		ContextVersion:  strings.TrimSpace(rec.ContextVersion),
		PolicyStatus:    strings.TrimSpace(rec.PolicyStatus),
		DropReason:      strings.TrimSpace(rec.DropReason),
		Count:           rec.Count,
	}

	// 1. Policy gap / disabled / dropped data must be surfaced truthfully and never confused with unbound or zero clicks.
	if isPolicyGapRecord(rec) {
		out.Classification = "policy_gap"
		out.ResolutionStatus = "policy_gap"
		reason := out.DropReason
		if reason == "" {
			reason = out.PolicyStatus
		}
		if reason == "" {
			reason = out.BindingSource
		}
		out.Note = fmt.Sprintf("Data dropped because the app is disabled or filtered by cloud policy (%s); do not interpret this as zero user clicks.", reason)
		return out
	}

	// 2. Unbound native click (empty semantic_event_id or explicitly marked native/unresolved)
	if out.SemanticEventID == "" || strings.EqualFold(out.SemanticEventID, "unresolved") || isUnboundNativeSource(out.BindingSource) {
		out.Classification = "unbound_native"
		out.ResolutionStatus = "unresolved"
		out.Note = "Unbound native click without a semantic control binding (unresolved)."
		return out
	}

	// 3. Versioned event: strictly resolve against the exact context_version dictionary.
	if out.ContextVersion != "" {
		var versionBundle *contextgen.SemanticBundle
		for _, b := range bundles {
			if b != nil && strings.TrimSpace(b.ContextVersion) == out.ContextVersion {
				versionBundle = b
				break
			}
		}
		if versionBundle == nil {
			out.Classification = "unresolved"
			out.ResolutionStatus = "unknown_version"
			out.Note = fmt.Sprintf("No archived dictionary found for context_version=%q; refusing to guess across versions.", out.ContextVersion)
			return out
		}
		hit, ok := lookupInBundle(versionBundle, out.SemanticEventID)
		if !ok {
			out.Classification = "unresolved"
			out.ResolutionStatus = "unresolved"
			out.Note = fmt.Sprintf("Semantic event %q was not found in dictionary context_version=%q.", out.SemanticEventID, out.ContextVersion)
			return out
		}
		out.Classification = "semantic_bound"
		if hit.MatchedVia == "alias" {
			out.ResolutionStatus = "resolved_alias"
		} else {
			out.ResolutionStatus = "resolved"
		}
		out.CanonicalEventID = hit.CanonicalEventID
		out.ResolvedVersion = hit.ContextVersion
		out.MatchedVersions = []string{hit.ContextVersion}
		out.Label = hit.Label
		out.RouteTemplate = hit.RouteTemplate
		return out
	}

	// 4. Unversioned legacy event: only resolve if unique and non-conflicting across all historical versions.
	type semanticSig struct {
		canonicalID   string
		label         string
		routeTemplate string
	}
	uniqueSigs := make(map[semanticSig]bundleLookupHit)
	var matchedVersions []string

	for _, b := range bundles {
		if b == nil {
			continue
		}
		if hit, ok := lookupInBundle(b, out.SemanticEventID); ok {
			sig := semanticSig{
				canonicalID:   hit.CanonicalEventID,
				label:         hit.Label,
				routeTemplate: hit.RouteTemplate,
			}
			uniqueSigs[sig] = hit
			if b.ContextVersion != "" {
				matchedVersions = append(matchedVersions, b.ContextVersion)
			}
		}
	}
	sort.Strings(matchedVersions)

	if len(uniqueSigs) == 0 {
		out.Classification = "unresolved"
		out.ResolutionStatus = "unresolved"
		out.Note = fmt.Sprintf("Missing context_version and event %q was not found in any archived dictionary.", out.SemanticEventID)
		return out
	}
	if len(uniqueSigs) > 1 {
		out.Classification = "ambiguous_version"
		out.ResolutionStatus = "ambiguous_version"
		out.MatchedVersions = matchedVersions
		out.Note = fmt.Sprintf("Event %q lacks context_version and has conflicting definitions across versions (%s); refusing to guess by timestamp.", out.SemanticEventID, strings.Join(matchedVersions, ", "))
		return out
	}

	// Exactly one unambiguous semantic definition across all matching historical versions.
	var sole bundleLookupHit
	for _, hit := range uniqueSigs {
		sole = hit
	}
	out.Classification = "semantic_bound"
	out.ResolutionStatus = "resolved_unversioned_unique"
	out.CanonicalEventID = sole.CanonicalEventID
	out.ResolvedVersion = sole.ContextVersion
	out.MatchedVersions = matchedVersions
	out.Label = sole.Label
	out.RouteTemplate = sole.RouteTemplate
	return out
}

func roundRatio(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10000) / 10000
}

// EvaluateUnresolvedDrift checks whether unresolved clicks spiked significantly above baseline.
func EvaluateUnresolvedDrift(unresolvedClicks, evaluableClicks float64, cfg DriftDetectionConfig) *UnresolvedDriftAlert {
	minSample := cfg.MinSampleSize
	if minSample <= 0 {
		minSample = DefaultDriftMinSampleSize
	}
	absThreshold := cfg.AbsThreshold
	if absThreshold <= 0 {
		absThreshold = DefaultDriftAbsThreshold
	}
	deltaThreshold := cfg.DeltaThreshold
	if deltaThreshold <= 0 {
		deltaThreshold = DefaultDriftDeltaThreshold
	}
	multiplier := cfg.RatioMultiplier
	if multiplier <= 0 {
		multiplier = DefaultDriftRatioMultiplier
	}
	baseline := cfg.BaselineUnresolvedRatio
	if !cfg.HasBaseline {
		baseline = DefaultDriftBaselineRatio
	}

	if evaluableClicks <= 0 {
		return &UnresolvedDriftAlert{
			Triggered:               false,
			CurrentUnresolvedRatio:  0,
			BaselineUnresolvedRatio: roundRatio(baseline),
			DeltaRatio:              0,
			UnresolvedClicks:        unresolvedClicks,
			EvaluableClicks:         evaluableClicks,
		}
	}

	currentRatio := unresolvedClicks / evaluableClicks
	delta := currentRatio - baseline

	triggered := false
	if evaluableClicks >= minSample && currentRatio >= absThreshold {
		if baseline <= 0 {
			triggered = true
		} else if delta >= deltaThreshold || currentRatio >= baseline*multiplier {
			triggered = true
		}
	}

	alert := &UnresolvedDriftAlert{
		Triggered:               triggered,
		CurrentUnresolvedRatio:  roundRatio(currentRatio),
		BaselineUnresolvedRatio: roundRatio(baseline),
		DeltaRatio:              roundRatio(delta),
		UnresolvedClicks:        unresolvedClicks,
		EvaluableClicks:         evaluableClicks,
	}
	if triggered {
		alert.Message = DriftAlertMessage
		alert.SuggestedCommand = DriftSuggestedCommand
	}
	return alert
}

// AnalyzeSemanticEvents decodes a batch of cloud event records against archived dictionaries,
// computes the three-state breakdown, and evaluates unresolved surge drift alerts.
func AnalyzeSemanticEvents(records []SemanticEventRecord, bundles []*contextgen.SemanticBundle, cfg DriftDetectionConfig) *SemanticDiagnostics {
	diag := &SemanticDiagnostics{
		DecodedEvents: make([]DecodedSemanticEvent, 0, len(records)),
	}

	var unresolvedClicks float64
	var evaluableClicks float64

	for _, rec := range records {
		decoded := DecodeSemanticEvent(rec, bundles)
		diag.DecodedEvents = append(diag.DecodedEvents, decoded)

		weight := rec.Count
		if weight < 0 {
			weight = 0
		}
		diag.ThreeState.TotalObservedClicks += weight

		switch decoded.Classification {
		case "semantic_bound":
			diag.ThreeState.SemanticBoundClicks += weight
			evaluableClicks += weight
		case "unbound_native":
			diag.ThreeState.UnboundNativeClicks += weight
			unresolvedClicks += weight
			evaluableClicks += weight
		case "unresolved":
			diag.ThreeState.UnboundNativeClicks += weight
			unresolvedClicks += weight
			evaluableClicks += weight
		case "ambiguous_version":
			diag.ThreeState.AmbiguousVersionClicks += weight
			diag.AmbiguousVersionCount++
			evaluableClicks += weight
		case "policy_gap":
			diag.ThreeState.PolicyGapClicks += weight
			diag.HasPolicyGap = true
		}
	}

	if diag.HasPolicyGap {
		diag.PolicyGapNotice = fmt.Sprintf(
			"Detected %.0f records dropped or filtered due to app deactivation or cloud policy (policy_gap); do not interpret missing data as zero user clicks.",
			diag.ThreeState.PolicyGapClicks,
		)
	}

	diag.DriftAlert = EvaluateUnresolvedDrift(unresolvedClicks, evaluableClicks, cfg)
	return diag
}

func stringFromAnyMap(m map[string]interface{}, keys ...string) string {
	for _, k := range keys {
		if raw, ok := m[k]; ok && raw != nil {
			s := strings.TrimSpace(fmt.Sprintf("%v", raw))
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

// EnrichAnalyticsResponseWithSemantics inspects query panel rows for semantic event columns
// (semantic_event_id, binding_source, context_version, policy_status/drop_reason), runs
// version-aware decoding and drift detection, and attaches SemanticDiagnostics to resp.
func EnrichAnalyticsResponseWithSemantics(resp *AnalyticsResponse, bundles []*contextgen.SemanticBundle, cfg DriftDetectionConfig) {
	if resp == nil {
		return
	}

	var records []SemanticEventRecord
	for _, panel := range resp.Panels {
		for _, pt := range panel.Data {
			if pt.Dimensions == nil {
				continue
			}
			semID := stringFromAnyMap(pt.Dimensions, "semantic_event_id", "event_id")
			bindingSource := stringFromAnyMap(pt.Dimensions, "binding_source")
			ctxVer := stringFromAnyMap(pt.Dimensions, "context_version")
			policyStatus := stringFromAnyMap(pt.Dimensions, "policy_status", "app_status")
			dropReason := stringFromAnyMap(pt.Dimensions, "drop_reason", "policy_gap_reason")
			route := stringFromAnyMap(pt.Dimensions, "route", "path")

			if semID == "" && bindingSource == "" && ctxVer == "" && policyStatus == "" && dropReason == "" {
				continue
			}

			records = append(records, SemanticEventRecord{
				SemanticEventID: semID,
				BindingSource:   bindingSource,
				ContextVersion:  ctxVer,
				PolicyStatus:    policyStatus,
				DropReason:      dropReason,
				Route:           route,
				Count:           pt.Value,
				Timestamp:       pt.Timestamp,
			})
		}
	}

	if len(records) == 0 {
		return
	}

	diag := AnalyzeSemanticEvents(records, bundles, cfg)
	resp.SemanticDiagnostics = diag

	var notices []string
	if diag.DriftAlert != nil && diag.DriftAlert.Triggered {
		notices = append(notices, fmt.Sprintf("[Drift Alert] %s (unresolved=%.1f%%, baseline=%.1f%%)",
			diag.DriftAlert.Message, diag.DriftAlert.CurrentUnresolvedRatio*100, diag.DriftAlert.BaselineUnresolvedRatio*100))
	}
	if diag.HasPolicyGap && diag.PolicyGapNotice != "" {
		notices = append(notices, "[Policy Gap] "+diag.PolicyGapNotice)
	}
	if len(notices) > 0 {
		if resp.AgentBrief != "" {
			resp.AgentBrief += "\n\n" + strings.Join(notices, "\n")
		} else {
			resp.AgentBrief = strings.Join(notices, "\n")
		}
	}
}
