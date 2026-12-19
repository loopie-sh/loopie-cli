package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestOnboardingThreeStateBackwardCompatibility(t *testing.T) {
	tmpDir := t.TempDir()

	// 1. Simulate legacy .loopie.json with only context_completed: true
	legacyJSON := `{
		"app_id": "app_legacy_123",
		"app_name": "Legacy App",
		"onboarding": {
			"sdk_installed": true,
			"context_completed": true,
			"completed_at": "2026-09-01T00:00:00Z"
		}
	}`
	cfgPath := filepath.Join(tmpDir, LOCAL_CONFIG_FILE)
	if err := os.WriteFile(cfgPath, []byte(legacyJSON), 0644); err != nil {
		t.Fatalf("failed to write legacy config: %v", err)
	}

	cfg, err := GetLocalConfig(tmpDir)
	if err != nil {
		t.Fatalf("failed to load legacy config: %v", err)
	}

	if cfg.Onboarding == nil {
		t.Fatalf("expected onboarding to be non-nil")
	}

	// Verify downward compatibility: ContextCompleted = true automatically maps to EvidenceReady = true
	if !cfg.Onboarding.EvidenceReady {
		t.Errorf("expected EvidenceReady to be true for legacy config")
	}
	if !cfg.Onboarding.ContextCompleted {
		t.Errorf("expected ContextCompleted to remain true")
	}
	if cfg.Onboarding.SemanticState != "evidence_ready" {
		t.Errorf("expected SemanticState = evidence_ready, got %s", cfg.Onboarding.SemanticState)
	}
	if cfg.Onboarding.SemanticApplied {
		t.Errorf("expected SemanticApplied to be false initially")
	}
	if cfg.Onboarding.Verified {
		t.Errorf("expected Verified to be false initially")
	}

	// 2. Progression to SemanticApplied
	cfg.Onboarding.SemanticApplied = true
	if err := SaveLocalConfig(cfg, tmpDir); err != nil {
		t.Fatalf("failed to save config with SemanticApplied: %v", err)
	}

	cfgReloaded, err := GetLocalConfig(tmpDir)
	if err != nil {
		t.Fatalf("failed to reload config: %v", err)
	}
	if !cfgReloaded.Onboarding.SemanticApplied {
		t.Errorf("expected SemanticApplied to persist as true")
	}
	if !cfgReloaded.Onboarding.EvidenceReady {
		t.Errorf("expected EvidenceReady to remain true")
	}
	if !cfgReloaded.Onboarding.ContextCompleted {
		t.Errorf("expected ContextCompleted to remain true")
	}
	if cfgReloaded.Onboarding.SemanticState != "semantic_applied" {
		t.Errorf("expected SemanticState = semantic_applied, got %s", cfgReloaded.Onboarding.SemanticState)
	}

	// 3. Progression to Verified
	cfgReloaded.Onboarding.Verified = true
	if err := SaveLocalConfig(cfgReloaded, tmpDir); err != nil {
		t.Fatalf("failed to save config with Verified: %v", err)
	}

	cfgVerified, err := GetLocalConfig(tmpDir)
	if err != nil {
		t.Fatalf("failed to reload config: %v", err)
	}
	if !cfgVerified.Onboarding.Verified {
		t.Errorf("expected Verified to persist as true")
	}
	if cfgVerified.Onboarding.SemanticState != "verified" {
		t.Errorf("expected SemanticState = verified, got %s", cfgVerified.Onboarding.SemanticState)
	}

	// 4. Verify raw JSON output still contains legacy context_completed: true
	rawData, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("failed to read raw json: %v", err)
	}
	var rawMap map[string]interface{}
	if err := json.Unmarshal(rawData, &rawMap); err != nil {
		t.Fatalf("failed to parse raw json: %v", err)
	}
	rawOnboarding, ok := rawMap["onboarding"].(map[string]interface{})
	if !ok {
		t.Fatalf("raw onboarding missing from saved json")
	}
	if rawOnboarding["context_completed"] != true {
		t.Errorf("expected raw JSON to retain context_completed: true for legacy compatibility")
	}
	if rawOnboarding["evidence_ready"] != true {
		t.Errorf("expected raw JSON to contain evidence_ready: true")
	}
	if rawOnboarding["semantic_applied"] != true {
		t.Errorf("expected raw JSON to contain semantic_applied: true")
	}
	if rawOnboarding["verified"] != true {
		t.Errorf("expected raw JSON to contain verified: true")
	}
}
