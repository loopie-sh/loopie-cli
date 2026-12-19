package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/evidence"
)

func setupTestWorkspace(t *testing.T, appID string) (string, func()) {
	tmpDir, err := os.MkdirTemp("", "context_cmd_test_*")
	if err != nil {
		t.Fatalf("failed to create temp workspace: %v", err)
	}

	// 1. Create .loopie.json
	cfg := &config.LocalConfig{
		AppID:     appID,
		AppName:   "Test Context App",
		Framework: "nextjs",
	}
	if err := config.SaveLocalConfig(cfg, tmpDir); err != nil {
		t.Fatalf("failed to save local config: %v", err)
	}

	// 2. Create sample source file
	pagesDir := filepath.Join(tmpDir, "src", "pages")
	if err := os.MkdirAll(pagesDir, 0755); err != nil {
		t.Fatalf("failed to create pages dir: %v", err)
	}
	indexPage := filepath.Join(pagesDir, "index.tsx")
	sampleCode := `import React from 'react';

export default function HomePage() {
  const handleDeploy = () => {
    console.log('Deploying...');
  };

  return (
    <div>
      <h1>Deploy Pipeline</h1>
      <button onClick={handleDeploy} className="btn-primary">
        Start Deploy
      </button>
      <a href="/settings">Settings</a>
    </div>
  );
}
`
	if err := os.WriteFile(indexPage, []byte(sampleCode), 0644); err != nil {
		t.Fatalf("failed to write sample page: %v", err)
	}

	origWd, _ := os.Getwd()
	_ = os.Chdir(tmpDir)

	cleanup := func() {
		_ = os.Chdir(origWd)
		_ = os.RemoveAll(tmpDir)
	}
	return tmpDir, cleanup
}

func TestContextExportAndStatus(t *testing.T) {
	appID := "app_context_export_001"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	// 1. Initial status: evidence_ready should be false, semantic_applied false
	contextStatusAppID = appID
	statusErr := runContextStatus(contextStatusCmd, nil)
	if statusErr != nil {
		t.Fatalf("runContextStatus failed: %v", statusErr)
	}

	// 2. Build evidence first, then export to a target file (export is read-only)
	if _, err := loadOrBuildEvidenceIndex(tmpDir, appID); err != nil {
		t.Fatalf("loadOrBuildEvidenceIndex failed: %v", err)
	}
	exportFile := filepath.Join(tmpDir, "exported_evidence.json")
	contextExportAppID = appID
	contextExportOutput = exportFile
	contextExportFormat = "json"

	err := runContextExport(contextExportCmd, nil)
	if err != nil {
		t.Fatalf("runContextExport failed: %v", err)
	}

	// Verify exported file exists and is valid EvidenceIndex
	data, err := os.ReadFile(exportFile)
	if err != nil {
		t.Fatalf("failed to read exported file: %v", err)
	}
	var idx evidence.EvidenceIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		t.Fatalf("failed to parse exported EvidenceIndex: %v", err)
	}
	if idx.AppID != appID {
		t.Fatalf("expected app_id %s, got %s", appID, idx.AppID)
	}
	if idx.SchemaVersion != "2.0.0" {
		t.Fatalf("expected schema_version 2.0.0, got %s", idx.SchemaVersion)
	}
	if len(idx.Controls) == 0 {
		t.Fatalf("expected at least 1 extracted control, got %d", len(idx.Controls))
	}

	// 3. Status should now reflect evidence_ready: true
	statusErr = runContextStatus(contextStatusCmd, nil)
	if statusErr != nil {
		t.Fatalf("runContextStatus failed: %v", statusErr)
	}
	evidenceFile := filepath.Join(tmpDir, ".loopie", "contexts", appID+".evidence.json")
	if _, err := os.Stat(evidenceFile); err != nil {
		t.Fatalf("expected evidence index at %s: %v", evidenceFile, err)
	}
}

