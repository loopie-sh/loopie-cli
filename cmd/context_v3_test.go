package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/exitcode"
)

func v3InputFromEvidence(idx *evidence.EvidenceIndex) *agentproto.AgentSemanticInput {
	input := &agentproto.AgentSemanticInput{
		SchemaVersion: agentproto.SchemaVersionV3,
		AppID:         idx.AppID,
		GeneratedBy:   "agent:test",
	}
	pageSeen := map[string]bool{}
	readSeen := map[string]bool{}
	addRead := func(loc string) {
		file := loc
		if i := strings.LastIndex(file, ":"); i > 0 {
			if _, err := os.Stat(file); err != nil {
				file = file[:i]
			}
		}
		if file != "" && !readSeen[file] {
			readSeen[file] = true
			input.ReadFiles = append(input.ReadFiles, agentproto.SemanticReadFile{Path: file, Status: "read"})
		}
	}
	for _, route := range idx.Routes {
		if route.RoutePath == "" || pageSeen[route.RoutePath] {
			continue
		}
		pageSeen[route.RoutePath] = true
		key := "home"
		if route.RoutePath != "/" {
			key = strings.Trim(strings.ReplaceAll(strings.Trim(route.RoutePath, "/"), "/", "-"), "-")
			if key == "" {
				key = "page"
			}
		}
		input.Pages = append(input.Pages, agentproto.SemanticPage{
			Key: key, Name: "Page " + route.RoutePath, Paths: []string{route.RoutePath},
			UserNeed:    "Complete the main workflow on this page.",
			Description: "Users open the workspace to review its status, enter data or select an action, and see the result on this page.",
		})
		addRead(route.FilePath)
	}
	pageForRoute := map[string]string{}
	for _, page := range input.Pages {
		pageForRoute[page.Paths[0]] = page.Identify()
	}
	for _, ctrl := range idx.Controls {
		title := strings.TrimSpace(ctrl.StaticText)
		if title == "" || title == "Action Button" || title == "Navigation Link" {
			title = "Unknown control"
		}
		input.Controls = append(input.Controls, agentproto.SemanticControl{
			EvidenceID: ctrl.EvidenceID,
			PageKey:    pageForRoute[ctrl.RoutePath],
			Title:      title + " control",
			Purpose:    "Submit the selected action or enter data for this workflow.",
		})
		addRead(ctrl.SourceLoc)
	}
	for _, gap := range idx.Gaps {
		if strings.TrimSpace(gap.SourceLoc) == "" {
			continue
		}
		input.Exclusions = append(input.Exclusions, agentproto.SemanticExclusion{
			EvidenceID:      gap.EvidenceID,
			ReasonCode:      "non_interactive",
			ReviewedSources: []string{gap.SourceLoc},
		})
		addRead(gap.SourceLoc)
	}
	return input
}

