package agentproto

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/loopie/cli/pkg/evidence"
)

func createTestEvidenceIndex(appID string) *evidence.EvidenceIndex {
	ctrl1Hash := evidence.ComputeContentHash("<button onClick={handleSubmit}>Submit</button>")
	ctrl2Hash := evidence.ComputeContentHash("<a href=\"/dashboard\">Dashboard</a>")

	return &evidence.EvidenceIndex{
		SchemaVersion: "2.0.0",
		AppID:         appID,
		AppName:       "Test App",
		GeneratedAt:   "2026-10-10T16:00:00Z",
		Summary: evidence.EvidenceSummary{
			TotalPages:    1,
			TotalControls: 2,
		},
		Controls: []evidence.ControlEvidence{
			{
				EvidenceID:  "evi:control:/:src/pages/index.tsx:10_5:submit_btn",
				RoutePath:   "/",
				Tag:         "button",
				ContentHash: ctrl1Hash,
				Handlers: []evidence.HandlerEvidence{
					{Event: "click", HandlerExpr: "handleSubmit"},
				},
			},
			{
				EvidenceID:  "evi:control:/:src/pages/index.tsx:25_5:nav_link",
				RoutePath:   "/",
				Tag:         "a",
				ContentHash: ctrl2Hash,
				Handlers: []evidence.HandlerEvidence{
					{Event: "click", HandlerExpr: "navigateToDashboard"},
				},
			},
		},
	}
}

func createValidSemanticInput(appID string, idx *evidence.EvidenceIndex) *AgentSemanticInput {
	return &AgentSemanticInput{
		SchemaVersion: "2.0.0",
		AppID:         appID,
		GeneratedBy:   "agent:gpt-4o",
		ProductProfile: ProductProfile{
			AppType:        "SaaS Productivity Tool",
			TargetAudience: "Developers and DevOps",
			CoreValueProp:  "Automated pipeline metrics and observability",
			AhaMoment:      "First pipeline triggered and viewed in dashboard",
		},
		CoreTasks: []CoreTaskItem{
			{
				TaskID:      "task_run_pipeline",
				Name:        "Trigger build pipeline",
				Description: "User submits configuration and starts job",
				Steps:       []string{"click submit button", "wait for runner"},
			},
		},
		ControlSemantics: []ControlSemanticItem{
			{
				EvidenceID:       idx.Controls[0].EvidenceID,
				EvidenceHash:     idx.Controls[0].ContentHash,
				ActionRole:       string(ActionRoleActionTrigger),
				BusinessBoundary: "trigger_only",
				ConversionRole:   string(ConversionRoleOECCandidate),
				Notes:            "Primary action button triggering build",
			},
			{
				EvidenceID:       idx.Controls[1].EvidenceID,
				EvidenceHash:     idx.Controls[1].ContentHash,
				ActionRole:       "navigation",
				BusinessBoundary: "trigger_only",
				ConversionRole:   "non_conversion",
				Notes:            "Navigation link to dashboard",
			},
		},
	}
}

func TestSaveAndLoadSemanticOutput_Idempotency(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "agentproto_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	appID := "app_test_storage_123"
	idx := createTestEvidenceIndex(appID)
	input := createValidSemanticInput(appID, idx)

	savedPath, err := SaveSemanticOutput(tmpDir, appID, input)
	if err != nil {
		t.Fatalf("SaveSemanticOutput failed: %v", err)
	}

	expectedPath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".semantic.json")
	if savedPath != expectedPath {
		t.Fatalf("expected saved path %s, got %s", expectedPath, savedPath)
	}

	loaded, err := LoadSemanticOutput(tmpDir, appID)
	if err != nil {
		t.Fatalf("LoadSemanticOutput failed: %v", err)
	}

	if loaded.AppID != input.AppID {
		t.Fatalf("loaded AppID mismatch: expected %s, got %s", input.AppID, loaded.AppID)
	}
	if loaded.SchemaVersion != input.SchemaVersion {
		t.Fatalf("loaded SchemaVersion mismatch: expected %s, got %s", input.SchemaVersion, loaded.SchemaVersion)
	}
	if len(loaded.ControlSemantics) != len(input.ControlSemantics) {
		t.Fatalf("loaded ControlSemantics length mismatch: expected %d, got %d", len(input.ControlSemantics), len(loaded.ControlSemantics))
	}
	if loaded.ProductProfile.AhaMoment != input.ProductProfile.AhaMoment {
		t.Fatalf("loaded AhaMoment mismatch: expected %s, got %s", input.ProductProfile.AhaMoment, loaded.ProductProfile.AhaMoment)
	}
}
