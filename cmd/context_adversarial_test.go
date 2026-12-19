package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/output"
)

func captureContextStatusJSON(t *testing.T, appID string) map[string]interface{} {
	t.Helper()
	var buf bytes.Buffer
	origJSONFlag := isJSONOutput
	origJSONMode := output.IsJSONMode()
	isJSONOutput = true
	output.SetJSONMode(true)
	output.SetWriters(&buf, &buf)
	defer func() {
		isJSONOutput = origJSONFlag
		output.SetJSONMode(origJSONMode)
		output.SetWriters(os.Stdout, os.Stderr)
	}()

	contextStatusAppID = appID
	if err := runContextStatus(contextStatusCmd, nil); err != nil {
		t.Fatalf("runContextStatus failed: %v", err)
	}
	var res map[string]interface{}
	if err := json.Unmarshal(buf.Bytes(), &res); err != nil {
		t.Fatalf("failed to parse context status JSON (%q): %v", buf.String(), err)
	}
	return res
}

// setupEmptyWorkspace creates a workspace with local config but zero pages or source files
func setupEmptyWorkspace(t *testing.T, appID string) (string, func()) {
	tmpDir, err := os.MkdirTemp("", "context_empty_ws_*")
	if err != nil {
		t.Fatalf("failed to create temp workspace: %v", err)
	}

	cfg := &config.LocalConfig{
		AppID:     appID,
		AppName:   "Empty Context App",
		Framework: "custom",
	}
	if err := config.SaveLocalConfig(cfg, tmpDir); err != nil {
		t.Fatalf("failed to save local config: %v", err)
	}

	origWd, _ := os.Getwd()
	_ = os.Chdir(tmpDir)

	cleanup := func() {
		_ = os.Chdir(origWd)
		_ = os.RemoveAll(tmpDir)
	}
	return tmpDir, cleanup
}

// -------------------------------------------------------------
// Category 1: Three-State Decoupling & State Machine Boundary
// -------------------------------------------------------------

func TestStateMachine_OnlyEvidenceExists(t *testing.T) {
	appID := "app_sm_only_evidence_001"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	// 1. Initially nothing exists
	st0 := captureContextStatusJSON(t, appID)
	if st0["evidence_ready"] != false || st0["semantic_applied"] != false || st0["state"] != "none" {
		t.Fatalf("expected initial status evidence_ready=false, semantic_applied=false, state=none, got %+v", st0)
	}

	// 2. Build evidence only (read/export are read-only and never create .evidence.json)
	if _, err := loadOrBuildEvidenceIndex(tmpDir, appID); err != nil {
		t.Fatalf("loadOrBuildEvidenceIndex failed: %v", err)
	}

	// Verify .evidence.json exists and .semantic.json does not
	evidencePath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".evidence.json")
	semanticPath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".semantic.json")

	if _, err := os.Stat(evidencePath); os.IsNotExist(err) {
		t.Fatalf("expected evidence file to exist at %s", evidencePath)
	}
	if _, err := os.Stat(semanticPath); !os.IsNotExist(err) {
		t.Fatalf("expected semantic file to NOT exist yet at %s", semanticPath)
	}

	// 3. Test status: MUST return evidence_ready: true, semantic_applied: false
	idx, err := evidence.LoadEvidenceIndex(evidencePath)
	if err != nil || idx == nil {
		t.Fatalf("failed to load evidence index: %v", err)
	}
	sem, semErr := agentproto.LoadSemanticOutput(tmpDir, appID)
	if semErr == nil || sem != nil {
		t.Fatalf("expected semantic load to fail, but got %v", sem)
	}

	// Run status command and assert JSON output
	st1 := captureContextStatusJSON(t, appID)
	if st1["evidence_ready"] != true || st1["semantic_applied"] != false || st1["state"] != "evidence_ready" {
		t.Fatalf("expected evidence_ready=true, semantic_applied=false, state=evidence_ready, got %+v", st1)
	}
}

