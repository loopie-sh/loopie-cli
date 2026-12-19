package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
)

func setupV4TestWorkspace(t *testing.T, appID string) (string, func()) {
	t.Helper()
	tmpDir := t.TempDir()
	if err := config.SaveLocalConfig(&config.LocalConfig{
		AppID:     appID,
		AppName:   "V4 E2E App",
		Framework: "nextjs",
	}, tmpDir); err != nil {
		t.Fatalf("save local config: %v", err)
	}

	pagesDir := filepath.Join(tmpDir, "src", "pages")
	if err := os.MkdirAll(pagesDir, 0755); err != nil {
		t.Fatalf("mkdir pages: %v", err)
	}
	pageSrc := `import React from 'react';

export default function DeployPage() {
  const triggerRelease = () => {
    fetch('/api/release', { method: 'POST' });
  };
  return (
    <main>
      <h1>Release Console</h1>
      <button onClick={triggerRelease}>Publish Build</button>
      <a href="/logs">View Logs</a>
      <div className="toolbar">
        <button onClick={triggerRelease}>Retry</button>
        <button onClick={triggerRelease}>Rollback</button>
      </div>
    </main>
  );
}
`
	if err := os.WriteFile(filepath.Join(pagesDir, "index.tsx"), []byte(pageSrc), 0644); err != nil {
		t.Fatalf("write index.tsx: %v", err)
	}

	resetFlags := func() {
		contextGenProject = ""
		contextGenOutputDir = ""
		contextGenStrictAccounting = true
		contextExportOutput = ""
		contextExportFormat = "json"
		contextExportSource = "evidence"
		contextExportAppID = ""
		contextExportIncludeRuntime = true
		contextReadAppID = ""
		contextReadEvidenceID = ""
		contextReadRoute = ""
		contextReadQueue = ""
		contextReadFilePath = ""
		contextApplyFile = ""
		contextApplyAppID = ""
		contextApplyAllowLegacyV3 = true
		contextStatusAppID = ""
		contextFile = ""
	}
	resetFlags()

	origWD, _ := os.Getwd()
	_ = os.Chdir(tmpDir)
	return tmpDir, func() {
		_ = os.Chdir(origWD)
		resetFlags()
	}
}

func captureJSON(t *testing.T, fn func() error) (map[string]interface{}, error) {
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

	err := fn()
	if err != nil {
		return nil, err
	}
	var out map[string]interface{}
	if uerr := json.Unmarshal(buf.Bytes(), &out); uerr != nil {
		t.Fatalf("expected valid JSON output, got %q: %v", buf.String(), uerr)
	}
	return out, nil
}

func buildValidV4Doc(appID string, idxV3 *evidence.EvidenceIndexV3) agentproto.SemanticV4Document {
	controls := make([]agentproto.SemanticV4Control, 0, len(idxV3.Controls))
	for i, c := range idxV3.Controls {
		title := c.StaticText
		if title == "" {
			title = c.Tag
		}
		purpose := "Start the selected build or open its log and update the deployment status"
		if i == 1 {
			purpose = "Open the build log to inspect live output and error traces for this release"
		} else if i == 2 {
			purpose = "Retry the failed build and refresh its progress in the status panel"
		} else if i >= 3 {
			purpose = "Restore the previous verified release in production and record the rollback in the audit log"
		}
		controls = append(controls, agentproto.SemanticV4Control{
			SemanticControl: agentproto.SemanticControl{
				EvidenceID: c.EvidenceID,
				PageKey:    "home",
				Title:      title,
				Purpose:    purpose,
				Kind:       c.Tag,
			},
			ThreeEvidence: c.ThreeEvidence,
			Locator:       c.Locator,
		})
	}

	return agentproto.SemanticV4Document{
		VersionContentLock: evidence.NewVersionContentLock(agentproto.SchemaVersionV4, idxV3.SourceTreeHash),
		AppID:              appID,
		GeneratedBy:        "agent:v4-test",
		GeneratedAt:        "2026-12-07T00:00:00Z",
		ConservationLedger: idxV3.ConservationLedger,
		ProductProfile: agentproto.ProductProfile{
			AppType:        "developer_tools",
			TargetAudience: "Engineers who manage production releases and rollbacks",
			CoreValueProp:  "Shorten delivery times by managing builds, logs, and rollbacks in one place",
			AhaMoment:      "Start the first successful build and verify deployment in its log",
		},
		CoreTasks: []agentproto.CoreTaskItem{
			{TaskID: "task_publish", Name: "Start a release", Description: "Start a build in the console and check the release log"},
		},
		Pages: []agentproto.SemanticPage{
			{
				Key:         "home",
				Name:        "Release console",
				Paths:       []string{"/"},
				UserNeed:    "Build a new release, retry or roll back a deployment, and inspect the logs",
				Description: "Engineers inspect the current release, deploy a new version, retry or roll back failed builds, and review the deployment log.",
			},
		},
		Controls: controls,
	}
}

