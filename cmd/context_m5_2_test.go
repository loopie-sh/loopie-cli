package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/exitcode"
)

func resetM52ContextFlags() {
	contextExportAppID = ""
	contextExportSource = "evidence"
	contextExportFormat = "json"
	contextExportOutput = ""
	contextExportIncludeRuntime = true
	contextReadAppID = ""
	contextReadEvidenceID = ""
	contextReadRoute = ""
	contextReadQueue = ""
	contextReadFilePath = ""
	contextReadPage = 1
	contextReadPageSize = 20
	contextApplyFile = ""
	contextApplyAppID = ""
	contextApplyAllowLegacyV3 = true
	contextStatusAppID = ""
	contextFile = ""
	contextName = ""
	contextFramework = ""
}

func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if info.IsDir() {
			out[rel+"/"] = "dir"
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		out[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot tree failed: %v", err)
	}
	return out
}

func assertSameTree(t *testing.T, before, after map[string]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("directory tree changed: before=%d entries after=%d entries", len(before), len(after))
	}
	for k, v := range before {
		got, ok := after[k]
		if !ok {
			t.Fatalf("directory tree lost entry %s", k)
		}
		if got != v {
			t.Fatalf("directory tree modified entry %s", k)
		}
	}
}

func requireAppError(t *testing.T, err error, wantCode string, wantExit int) *exitcode.AppError {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error code %s, got nil", wantCode)
	}
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected *exitcode.AppError, got %T: %v", err, err)
	}
	if wantCode != "" && appErr.Code != wantCode {
		t.Fatalf("expected code %s, got %s (%v)", wantCode, appErr.Code, err)
	}
	if wantExit != 0 && appErr.ExitCode != wantExit {
		t.Fatalf("expected exit code %d, got %d (%v)", wantExit, appErr.ExitCode, err)
	}
	return appErr
}

func TestM52_ExportEvidenceRejectsMarkdownFormat(t *testing.T) {
	resetM52ContextFlags()
	t.Cleanup(resetM52ContextFlags)
	appID := "app_m52_export_format"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()
	if _, err := loadOrBuildEvidenceIndex(tmpDir, appID); err != nil {
		t.Fatalf("loadOrBuildEvidenceIndex failed: %v", err)
	}

	contextExportAppID = appID
	contextExportSource = "evidence"
	contextExportFormat = "markdown"
	contextExportOutput = ""
	err := runContextExport(contextExportCmd, nil)
	requireAppError(t, err, "INVALID_ARGS", exitcode.ExitInvalidArgs)

	// semantic source still supports markdown
	contextExportSource = "semantic"
	contextExportFormat = "markdown"
	mdOut := filepath.Join(tmpDir, "semantic.md")
	contextExportOutput = mdOut
	// no semantic file exists yet -> FILE_NOT_FOUND, proving format validation passed
	err = runContextExport(contextExportCmd, nil)
	requireAppError(t, err, "FILE_NOT_FOUND", exitcode.ExitInvalidArgs)
}

func TestM52_ReadAndExportAreReadOnlyOnMissingEvidence(t *testing.T) {
	resetM52ContextFlags()
	t.Cleanup(resetM52ContextFlags)
	appID := "app_m52_readonly"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	before := snapshotTree(t, tmpDir)

	contextExportAppID = appID
	contextExportSource = "evidence"
	contextExportFormat = "json"
	err := runContextExport(contextExportCmd, nil)
	appErr := requireAppError(t, err, "EVIDENCE_NOT_FOUND", exitcode.ExitInvalidArgs)
	if !strings.Contains(strings.ToLower(appErr.Remedy), "context generate") {
		t.Fatalf("expected remediation hint mentioning context generate, got %q", appErr.Remedy)
	}
	assertSameTree(t, before, snapshotTree(t, tmpDir))

	contextReadAppID = appID
	contextReadRoute = "/"
	err = runContextRead(contextReadCmd, nil)
	requireAppError(t, err, "EVIDENCE_NOT_FOUND", exitcode.ExitInvalidArgs)
	assertSameTree(t, before, snapshotTree(t, tmpDir))

	contextReadRoute = ""
	contextReadEvidenceID = "evi:control:missing"
	err = runContextRead(contextReadCmd, nil)
	requireAppError(t, err, "EVIDENCE_NOT_FOUND", exitcode.ExitInvalidArgs)
	assertSameTree(t, before, snapshotTree(t, tmpDir))

	contextExportFormat = "markdown"
	err = runContextExport(contextExportCmd, nil)
	requireAppError(t, err, "INVALID_ARGS", exitcode.ExitInvalidArgs)
	assertSameTree(t, before, snapshotTree(t, tmpDir))
}