func TestStateMachine_CorruptedSemanticFile(t *testing.T) {
	appID := "app_sm_corrupted_sem_002"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	// 1. Generate evidence first
	if _, err := loadOrBuildEvidenceIndex(tmpDir, appID); err != nil {
		t.Fatalf("loadOrBuildEvidenceIndex failed: %v", err)
	}

	// 2. Place corrupted .semantic.json
	contextsDir := filepath.Join(tmpDir, ".loopie", "contexts")
	_ = os.MkdirAll(contextsDir, 0755)
	semanticPath := filepath.Join(contextsDir, appID+".semantic.json")

	corruptedPayloads := [][]byte{
		[]byte("{ invalid json truncated..."),
		[]byte(""),
		[]byte("\x00\x01\x02\xFF\xFE\xFD"),
		[]byte(`{"schema_version": 123, "broken": [}`),
	}

	for i, payload := range corruptedPayloads {
		if err := os.WriteFile(semanticPath, payload, 0644); err != nil {
			t.Fatalf("failed to write corrupted semantic file: %v", err)
		}

		// Status must NOT panic and must safely evaluate semantic_applied as false
		stCorrupt := captureContextStatusJSON(t, appID)
		if stCorrupt["evidence_ready"] != true || stCorrupt["semantic_applied"] != false {
			t.Fatalf("payload #%d: expected evidence_ready=true, semantic_applied=false, got %+v", i, stCorrupt)
		}

		// Also verify LoadSemanticOutput returns non-nil error
		_, loadErr := agentproto.LoadSemanticOutput(tmpDir, appID)
		if loadErr == nil {
			t.Fatalf("expected LoadSemanticOutput to fail on payload #%d", i)
		}
	}

	// 3. Test apply can HEAL corrupted .semantic.json
	evidencePath := filepath.Join(contextsDir, appID+".evidence.json")
	idx, err := evidence.LoadEvidenceIndex(evidencePath)
	if err != nil || len(idx.Controls) == 0 {
		t.Fatalf("valid evidence index required: %v", err)
	}
	validInput := v3InputFromEvidence(idx)
	validInput.GeneratedBy = "agent:adversarial-healer"
	healFile := filepath.Join(tmpDir, "healing_semantic.json")
	healData, _ := json.Marshal(validInput)
	_ = os.WriteFile(healFile, healData, 0644)

	contextApplyFile = healFile
	contextApplyAppID = appID
	if err := runContextApply(contextApplyCmd, nil); err != nil {
		t.Fatalf("runContextApply failed to heal corrupted semantic file: %v", err)
	}

	// After apply, status should now report semantic_applied = true
	loadedSem, err := agentproto.LoadSemanticOutput(tmpDir, appID)
	if err != nil || loadedSem == nil {
		t.Fatalf("failed to load healed semantic output: %v", err)
	}
	if loadedSem.GeneratedBy != "agent:adversarial-healer" {
		t.Fatalf("unexpected content in healed semantic file: %+v", loadedSem)
	}
}

func TestStateMachine_CorruptedEvidenceFile(t *testing.T) {
	appID := "app_sm_corrupted_evi_003"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	contextsDir := filepath.Join(tmpDir, ".loopie", "contexts")
	_ = os.MkdirAll(contextsDir, 0755)
	evidencePath := filepath.Join(contextsDir, appID+".evidence.json")

	// Corrupt .evidence.json
	_ = os.WriteFile(evidencePath, []byte("NOT_A_VALID_JSON{{{"), 0644)

	// Status must gracefully report evidence_ready: false without panicking
	stBadEvi := captureContextStatusJSON(t, appID)
	if stBadEvi["evidence_ready"] != false || stBadEvi["semantic_applied"] != false {
		t.Fatalf("expected evidence_ready=false, semantic_applied=false on corrupted evidence, got %+v", stBadEvi)
	}

	// Apply must gracefully fail because EvidenceIndex cannot be loaded
	dummyInputFile := filepath.Join(tmpDir, "dummy_agent.json")
	_ = os.WriteFile(dummyInputFile, []byte(`{"schema_version":"2.0.0"}`), 0644)
	contextApplyFile = dummyInputFile
	contextApplyAppID = appID
	err := runContextApply(contextApplyCmd, nil)
	if err == nil {
		t.Fatalf("expected runContextApply to fail when evidence file is corrupted")
	}
}

