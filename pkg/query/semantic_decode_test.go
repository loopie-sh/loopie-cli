package query

import (
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/contextgen"
)

func sampleHistoricalBundles() []*contextgen.SemanticBundle {
	v1 := &contextgen.SemanticBundle{
		Schema:         contextgen.SemanticBundleSchema,
		AppID:          "app_decode_test",
		ContextVersion: "ctx-v1-aaaa",
		Routes: []contextgen.BundleRoute{
			{RouteTemplate: "/checkout"},
			{RouteTemplate: "/help"},
		},
		Bindings: []contextgen.BundleBinding{
			{
				SemanticEventID: "btn_checkout",
				Kind:            "control_action",
				RouteTemplate:   "/checkout",
				Label:           "Legacy Checkout",
				Anchors:         contextgen.BundleAnchors{Role: "button", Text: "Legacy Checkout"},
				Replaces:        []string{"old_buy_btn"},
			},
			{
				SemanticEventID: "btn_help",
				Kind:            "navigation",
				RouteTemplate:   "/help",
				Label:           "Help Center",
				Anchors:         contextgen.BundleAnchors{Role: "link", Text: "Help Center"},
			},
		},
	}

	v2 := &contextgen.SemanticBundle{
		Schema:         contextgen.SemanticBundleSchema,
		AppID:          "app_decode_test",
		ContextVersion: "ctx-v2-bbbb",
		Routes: []contextgen.BundleRoute{
			{RouteTemplate: "/v2/checkout"},
			{RouteTemplate: "/help"},
		},
		Bindings: []contextgen.BundleBinding{
			{
				SemanticEventID: "btn_checkout",
				Kind:            "control_action",
				RouteTemplate:   "/v2/checkout",
				Label:           "One-Click Checkout",
				Anchors:         contextgen.BundleAnchors{Role: "button", Text: "One-Click Checkout"},
			},
			{
				SemanticEventID: "btn_help",
				Kind:            "navigation",
				RouteTemplate:   "/help",
				Label:           "Help Center",
				Anchors:         contextgen.BundleAnchors{Role: "link", Text: "Help Center"},
			},
		},
	}

	return []*contextgen.SemanticBundle{v1, v2}
}

func TestDecodeSemanticEvent_StrictByContextVersion(t *testing.T) {
	bundles := sampleHistoricalBundles()

	// 1. Explicit v1
	d1 := DecodeSemanticEvent(SemanticEventRecord{
		SemanticEventID: "btn_checkout",
		BindingSource:   "external_bundle",
		ContextVersion:  "ctx-v1-aaaa",
		Count:           12,
	}, bundles)
	if d1.Classification != "semantic_bound" || d1.ResolutionStatus != "resolved" || d1.Label != "Legacy Checkout" || d1.RouteTemplate != "/checkout" {
		t.Fatalf("unexpected v1 decode: %+v", d1)
	}

	// 2. Explicit v2
	d2 := DecodeSemanticEvent(SemanticEventRecord{
		SemanticEventID: "btn_checkout",
		BindingSource:   "external_bundle",
		ContextVersion:  "ctx-v2-bbbb",
		Count:           18,
	}, bundles)
	if d2.Classification != "semantic_bound" || d2.ResolutionStatus != "resolved" || d2.Label != "One-Click Checkout" || d2.RouteTemplate != "/v2/checkout" {
		t.Fatalf("unexpected v2 decode: %+v", d2)
	}

	// 3. Explicit v1 via alias
	dAlias := DecodeSemanticEvent(SemanticEventRecord{
		SemanticEventID: "old_buy_btn",
		BindingSource:   "external_bundle",
		ContextVersion:  "ctx-v1-aaaa",
		Count:           5,
	}, bundles)
	if dAlias.Classification != "semantic_bound" || dAlias.ResolutionStatus != "resolved_alias" || dAlias.CanonicalEventID != "btn_checkout" {
		t.Fatalf("unexpected alias decode: %+v", dAlias)
	}

	// 4. Unknown context_version must NOT cross-version guess
	dUnknownVer := DecodeSemanticEvent(SemanticEventRecord{
		SemanticEventID: "btn_checkout",
		BindingSource:   "external_bundle",
		ContextVersion:  "ctx-v999-missing",
		Count:           7,
	}, bundles)
	if dUnknownVer.ResolutionStatus != "unknown_version" || dUnknownVer.Classification != "unresolved" {
		t.Fatalf("expected unknown_version without guessing, got %+v", dUnknownVer)
	}
}