func TestM52_CorruptedSchemaMatchingFilesReturnExplicitError(t *testing.T) {
	resetM52ContextFlags()
	t.Cleanup(resetM52ContextFlags)
	appID := "app_m52_corrupted"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()
	contextsDir := filepath.Join(tmpDir, ".loopie", "contexts")
	if err := os.MkdirAll(contextsDir, 0755); err != nil {
		t.Fatal(err)
	}

	evidencePath := filepath.Join(contextsDir, appID+".evidence.json")
	if err := os.WriteFile(evidencePath, []byte("{\n  \"schema_version\": \"3.0.0\",\n  \"app_id\": \""+appID+"\",\n  \"routes\": [\n"), 0644); err != nil {
		t.Fatal(err)
	}
	contextExportAppID = appID
	contextExportSource = "evidence"
	contextExportFormat = "json"
	requireAppError(t, runContextExport(contextExportCmd, nil), "INVALID_SCHEMA", exitcode.ExitInvalidArgs)

	contextReadAppID = appID
	contextReadRoute = "/"
	requireAppError(t, runContextRead(contextReadCmd, nil), "INVALID_SCHEMA", exitcode.ExitInvalidArgs)

	contextStatusAppID = appID
	requireAppError(t, runContextStatus(contextStatusCmd, nil), "INVALID_SCHEMA", exitcode.ExitInvalidArgs)

	semanticPath := filepath.Join(contextsDir, appID+".semantic.json")
	if err := os.WriteFile(semanticPath, []byte("{\n  \"schema_version\": \"4.0.0\",\n  \"app_id\": \""+appID+"\",\n  \"controls\": [\n"), 0644); err != nil {
		t.Fatal(err)
	}
	requireAppError(t, runContextShow(contextShowCmd, nil), "INVALID_SCHEMA", exitcode.ExitInvalidArgs)

	contextExportSource = "semantic"
	contextExportFormat = "json"
	contextExportOutput = ""
	requireAppError(t, runContextExport(contextExportCmd, nil), "INVALID_SCHEMA", exitcode.ExitInvalidArgs)
}

func TestM52_ApplyStrictRequiresV4AndRejectsV2AndV3(t *testing.T) {
	resetM52ContextFlags()
	t.Cleanup(resetM52ContextFlags)
	appID := "app_m52_apply_strict"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()
	idx, err := loadOrBuildEvidenceIndex(tmpDir, appID)
	if err != nil {
		t.Fatalf("loadOrBuildEvidenceIndex failed: %v", err)
	}

	v3Input := v3InputFromEvidence(idx)
	v3File := filepath.Join(tmpDir, "v3_input.json")
	v3Data, _ := json.MarshalIndent(v3Input, "", "  ")
	if err := os.WriteFile(v3File, v3Data, 0644); err != nil {
		t.Fatal(err)
	}
	v2File := filepath.Join(tmpDir, "v2_input.json")
	if err := os.WriteFile(v2File, []byte(`{"schema_version":"2.0.0","app_id":"`+appID+`"}`), 0644); err != nil {
		t.Fatal(err)
	}

	contextApplyAppID = appID
	contextApplyAllowLegacyV3 = false
	contextApplyFile = v3File
	appErr := requireAppError(t, runContextApply(contextApplyCmd, nil), "LEGACY_SCHEMA_MIGRATION_REQUIRED", exitcode.ExitInvalidArgs)
	if appErr.SuggestedCommand != "loopie context generate --json" {
		t.Fatalf("unexpected suggested command: %q", appErr.SuggestedCommand)
	}

	contextApplyFile = v2File
	requireAppError(t, runContextApply(contextApplyCmd, nil), "LEGACY_SCHEMA_MIGRATION_REQUIRED", exitcode.ExitInvalidArgs)

	contextApplyAllowLegacyV3 = true
	requireAppError(t, runContextApply(contextApplyCmd, nil), "INVALID_SCHEMA", exitcode.ExitInvalidArgs)

	contextApplyFile = v3File
	if err := runContextApply(contextApplyCmd, nil); err != nil {
		t.Fatalf("expected default allow-legacy-v3=true to accept v3 input, got %v", err)
	}
	loaded, err := agentproto.LoadSemanticOutput(tmpDir, appID)
	if err != nil || loaded == nil || loaded.SchemaVersion != agentproto.SchemaVersionV3 {
		t.Fatalf("expected persisted legacy v3 semantic output, got %v err=%v", loaded, err)
	}
}

