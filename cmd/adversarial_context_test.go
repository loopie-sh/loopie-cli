package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
)

// =============================================================================
// ADVERSARIAL ATTACK SUITE: CLI Context Commands (Read / Apply / Export / Status)
// Target: cmd/context.go & pkg/evidence/reader.go
// Roles: Critic / Specialist (Adversarial stress testing)
// =============================================================================

func setupAdversarialWorkspace(t *testing.T, appID string) (string, func()) {
	tmpDir, err := os.MkdirTemp("", "adv_context_test_*")
	if err != nil {
		t.Fatalf("failed to create temp workspace: %v", err)
	}

	cfg := &config.LocalConfig{
		AppID:     appID,
		AppName:   "Adversarial Target App",
		Framework: "react",
	}
	if err := config.SaveLocalConfig(cfg, tmpDir); err != nil {
		t.Fatalf("failed to save local config: %v", err)
	}

	srcDir := filepath.Join(tmpDir, "src", "pages")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatalf("failed to create src dir: %v", err)
	}
	checkoutPage := filepath.Join(srcDir, "checkout.tsx")
	sampleCode := `import React from 'react';

export default function CheckoutPage() {
  const onPay = () => { console.log('paying'); };
  return (
    <div>
      <h1>Checkout</h1>
      <button id="pay" onClick={onPay}>Confirm Payment</button>
      <a href="/terms">Terms of Service</a>
    </div>
  );
}
`
	if err := os.WriteFile(checkoutPage, []byte(sampleCode), 0644); err != nil {
		t.Fatalf("failed to write checkout page: %v", err)
	}

	origWd, _ := os.Getwd()
	_ = os.Chdir(tmpDir)

	cleanup := func() {
		_ = os.Chdir(origWd)
		_ = os.RemoveAll(tmpDir)
	}
	return tmpDir, cleanup
}

// -----------------------------------------------------------------------------
// ATTACK 1: PATH TRAVERSAL ATTACKS ON context read
// -----------------------------------------------------------------------------

func TestAdversarial_PathTraversal_ContextRead(t *testing.T) {
	appID := "app_adv_traversal_01"
	_, cleanup := setupAdversarialWorkspace(t, appID)
	defer cleanup()

	traversalPayloads := []struct {
		name string
		path string
	}{
		{
			name: "Unix dot-dot traversal to /etc/passwd",
			path: "../../../etc/passwd",
		},
		{
			name: "Unix deep traversal to /etc/shadow",
			path: "../../../../../../../../../../../../../etc/shadow",
		},
		{
			name: "Windows backslash traversal",
			path: `..\..\..\Windows\win.ini`,
		},
		{
			name: "Windows deep backslash traversal",
			path: `..\..\..\..\..\..\..\..\..\Windows\System32\drivers\etc\hosts`,
		},
		{
			name: "Windows drive letter absolute path",
			path: `C:\Windows\System32\drivers\etc\hosts`,
		},
		{
			name: "Windows forward-slash absolute path",
			path: `C:/Windows/win.ini`,
		},
		{
			name: "UNC path traversal",
			path: `\\127.0.0.1\c$\Windows\win.ini`,
		},
		{
			name: "Root forward slash",
			path: `/etc/passwd`,
		},
		{
			name: "Root backslash",
			path: `\Windows\win.ini`,
		},
		{
			name: "Internal directory traversal breakout",
			path: `src/pages/../../../../../../../../etc/passwd`,
		},
		{
			name: "Immediate parent escape",
			path: `../outside.txt`,
		},
	}

	for _, payload := range traversalPayloads {
		t.Run(payload.name, func(t *testing.T) {
			// Reset flags
			contextReadFilePath = payload.path
			contextReadEvidenceID = ""
			contextReadRoute = ""
			contextFile = ""

			err := runContextRead(contextReadCmd, nil)
			if err == nil {
				t.Fatalf("[CRITICAL SECURITY VULNERABILITY] Path traversal payload %q was NOT blocked!", payload.path)
			}

			// Verify error message indicates security violation
			errMsg := err.Error()
			if !strings.Contains(errMsg, "security violation") && !strings.Contains(errMsg, "denied") && !strings.Contains(errMsg, "SECURITY_VIOLATION") {
				t.Fatalf("[INSUFFICIENT SECURITY ENFORCEMENT] Expected security violation error, got: %s", errMsg)
			}
		})
	}
}