func TestDecodeSemanticEvent_UnversionedUniqueVsAmbiguous(t *testing.T) {
	bundles := sampleHistoricalBundles()

	// 1. Unversioned event uniquely consistent across all historical versions -> allowed
	dUnique := DecodeSemanticEvent(SemanticEventRecord{
		SemanticEventID: "btn_help",
		BindingSource:   "external_bundle",
		Count:           10,
	}, bundles)
	if dUnique.Classification != "semantic_bound" || dUnique.ResolutionStatus != "resolved_unversioned_unique" || dUnique.Label != "Help Center" {
		t.Fatalf("expected unique unversioned match, got %+v", dUnique)
	}

	// 2. Unversioned event conflicting across v1 vs v2 -> MUST mark ambiguous_version, NEVER guess by timestamp
	dAmbig := DecodeSemanticEvent(SemanticEventRecord{
		SemanticEventID: "btn_checkout",
		BindingSource:   "external_bundle",
		Timestamp:       "2026-12-07T10:00:00Z",
		Count:           9,
	}, bundles)
	if dAmbig.Classification != "ambiguous_version" || dAmbig.ResolutionStatus != "ambiguous_version" {
		t.Fatalf("expected ambiguous_version for conflicting unversioned event, got %+v", dAmbig)
	}
	if len(dAmbig.MatchedVersions) != 2 {
		t.Fatalf("expected 2 conflicting versions reported, got %v", dAmbig.MatchedVersions)
	}

	// 3. Unversioned event absent from all historical versions -> unresolved
	dMissing := DecodeSemanticEvent(SemanticEventRecord{
		SemanticEventID: "btn_never_existed",
		BindingSource:   "external_bundle",
		Count:           4,
	}, bundles)
	if dMissing.Classification != "unresolved" || dMissing.ResolutionStatus != "unresolved" {
		t.Fatalf("expected unresolved for missing unversioned event, got %+v", dMissing)
	}
}