func TestM52_LoadLocalSemanticSourceClassification(t *testing.T) {
	resetM52ContextFlags()
	t.Cleanup(resetM52ContextFlags)
	appID := "app_m52_loader"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	if isV4Payload("4.0.0", nil) != true {
		t.Fatal("expected schema 4.0.0 to be v4 payload")
	}
	if isV4Payload("", map[string]any{"dict_version": "d1"}) != true {
		t.Fatal("expected dict_version marker to be v4 payload")
	}
	if isV4Payload("3.3.0", map[string]any{"app_id": appID}) != false {
		t.Fatal("expected legacy v3 payload not to be v4 payload")
	}

	src, err := loadLocalSemanticSource(tmpDir, appID)
	if err != nil || src.Kind != semanticSourceNone {
		t.Fatalf("expected missing semantic file to yield none, got kind=%q err=%v", src.Kind, err)
	}

	contextsDir := filepath.Join(tmpDir, ".loopie", "contexts")
	if err := os.MkdirAll(contextsDir, 0755); err != nil {
		t.Fatal(err)
	}
	semanticPath := filepath.Join(contextsDir, appID+".semantic.json")
	v3Raw, _ := json.Marshal(&agentproto.AgentSemanticInput{
		SchemaVersion: agentproto.SchemaVersionV3,
		AppID:         appID,
		Pages: []agentproto.SemanticPage{{
			Key: "home", Name: "Home", Paths: []string{"/"},
			UserNeed: "Review status", Description: "Users review status on this page.",
		}},
	})
	if err := os.WriteFile(semanticPath, v3Raw, 0644); err != nil {
		t.Fatal(err)
	}
	src, err = loadLocalSemanticSource(tmpDir, appID)
	if err != nil || src.Kind != semanticSourceV3 || src.V3 == nil || src.Markdown == "" {
		t.Fatalf("expected v3 source, got kind=%q err=%v", src.Kind, err)
	}

	v4Raw := []byte(`{"schema_version":"4.0.0","app_id":"` + appID + `","dict_version":"r5-dict-20261204-v1"}`)
	if err := os.WriteFile(semanticPath, v4Raw, 0644); err != nil {
		t.Fatal(err)
	}
	src, err = loadLocalSemanticSource(tmpDir, appID)
	if err != nil || src.Kind != semanticSourceV4 || src.V4 == nil {
		t.Fatalf("expected v4 source, got kind=%q err=%v", src.Kind, err)
	}

	if err := os.WriteFile(semanticPath, []byte(`{"schema_version":"4.0.0","controls":[`), 0644); err != nil {
		t.Fatal(err)
	}
	_, err = loadLocalSemanticSource(tmpDir, appID)
	requireAppError(t, err, "INVALID_SCHEMA", exitcode.ExitInvalidArgs)
}

func TestM52_GenerateWritesAuthoritativeV3EvidenceWithoutStagingLeftovers(t *testing.T) {
	resetM52ContextFlags()
	t.Cleanup(resetM52ContextFlags)
	appID := "app_m52_generate"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	contextName = "M52 Generate App"
	if err := runContextGenerate(contextGenCmd, nil); err != nil {
		t.Fatalf("runContextGenerate failed: %v", err)
	}
	evidencePath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".evidence.json")
	idxV3, isV3, err := loadEvidenceIndexV3(evidencePath)
	if err != nil || !isV3 || idxV3 == nil {
		t.Fatalf("expected authoritative v3 evidence index, isV3=%v err=%v", isV3, err)
	}
	if idxV3.SchemaVersion != evidence.SchemaVersionV3 {
		t.Fatalf("expected schema %s, got %s", evidence.SchemaVersionV3, idxV3.SchemaVersion)
	}
	entries, err := os.ReadDir(filepath.Join(tmpDir, ".loopie"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".contextgen-stage-") {
			t.Fatalf("staging directory leaked: %s", entry.Name())
		}
	}
	for _, name := range []string{appID + ".md", appID + ".json", appID + ".events.json", appID + ".semantic-task.json"} {
		if _, statErr := os.Stat(filepath.Join(tmpDir, ".loopie", "contexts", name)); statErr != nil {
			t.Fatalf("expected generated artifact %s: %v", name, statErr)
		}
	}
}