func TestContextV3GenerateApplyStatusExport(t *testing.T) {
	appID := "app_context_v3_001"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	contextName = "V3 Test App"
	contextFramework = ""
	if err := runContextGenerate(contextGenCmd, nil); err != nil {
		t.Fatalf("runContextGenerate failed: %v", err)
	}
	taskPath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".semantic-task.json")
	taskData, err := os.ReadFile(taskPath)
	if err != nil {
		t.Fatalf("expected semantic task file: %v", err)
	}
	if !strings.Contains(string(taskData), "Write pages first") && !strings.Contains(string(taskData), "Page Descriptions") {
		t.Fatalf("task file should guide page-first authoring, got: %s", string(taskData)[:200])
	}
	if !strings.Contains(string(taskData), `"context_summary"`) || !strings.Contains(string(taskData), "No visual context, no forced spatial directions") {
		t.Fatalf("task file should embed context_summary and R4 Context-not-Control rules")
	}
	var taskDoc map[string]interface{}
	if err := json.Unmarshal(taskData, &taskDoc); err != nil {
		t.Fatalf("semantic task file is not valid JSON: %v", err)
	}
	if taskDoc["schema_version"] != "4.0.0" {
		t.Fatalf("expected V4 semantic task schema_version 4.0.0, got %v", taskDoc["schema_version"])
	}
	if taskDoc["task"] != "author_static_semantic_v4" {
		t.Fatalf("expected task author_static_semantic_v4, got %v", taskDoc["task"])
	}
	tpl, ok := taskDoc["template"].(map[string]interface{})
	if !ok || tpl["schema_version"] != agentproto.SchemaVersionV4 {
		t.Fatalf("expected V4 template in semantic task, got %#v", taskDoc["template"])
	}

	idx, err := loadOrBuildEvidenceIndex(tmpDir, appID)
	if err != nil {
		t.Fatalf("loadOrBuildEvidenceIndex failed: %v", err)
	}
	if len(idx.Controls) == 0 {
		t.Fatal("expected scanned controls")
	}
	input := v3InputFromEvidence(idx)
	firstEID := input.Controls[0].EvidenceID
	input.Controls[0].Kind = ""
	input.KindOverrides = map[string]string{firstEID: "display"}
	inputFile := filepath.Join(tmpDir, "semantic_v3.json")
	data, _ := json.MarshalIndent(input, "", "  ")
	if err := os.WriteFile(inputFile, data, 0644); err != nil {
		t.Fatal(err)
	}

	contextApplyFile = inputFile
	contextApplyAppID = appID
	contextFile = ""
	if err := runContextApply(contextApplyCmd, nil); err != nil {
		t.Fatalf("runContextApply v3 failed: %v", err)
	}
	semanticPath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".semantic.json")
	if _, err := os.Stat(semanticPath); err != nil {
		t.Fatalf("expected v3 semantic file: %v", err)
	}
	loaded, err := agentproto.LoadSemanticOutput(tmpDir, appID)
	if err != nil {
		t.Fatalf("LoadSemanticOutput failed: %v", err)
	}
	if loaded.SchemaVersion != agentproto.SchemaVersionV3 || len(loaded.Pages) == 0 {
		t.Fatalf("expected v3 document to persist, got %+v", loaded.SchemaVersion)
	}
	if loaded.Controls[0].Kind != "display" {
		t.Fatalf("expected kind_overrides to merge into persisted control kind, got %q", loaded.Controls[0].Kind)
	}

	contextStatusAppID = appID
	if err := runContextStatus(contextStatusCmd, nil); err != nil {
		t.Fatalf("runContextStatus v3 failed: %v", err)
	}

	contextExportAppID = appID
	contextExportSource = "semantic"
	contextExportFormat = "markdown"
	markdownPath := filepath.Join(tmpDir, "semantic_manual.md")
	contextExportOutput = markdownPath
	if err := runContextExport(contextExportCmd, nil); err != nil {
		t.Fatalf("semantic markdown export failed: %v", err)
	}
	manual, err := os.ReadFile(markdownPath)
	if err != nil {
		t.Fatalf("failed to read markdown manual: %v", err)
	}
	if !strings.Contains(string(manual), "App Semantic Spec") || !strings.Contains(string(manual), "Users open the workspace") {
		t.Fatalf("markdown manual should carry page descriptions, got %s", string(manual)[:200])
	}

	contextExportFormat = "json"
	jsonPath := filepath.Join(tmpDir, "semantic_export.json")
	contextExportOutput = jsonPath
	if err := runContextExport(contextExportCmd, nil); err != nil {
		t.Fatalf("semantic json export failed: %v", err)
	}
	var exported agentproto.AgentSemanticInput
	raw, _ := os.ReadFile(jsonPath)
	if err := json.Unmarshal(raw, &exported); err != nil {
		t.Fatalf("exported semantic json invalid: %v", err)
	}
	if exported.AppID != appID || len(exported.Controls) == 0 {
		t.Fatalf("exported semantic json incomplete: %+v", exported.AppID)
	}

	contextExportSource = ""
	contextExportOutput = ""
	contextExportFormat = "json"
	contextFile = ""
}