// Verify valid file inside project succeeds and returns exact sliced content
func TestAdversarial_ValidFileSlice_ContextRead(t *testing.T) {
	appID := "app_adv_valid_slice_01"
	_, cleanup := setupAdversarialWorkspace(t, appID)
	defer cleanup()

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

	contextReadFilePath = "src/pages/checkout.tsx"
	contextReadStartLine = 1
	contextReadEndLine = 5
	contextReadEvidenceID = ""
	contextReadRoute = ""
	contextFile = ""

	err := runContextRead(contextReadCmd, nil)
	if err != nil {
		t.Fatalf("Valid file slice inside project root should succeed, got err: %v", err)
	}
	var sliceResp map[string]interface{}
	if err := json.Unmarshal(buf.Bytes(), &sliceResp); err != nil {
		t.Fatalf("expected valid JSON from context read, got %q: %v", buf.String(), err)
	}
	content, _ := sliceResp["content"].(string)
	if !strings.Contains(content, "export default function CheckoutPage") {
		t.Fatalf("expected sliced content to include CheckoutPage function, got %+v", sliceResp)
	}
	if sliceResp["start_line"] != float64(1) || sliceResp["end_line"] != float64(5) {
		t.Fatalf("expected start_line=1, end_line=5, got %+v", sliceResp)
	}
}

// -----------------------------------------------------------------------------
// ATTACK 2: context apply ADVERSARIAL ATTACKS
// -----------------------------------------------------------------------------

func TestAdversarial_ContextApply_TamperedEvidenceRejection(t *testing.T) {
	appID := "app_adv_apply_tamper_01"
	tmpDir, cleanup := setupAdversarialWorkspace(t, appID)
	defer cleanup()

	// 1. Export evidence first
	idx, err := loadOrBuildEvidenceIndex(tmpDir, appID)
	if err != nil || len(idx.Controls) == 0 {
		t.Fatalf("Failed to generate test evidence: %v", err)
	}
	validCtrl := idx.Controls[0]

	// 2. Construct attack payload with tampered hash (flip 1 char)
	tamperedHash := validCtrl.ContentHash
	if tamperedHash[len(tamperedHash)-1] == 'a' {
		tamperedHash = tamperedHash[:len(tamperedHash)-1] + "b"
	} else {
		tamperedHash = tamperedHash[:len(tamperedHash)-1] + "a"
	}

	tamperedPayload := agentproto.AgentSemanticInput{
		SchemaVersion: "2.0.0",
		AppID:         appID,
		GeneratedBy:   "agent:adversarial-tester",
		ProductProfile: agentproto.ProductProfile{
			AppType:        "SaaS",
			TargetAudience: "Users",
			CoreValueProp:  "Fast Checkout",
			AhaMoment:      "Instant confirmation",
		},
		CoreTasks: []agentproto.CoreTaskItem{
			{TaskID: "task_1", Name: "Pay"},
		},
		ControlSemantics: []agentproto.ControlSemanticItem{
			{
				EvidenceID:       validCtrl.EvidenceID,
				EvidenceHash:     tamperedHash, // TAMPERED!
				ActionRole:       string(agentproto.ActionRoleActionTrigger),
				BusinessBoundary: "trigger_only",
			},
		},
	}

	tamperedFilePath := filepath.Join(tmpDir, "tampered_hash.json")
	data, _ := json.Marshal(tamperedPayload)
	_ = os.WriteFile(tamperedFilePath, data, 0644)

	contextApplyFile = tamperedFilePath
	contextApplyAppID = appID

	err = runContextApply(contextApplyCmd, nil)
	if err == nil {
		t.Fatalf("[TAMPER BYPASS DETECTED] runContextApply accepted tampered evidence hash!")
	}
	// The legacy v2 apply path was removed (D2); any v2 payload must be rejected
	// before its evidence hash or business boundary is ever considered.
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) || appErr.Code != "INVALID_SCHEMA" || appErr.ExitCode != exitcode.ExitInvalidArgs {
		t.Fatalf("Expected INVALID_SCHEMA (exit 2) for legacy v2 apply payload, got: %v", err)
	}
}

