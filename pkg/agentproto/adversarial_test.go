package agentproto

import (
	"testing"
)

func setupLegacyV3AdversarialBaseline() *AgentSemanticInput {
	return &AgentSemanticInput{
		SchemaVersion: SchemaVersionV3,
		AppID:         "app_legacy_adv_001",
		GeneratedBy:   "agent:adversarial-tester",
		Pages: []SemanticPage{{
			Key:         "home",
			Name:        "Home",
			Paths:       []string{"/"},
			UserNeed:    "Review the release status",
			Description: "Users review the current release status and act on the available controls.",
		}},
		Controls: []SemanticControl{
			{EvidenceID: "evi:control:home:pay_btn", PageKey: "home", Title: "Pay button", Purpose: "Submit the payment request.", Kind: "button"},
			{EvidenceID: "evi:control:home:docs_link", PageKey: "home", Title: "Docs link", Purpose: "Open the documentation page."},
		},
	}
}

func TestAdversarial_LegacyV3_StructuralAttacks(t *testing.T) {
	scenarios := []struct {
		name     string
		mutate   func(in *AgentSemanticInput)
		wantCode string
	}{
		{
			name:     "bad_schema_version",
			mutate:   func(in *AgentSemanticInput) { in.SchemaVersion = "1.0.0" },
			wantCode: "H7_SCHEMA_VERSION",
		},
		{
			name:     "missing_pages",
			mutate:   func(in *AgentSemanticInput) { in.Pages = nil },
			wantCode: "H3_PAGES",
		},
		{
			name:     "duplicate_page_key",
			mutate:   func(in *AgentSemanticInput) { in.Pages = append(in.Pages, in.Pages[0]) },
			wantCode: "H7_PAGE_DUPLICATE",
		},
		{
			name:     "missing_page_description",
			mutate:   func(in *AgentSemanticInput) { in.Pages[0].Description = " " },
			wantCode: "H3_PAGE_DESCRIPTION",
		},
		{
			name:     "missing_control_title",
			mutate:   func(in *AgentSemanticInput) { in.Controls[0].Title = "" },
			wantCode: "H4_TITLE",
		},
		{
			name:     "missing_control_purpose_and_unknown",
			mutate:   func(in *AgentSemanticInput) { in.Controls[0].Purpose = ""; in.Controls[0].Unknown = "" },
			wantCode: "H4_PURPOSE",
		},
		{
			name:     "duplicate_control_id",
			mutate:   func(in *AgentSemanticInput) { in.Controls = append(in.Controls, in.Controls[0]) },
			wantCode: "H7_CONTROL_DUPLICATE",
		},
		{
			name:     "unknown_page_reference",
			mutate:   func(in *AgentSemanticInput) { in.Controls[0].PageKey = "ghost_page" },
			wantCode: "H7_CONTROL_PAGE",
		},
		{
			name:     "unknown_kind",
			mutate:   func(in *AgentSemanticInput) { in.Controls[0].Kind = "hologram" },
			wantCode: "H7_KIND",
		},
		{
			name:     "unbound_kind_override_key",
			mutate:   func(in *AgentSemanticInput) { in.KindOverrides = map[string]string{"evi:control:missing": "display"} },
			wantCode: "H7_KIND_OVERRIDE_KEY",
		},
		{
			name:     "invalid_kind_override_kind",
			mutate:   func(in *AgentSemanticInput) { in.KindOverrides = map[string]string{in.Controls[0].EvidenceID: "hologram"} },
			wantCode: "H7_KIND_OVERRIDE_KIND",
		},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			input := setupLegacyV3AdversarialBaseline()
			sc.mutate(input)
			report, err := ValidateLegacyV3Basic(input)
			if err != nil {
				t.Fatalf("expected nil error for structural failure, got %v", err)
			}
			if report == nil || report.Valid {
				t.Fatalf("expected invalid report for %s, got %+v", sc.name, report)
			}
			found := false
			for _, e := range report.Errors {
				if e.Code == sc.wantCode {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected error code %s, got %+v", sc.wantCode, report.Errors)
			}
		})
	}
}

func TestAdversarial_LegacyV3_ValidAndKindOverrideMerge(t *testing.T) {
	input := setupLegacyV3AdversarialBaseline()
	report, err := ValidateLegacyV3Basic(input)
	if err != nil || report == nil || !report.Valid {
		t.Fatalf("expected valid baseline, got report=%+v err=%v", report, err)
	}

	overridden := setupLegacyV3AdversarialBaseline()
	overridden.Controls[0].Kind = ""
	overridden.KindOverrides = map[string]string{overridden.Controls[0].EvidenceID: "display"}
	report, err = ValidateLegacyV3Basic(overridden)
	if err != nil || report == nil || !report.Valid {
		t.Fatalf("expected valid kind override, got report=%+v err=%v", report, err)
	}
	if overridden.Controls[0].Kind != "display" {
		t.Fatalf("expected merged kind display, got %q", overridden.Controls[0].Kind)
	}
}