func TestStateMachine_ConcurrentStatusQueries(t *testing.T) {
	appID := "app_sm_concurrency_004"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	// Build evidence
	if _, err := loadOrBuildEvidenceIndex(tmpDir, appID); err != nil {
		t.Fatalf("loadOrBuildEvidenceIndex failed: %v", err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 20)

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			evidencePath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".evidence.json")
			idx, err := evidence.LoadEvidenceIndex(evidencePath)
			if err != nil || idx == nil {
				errCh <- fmt.Errorf("worker %d: LoadEvidenceIndex failed: %w", workerID, err)
				return
			}
			if idx.AppID != appID {
				errCh <- fmt.Errorf("worker %d: AppID mismatch: %s vs %s", workerID, idx.AppID, appID)
				return
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent query failed: %v", err)
	}
}

// -------------------------------------------------------------
// Category 2: Extreme Arguments & Stress Tests
// -------------------------------------------------------------

func TestExtremeArguments_PageAndPageSize(t *testing.T) {
	appID := "app_extreme_pagination_001"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	// Build evidence to ensure controls exist
	if _, err := loadOrBuildEvidenceIndex(tmpDir, appID); err != nil {
		t.Fatalf("setup loadOrBuildEvidenceIndex failed: %v", err)
	}

	evidencePath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".evidence.json")
	idx, err := evidence.LoadEvidenceIndex(evidencePath)
	if err != nil || len(idx.Controls) == 0 {
		t.Fatalf("failed to load valid evidence index")
	}

	testCases := []struct {
		name         string
		page         int
		pageSize     int
		expectedPage int
		expectedLim  int
		expectEmpty  bool
	}{
		{"negative_page", -5, 10, 1, 10, false},
		{"zero_page", 0, 10, 1, 10, false},
		{"negative_pageSize", 1, -20, 1, 20, false},
		{"zero_pageSize", 1, 0, 1, 20, false},
		{"huge_page", 1000000000, 10, 1000000000, 10, true},
		{"huge_pageSize_capped", 1, 1000000000, 1, 100, false},
		{"both_negative", -999, -999, 1, 20, false},
		{"large_overflow_risk_page", 1000000000000, 20, 1000000000000, 20, true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := evidence.ReadRoutePaginated(idx, "/", tc.page, tc.pageSize)
			if err != nil {
				t.Fatalf("ReadRoutePaginated unexpected error: %v", err)
			}
			if res == nil {
				t.Fatalf("ReadRoutePaginated returned nil result")
			}
			if res.Pagination.Page != tc.expectedPage {
				t.Errorf("expected page %d, got %d", tc.expectedPage, res.Pagination.Page)
			}
			if res.Pagination.Limit != tc.expectedLim {
				t.Errorf("expected limit %d, got %d", tc.expectedLim, res.Pagination.Limit)
			}
			if tc.expectEmpty && len(res.Items) != 0 {
				t.Errorf("expected 0 items for out of bounds page, got %d", len(res.Items))
			}
		})
	}

	// Adversarial stress: Test integer overflow vulnerability on math.MaxInt64
	t.Run("max_int64_page_overflow_protection", func(t *testing.T) {
		panicked := false
		var panicVal interface{}
		var res *evidence.PaginatedRouteResult
		var err error
		func() {
			defer func() {
				if r := recover(); r != nil {
					panicked = true
					panicVal = r
				}
			}()
			res, err = evidence.ReadRoutePaginated(idx, "/", math.MaxInt64, 20)
		}()

		if panicked {
			t.Fatalf("CRITICAL BUG: ReadRoutePaginated panicked on extreme page (math.MaxInt64): %v", panicVal)
		}
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res == nil || len(res.Items) != 0 {
			t.Errorf("expected empty items for extreme page value, got %v", res)
		}
	})
}