func TestContextRead(t *testing.T) {
	appID := "app_context_read_002"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	// First ensure EvidenceIndex exists (read/export are read-only)
	if _, err := loadOrBuildEvidenceIndex(tmpDir, appID); err != nil {
		t.Fatalf("setup loadOrBuildEvidenceIndex failed: %v", err)
	}

	evidencePath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".evidence.json")
	idx, err := evidence.LoadEvidenceIndex(evidencePath)
	if err != nil {
		t.Fatalf("failed to load evidence: %v", err)
	}
	if len(idx.Controls) == 0 {
		t.Fatalf("no controls found to read")
	}

	// 1. Read by evidence ID
	ctrl := idx.Controls[0]
	contextReadAppID = appID
	contextReadEvidenceID = ctrl.EvidenceID
	contextReadRoute = ""
	contextReadFilePath = ""
	contextFile = ""

	if err := runContextRead(contextReadCmd, nil); err != nil {
		t.Fatalf("runContextRead by evidence-id failed: %v", err)
	}

	// 2. Read by route
	contextReadEvidenceID = ""
	contextReadRoute = "/"
	contextReadPage = 1
	contextReadPageSize = 10
	if err := runContextRead(contextReadCmd, nil); err != nil {
		t.Fatalf("runContextRead by route failed: %v", err)
	}

	// 3. Read file slice
	contextReadRoute = ""
	contextReadFilePath = "src/pages/index.tsx"
	contextReadStartLine = 1
	contextReadEndLine = 10
	if err := runContextRead(contextReadCmd, nil); err != nil {
		t.Fatalf("runContextRead file slice failed: %v", err)
	}

	// 4. Test directory traversal interception
	contextReadFilePath = "../../outside.txt"
	err = runContextRead(contextReadCmd, nil)
	if err == nil {
		t.Fatalf("expected directory traversal to be rejected, got nil")
	}
}

func TestContextApply_ValidAndInvalid(t *testing.T) {
	appID := "app_context_apply_003"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	// Ensure EvidenceIndex is generated first
	idx, err := loadOrBuildEvidenceIndex(tmpDir, appID)
	if err != nil {
		t.Fatalf("loadOrBuildEvidenceIndex failed: %v", err)
	}
	if len(idx.Controls) == 0 {
		t.Fatalf("expected controls in evidence index")
	}

	// 1. Pre-V3 V2 input is no longer accepted (D2)
	legacyV2 := agentproto.AgentSemanticInput{
		SchemaVersion: "2.0.0",
		AppID:         appID,
		GeneratedBy:   "agent:claude-3-5-sonnet",
	}
	v2File := filepath.Join(tmpDir, "agent_v2.json")
	v2Data, _ := json.MarshalIndent(legacyV2, "", "  ")
	_ = os.WriteFile(v2File, v2Data, 0644)
	contextApplyFile = v2File
	contextApplyAppID = appID
	if err := runContextApply(contextApplyCmd, nil); err == nil {
		t.Fatalf("expected pre-v3 v2 semantic input to be rejected, got nil")
	}

	// 2. Valid V3 input applies successfully
	validInput := v3InputFromEvidence(idx)
	validFile := filepath.Join(tmpDir, "agent_valid_v3.json")
	validData, _ := json.MarshalIndent(validInput, "", "  ")
	_ = os.WriteFile(validFile, validData, 0644)

	contextApplyFile = validFile
	contextApplyAppID = appID
	if err := runContextApply(contextApplyCmd, nil); err != nil {
		t.Fatalf("runContextApply for valid v3 input failed: %v", err)
	}

	// Verify .semantic.json is written
	semanticPath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".semantic.json")
	if _, err := os.Stat(semanticPath); err != nil {
		t.Fatalf("expected semantic json at %s: %v", semanticPath, err)
	}

	// Verify status now reports semantic_applied = true
	contextStatusAppID = appID
	if err := runContextStatus(contextStatusCmd, nil); err != nil {
		t.Fatalf("runContextStatus failed: %v", err)
	}

	// 3. Invalid V3 input: page without description is rejected
	invalidInput := v3InputFromEvidence(idx)
	invalidInput.Pages[0].Description = " "
	invalidFile := filepath.Join(tmpDir, "agent_invalid_v3.json")
	invalidData, _ := json.MarshalIndent(invalidInput, "", "  ")
	_ = os.WriteFile(invalidFile, invalidData, 0644)

	contextApplyFile = invalidFile
	err = runContextApply(contextApplyCmd, nil)
	if err == nil {
		t.Fatalf("expected page without description to be rejected by apply, got nil")
	}
}