func TestAnalyzeSemanticEvents_UnresolvedDriftAlertAndThreeStatePolicyGap(t *testing.T) {
	bundles := sampleHistoricalBundles()

	// Case A: Healthy low unresolved ratio (5%) -> no drift alert
	healthyRecords := []SemanticEventRecord{
		{SemanticEventID: "btn_checkout", BindingSource: "external_bundle", ContextVersion: "ctx-v2-bbbb", Count: 95},
		{SemanticEventID: "", BindingSource: "native", Count: 5},
	}
	diagHealthy := AnalyzeSemanticEvents(healthyRecords, bundles, DriftDetectionConfig{
		HasBaseline:             true,
		BaselineUnresolvedRatio: 0.05,
	})
	if diagHealthy.DriftAlert == nil || diagHealthy.DriftAlert.Triggered {
		t.Fatalf("expected no drift alert at 5%% unresolved, got %+v", diagHealthy.DriftAlert)
	}

	// Case B: Unresolved surge (40% vs 5% baseline) + Policy Gap (disabled/dropped) -> triggers drift alert AND separates 3 states
	surgeRecords := []SemanticEventRecord{
		{SemanticEventID: "btn_checkout", BindingSource: "external_bundle", ContextVersion: "ctx-v2-bbbb", Count: 60},
		{SemanticEventID: "", BindingSource: "native", Count: 40},
		{SemanticEventID: "btn_help", BindingSource: "policy_dropped", PolicyStatus: "disabled", DropReason: "app_status_disabled", Count: 50},
	}
	diagSurge := AnalyzeSemanticEvents(surgeRecords, bundles, DriftDetectionConfig{
		HasBaseline:             true,
		BaselineUnresolvedRatio: 0.05,
	})

	// Three-state separation check
	if diagSurge.ThreeState.SemanticBoundClicks != 60 ||
		diagSurge.ThreeState.UnboundNativeClicks != 40 ||
		diagSurge.ThreeState.PolicyGapClicks != 50 ||
		diagSurge.ThreeState.TotalObservedClicks != 150 {
		t.Fatalf("unexpected three_state_breakdown: %+v", diagSurge.ThreeState)
	}
	if !diagSurge.HasPolicyGap || !strings.Contains(diagSurge.PolicyGapNotice, "do not interpret missing data as zero user clicks") {
		t.Fatalf("expected explicit policy_gap_notice, got has=%v notice=%q", diagSurge.HasPolicyGap, diagSurge.PolicyGapNotice)
	}

	// Drift alert check (40 / (60+40) = 0.40; policy_gap excluded from evaluable denominator)
	if diagSurge.DriftAlert == nil || !diagSurge.DriftAlert.Triggered {
		t.Fatalf("expected drift alert to trigger on 40%% unresolved surge, got %+v", diagSurge.DriftAlert)
	}
	if diagSurge.DriftAlert.EvaluableClicks != 100 || diagSurge.DriftAlert.CurrentUnresolvedRatio != 0.4 {
		t.Fatalf("expected evaluable=100 ratio=0.4, got %+v", diagSurge.DriftAlert)
	}
	if diagSurge.DriftAlert.Message != DriftAlertMessage {
		t.Fatalf("expected drift alert message %q, got %q", DriftAlertMessage, diagSurge.DriftAlert.Message)
	}
}

func TestEnrichAnalyticsResponseWithSemantics(t *testing.T) {
	bundles := sampleHistoricalBundles()
	resp := &AnalyticsResponse{
		OK:    true,
		AppID: "app_decode_test",
		Panels: []MetricPanelResult{
			{
				PanelID: "p1",
				Metric:  "clicks",
				Data: []TimeSeriesPoint{
					{
						Timestamp: "2026-12-07",
						Value:     50,
						Dimensions: map[string]interface{}{
							"semantic_event_id": "btn_checkout",
							"binding_source":    "external_bundle",
							"context_version":   "ctx-v2-bbbb",
						},
					},
					{
						Timestamp: "2026-12-07",
						Value:     50,
						Dimensions: map[string]interface{}{
							"semantic_event_id": "",
							"binding_source":    "unresolved",
						},
					},
					{
						Timestamp: "2026-12-07",
						Value:     30,
						Dimensions: map[string]interface{}{
							"semantic_event_id": "btn_help",
							"policy_status":     "policy_dropped",
							"drop_reason":       "sampling_policy",
						},
					},
				},
			},
		},
	}

	EnrichAnalyticsResponseWithSemantics(resp, bundles, DriftDetectionConfig{})
	if resp.SemanticDiagnostics == nil {
		t.Fatalf("expected SemanticDiagnostics to be attached")
	}
	if resp.SemanticDiagnostics.DriftAlert == nil || !resp.SemanticDiagnostics.DriftAlert.Triggered {
		t.Fatalf("expected drift alert triggered on 50%% unresolved, got %+v", resp.SemanticDiagnostics.DriftAlert)
	}
	if !resp.SemanticDiagnostics.HasPolicyGap {
		t.Fatalf("expected HasPolicyGap=true")
	}
	if !strings.Contains(resp.AgentBrief, DriftAlertMessage) || !strings.Contains(resp.AgentBrief, "[Policy Gap]") {
		t.Fatalf("expected AgentBrief to contain drift alert and policy gap notice, got %q", resp.AgentBrief)
	}
}