func TestExtremeArguments_AppIDStress(t *testing.T) {
	appID := "app_extreme_appid_002"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	// 1. AppID with Unicode and emojis
	t.Run("unicode_and_emoji_appid", func(t *testing.T) {
		unicodeAppID := "app_aplicación_🚀_123"
		idx, _, err := buildLegacyEvidenceForTest(tmpDir, filepath.Join(tmpDir, ".loopie", "contexts"), unicodeAppID, "Unicode App", "nextjs")
		if err != nil {
			t.Fatalf("failed to build evidence index with unicode appID: %v", err)
		}
		if idx.AppID != unicodeAppID {
			t.Errorf("expected appID %s, got %s", unicodeAppID, idx.AppID)
		}
		savedPath := filepath.Join(tmpDir, ".loopie", "contexts", unicodeAppID+".evidence.json")
		loaded, err := evidence.LoadEvidenceIndex(savedPath)
		if err != nil || loaded.AppID != unicodeAppID {
			t.Fatalf("failed to load unicode evidence index: %v", err)
		}
	})

	// 2. AppID with spaces
	t.Run("appid_with_spaces", func(t *testing.T) {
		spaceAppID := "app with spaces 007"
		idx, _, err := buildLegacyEvidenceForTest(tmpDir, filepath.Join(tmpDir, ".loopie", "contexts"), spaceAppID, "Space App", "nextjs")
		if err != nil {
			t.Fatalf("failed to build evidence index with spaces in appID: %v", err)
		}
		if idx.AppID != spaceAppID {
			t.Errorf("expected appID %s, got %s", spaceAppID, idx.AppID)
		}
	})

	// 3. Path traversal in AppID
	t.Run("appid_path_traversal_detection", func(t *testing.T) {
		traversalAppID := "../../traversal_attack"
		contextsDir := filepath.Join(tmpDir, ".loopie", "contexts")
		_, _, err := buildLegacyEvidenceForTest(tmpDir, contextsDir, traversalAppID, "Attack", "nextjs")
		if err == nil {
			t.Errorf("expected error when building evidence index with traversal appID %q, got nil", traversalAppID)
		}
		leakedFile := filepath.Join(tmpDir, "traversal_attack.evidence.json")
		if _, statErr := os.Stat(leakedFile); statErr == nil {
			_ = os.Remove(leakedFile)
			t.Fatalf("CRITICAL BUG: AppID with path traversal %q escaped contextsDir to %s", traversalAppID, leakedFile)
		}
	})

	// 4. Empty and whitespace-only AppID
	t.Run("empty_and_whitespace_appid", func(t *testing.T) {
		for _, invalidID := range []string{"", "   ", "\t\n"} {
			_, err := agentproto.SaveSemanticOutput(tmpDir, invalidID, &agentproto.AgentSemanticInput{})
			if err == nil {
				t.Errorf("expected SaveSemanticOutput to reject empty/whitespace appID %q", invalidID)
			}
			_, err = agentproto.LoadSemanticOutput(tmpDir, invalidID)
			if err == nil {
				t.Errorf("expected LoadSemanticOutput to reject empty/whitespace appID %q", invalidID)
			}
		}
	})
}

// -------------------------------------------------------------
// Category 3: Zero-Route / Empty Project Boundary Tests
// -------------------------------------------------------------