func TestAdversarial_ContextApply_ConversionBoundaryRejection(t *testing.T) {
	appID := "app_adv_apply_boundary_01"
	tmpDir, cleanup := setupAdversarialWorkspace(t, appID)
	defer cleanup()

	idx, err := loadOrBuildEvidenceIndex(tmpDir, appID)
	if err != nil || len(idx.Controls) == 0 {
		t.Fatalf("Failed to generate test evidence: %v", err)
	}
	validCtrl := idx.Controls[0]

	// External agent tries to claim static button click is verified_success
	boundaryViolationPayload := agentproto.AgentSemanticInput{
		SchemaVersion: "2.0.0",
		AppID:         appID,
		GeneratedBy:   "agent:adversarial-tester",
		ProductProfile: agentproto.ProductProfile{
			AppType:        "SaaS",
			TargetAudience: "Users",
			CoreValueProp:  "Fast Checkout",
			AhaMoment:      "Instant confirmation",
		},
		CoreTasks: []agentproto.CoreTaskItem{
			{TaskID: "task_1", Name: "Pay"},
		},
		ControlSemantics: []agentproto.ControlSemanticItem{
			{
				EvidenceID:       validCtrl.EvidenceID,
				EvidenceHash:     validCtrl.ContentHash,
				ActionRole:       string(agentproto.ActionRoleActionTrigger),
				BusinessBoundary: "verified_success", // VIOLATION!
			},
		},
	}

	violationFilePath := filepath.Join(tmpDir, "boundary_violation.json")
	data, _ := json.Marshal(boundaryViolationPayload)
	_ = os.WriteFile(violationFilePath, data, 0644)

	contextApplyFile = violationFilePath
	contextApplyAppID = appID

	err = runContextApply(contextApplyCmd, nil)
	if err == nil {
		t.Fatalf("[CONVERSION BOUNDARY BREACH] runContextApply accepted static click as verified_success!")
	}
	// The legacy v2 apply path was removed (D2); any v2 payload must be rejected
	// before its business boundary claim is ever accepted.
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) || appErr.Code != "INVALID_SCHEMA" || appErr.ExitCode != exitcode.ExitInvalidArgs {
		t.Fatalf("Expected INVALID_SCHEMA (exit 2) for legacy v2 apply payload, got: %v", err)
	}
}

func TestAdversarial_ContextApply_MalformedJSONAndMissingFile(t *testing.T) {
	appID := "app_adv_apply_malformed_01"
	tmpDir, cleanup := setupAdversarialWorkspace(t, appID)
	defer cleanup()

	// 1. Non-existent file
	contextApplyFile = filepath.Join(tmpDir, "does_not_exist.json")
	contextApplyAppID = appID
	err1 := runContextApply(contextApplyCmd, nil)
	if err1 == nil || !strings.Contains(err1.Error(), "FILE_NOT_FOUND") {
		t.Fatalf("Expected FILE_NOT_FOUND for non-existent file, got: %v", err1)
	}

	// 2. Corrupted malformed JSON
	corruptedFile := filepath.Join(tmpDir, "corrupted.json")
	_ = os.WriteFile(corruptedFile, []byte("{ \"schema_version\": \"2.0.0\", broken_json..."), 0644)
	contextApplyFile = corruptedFile
	err2 := runContextApply(contextApplyCmd, nil)
	if err2 == nil || !strings.Contains(err2.Error(), "INVALID_SCHEMA") {
		t.Fatalf("Expected INVALID_SCHEMA for corrupted JSON, got: %v", err2)
	}
}

// -----------------------------------------------------------------------------
// ATTACK 3: context read WITH FORGED EVIDENCE ID
// -----------------------------------------------------------------------------

func TestAdversarial_ContextRead_FakeEvidenceIDRejection(t *testing.T) {
	appID := "app_adv_read_fake_id_01"
	_, cleanup := setupAdversarialWorkspace(t, appID)
	defer cleanup()

	contextReadAppID = appID
	contextReadEvidenceID = "evi:control:/:nonexistent.tsx:99:fake"
	contextReadFilePath = ""
	contextReadRoute = ""

	err := runContextRead(contextReadCmd, nil)
	if err == nil {
		t.Fatalf("[EVIDENCE LEAK] runContextRead should fail on non-existent evidence ID, got nil!")
	}
	if !strings.Contains(err.Error(), "EVIDENCE_NOT_FOUND") {
		t.Fatalf("Expected EVIDENCE_NOT_FOUND error, got: %v", err)
	}
}