func TestContextV4FullLifecycle_GenerateExportReadApplyStatus(t *testing.T) {
	appID := "app_v4_lifecycle_001"
	tmpDir, cleanup := setupV4TestWorkspace(t, appID)
	defer cleanup()

	// 1. generate
	genOut, err := captureJSON(t, func() error {
		return runContextGenerate(contextGenCmd, nil)
	})
	if err != nil {
		t.Fatalf("context generate failed: %v", err)
	}
	if genOut["schema_version"] != evidence.SchemaVersionV3 {
		t.Fatalf("expected schema_version %q, got %v", evidence.SchemaVersionV3, genOut["schema_version"])
	}
	if genOut["dict_version"] != assets.DictVersion() {
		t.Fatalf("expected dict_version %q, got %v", assets.DictVersion(), genOut["dict_version"])
	}
	if genOut["balanced"] != true {
		t.Fatalf("expected balanced=true, got %v", genOut["balanced"])
	}
	acc, ok := genOut["accounting"].(map[string]interface{})
	if !ok || acc["silent_skipped"] != float64(0) || acc["balanced"] != true {
		t.Fatalf("unexpected accounting ledger: %#v", genOut["accounting"])
	}

	// semantic-task.json must be the V4 authoring task contract.
	taskPath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".semantic-task.json")
	taskRaw, err := os.ReadFile(taskPath)
	if err != nil {
		t.Fatalf("expected V4 semantic task file: %v", err)
	}
	var taskDoc map[string]interface{}
	if err := json.Unmarshal(taskRaw, &taskDoc); err != nil {
		t.Fatalf("semantic task file is not valid JSON: %v", err)
	}
	if taskDoc["schema_version"] != "4.0.0" {
		t.Fatalf("expected semantic task schema_version 4.0.0, got %v", taskDoc["schema_version"])
	}
	if taskDoc["task"] != "author_static_semantic_v4" {
		t.Fatalf("expected task author_static_semantic_v4, got %v", taskDoc["task"])
	}
	if taskDoc["dict_version"] != assets.DictVersion() || taskDoc["conservation_ledger"] == nil {
		t.Fatalf("expected V4 lock and ledger fields in semantic task, got %#v", taskDoc)
	}
	tpl, ok := taskDoc["template"].(map[string]interface{})
	if !ok || tpl["schema_version"] != agentproto.SchemaVersionV4 {
		t.Fatalf("expected V4 template in semantic task, got %#v", taskDoc["template"])
	}

	evPath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".evidence.json")
	idxV3, isV3, err := loadEvidenceIndexV3(evPath)
	if err != nil || !isV3 || idxV3 == nil {
		t.Fatalf("expected persisted EvidenceIndexV3, isV3=%v err=%v", isV3, err)
	}
	if len(idxV3.Controls) < 3 {
		t.Fatalf("expected at least 3 controls in EvidenceIndexV3, got %d", len(idxV3.Controls))
	}

	// 2. export evidence
	contextExportAppID = appID
	contextExportSource = "evidence"
	contextExportFormat = "json"
	expEvOut, err := captureJSON(t, func() error {
		return runContextExport(contextExportCmd, nil)
	})
	if err != nil {
		t.Fatalf("context export evidence failed: %v", err)
	}
	if expEvOut["schema_version"] != evidence.SchemaVersionV3 || expEvOut["dict_version"] != assets.DictVersion() {
		t.Fatalf("unexpected export evidence metadata: %#v", expEvOut)
	}

	// 3. read by evidence-id, route, and queue=runtime_verify
	contextReadAppID = appID
	contextReadEvidenceID = idxV3.Controls[0].EvidenceID
	readIDOut, err := captureJSON(t, func() error {
		return runContextRead(contextReadCmd, nil)
	})
	if err != nil {
		t.Fatalf("context read --evidence-id failed: %v", err)
	}
	if readIDOut["schema_version"] != evidence.SchemaVersionV3 || readIDOut["three_evidence"] == nil {
		t.Fatalf("expected v3 three_evidence in read output, got %#v", readIDOut)
	}

	contextReadEvidenceID = ""
	contextReadRoute = "/"
	readRouteOut, err := captureJSON(t, func() error {
		return runContextRead(contextReadCmd, nil)
	})
	if err != nil {
		t.Fatalf("context read --route failed: %v", err)
	}
	if readRouteOut["total"] == float64(0) {
		t.Fatalf("expected controls on route /, got %#v", readRouteOut)
	}

	contextReadRoute = ""
	contextReadQueue = "runtime_verify"
	readQueueOut, err := captureJSON(t, func() error {
		return runContextRead(contextReadCmd, nil)
	})
	if err != nil {
		t.Fatalf("context read --queue runtime_verify failed: %v", err)
	}
	if readQueueOut["queue"] != "runtime_verify" || readQueueOut["dict_version"] != assets.DictVersion() {
		t.Fatalf("unexpected queue output: %#v", readQueueOut)
	}

	// 4. apply valid v4 document
	doc := buildValidV4Doc(appID, idxV3)
	docPath := filepath.Join(tmpDir, "semantic_v4_valid.json")
	rawDoc, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(docPath, rawDoc, 0644); err != nil {
		t.Fatal(err)
	}
	contextApplyFile = docPath
	contextApplyAppID = appID
	applyOut, err := captureJSON(t, func() error {
		return runContextApply(contextApplyCmd, nil)
	})
	if err != nil {
		t.Fatalf("context apply v4 failed: %v", err)
	}
	if applyOut["schema_version"] != agentproto.SchemaVersionV4 || applyOut["dict_version"] != assets.DictVersion() || applyOut["balanced"] != true {
		t.Fatalf("unexpected apply v4 output: %#v", applyOut)
	}

	// 5. export semantic v4 (json & markdown)
	contextExportSource = "semantic"
	contextExportFormat = "markdown"
	expSemOut, err := captureJSON(t, func() error {
		return runContextExport(contextExportCmd, nil)
	})
	if err != nil {
		t.Fatalf("context export semantic v4 failed: %v", err)
	}
	if expSemOut["schema_version"] != agentproto.SchemaVersionV4 || expSemOut["dict_version"] != assets.DictVersion() {
		t.Fatalf("unexpected export semantic v4 metadata: %#v", expSemOut)
	}

	// 6. status reports v4 applied, dict matched, balanced
	contextStatusAppID = appID
	statusOut, err := captureJSON(t, func() error {
		return runContextStatus(contextStatusCmd, nil)
	})
	if err != nil {
		t.Fatalf("context status v4 failed: %v", err)
	}
	if statusOut["semantic_applied"] != true || statusOut["semantic_schema_version"] != agentproto.SchemaVersionV4 {
		t.Fatalf("unexpected status semantic fields: %#v", statusOut)
	}
	if statusOut["dict_version"] != assets.DictVersion() || statusOut["dict_version_matched"] != true || statusOut["balanced"] != true {
		t.Fatalf("unexpected status v4 lock/ledger fields: %#v", statusOut)
	}
}