func TestContextV3ApplyRejectsMissingPageDescription(t *testing.T) {
	appID := "app_context_v3_002"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	idx, err := loadOrBuildEvidenceIndex(tmpDir, appID)
	if err != nil {
		t.Fatal(err)
	}
	input := v3InputFromEvidence(idx)
	input.Pages[0].Description = " "
	inputFile := filepath.Join(tmpDir, "semantic_v3_bad.json")
	data, _ := json.MarshalIndent(input, "", "  ")
	_ = os.WriteFile(inputFile, data, 0644)

	contextApplyFile = inputFile
	contextApplyAppID = appID
	contextFile = ""
	if err := runContextApply(contextApplyCmd, nil); err == nil {
		t.Fatal("expected apply to reject a page without description")
	}
	if _, err := os.Stat(filepath.Join(tmpDir, ".loopie", "contexts", appID+".semantic.json")); err == nil {
		t.Fatal("failed validation must not write .semantic.json")
	}
}

func TestContextV3ApplyLegacyDisabledReturnsExit2(t *testing.T) {
	appID := "app_context_v3_003"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	idx, err := loadOrBuildEvidenceIndex(tmpDir, appID)
	if err != nil {
		t.Fatal(err)
	}
	input := v3InputFromEvidence(idx)
	inputFile := filepath.Join(tmpDir, "semantic_v3_legacy.json")
	data, _ := json.MarshalIndent(input, "", "  ")
	if err := os.WriteFile(inputFile, data, 0644); err != nil {
		t.Fatal(err)
	}

	contextApplyFile = inputFile
	contextApplyAppID = appID
	contextApplyAllowLegacyV3 = false
	defer func() { contextApplyAllowLegacyV3 = true }()
	err = runContextApply(contextApplyCmd, nil)
	if err == nil {
		t.Fatal("expected legacy v3 apply to be rejected when --allow-legacy-v3=false")
	}
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) || appErr.ExitCode != exitcode.ExitInvalidArgs || appErr.Code != "LEGACY_SCHEMA_MIGRATION_REQUIRED" {
		t.Fatalf("expected LEGACY_SCHEMA_MIGRATION_REQUIRED exit 2, got %T: %v", err, err)
	}
	if _, statErr := os.Stat(filepath.Join(tmpDir, ".loopie", "contexts", appID+".semantic.json")); statErr == nil {
		t.Fatal("rejected legacy apply must not write .semantic.json")
	}
}

func TestInitLocalDashboardConsumesV3SemanticOutput(t *testing.T) {
	dir := t.TempDir()
	appID := "app_dash_v3_consumer"
	if err := config.SaveLocalConfig(&config.LocalConfig{
		AppID: appID, AppName: "V3 Dashboard App", Industry: "dev_tools",
	}, dir); err != nil {
		t.Fatal(err)
	}
	doc := &agentproto.AgentSemanticInput{
		SchemaVersion: agentproto.SchemaVersionV3,
		AppID:         appID,
		GeneratedBy:   "agent:test",
		Pages: []agentproto.SemanticPage{{
			Key: "home", Name: "Home", Paths: []string{"/"},
			UserNeed: "Run a tool", Description: "Users select and run a tool, then review the output in the results panel.",
		}},
		Controls: []agentproto.SemanticControl{{
			EvidenceID: "evi:control:home:src/pages/home.tsx:10:btn_run",
			PageKey:    "home", Title: "Run tool", Purpose: "Run the selected tool.",
		}},
	}
	if _, err := agentproto.SaveSemanticOutput(dir, appID, doc); err != nil {
		t.Fatal(err)
	}
	cfg, err := initLocalDashboard(dir)
	if err != nil {
		t.Fatalf("initLocalDashboard v3 failed: %v", err)
	}
	if cfg.Product.Summary != "Users select and run a tool, then review the output in the results panel." {
		t.Fatalf("expected product summary from v3 page description, got %q", cfg.Product.Summary)
	}
	bound := false
	for _, inst := range cfg.Instrumentation {
		if inst.SourceLocation == "evi:control:home:src/pages/home.tsx:10:btn_run" {
			bound = true
		}
	}
	if !bound {
		t.Fatal("expected v3 control evidence id to bind instrumentation")
	}
}