func TestEmptyProject_ZeroRoutesExportAndRead(t *testing.T) {
	appID := "app_empty_project_001"
	tmpDir, cleanup := setupEmptyWorkspace(t, appID)
	defer cleanup()

	// 1. Build evidence index on completely empty project (read/export never write)
	if _, err := loadOrBuildEvidenceIndex(tmpDir, appID); err != nil {
		t.Fatalf("loadOrBuildEvidenceIndex failed on project with zero routes: %v", err)
	}
	contextExportAppID = appID
	contextExportOutput = filepath.Join(tmpDir, "empty_export.json")
	contextExportFormat = "json"

	err := runContextExport(contextExportCmd, nil)
	if err != nil {
		t.Fatalf("runContextExport failed on project with zero routes: %v", err)
	}

	// 2. Validate exported EvidenceIndex
	data, err := os.ReadFile(contextExportOutput)
	if err != nil {
		t.Fatalf("failed to read empty exported file: %v", err)
	}
	var idx evidence.EvidenceIndex
	if err := json.Unmarshal(data, &idx); err != nil {
		t.Fatalf("failed to unmarshal empty EvidenceIndex: %v", err)
	}

	if idx.SchemaVersion != "2.0.0" {
		t.Errorf("expected schema_version 2.0.0, got %s", idx.SchemaVersion)
	}
	// Fallback root page is created by scanner.DetectProjectPages
	if idx.Summary.TotalPages > 1 {
		t.Errorf("expected at most 1 fallback page for empty project, got %d", idx.Summary.TotalPages)
	}
	if idx.Summary.TotalControls != 0 {
		t.Errorf("expected TotalControls = 0, got %d", idx.Summary.TotalControls)
	}
	if idx.Summary.TotalGaps != 0 {
		t.Errorf("expected TotalGaps = 0, got %d", idx.Summary.TotalGaps)
	}

	// 3. Status on empty project
	stEmpty := captureContextStatusJSON(t, appID)
	if stEmpty["evidence_ready"] != true || stEmpty["semantic_applied"] != false || stEmpty["state"] != "evidence_ready" {
		t.Fatalf("expected evidence_ready=true, semantic_applied=false, state=evidence_ready on empty project, got %+v", stEmpty)
	}

	// 4. Read route on empty project
	res, err := evidence.ReadRoutePaginated(&idx, "/", 1, 20)
	if err != nil {
		t.Fatalf("ReadRoutePaginated failed on empty index: %v", err)
	}
	if res.Pagination.TotalItems != 0 {
		t.Errorf("expected 0 total items, got %d", res.Pagination.TotalItems)
	}
	if len(res.Items) != 0 {
		t.Errorf("expected 0 items, got %d", len(res.Items))
	}
}

// -------------------------------------------------------------
// Category 4: Agent Semantic Contract & Security Boundary Tests
// -------------------------------------------------------------