func TestContextApplyV4_RejectionsAndZeroDiskWrite(t *testing.T) {
	appID := "app_v4_reject_001"
	tmpDir, cleanup := setupV4TestWorkspace(t, appID)
	defer cleanup()

	if _, err := captureJSON(t, func() error { return runContextGenerate(contextGenCmd, nil) }); err != nil {
		t.Fatalf("generate failed: %v", err)
	}
	evPath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".evidence.json")
	idxV3, _, err := loadEvidenceIndexV3(evPath)
	if err != nil {
		t.Fatal(err)
	}
	semanticTarget := filepath.Join(tmpDir, ".loopie", "contexts", appID+".semantic.json")

	assertAppExitCode := func(t *testing.T, err error, wantCode int) {
		t.Helper()
		if err == nil {
			t.Fatalf("expected error with exit code %d, got nil", wantCode)
		}
		var appErr *exitcode.AppError
		if !errors.As(err, &appErr) {
			t.Fatalf("expected *exitcode.AppError, got %T: %v", err, err)
		}
		if appErr.ExitCode != wantCode {
			t.Fatalf("expected exit code %d, got %d (code=%s msg=%s)", wantCode, appErr.ExitCode, appErr.Code, appErr.Message)
		}
		if _, statErr := os.Stat(semanticTarget); statErr == nil {
			t.Fatalf("zero-write violated: %s was written on failed apply", semanticTarget)
		}
	}

	t.Run("dict_version_drift_exit_11", func(t *testing.T) {
		doc := buildValidV4Doc(appID, idxV3)
		doc.DictVersion = "r5-dict-drifted-old"
		p := filepath.Join(tmpDir, "bad_dict.json")
		raw, _ := json.MarshalIndent(doc, "", "  ")
		_ = os.WriteFile(p, raw, 0644)
		contextApplyFile = p
		contextApplyAppID = appID
		assertAppExitCode(t, runContextApply(contextApplyCmd, nil), exitcode.DictVersionDrift)
	})

	t.Run("conservation_imbalance_exit_10", func(t *testing.T) {
		doc := buildValidV4Doc(appID, idxV3)
		doc.ConservationLedger.SilentSkipped = 1
		doc.ConservationLedger.Expected = doc.ConservationLedger.Processed + 1
		p := filepath.Join(tmpDir, "bad_ledger.json")
		raw, _ := json.MarshalIndent(doc, "", "  ")
		_ = os.WriteFile(p, raw, 0644)
		contextApplyFile = p
		contextApplyAppID = appID
		assertAppExitCode(t, runContextApply(contextApplyCmd, nil), exitcode.ConservationImbalance)
	})

	t.Run("generic_fluff_hard_gate_exit_12", func(t *testing.T) {
		doc := buildValidV4Doc(appID, idxV3)
		doc.Controls[0].Purpose = "click button"
		p := filepath.Join(tmpDir, "bad_fluff.json")
		raw, _ := json.MarshalIndent(doc, "", "  ")
		_ = os.WriteFile(p, raw, 0644)
		contextApplyFile = p
		contextApplyAppID = appID
		assertAppExitCode(t, runContextApply(contextApplyCmd, nil), exitcode.HardGateBlocked)
	})

	t.Run("container_merge_hard_gate_exit_12", func(t *testing.T) {
		doc := buildValidV4Doc(appID, idxV3)
		// Add a merged <div> container pointing to lines 12-15 containing 2 independent <button> elements
		doc.Controls = append(doc.Controls, agentproto.SemanticV4Control{
			SemanticControl: agentproto.SemanticControl{
				EvidenceID: "ctrl:merged_toolbar",
				PageKey:    "home",
				Title:      "Action toolbar",
				Purpose:    "Retry or roll back a deployment and refresh its status",
				Kind:       "div",
			},
			ThreeEvidence: evidence.StaticThreeEvidence{
				ClickBinding:       evidence.EvidenceStateUnknown,
				InteractiveRole:    evidence.EvidenceStateUnknown,
				KeyboardFocusable:  evidence.EvidenceStateUnknown,
				BubblingContainer:  false,
				StaticStatus:       evidence.StaticStatusUnknown,
				NeedsRuntimeVerify: true,
			},
			Locator: evidence.PenetrationLocator{
				CallSite: &evidence.SourceLocation{
					FilePath: "src/pages/index.tsx",
					Line:     12,
					EndLine:  15,
				},
				LocatorType: evidence.LocatorTypeRoleName,
			},
		})
		p := filepath.Join(tmpDir, "bad_container_merge.json")
		raw, _ := json.MarshalIndent(doc, "", "  ")
		_ = os.WriteFile(p, raw, 0644)
		contextApplyFile = p
		contextApplyAppID = appID
		assertAppExitCode(t, runContextApply(contextApplyCmd, nil), exitcode.HardGateBlocked)
	})

	t.Run("path_guard_escape_exit_13", func(t *testing.T) {
		doc := buildValidV4Doc(appID, idxV3)
		raw, _ := json.MarshalIndent(doc, "", "  ")
		escapedTarget := filepath.Join(tmpDir, "outside_contexts.semantic.json")
		err := runContextApplyV4(tmpDir, appID, raw, escapedTarget)
		assertAppExitCode(t, err, exitcode.WriteGuardBlocked)
		if _, statErr := os.Stat(escapedTarget); statErr == nil {
			t.Fatalf("path guard violated: escaped file %s was written", escapedTarget)
		}
	})
}