func TestAgentContract_BoundaryViolations(t *testing.T) {
	appID := "app_contract_adversarial_001"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	idx, err := loadOrBuildEvidenceIndex(tmpDir, appID)
	if err != nil || len(idx.Controls) == 0 {
		t.Fatalf("failed to build evidence index: %v", err)
	}

	contextApplyAppID = appID
	contextApplyAllowLegacyV3 = true

	scenarios := []struct {
		name   string
		mutate func(in *agentproto.AgentSemanticInput)
	}{
		{"missing_pages", func(in *agentproto.AgentSemanticInput) { in.Pages = nil }},
		{"missing_page_description", func(in *agentproto.AgentSemanticInput) { in.Pages[0].Description = " " }},
		{"missing_control_title", func(in *agentproto.AgentSemanticInput) { in.Controls[0].Title = "" }},
		{"missing_purpose_and_unknown", func(in *agentproto.AgentSemanticInput) {
			in.Controls[0].Purpose = ""
			in.Controls[0].Unknown = ""
		}},
		{"unknown_kind", func(in *agentproto.AgentSemanticInput) { in.Controls[0].Kind = "hologram" }},
		{"unknown_page_reference", func(in *agentproto.AgentSemanticInput) { in.Controls[0].PageKey = "ghost" }},
		{"duplicate_control_id", func(in *agentproto.AgentSemanticInput) {
			in.Controls = append(in.Controls, in.Controls[0])
		}},
		{"unbound_kind_override", func(in *agentproto.AgentSemanticInput) {
			in.KindOverrides = map[string]string{"evi:control:missing": "display"}
		}},
		{"invalid_kind_override_kind", func(in *agentproto.AgentSemanticInput) {
			in.KindOverrides = map[string]string{in.Controls[0].EvidenceID: "hologram"}
		}},
	}

	semanticPath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".semantic.json")
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			in := v3InputFromEvidence(idx)
			sc.mutate(in)
			payloadPath := filepath.Join(tmpDir, "boundary_"+sc.name+".json")
			raw, _ := json.MarshalIndent(in, "", "  ")
			if err := os.WriteFile(payloadPath, raw, 0644); err != nil {
				t.Fatal(err)
			}
			contextApplyFile = payloadPath
			if err := runContextApply(contextApplyCmd, nil); err == nil {
				t.Fatalf("expected %s to be rejected by apply", sc.name)
			}
			if _, statErr := os.Stat(semanticPath); statErr == nil {
				t.Fatalf("rejected payload %s must not write .semantic.json", sc.name)
			}
		})
	}

	// Legacy v2 payloads are rejected with INVALID_SCHEMA before any semantic check.
	t.Run("legacy_v2_payload_rejected", func(t *testing.T) {
		v2Path := filepath.Join(tmpDir, "legacy_v2.json")
		if err := os.WriteFile(v2Path, []byte(`{"schema_version":"2.0.0","app_id":"`+appID+`"}`), 0644); err != nil {
			t.Fatal(err)
		}
		contextApplyFile = v2Path
		if err := runContextApply(contextApplyCmd, nil); err == nil {
			t.Fatalf("expected legacy v2 payload to be rejected")
		}
	})
}

// -------------------------------------------------------------
// Category 5: AppID Path Traversal Security & Fail-Closed Tests
// -------------------------------------------------------------

func TestAppID_PathTraversalSecurity(t *testing.T) {
	appID := "app_security_base_001"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	traversalPayloads := []string{
		"../../evil",
		"../escape",
		"..\\win_escape",
		"evil/nested",
		"evil\\nested",
		"app:colon",
		"/root/escape",
		"\\root\\escape",
		"app?mark",
		"app*star",
		"app|pipe",
		"app<bracket>",
	}

	for _, payload := range traversalPayloads {
		t.Run(fmt.Sprintf("export_reject_%s", payload), func(t *testing.T) {
			contextExportAppID = payload
			contextExportOutput = ""
			contextExportFormat = "json"
			err := runContextExport(contextExportCmd, nil)
			if err == nil {
				t.Fatalf("expected runContextExport to reject traversal appID %q", payload)
			}
		})

		t.Run(fmt.Sprintf("read_reject_%s", payload), func(t *testing.T) {
			contextReadAppID = payload
			contextReadEvidenceID = "evi:test"
			contextReadRoute = ""
			contextReadFilePath = ""
			contextFile = ""
			err := runContextRead(contextReadCmd, nil)
			if err == nil {
				t.Fatalf("expected runContextRead to reject traversal appID %q", payload)
			}
		})

		t.Run(fmt.Sprintf("status_reject_%s", payload), func(t *testing.T) {
			contextStatusAppID = payload
			err := runContextStatus(contextStatusCmd, nil)
			if err == nil {
				t.Fatalf("expected runContextStatus to reject traversal appID %q", payload)
			}
		})

		t.Run(fmt.Sprintf("storage_save_reject_%s", payload), func(t *testing.T) {
			_, err := agentproto.SaveSemanticOutput(tmpDir, payload, &agentproto.AgentSemanticInput{AppID: payload})
			if err == nil {
				t.Fatalf("expected SaveSemanticOutput to reject traversal appID %q", payload)
			}
		})

		t.Run(fmt.Sprintf("storage_load_reject_%s", payload), func(t *testing.T) {
			_, err := agentproto.LoadSemanticOutput(tmpDir, payload)
			if err == nil {
				t.Fatalf("expected LoadSemanticOutput to reject traversal appID %q", payload)
			}
		})
	}
}
