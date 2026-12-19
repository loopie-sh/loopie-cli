package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/dashboard"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
)

var appIDMarkdownPattern = regexp.MustCompile(`(?i)app_id[^\w\n]*[:=]\s*([a-zA-Z0-9_.\-]+)`)

func extractAppIdFromMarkdown(content string) string {
	m := appIDMarkdownPattern.FindStringSubmatch(content)
	if len(m) > 1 {
		return m[1]
	}
	return ""
}

func currentWorkDir() string {
	wd, _ := os.Getwd()
	if wd == "" {
		return "."
	}
	return wd
}

// resolveValidatedAppID resolves an optional --app-id override (falling back to
// project config via ResolveAppID) and validates it for safe local file paths.
func resolveValidatedAppID(override string) (string, error) {
	appId := override
	if appId == "" {
		var err error
		appId, err = ResolveAppID()
		if err != nil {
			return "", err
		}
	}
	if err := evidence.ValidateAppID(appId); err != nil {
		return "", exitcode.NewInvalidArgs(err.Error())
	}
	return appId, nil
}

// safeContextsPath guards the evidence index path against app_id traversal.
func safeContextsPath(contextsDir, appID string) (string, error) {
	cleanTarget := filepath.Clean(filepath.Join(contextsDir, fmt.Sprintf("%s.evidence.json", appID)))
	cleanDir := filepath.Clean(contextsDir)
	rel, err := filepath.Rel(cleanDir, cleanTarget)
	if err != nil || strings.HasPrefix(rel, "..") || rel == "." || strings.Contains(rel, "/") || strings.Contains(rel, "\\") {
		return "", exitcode.NewInvalidArgs(fmt.Sprintf("invalid app-id %q: path traversal escape detected outside contexts directory", appID))
	}
	return cleanTarget, nil
}

// updateLocalOnboarding persists onboarding progress when a local config exists.
// CompletedAt is only written once. It returns true when the save succeeded.
func updateLocalOnboarding(wd string, semanticApplied bool) bool {
	localCfg, _ := config.GetLocalConfig(wd)
	if localCfg == nil {
		return false
	}
	if localCfg.Onboarding == nil {
		localCfg.Onboarding = &config.OnboardingStatus{}
	}
	localCfg.Onboarding.EvidenceReady = true
	localCfg.Onboarding.ContextCompleted = true
	if semanticApplied {
		localCfg.Onboarding.SemanticApplied = true
		localCfg.Onboarding.SemanticState = "semantic_applied"
	} else {
		localCfg.Onboarding.SemanticState = "evidence_ready"
	}
	if localCfg.Onboarding.CompletedAt == "" {
		localCfg.Onboarding.CompletedAt = time.Now().UTC().Format(time.RFC3339)
	}
	return config.SaveLocalConfig(localCfg, wd) == nil
}

// paginateWindow clamps page/pageSize and computes a safe slice window.
func paginateWindow(total, page, pageSize int) (start, end, clampedPage, clampedPageSize int) {
	clampedPage = page
	if clampedPage < 1 {
		clampedPage = 1
	}
	clampedPageSize = pageSize
	if clampedPageSize < 1 {
		clampedPageSize = 20
	}
	if total < 0 {
		total = 0
	}
	if clampedPage-1 > total/clampedPageSize {
		start = total
	} else {
		start = (clampedPage - 1) * clampedPageSize
		if start > total {
			start = total
		}
	}
	end = start + clampedPageSize
	if end > total {
		end = total
	}
	return start, end, clampedPage, clampedPageSize
}

func printReadResult(v any) error {
	if isJSONOutput {
		return output.PrintJSON(v)
	}
	data, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(data))
	return nil
}

var (
	contextFile      string
	contextForce     bool
	contextCloud     bool
	contextName      string
	contextFramework string

	contextGenProject          string
	contextGenOutputDir        string
	contextGenStrictAccounting bool

	contextExportOutput         string
	contextExportFormat         string
	contextExportAppID          string
	contextExportSource         string
	contextExportIncludeRuntime bool

	contextReadAppID      string
	contextReadEvidenceID string
	contextReadRoute      string
	contextReadQueue      string
	contextReadPage       int
	contextReadPageSize   int
	contextReadFilePath   string
	contextReadStartLine  int
	contextReadEndLine    int

	contextApplyFile          string
	contextApplyAppID         string
	contextApplyAllowLegacyV3 bool

	contextStatusAppID string

	contextDeleteAppID string
)

var contextCmd = &cobra.Command{
	Use:   "context [subcommand]",
	Short: "Manage local and remote application business context and UI dictionary",
	Long:  "Manage local and remote application business context and UI dictionary.\nSubcommands: generate, push, pull, show, export, read, apply, status, delete",
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return runContextShow(cmd, args)
		}
		switch args[0] {
		case "scan", "extract":
			return runContextGenerate(cmd, args)
		default:
			return fmt.Errorf("unknown context subcommand: %s. Supported: generate, push, pull, show, export, read, apply, status, delete", args[0])
		}
	},
}

func resolveGenerateTargets() (scanDir, outDir, appID, appName, framework string, localCfg *config.LocalConfig, err error) {
	wd := currentWorkDir()
	scanDir = strings.TrimSpace(contextGenProject)
	if scanDir == "" {
		scanDir = wd
	}
	if absScan, absErr := filepath.Abs(scanDir); absErr == nil {
		scanDir = absScan
	}
	outDir = strings.TrimSpace(contextGenOutputDir)
	if outDir == "" {
		outDir = scanDir
	}
	if absOut, absErr := filepath.Abs(outDir); absErr == nil {
		outDir = absOut
	}

	appID = strings.TrimSpace(appIDFlag)
	if appID == "" {
		if cfg, cfgErr := config.GetLocalConfig(outDir); cfgErr == nil && cfg != nil && cfg.AppID != "" {
			appID = cfg.AppID
		}
	}
	if appID == "" {
		if cfg, cfgErr := config.GetLocalConfig(scanDir); cfgErr == nil && cfg != nil && cfg.AppID != "" {
			appID = cfg.AppID
		}
	}
	if appID == "" {
		appID, err = ResolveAppID()
		if err != nil {
			return "", "", "", "", "", nil, err
		}
	}
	if err = evidence.ValidateAppID(appID); err != nil {
		return "", "", "", "", "", nil, exitcode.NewInvalidArgs(err.Error())
	}

	localCfg, _ = config.GetLocalConfig(outDir)
	if localCfg == nil && outDir != scanDir {
		localCfg, _ = config.GetLocalConfig(scanDir)
	}
	appName = contextName
	if appName == "" && localCfg != nil {
		appName = localCfg.AppName
	}
	if appName == "" {
		appName = filepath.Base(scanDir)
	}
	framework = contextFramework
	if framework == "" && localCfg != nil {
		framework = localCfg.Framework
	}
	return scanDir, outDir, appID, appName, framework, localCfg, nil
}

// generateLegacyContextArtifacts runs the legacy contextgen pipeline in an
// isolated staging directory under .loopie so its legacy .evidence.json write
// never races with the authoritative V3 evidence file. The .md, .json and
// .events.json artifacts are copied into place afterwards.
func generateLegacyContextArtifacts(scanDir, outDir, appID, appName, framework string) (*contextgen.ProjectContextResult, interface{}, error) {
	realContextsDir := filepath.Join(outDir, ".loopie", "contexts")
	loopieDir := filepath.Join(outDir, ".loopie")
	if err := os.MkdirAll(loopieDir, 0755); err != nil {
		return nil, nil, fmt.Errorf("create .loopie dir: %w", err)
	}
	stageDir, err := os.MkdirTemp(loopieDir, ".contextgen-stage-")
	if err != nil {
		return nil, nil, fmt.Errorf("create contextgen staging dir: %w", err)
	}
	defer os.RemoveAll(stageDir)

	// Seed staging with existing context files so markdown protection and event
	// alias merging observe the same inputs as the in-place legacy flow.
	if entries, readErr := os.ReadDir(realContextsDir); readErr == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			src := filepath.Join(realContextsDir, entry.Name())
			if data, fileErr := os.ReadFile(src); fileErr == nil {
				_ = os.WriteFile(filepath.Join(stageDir, entry.Name()), data, 0644)
			}
		}
	}

	genResult, genErr := contextgen.GenerateProjectContextWithOutputDir(scanDir, stageDir, appID, appName, framework)
	if copyErr := os.MkdirAll(realContextsDir, 0755); copyErr != nil {
		return nil, nil, fmt.Errorf("create contexts dir: %w", copyErr)
	}
	evidenceName := fmt.Sprintf("%s.evidence.json", appID)
	if entries, readErr := os.ReadDir(stageDir); readErr == nil {
		for _, entry := range entries {
			if entry.IsDir() || entry.Name() == evidenceName {
				continue
			}
			data, fileErr := os.ReadFile(filepath.Join(stageDir, entry.Name()))
			if fileErr != nil {
				continue
			}
			if writeErr := os.WriteFile(filepath.Join(realContextsDir, entry.Name()), data, 0644); writeErr != nil {
				return nil, nil, fmt.Errorf("write context artifact %s: %w", entry.Name(), writeErr)
			}
		}
	}
	if genErr != nil {
		return nil, nil, fmt.Errorf("generate context contract: %w", genErr)
	}

	remap := func(p string) string {
		if p == "" {
			return ""
		}
		return filepath.Join(realContextsDir, filepath.Base(p))
	}
	genResult.FilePath = remap(genResult.FilePath)
	genResult.JsonPath = remap(genResult.JsonPath)
	genResult.EventPath = remap(genResult.EventPath)
	genResult.EvidencePath = remap(genResult.EvidencePath)
	relToOut := func(p string) string {
		rel, relErr := filepath.Rel(outDir, p)
		if relErr != nil {
			return filepath.ToSlash(p)
		}
		return filepath.ToSlash(rel)
	}
	genResult.RelPath = relToOut(genResult.FilePath)
	genResult.RelJsonPath = relToOut(genResult.JsonPath)
	genResult.RelEventPath = relToOut(genResult.EventPath)
	genResult.RelEvidencePath = relToOut(genResult.EvidencePath)
	meta := contextgen.GetContextMeta(appID, scanDir)
	return &genResult, meta, nil
}

func writeSemanticTaskFile(scanDir, outDir, contextsDir, appID, relEvidence string, idxV3 *evidence.EvidenceIndexV3, idxForSummary *evidence.EvidenceIndex) (string, map[string]any, error) {
	semanticTask := agentproto.BuildSemanticTaskV4(appID, filepath.ToSlash(relEvidence), scanDir, idxV3, idxForSummary)
	semanticTaskPath := filepath.Join(contextsDir, fmt.Sprintf("%s.semantic-task.json", appID))
	taskData, err := json.MarshalIndent(semanticTask, "", "  ")
	if err != nil {
		return "", nil, fmt.Errorf("marshal semantic task: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(semanticTaskPath), 0755); err != nil {
		return "", nil, fmt.Errorf("create semantic task dir: %w", err)
	}
	if err := os.WriteFile(semanticTaskPath, taskData, 0644); err != nil {
		return "", nil, fmt.Errorf("write semantic task file: %w", err)
	}
	return semanticTaskPath, semanticTask, nil
}

func buildGenerateResult(appId string, idxV3 *evidence.EvidenceIndexV3, threeSummary threeEvidenceSummary, accounting map[string]any, balanced bool, evidencePath, relEvidence, semanticTaskPath, semanticTaskRel string, semanticTask map[string]any, genResult *contextgen.ProjectContextResult, meta interface{}, hasConflicts bool, conflictsCount int) map[string]interface{} {
	pagesCount := len(idxV3.Routes)
	buttonsCount := len(idxV3.Controls)
	oecCount := threeSummary.ConfirmedInteractive
	var filePath, relPath, jsonPath, relJsonPath, eventPath, relEventPath string
	if genResult != nil {
		filePath = genResult.FilePath
		relPath = genResult.RelPath
		jsonPath = genResult.JsonPath
		relJsonPath = genResult.RelJsonPath
		eventPath = genResult.EventPath
		relEventPath = genResult.RelEventPath
		if genResult.TotalPages > pagesCount {
			pagesCount = genResult.TotalPages
		}
		if genResult.TotalOEC > oecCount {
			oecCount = genResult.TotalOEC
		}
	}
	return map[string]interface{}{
		"ok":                         true,
		"action":                     "generate",
		"app_id":                     appId,
		"schema_version":             idxV3.SchemaVersion,
		"evidence_schema_version":    idxV3.SchemaVersion,
		"dict_version":               idxV3.DictVersion,
		"rules_version":              idxV3.RulesVersion,
		"source_tree_hash":           idxV3.SourceTreeHash,
		"evidence_file":              evidencePath,
		"rel_evidence_file":          filepath.ToSlash(relEvidence),
		"conservation_ledger":        idxV3.ConservationLedger,
		"accounting":                 accounting,
		"balanced":                   balanced,
		"runtime_verify_queue_count": len(idxV3.RuntimeVerifyQueue),
		"three_evidence_summary":     threeSummary,
		"file":                       filePath,
		"rel_file":                   relPath,
		"json_file":                  jsonPath,
		"rel_json_file":              relJsonPath,
		"events_file":                eventPath,
		"rel_events_file":            relEventPath,
		"pages_count":                pagesCount,
		"buttons_count":              buttonsCount,
		"oec_count":                  oecCount,
		"has_unresolved_conflicts":   hasConflicts,
		"conflicts_count":            conflictsCount,
		"context_meta":               meta,
		"semantic_task_file":         semanticTaskPath,
		"rel_semantic_task_file":     filepath.ToSlash(semanticTaskRel),
		"semantic_task":              semanticTask,
		"message":                    fmt.Sprintf("Application business context scanned and saved to %s (%d pages, %d controls, dict_version=%s, silent_skipped=%d). Write pages first (user_need + description), then controls; see %s.", filepath.ToSlash(relEvidence), pagesCount, buttonsCount, idxV3.DictVersion, idxV3.ConservationLedger.SilentSkipped, filepath.ToSlash(semanticTaskRel)),
	}
}

func runContextGenerate(cmd *cobra.Command, args []string) error {
	scanDir, outDir, appId, appName, framework, localCfg, err := resolveGenerateTargets()
	if err != nil {
		return err
	}

	// Run pure Go semanticv4 read-only engine on scanDir to build EvidenceIndexV3
	idxV3, _, threeSummary, err := generateEvidenceIndexV3(scanDir, appId, appName, framework)
	if err != nil {
		if strings.Contains(err.Error(), "conservation_ledger") {
			return exitcode.NewConservationImbalance(err.Error())
		}
		return fmt.Errorf("generate evidence v3: %w", err)
	}

	accounting, balanced := buildAccountingMap(idxV3.ConservationLedger)
	if contextGenStrictAccounting && !balanced {
		return exitcode.NewConservationImbalance(
			fmt.Sprintf("conservation ledger imbalanced (expected=%d, processed=%d, silent_skipped=%d)",
				idxV3.ConservationLedger.Expected, idxV3.ConservationLedger.Processed, idxV3.ConservationLedger.SilentSkipped),
			map[string]interface{}{
				"app_id":              appId,
				"dict_version":        idxV3.DictVersion,
				"accounting":          accounting,
				"conservation_ledger": idxV3.ConservationLedger,
			},
		)
	}

	sameDir := filepath.Clean(scanDir) == filepath.Clean(outDir)
	var genResult *contextgen.ProjectContextResult
	var meta interface{}
	if sameDir {
		r, m, gErr := generateLegacyContextArtifacts(scanDir, outDir, appId, appName, framework)
		if gErr != nil {
			return gErr
		}
		genResult = r
		meta = m
	}

	contextsDir := filepath.Join(outDir, ".loopie", "contexts")
	evidencePath := filepath.Join(contextsDir, fmt.Sprintf("%s.evidence.json", appId))
	if err := saveEvidenceIndexV3(idxV3, evidencePath); err != nil {
		return fmt.Errorf("write evidence v3 file: %w", err)
	}
	relEvidence, _ := filepath.Rel(outDir, evidencePath)

	// Load EvidenceIndex view for semantic task summary compatibility
	idxForSummary, _ := evidence.LoadEvidenceIndex(evidencePath)
	semanticTaskPath, semanticTask, err := writeSemanticTaskFile(scanDir, outDir, contextsDir, appId, relEvidence, idxV3, idxForSummary)
	if err != nil {
		return err
	}
	semanticTaskRel, _ := filepath.Rel(outDir, semanticTaskPath)

	// Explicitly persist onboarding status (decoupled 3-state machine; only writes when outDir already has local config to avoid polluting read-only sample dirs)
	if sameDir && localCfg != nil {
		alreadyApplied := localCfg.Onboarding != nil && localCfg.Onboarding.SemanticApplied
		if updateLocalOnboarding(outDir, alreadyApplied) {
			// Asynchronously notify backend User Manual service to refresh current project status
			notifyManualServer(outDir)
		}
	}

	conflictsReport, _ := contextgen.LoadPendingConflicts(outDir)
	hasConflicts := conflictsReport != nil && conflictsReport.HasUnresolvedConflicts
	conflictsCount := 0
	if hasConflicts {
		conflictsCount = len(conflictsReport.Conflicts)
	}

	res := buildGenerateResult(appId, idxV3, threeSummary, accounting, balanced, evidencePath, relEvidence, semanticTaskPath, semanticTaskRel, semanticTask, genResult, meta, hasConflicts, conflictsCount)
	if isJSONOutput {
		return output.PrintJSON(res)
	}

	fmt.Printf("✅ Application business context scanned and saved to %s (%d pages, %d controls, dict_version=%s).\n", filepath.ToSlash(relEvidence), res["pages_count"], res["buttons_count"], idxV3.DictVersion)
	fmt.Printf("📝 Next: write page user_need + description first, then control title/purpose/unknown. Task file: %s\n", filepath.ToSlash(semanticTaskRel))
	return nil
}

func runContextPush(cmd *cobra.Command, args []string) error {
	appId, err := ResolveAppID()
	if err != nil {
		return err
	}
	wd := currentWorkDir()
	filePath := contextgen.GetContextFilePath(appId, contextFile, wd)

	var content string
	var semInput *agentproto.AgentSemanticInput
	var semV4 *agentproto.SemanticV4Document
	sourceKind := "markdown"

	// Prioritize V4 / V3 .semantic.json when no explicit --file override was provided
	if contextFile == "" {
		src, srcErr := loadLocalSemanticSource(wd, appId)
		if srcErr != nil {
			return srcErr
		}
		switch src.Kind {
		case semanticSourceV4:
			semV4 = src.V4
			content = src.Markdown
			sourceKind = "semantic_v4"
			filePath = src.FilePath
		case semanticSourceV3:
			semInput = src.V3
			content = src.Markdown
			sourceKind = "semantic_v3"
			filePath = src.FilePath
		}
	}

	var data []byte
	if content == "" {
		var readErr error
		data, readErr = os.ReadFile(filePath)
		if readErr != nil {
			rel, _ := filepath.Rel(wd, filePath)
			return exitcode.New("cli", "FILE_NOT_FOUND", fmt.Sprintf("Local context file not found: %s. Generate business context first.", filepath.ToSlash(rel)), exitcode.ExitInvalidArgs)
		}
		content = string(data)
		declaredAppId := extractAppIdFromMarkdown(content)
		if declaredAppId != "" && declaredAppId != appId {
			return exitcode.New("cli", "APP_ID_MISMATCH", fmt.Sprintf("Context file app_id (%s) does not match current target app_id (%s). Push rejected.", declaredAppId, appId), exitcode.ExitInvalidArgs)
		}
	} else {
		data = []byte(content)
	}

	client, err := GetAPIClient()
	if err != nil {
		return err
	}
	localCfg, _ := config.GetLocalConfig(wd)
	appName := contextName
	if appName == "" && localCfg != nil {
		appName = localCfg.AppName
	}

	payload := map[string]interface{}{
		"context_markdown": content,
		"app_name":         appName,
	}
	if semV4 != nil {
		payload["semantic_contract"] = semV4
		payload["schema_version"] = semV4.SchemaVersion
		payload["dict_version"] = semV4.DictVersion
	} else if semInput != nil {
		payload["semantic_contract"] = semInput
		payload["schema_version"] = semInput.SchemaVersion
	}

	syncResult, err := client.UploadProjectContext(appId, payload)
	if err != nil {
		return err
	}

	updatedAt := time.Now().UTC().Format(time.RFC3339)
	if u, ok := syncResult["updated_at"].(string); ok && u != "" {
		updatedAt = u
	}
	rel, _ := filepath.Rel(wd, filePath)

	if isJSONOutput {
		return output.PrintJSON(map[string]interface{}{
			"ok":          true,
			"action":      "push",
			"app_id":      appId,
			"source_kind": sourceKind,
			"file":        filePath,
			"bytes":       len(data),
			"message":     fmt.Sprintf("Application business context (%s) synced to cloud successfully.", filepath.ToSlash(rel)),
			"updated_at":  updatedAt,
		})
	}

	fmt.Printf("✅ Application business context (%s) synced to cloud successfully.\n", filepath.ToSlash(rel))
	return nil
}

func runContextPull(cmd *cobra.Command, args []string) error {
	appId, err := resolveValidatedAppID("")
	if err != nil {
		return err
	}
	wd := currentWorkDir()
	filePath := contextgen.GetContextFilePath(appId, contextFile, wd)

	if _, err := os.Stat(filePath); err == nil && !contextForce {
		rel, _ := filepath.Rel(wd, filePath)
		return exitcode.New("cli", "FILE_EXISTS", fmt.Sprintf("Local file %s already exists. Pass --force to overwrite.", filepath.ToSlash(rel)), exitcode.ExitInvalidArgs)
	}

	client, err := GetAPIClient()
	if err != nil {
		return err
	}
	pullResult, err := client.GetProjectContext(appId)
	if err != nil {
		return err
	}

	mdContent := ""
	if m, ok := pullResult["context_markdown"].(string); ok {
		mdContent = m
	}

	semanticContract, hasSemantic := pullResult["semantic_contract"].(map[string]interface{})
	if !hasSemantic || semanticContract == nil {
		semanticContract = nil
	}
	if strings.TrimSpace(mdContent) == "" && semanticContract == nil {
		return exitcode.New("upstream", "NOT_FOUND", fmt.Sprintf("Cloud context for app %s is empty or not yet uploaded.", appId), exitcode.ExitUpstreamError)
	}

	semanticPath := filepath.Join(wd, ".loopie", "contexts", fmt.Sprintf("%s.semantic.json", appId))
	if semanticContract != nil {
		if _, err := os.Stat(semanticPath); err == nil && !contextForce {
			rel, _ := filepath.Rel(wd, semanticPath)
			return exitcode.New("cli", "FILE_EXISTS", fmt.Sprintf("Local semantic file %s already exists. Pass --force to overwrite.", filepath.ToSlash(rel)), exitcode.ExitInvalidArgs)
		}
	}

	var semanticBytes []byte
	var semanticReport map[string]interface{}
	semanticSchema := ""
	if semanticContract != nil {
		rendered, rErr := json.MarshalIndent(semanticContract, "", "  ")
		if rErr != nil {
			return fmt.Errorf("marshal pulled semantic contract: %w", rErr)
		}
		semanticBytes = append(rendered, '\n')
		report, vErr := verifyPulledSemanticContract(semanticContract, semanticBytes, appId)
		if vErr != nil {
			return vErr
		}
		semanticReport = report
		semanticSchema, _ = report["schema_version"].(string)
	}

	// Render markdown from the structured contract when the cloud payload omits context_markdown,
	// so pull still leaves an authoritative, human-readable SSOT on disk.
	if strings.TrimSpace(mdContent) == "" && semanticContract != nil {
		mdContent = renderPulledSemanticMarkdown(semanticContract)
	}

	if err := os.MkdirAll(filepath.Dir(filePath), 0755); err != nil {
		return fmt.Errorf("create context dir: %w", err)
	}
	if strings.TrimSpace(mdContent) != "" {
		if err := os.WriteFile(filePath, []byte(mdContent), 0644); err != nil {
			return fmt.Errorf("write pulled context file %s: %w", filePath, err)
		}
	}
	if semanticBytes != nil {
		if err := os.MkdirAll(filepath.Dir(semanticPath), 0755); err != nil {
			return fmt.Errorf("create semantic dir: %w", err)
		}
		if err := os.WriteFile(semanticPath, semanticBytes, 0644); err != nil {
			return fmt.Errorf("write pulled semantic contract %s: %w", semanticPath, err)
		}
	}
	rel, _ := filepath.Rel(wd, filePath)
	semanticRel, _ := filepath.Rel(wd, semanticPath)

	updatedAt := time.Now().UTC().Format(time.RFC3339)
	if u, ok := pullResult["updated_at"].(string); ok && u != "" {
		updatedAt = u
	}

	if isJSONOutput {
		resp := map[string]interface{}{
			"ok":             true,
			"action":         "pull",
			"app_id":         appId,
			"file":           filePath,
			"bytes":          len(mdContent),
			"message":        fmt.Sprintf("Business context pulled and saved to %s.", filepath.ToSlash(rel)),
			"updated_at":     updatedAt,
			"semantic_file":  nil,
			"semantic_saved": semanticBytes != nil,
		}
		if semanticBytes != nil {
			resp["semantic_file"] = semanticPath
			resp["rel_semantic_file"] = filepath.ToSlash(semanticRel)
			resp["semantic_bytes"] = len(semanticBytes)
			resp["semantic_schema_version"] = semanticSchema
			resp["semantic_verified"] = true
			if semanticReport != nil {
				for k, v := range semanticReport {
					resp[k] = v
				}
			}
			resp["message"] = fmt.Sprintf("Business context pulled and saved to %s (structured semantic contract saved to %s).", filepath.ToSlash(rel), filepath.ToSlash(semanticRel))
		}
		return output.PrintJSON(resp)
	}

	fmt.Printf("✅ Business context pulled and saved to %s.\n", filepath.ToSlash(rel))
	if semanticBytes != nil {
		fmt.Printf("✅ Structured semantic contract (%s) saved to %s and verified field-by-field.\n", semanticSchema, filepath.ToSlash(semanticRel))
	}
	return nil
}

// verifyPulledSemanticContract proves the structured cloud payload survives a full
// marshal/unmarshal round-trip and keeps its schema/app/dict/count fields intact.
func verifyPulledSemanticContract(raw map[string]interface{}, written []byte, appID string) (map[string]interface{}, error) {
	var reread map[string]interface{}
	if err := json.Unmarshal(written, &reread); err != nil {
		return nil, exitcode.New("cli", "PULLED_SEMANTIC_INCONSISTENT", fmt.Sprintf("pulled semantic contract is not valid JSON after write-back: %v", err), exitcode.ExitInvalidArgs)
	}
	if !reflect.DeepEqual(raw, reread) {
		return nil, exitcode.New("cli", "PULLED_SEMANTIC_INCONSISTENT", "pulled semantic contract lost fields during write-back (structured content mismatch)", exitcode.ExitInvalidArgs)
	}

	report := map[string]interface{}{"structured_fields_preserved": true}
	schemaVersion, _ := raw["schema_version"].(string)
	report["schema_version"] = strings.TrimSpace(schemaVersion)
	if dv, ok := raw["dict_version"].(string); ok && dv != "" {
		report["dict_version"] = dv
	}
	if v, ok := raw["app_id"].(string); ok && v != "" && appID != "" && v != appID {
		return nil, exitcode.New("cli", "PULLED_SEMANTIC_INCONSISTENT", fmt.Sprintf("pulled semantic contract app_id %q does not match target app_id %q", v, appID), exitcode.ExitInvalidArgs)
	}

	if isV4Payload(schemaVersion, raw) {
		var doc agentproto.SemanticV4Document
		if err := json.Unmarshal(written, &doc); err != nil {
			return nil, exitcode.New("cli", "PULLED_SEMANTIC_INCONSISTENT", fmt.Sprintf("pulled semantic contract is not a valid v4 document: %v", err), exitcode.ExitInvalidArgs)
		}
		report["schema_version"] = doc.SchemaVersion
		report["dict_version"] = doc.DictVersion
		report["pages_count"] = len(doc.Pages)
		report["controls_count"] = len(doc.Controls)
		report["semantic_schema"] = "v4"
		if strings.TrimSpace(doc.SchemaVersion) != strings.TrimSpace(schemaVersion) {
			return nil, exitcode.New("cli", "PULLED_SEMANTIC_INCONSISTENT", fmt.Sprintf("schema_version changed during write-back: %q -> %q", schemaVersion, doc.SchemaVersion), exitcode.ExitInvalidArgs)
		}
		return report, nil
	}

	var doc agentproto.AgentSemanticInput
	if err := json.Unmarshal(written, &doc); err != nil {
		return nil, exitcode.New("cli", "PULLED_SEMANTIC_INCONSISTENT", fmt.Sprintf("pulled semantic contract is not a valid v3 document: %v", err), exitcode.ExitInvalidArgs)
	}
	report["pages_count"] = len(doc.Pages)
	report["controls_count"] = len(doc.Controls)
	report["semantic_schema"] = "v3"
	if doc.SchemaVersion != "" {
		report["schema_version"] = doc.SchemaVersion
	}
	return report, nil
}

// renderPulledSemanticMarkdown renders a readable markdown SSOT from a pulled structured contract.
func renderPulledSemanticMarkdown(raw map[string]interface{}) string {
	payload, err := json.Marshal(raw)
	if err != nil {
		return ""
	}
	schemaVersion, _ := raw["schema_version"].(string)
	if isV4Payload(schemaVersion, raw) {
		var doc agentproto.SemanticV4Document
		if json.Unmarshal(payload, &doc) == nil {
			return renderSemanticV4Markdown(&doc)
		}
		return ""
	}
	var doc agentproto.AgentSemanticInput
	if json.Unmarshal(payload, &doc) == nil {
		return agentproto.RenderSemanticMarkdown(&doc)
	}
	return ""
}

// snapshotLocalContexts fingerprints every file under .loopie/contexts so delete
// can prove no local asset was touched.
func snapshotLocalContexts(root string) map[string]string {
	files := make(map[string]string)
	contextsDir := filepath.Join(root, ".loopie", "contexts")
	_ = filepath.WalkDir(contextsDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(contextsDir, path)
		if relErr != nil {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			files[rel] = "<unreadable>"
			return nil
		}
		sum := sha256.Sum256(data)
		files[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	return files
}

func runContextDelete(cmd *cobra.Command, args []string) error {
	appId, err := resolveValidatedAppID(contextDeleteAppID)
	if err != nil {
		return err
	}
	wd := currentWorkDir()
	before := snapshotLocalContexts(wd)

	client, err := GetAPIClient()
	if err != nil {
		return err
	}
	deleteResult, deleteErr := client.DeleteProjectContext(appId)
	if deleteErr != nil {
		var appErr *exitcode.AppError
		if errors.As(deleteErr, &appErr) && (appErr.Code == "NOT_FOUND" || appErr.Code == "CONTEXT_NOT_FOUND") {
			return exitcode.NewWithRemedy(
				"upstream",
				"CONTEXT_NOT_FOUND",
				fmt.Sprintf("Remote context for app %s does not exist (HTTP 404). Nothing was deleted and local files were left untouched.", appId),
				"No context has been uploaded to the cloud for this app yet, so nothing to delete; run `loopie context push` to upload",
				exitcode.ExitInvalidArgs,
			)
		}
		return deleteErr
	}

	after := snapshotLocalContexts(wd)
	if !reflect.DeepEqual(before, after) {
		return exitcode.New("cli", "LOCAL_CONTEXT_MODIFIED", "context delete must never touch local .loopie/contexts files, but a local change was detected", exitcode.ExitInvalidArgs)
	}

	contextsRel := filepath.ToSlash(filepath.Join(".loopie", "contexts"))
	if isJSONOutput {
		resp := map[string]interface{}{
			"ok":                    true,
			"action":                "delete",
			"app_id":                appId,
			"remote_deleted":        true,
			"local_files_preserved": true,
			"local_contexts_dir":    contextsRel,
			"local_files_checked":   len(before),
			"message":               fmt.Sprintf("Remote context for app %s deleted. %d local file(s) under %s were left untouched.", appId, len(before), contextsRel),
		}
		if deleteResult != nil {
			if u, ok := deleteResult["updated_at"].(string); ok && u != "" {
				resp["updated_at"] = u
			}
		}
		return output.PrintJSON(resp)
	}

	fmt.Printf("✅ Remote context for app %s deleted from cloud.\n", appId)
	fmt.Printf("🔒 Local files preserved: %d file(s) under %s were not modified.\n", len(before), contextsRel)
	return nil
}

func runContextShow(cmd *cobra.Command, args []string) error {
	appId, err := resolveValidatedAppID("")
	if err != nil {
		return err
	}
	wd := currentWorkDir()
	filePath := contextgen.GetContextFilePath(appId, contextFile, wd)

	content := ""
	source := "local"

	if !contextCloud {
		if contextFile == "" {
			src, semErr := loadLocalSemanticSource(wd, appId)
			if semErr != nil {
				return semErr
			}
			switch src.Kind {
			case semanticSourceV4:
				content = src.Markdown
				source = "local_semantic_v4"
				filePath = src.FilePath
			case semanticSourceV3:
				content = src.Markdown
				source = "local_semantic_v3"
				filePath = src.FilePath
			}
		}
		if content == "" {
			if data, err := os.ReadFile(filePath); err == nil {
				content = string(data)
				source = "local"
			}
		}
	}

	if content == "" {
		client, err := GetAPIClient()
		if err != nil {
			return err
		}
		res, err := client.GetProjectContext(appId)
		if err != nil {
			return err
		}
		if res != nil {
			if m, ok := res["context_markdown"].(string); ok && m != "" {
				content = m
				source = "cloud"
			}
		}
	}

	if content == "" {
		rel, _ := filepath.Rel(wd, filePath)
		return exitcode.New("cli", "FILE_NOT_FOUND", fmt.Sprintf("No context found locally (%s) or in cloud.", filepath.ToSlash(rel)), exitcode.ExitInvalidArgs)
	}

	if isJSONOutput {
		res := map[string]interface{}{
			"ok":               true,
			"app_id":           appId,
			"source":           source,
			"context_markdown": content,
		}
		if source != "cloud" {
			res["file"] = filePath
		} else {
			res["file"] = nil
		}
		return output.PrintJSON(res)
	}

	fmt.Println(content)
	return nil
}

// loadExistingLegacyEvidenceIndex loads an existing legacy EvidenceIndex
// read-only. It never scans or writes the workspace. Missing files return a
// remediation hint pointing at `loopie context generate`.
func loadExistingLegacyEvidenceIndex(wd, appId string) (*evidence.EvidenceIndex, error) {
	if err := evidence.ValidateAppID(appId); err != nil {
		return nil, exitcode.NewInvalidArgs(err.Error())
	}
	contextsDir := filepath.Join(wd, ".loopie", "contexts")
	evidencePath, err := safeContextsPath(contextsDir, appId)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(evidencePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			rel, _ := filepath.Rel(wd, evidencePath)
			return nil, exitcode.NewWithRemedy(
				"cli",
				"EVIDENCE_NOT_FOUND",
				fmt.Sprintf("Evidence index not found for app %s at %s.", appId, filepath.ToSlash(rel)),
				"run 'loopie context generate' to create the evidence index",
				exitcode.ExitInvalidArgs,
			)
		}
		return nil, err
	}
	idx, err := evidence.LoadEvidenceIndex(evidencePath)
	if err != nil {
		return nil, exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse evidence index at %s: %v", evidencePath, err), exitcode.ExitInvalidArgs)
	}
	return idx, nil
}

func validateSemanticExportFormat(format string) error {
	switch format {
	case "json", "markdown", "md", "yaml", "yml":
		return nil
	default:
		return exitcode.NewInvalidArgs(fmt.Sprintf("unsupported semantic export format %q (json, markdown, yaml)", format))
	}
}

func validateEvidenceExportFormat(format string) error {
	switch format {
	case "json", "yaml", "yml":
		return nil
	default:
		return exitcode.NewInvalidArgs(fmt.Sprintf("unsupported evidence export format %q (json, yaml)", format))
	}
}

func writeExportOutput(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("failed to create directory for %s: %w", path, err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("failed to write export to %s: %w", path, err)
	}
	return nil
}

func emitExportResult(data []byte, meta map[string]interface{}, stdoutExtras map[string]interface{}, jsonWhenStdout bool, fileMessage, extraTextHint string) error {
	if contextExportOutput != "" {
		if err := writeExportOutput(contextExportOutput, data); err != nil {
			return err
		}
		if isJSONOutput {
			meta["output_file"] = contextExportOutput
			return output.PrintJSON(meta)
		}
		fmt.Print(fileMessage)
		if extraTextHint != "" {
			fmt.Print(extraTextHint)
		}
		return nil
	}
	if isJSONOutput && jsonWhenStdout {
		for k, v := range stdoutExtras {
			meta[k] = v
		}
		return output.PrintJSON(meta)
	}
	fmt.Println(string(data))
	return nil
}

func exportSemanticV4(appId, format string, docV4 *agentproto.SemanticV4Document) error {
	exportDoc := *docV4
	if !contextExportIncludeRuntime {
		exportDoc.RuntimeReconcile = nil
	}
	var data []byte
	var err error
	switch format {
	case "json":
		data, err = json.MarshalIndent(&exportDoc, "", "  ")
	case "markdown", "md":
		data = []byte(renderSemanticV4Markdown(&exportDoc))
	case "yaml", "yml":
		data, err = yaml.Marshal(&exportDoc)
	default:
		return validateSemanticExportFormat(format)
	}
	if err != nil {
		return fmt.Errorf("failed to marshal semantic v4 document to %s: %w", format, err)
	}
	accounting, balanced := buildAccountingMap(exportDoc.ConservationLedger)
	meta := map[string]interface{}{
		"ok":                  true,
		"action":              "export",
		"app_id":              appId,
		"source":              "semantic",
		"format":              format,
		"schema_version":      exportDoc.SchemaVersion,
		"dict_version":        exportDoc.DictVersion,
		"conservation_ledger": exportDoc.ConservationLedger,
		"accounting":          accounting,
		"balanced":            balanced,
		"pages_count":         len(exportDoc.Pages),
		"controls_count":      len(exportDoc.Controls),
	}
	stdoutExtras := map[string]interface{}{
		"semantic": &exportDoc,
		"content":  string(data),
	}
	fileMessage := fmt.Sprintf("✅ Semantic v4 manual exported to %s (%d pages, %d controls).\n", contextExportOutput, len(exportDoc.Pages), len(exportDoc.Controls))
	return emitExportResult(data, meta, stdoutExtras, true, fileMessage, "")
}

func exportSemanticV3(appId, format string, doc *agentproto.AgentSemanticInput) error {
	var data []byte
	var err error
	switch format {
	case "json":
		data, err = json.MarshalIndent(doc, "", "  ")
	case "markdown", "md":
		data = []byte(agentproto.RenderSemanticMarkdown(doc))
	case "yaml", "yml":
		data, err = yaml.Marshal(doc)
	default:
		return validateSemanticExportFormat(format)
	}
	if err != nil {
		return fmt.Errorf("failed to marshal semantic document to %s: %w", format, err)
	}
	isLegacyV3 := agentproto.IsV3Schema(doc.SchemaVersion)
	legacyUnavailable := append([]string(nil), dashboard.LegacyV3UnavailableDimensions...)
	analysisFeasible := len(doc.Pages) > 0 || len(doc.Controls) > 0 || len(doc.ControlSemantics) > 0
	degradationMode := "partial"
	if !analysisFeasible {
		degradationMode = "infeasible"
	}
	meta := map[string]interface{}{
		"ok":                     true,
		"action":                 "export",
		"app_id":                 appId,
		"source":                 "semantic",
		"format":                 format,
		"schema_version":         doc.SchemaVersion,
		"pages_count":            len(doc.Pages),
		"controls_count":         len(doc.Controls),
		"legacy_v3_detected":     isLegacyV3,
		"legacy_degraded":        true,
		"analysis_feasible":      analysisFeasible,
		"degradation_mode":       degradationMode,
		"unavailable_dimensions": legacyUnavailable,
		"upgrade_hint":           legacyUpgradeHintMessage,
	}
	if !analysisFeasible {
		meta["infeasible_reason"] = "Legacy semantic file lacks usable page/control definitions; dimensional analysis is infeasible without guessing."
	}
	stdoutExtras := map[string]interface{}{
		"semantic": doc,
		"content":  string(data),
	}
	fileMessage := fmt.Sprintf("✅ Semantic manual exported to %s (%d pages, %d controls).\n", contextExportOutput, len(doc.Pages), len(doc.Controls))
	hint := fmt.Sprintf("ℹ️  %s\n", legacyUpgradeHintMessage)
	return emitExportResult(data, meta, stdoutExtras, true, fileMessage, hint)
}

func exportEvidenceV3(appId, format string, idxV3 *evidence.EvidenceIndexV3) error {
	exportIdx := *idxV3
	if !contextExportIncludeRuntime {
		exportIdx.RuntimeReconcile = nil
	}
	var data []byte
	var err error
	if format == "yaml" || format == "yml" {
		data, err = yaml.Marshal(&exportIdx)
	} else {
		data, err = json.MarshalIndent(&exportIdx, "", "  ")
	}
	if err != nil {
		return fmt.Errorf("failed to marshal evidence v3 index to %s: %w", format, err)
	}
	summary := evidenceV3Summary(&exportIdx)
	accounting, balanced := buildAccountingMap(exportIdx.ConservationLedger)
	meta := map[string]interface{}{
		"ok":                         true,
		"action":                     "export",
		"app_id":                     appId,
		"source":                     "evidence",
		"format":                     format,
		"schema_version":             exportIdx.SchemaVersion,
		"dict_version":               exportIdx.DictVersion,
		"conservation_ledger":        exportIdx.ConservationLedger,
		"accounting":                 accounting,
		"balanced":                   balanced,
		"runtime_verify_queue_count": len(exportIdx.RuntimeVerifyQueue),
		"summary":                    summary,
	}
	stdoutExtras := map[string]interface{}{
		"evidence_index": &exportIdx,
	}
	fileMessage := fmt.Sprintf("✅ EvidenceIndex v3 exported to %s (%d controls, %d runtime_verify_queue).\n", contextExportOutput, summary.TotalControls, len(exportIdx.RuntimeVerifyQueue))
	return emitExportResult(data, meta, stdoutExtras, format == "json", fileMessage, "")
}

func exportLegacyEvidence(appId, format string, idx *evidence.EvidenceIndex) error {
	var data []byte
	var err error
	if format == "yaml" || format == "yml" {
		data, err = yaml.Marshal(idx)
		if err != nil {
			return fmt.Errorf("failed to marshal evidence index to yaml: %w", err)
		}
	} else {
		data, err = json.MarshalIndent(idx, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to marshal evidence index to json: %w", err)
		}
	}
	meta := map[string]interface{}{
		"ok":      true,
		"action":  "export",
		"app_id":  appId,
		"source":  "evidence",
		"format":  format,
		"summary": idx.Summary,
	}
	stdoutExtras := map[string]interface{}{
		"evidence_index": idx,
	}
	fileMessage := fmt.Sprintf("✅ EvidenceIndex exported to %s (%d controls, %d gaps).\n", contextExportOutput, idx.Summary.TotalControls, idx.Summary.TotalGaps)
	return emitExportResult(data, meta, stdoutExtras, format == "json", fileMessage, "")
}

func exportEvidenceSource(wd, appId, format string) error {
	evidencePath := filepath.Join(wd, ".loopie", "contexts", fmt.Sprintf("%s.evidence.json", appId))
	idxV3, isV3, v3Err := loadEvidenceIndexV3(evidencePath)
	if isV3 {
		if v3Err != nil {
			return exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse EvidenceIndex v3 file %s: %v", evidencePath, v3Err), exitcode.ExitInvalidArgs)
		}
		if idxV3 != nil {
			return exportEvidenceV3(appId, format, idxV3)
		}
	}
	if v3Err != nil && !os.IsNotExist(v3Err) {
		return exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse evidence file %s: %v", evidencePath, v3Err), exitcode.ExitInvalidArgs)
	}
	idx, err := loadExistingLegacyEvidenceIndex(wd, appId)
	if err != nil {
		return err
	}
	return exportLegacyEvidence(appId, format, idx)
}

func runContextExport(cmd *cobra.Command, args []string) error {
	appId, err := resolveValidatedAppID(contextExportAppID)
	if err != nil {
		return err
	}
	wd := currentWorkDir()

	format := strings.ToLower(strings.TrimSpace(contextExportFormat))
	if format == "" {
		format = "json"
	}
	source := strings.ToLower(strings.TrimSpace(contextExportSource))
	if source == "" {
		source = "evidence"
	}

	switch source {
	case "bundle":
		return runContextBundleExport(wd, appId)
	case "semantic":
		if err := validateSemanticExportFormat(format); err != nil {
			return err
		}
		src, srcErr := loadLocalSemanticSource(wd, appId)
		if srcErr != nil {
			return srcErr
		}
		switch src.Kind {
		case semanticSourceV4:
			return exportSemanticV4(appId, format, src.V4)
		case semanticSourceV3:
			return exportSemanticV3(appId, format, src.V3)
		}
		doc, loadErr := agentproto.LoadSemanticOutput(wd, appId)
		if loadErr != nil {
			return exitcode.New("cli", "FILE_NOT_FOUND", fmt.Sprintf("Semantic output not found for app %s. Run `loopie context apply --file <semantic.json>` first.", appId), exitcode.ExitInvalidArgs)
		}
		return exportSemanticV3(appId, format, doc)
	case "evidence":
		if err := validateEvidenceExportFormat(format); err != nil {
			return err
		}
		return exportEvidenceSource(wd, appId, format)
	default:
		return exitcode.NewInvalidArgs(fmt.Sprintf("unsupported export source %q (evidence, semantic, bundle)", source))
	}
}

func readFileSliceMode(wd, targetFile string) error {
	sliceResult, err := evidence.ReadFileSlice(wd, targetFile, contextReadStartLine, contextReadEndLine)
	if err != nil {
		low := strings.ToLower(err.Error())
		if errors.Is(err, os.ErrNotExist) || strings.Contains(low, "no such file") || strings.Contains(low, "cannot find the file") || strings.Contains(low, "cannot find the path") || strings.Contains(low, "not found") {
			return exitcode.NewFileNotFound(fmt.Sprintf("File not found: %s (%v)", targetFile, err))
		}
		return exitcode.New("cli", "SECURITY_VIOLATION", err.Error(), exitcode.ExitInvalidArgs)
	}
	if isJSONOutput {
		return output.PrintJSON(sliceResult)
	}
	fmt.Println(sliceResult.Content)
	return nil
}

func readQueueMode(wd, appId, evidencePath string, idxV3 *evidence.EvidenceIndexV3) error {
	qName := strings.ToLower(strings.TrimSpace(contextReadQueue))
	if qName != "runtime_verify" {
		return exitcode.NewInvalidArgs(fmt.Sprintf("unsupported queue %q (supported: runtime_verify)", contextReadQueue))
	}
	if idxV3 == nil {
		legacySem, semErr := agentproto.LoadSemanticOutput(wd, appId)
		_, evStatErr := os.Stat(evidencePath)
		if (semErr == nil && legacySem != nil) || evStatErr == nil {
			missingFields := []string{"runtime_verify_queue", "three_evidence", "dict_version"}
			unavailableDims := []string{"runtime_verify_queue", "three_evidence_summary", "conservation_ledger", "dict_version"}
			resp := map[string]interface{}{
				"ok":                     true,
				"action":                 "read",
				"app_id":                 appId,
				"queue":                  "runtime_verify",
				"legacy_v3_detected":     true,
				"legacy_degraded":        true,
				"analysis_feasible":      false,
				"degradation_mode":       "infeasible",
				"missing_fields":         missingFields,
				"unavailable_dimensions": unavailableDims,
				"infeasible_reason":      "Legacy semantic/evidence file is missing runtime_verify_queue and three-evidence fields; queue analysis is infeasible without guessing. Re-run `loopie context generate` with the latest CLI or compare only available dimensions.",
				"upgrade_hint":           legacyUpgradeHintMessage,
			}
			if legacySem != nil {
				resp["schema_version"] = legacySem.SchemaVersion
			}
			if isJSONOutput {
				return output.PrintJSON(resp)
			}
			fmt.Printf("⚠️  %s\n", resp["infeasible_reason"])
			return nil
		}
		return exitcode.New("cli", "FILE_NOT_FOUND", fmt.Sprintf("EvidenceIndex v3 not found for app %s. Run `loopie context generate` first.", appId), exitcode.ExitInvalidArgs)
	}
	ctrlByID := make(map[string]evidence.ControlEvidenceV3, len(idxV3.Controls))
	for _, c := range idxV3.Controls {
		ctrlByID[c.EvidenceID] = c
	}
	total := len(idxV3.RuntimeVerifyQueue)
	start, end, page, pageSize := paginateWindow(total, contextReadPage, contextReadPageSize)
	items := make([]evidence.ControlEvidenceV3, 0, end-start)
	for _, id := range idxV3.RuntimeVerifyQueue[start:end] {
		if c, ok := ctrlByID[id]; ok {
			items = append(items, c)
		}
	}
	resp := map[string]interface{}{
		"ok":             true,
		"action":         "read",
		"app_id":         appId,
		"queue":          "runtime_verify",
		"schema_version": idxV3.SchemaVersion,
		"dict_version":   idxV3.DictVersion,
		"page":           page,
		"page_size":      pageSize,
		"total":          total,
		"items":          items,
	}
	return printReadResult(resp)
}

func readEvidenceIDMode(wd, appId string, idxV3 *evidence.EvidenceIndexV3) error {
	evidenceID := strings.TrimSpace(contextReadEvidenceID)
	if idxV3 != nil {
		for _, ctrl := range idxV3.Controls {
			if ctrl.EvidenceID == evidenceID {
				resp := map[string]interface{}{
					"ok":             true,
					"action":         "read",
					"app_id":         appId,
					"schema_version": idxV3.SchemaVersion,
					"dict_version":   idxV3.DictVersion,
					"evidence_id":    ctrl.EvidenceID,
					"type":           "control",
					"content_hash":   ctrl.ContentHash,
					"item":           ctrl,
					"three_evidence": ctrl.ThreeEvidence,
					"locator":        ctrl.Locator,
				}
				return printReadResult(resp)
			}
		}
	}
	idx, err := loadExistingLegacyEvidenceIndex(wd, appId)
	if err != nil {
		return err
	}
	detail, err := evidence.ReadByEvidenceID(idx, wd, contextReadEvidenceID)
	if err != nil {
		return exitcode.New("cli", "EVIDENCE_NOT_FOUND", err.Error(), exitcode.ExitInvalidArgs)
	}
	return printReadResult(detail)
}

func readRouteMode(wd, appId string, idxV3 *evidence.EvidenceIndexV3) error {
	if idxV3 != nil {
		cleanRoute := strings.TrimSpace(contextReadRoute)
		if !strings.HasPrefix(cleanRoute, "/") && cleanRoute != "" {
			cleanRoute = "/" + cleanRoute
		}
		var matched []evidence.ControlEvidenceV3
		for _, c := range idxV3.Controls {
			if c.RoutePath == cleanRoute {
				matched = append(matched, c)
			}
		}
		start, end, page, pageSize := paginateWindow(len(matched), contextReadPage, contextReadPageSize)
		resp := map[string]interface{}{
			"ok":             true,
			"action":         "read",
			"app_id":         appId,
			"schema_version": idxV3.SchemaVersion,
			"dict_version":   idxV3.DictVersion,
			"route":          cleanRoute,
			"page":           page,
			"page_size":      pageSize,
			"total":          len(matched),
			"controls":       matched[start:end],
		}
		return printReadResult(resp)
	}
	idx, err := loadExistingLegacyEvidenceIndex(wd, appId)
	if err != nil {
		return err
	}
	paged, err := evidence.ReadRoutePaginated(idx, contextReadRoute, contextReadPage, contextReadPageSize)
	if err != nil {
		return fmt.Errorf("failed to read paginated route: %w", err)
	}
	return printReadResult(paged)
}

func runContextRead(cmd *cobra.Command, args []string) error {
	wd := currentWorkDir()

	targetFile := contextReadFilePath
	if targetFile == "" && contextReadEvidenceID == "" && contextReadRoute == "" && contextReadQueue == "" {
		targetFile = contextFile
	}
	if targetFile != "" {
		return readFileSliceMode(wd, targetFile)
	}

	appId, err := resolveValidatedAppID(contextReadAppID)
	if err != nil {
		return err
	}

	evidencePath := filepath.Join(wd, ".loopie", "contexts", fmt.Sprintf("%s.evidence.json", appId))
	idxV3, isV3Ev, evErr := loadEvidenceIndexV3(evidencePath)
	if isV3Ev {
		if evErr != nil {
			return exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse EvidenceIndex v3 file %s: %v", evidencePath, evErr), exitcode.ExitInvalidArgs)
		}
	} else {
		if evErr != nil && !os.IsNotExist(evErr) {
			return exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse evidence file %s: %v", evidencePath, evErr), exitcode.ExitInvalidArgs)
		}
		idxV3 = nil
	}

	if strings.TrimSpace(contextReadQueue) != "" {
		return readQueueMode(wd, appId, evidencePath, idxV3)
	}
	if contextReadEvidenceID != "" {
		return readEvidenceIDMode(wd, appId, idxV3)
	}
	if contextReadRoute != "" {
		return readRouteMode(wd, appId, idxV3)
	}

	return exitcode.NewInvalidArgs("One of --evidence-id, --route, --queue, or --file must be specified for 'context read'")
}

func legacyV3DisabledError(schemaVersion string) error {
	errObj := exitcode.NewWithRemedy(
		"cli",
		"LEGACY_SCHEMA_MIGRATION_REQUIRED",
		fmt.Sprintf("Legacy semantic schema %q was rejected because --allow-legacy-v3=false was explicitly specified (v4 required: %s)", schemaVersion, agentproto.SchemaVersionV4),
		"Legacy v3 semantic files are supported by default; remove --allow-legacy-v3=false to allow it, or run `loopie context generate` to upgrade to Semantic v4",
		exitcode.ExitInvalidArgs,
	)
	errObj.SuggestedCommand = "loopie context generate --json"
	return errObj
}

func runContextApply(cmd *cobra.Command, args []string) error {
	wd := currentWorkDir()

	targetFile := contextApplyFile
	if targetFile == "" {
		targetFile = contextFile
	}
	if targetFile == "" && len(args) > 0 {
		targetFile = args[0]
	}
	if strings.TrimSpace(targetFile) == "" {
		return exitcode.NewInvalidArgs("Missing required argument: --file <agent_output.json>")
	}

	fileData, err := os.ReadFile(targetFile)
	if err != nil {
		return exitcode.New("cli", "FILE_NOT_FOUND", fmt.Sprintf("Failed to read agent semantic file at %s: %v", targetFile, err), exitcode.ExitInvalidArgs)
	}

	var probe struct {
		SchemaVersion      string          `json:"schema_version"`
		DictVersion        string          `json:"dict_version"`
		ConservationLedger json.RawMessage `json:"conservation_ledger"`
	}
	if err := json.Unmarshal(fileData, &probe); err != nil {
		return exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse agent semantic JSON: %v", err), exitcode.ExitInvalidArgs)
	}
	var rawPayload map[string]any
	if err := json.Unmarshal(fileData, &rawPayload); err != nil {
		return exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse agent semantic JSON: %v", err), exitcode.ExitInvalidArgs)
	}
	if isV4Payload(probe.SchemaVersion, rawPayload) {
		return runContextApplyV4(wd, contextApplyAppID, fileData, "")
	}

	if !agentproto.IsV3Schema(probe.SchemaVersion) {
		if !contextApplyAllowLegacyV3 {
			return legacyV3DisabledError(probe.SchemaVersion)
		}
		return exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Unsupported semantic schema_version %q: only Semantic v4 (%s) and legacy Semantic v3 are supported.", probe.SchemaVersion, agentproto.SchemaVersionV4), exitcode.ExitInvalidArgs)
	}
	if !contextApplyAllowLegacyV3 {
		return legacyV3DisabledError(probe.SchemaVersion)
	}

	var input agentproto.AgentSemanticInput
	if err := json.Unmarshal(fileData, &input); err != nil {
		return exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse agent semantic JSON: %v", err), exitcode.ExitInvalidArgs)
	}

	appId := contextApplyAppID
	if appId == "" && input.AppID != "" {
		appId = input.AppID
	}
	if appId == "" {
		appId, _ = ResolveAppID()
	}
	if appId == "" {
		return exitcode.NewInvalidArgs("Unable to determine target app_id (specify --app-id or include in semantic input)")
	}
	if err := evidence.ValidateAppID(appId); err != nil {
		return exitcode.NewInvalidArgs(err.Error())
	}

	// Legacy evidence is optional for legacy v3 apply; load it best-effort so
	// event sync can enrich bindings when available and stay safe when absent.
	idx, _ := loadExistingLegacyEvidenceIndex(wd, appId)

	v3Report, valErr := agentproto.ValidateLegacyV3Basic(&input)
	failed := valErr != nil || (v3Report != nil && !v3Report.Valid)
	if failed {
		errorCount := 0
		firstMessage := ""
		if v3Report != nil {
			errorCount = len(v3Report.Errors)
			if errorCount > 0 {
				firstMessage = v3Report.Errors[0].Message
			}
		}
		if isJSONOutput {
			payload := map[string]interface{}{
				"ok":      false,
				"action":  "apply",
				"app_id":  appId,
				"report":  v3Report,
				"message": fmt.Sprintf("Semantic input validation failed with %d error(s)", errorCount),
			}
			if valErr != nil {
				payload["error"] = valErr.Error()
			}
			_ = output.PrintJSON(payload)
		}
		errMsg := fmt.Sprintf("Semantic input validation failed: %v", valErr)
		if errorCount > 0 {
			errMsg = fmt.Sprintf("Semantic input validation failed with %d error(s): %s", errorCount, firstMessage)
		}
		return exitcode.New("cli", "VALIDATION_FAILED", errMsg, exitcode.ExitInvalidArgs)
	}

	if input.AppID == "" {
		input.AppID = appId
	}
	if strings.TrimSpace(input.SchemaVersion) == "" {
		input.SchemaVersion = probe.SchemaVersion
	}
	savedPath, err := agentproto.SaveSemanticOutput(wd, appId, &input)
	if err != nil {
		return fmt.Errorf("failed to save semantic output: %w", err)
	}

	mdSavedPath := contextgen.GetContextFilePath(appId, "", wd)
	mdBaselinePath := filepath.Join(wd, ".loopie", "contexts", fmt.Sprintf(".%s.md.sha256", appId))
	renderedMD := agentproto.RenderSemanticMarkdown(&input)
	if err := contextgen.WriteContextMarkdownWithBaseline(mdSavedPath, mdBaselinePath, []byte(renderedMD)); err != nil {
		return fmt.Errorf("failed to render authoritative context markdown: %w", err)
	}
	eventsSavedPath, err := syncV3EventsContract(wd, appId, &input, idx)
	if err != nil {
		return fmt.Errorf("failed to sync events contract from v3 semantic: %w", err)
	}

	updateLocalOnboarding(wd, true)

	relSaved, _ := filepath.Rel(wd, savedPath)
	res := map[string]interface{}{
		"ok":                true,
		"action":            "apply",
		"app_id":            appId,
		"semantic_file":     savedPath,
		"rel_semantic_file": filepath.ToSlash(relSaved),
		"report":            v3Report,
	}
	if v3Report != nil {
		res["schema_version"] = v3Report.SchemaVersion
		res["pages_count"] = len(input.Pages)
		res["controls_count"] = len(input.Controls)
		res["legacy_v3_detected"] = true
		res["legacy_degraded"] = true
		res["analysis_feasible"] = true
		res["degradation_mode"] = "partial"
		res["unavailable_dimensions"] = []string{"dict_version", "conservation_ledger", "three_evidence_summary", "degas_summary"}
		res["upgrade_hint"] = legacyUpgradeHintMessage
		if mdSavedPath != "" {
			relMD, _ := filepath.Rel(wd, mdSavedPath)
			res["md_file"] = mdSavedPath
			res["rel_md_file"] = filepath.ToSlash(relMD)
		}
		if eventsSavedPath != "" {
			relEv, _ := filepath.Rel(wd, eventsSavedPath)
			res["events_file"] = eventsSavedPath
			res["rel_events_file"] = filepath.ToSlash(relEv)
		}
		res["message"] = fmt.Sprintf("Successfully validated and applied legacy semantic v3 context for app %s (%d pages, %d controls).", appId, len(input.Pages), len(input.Controls))
	}

	if isJSONOutput {
		return output.PrintJSON(res)
	}
	fmt.Printf("✅ %s\n", res["message"])
	return nil
}

func syncV3EventsContract(wd, appId string, input *agentproto.AgentSemanticInput, idx *evidence.EvidenceIndex) (string, error) {
	pagePathByKey := make(map[string]string, len(input.Pages))
	for _, p := range input.Pages {
		key := p.Identify()
		if key != "" && len(p.Paths) > 0 {
			pagePathByKey[key] = p.Paths[0]
		}
	}
	ctrlByID := make(map[string]evidence.ControlEvidence)
	gapByID := make(map[string]evidence.FactGapEvidence)
	if idx != nil {
		for _, c := range idx.Controls {
			ctrlByID[c.EvidenceID] = c
		}
		for _, g := range idx.Gaps {
			gapByID[g.EvidenceID] = g
			if g.GapID != "" {
				gapByID[g.GapID] = g
			}
		}
	}

	defs := make([]contextgen.EventDefinition, 0, len(input.Controls))
	for _, sc := range input.Controls {
		eid := sc.Identify()
		routePath := pagePathByKey[sc.PageIdentify()]
		var srcRef, tag string
		var domCandidates, handlerCandidates []string

		if ec, ok := ctrlByID[eid]; ok {
			if routePath == "" {
				routePath = ec.RoutePath
			}
			srcRef = ec.SourceLoc
			tag = strings.ToLower(strings.TrimSpace(ec.Tag))
			if tag != "" {
				domCandidates = append(domCandidates, tag)
			}
			for _, h := range ec.Handlers {
				if h.HandlerExpr != "" {
					handlerCandidates = append(handlerCandidates, h.HandlerExpr)
				}
			}
		} else if eg, ok := gapByID[eid]; ok {
			if routePath == "" {
				routePath = eg.RoutePath
			}
			srcRef = eg.SourceLoc
			tag = strings.Trim(strings.ToLower(strings.TrimSpace(eg.EnclosingTag)), "<>")
			if tag != "" {
				domCandidates = append(domCandidates, tag)
			}
		}
		if routePath == "" {
			routePath = "/"
		}

		eventID := deriveSemanticEventID(eid, routePath)
		kind := semanticEventKind(sc.Kind)
		binding := contextgen.EventBinding{
			DOMCandidates:     domCandidates,
			HandlerCandidates: handlerCandidates,
		}
		defs = append(defs, newEventDefinition(eventID, kind, routePath, sc.Title, sc.Kind, "semantic_v3", srcRef, binding))
	}
	return contextgen.WriteEventContractDefinitions(wd, appId, defs)
}

func runContextStatus(cmd *cobra.Command, args []string) error {
	appId, err := resolveValidatedAppID(contextStatusAppID)
	if err != nil {
		return err
	}
	wd := currentWorkDir()

	contextsDir := filepath.Join(wd, ".loopie", "contexts")
	evidencePath, err := safeContextsPath(contextsDir, appId)
	if err != nil {
		return err
	}
	semanticPath := filepath.Join(contextsDir, fmt.Sprintf("%s.semantic.json", appId))

	artifacts := dashboard.LoadContextArtifacts(wd, appId)
	if artifacts.EvidenceV3Matched && artifacts.EvidenceV3Err != nil {
		return exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse EvidenceIndex v3 file %s: %v", evidencePath, artifacts.EvidenceV3Err), exitcode.ExitInvalidArgs)
	}
	if artifacts.SemanticV4Matched && artifacts.SemanticV4Err != nil {
		return exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse Semantic v4 file %s: %v", semanticPath, artifacts.SemanticV4Err), exitcode.ExitInvalidArgs)
	}
	if artifacts.SemanticV3Matched && artifacts.SemanticV3Err != nil {
		return exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse legacy Semantic v3 file %s: %v", semanticPath, artifacts.SemanticV3Err), exitcode.ExitInvalidArgs)
	}

	evidenceReady := false
	semanticApplied := false
	verified := false
	evidenceCount := 0
	controlsCount := 0
	gapsCount := 0
	evidenceSchema := ""
	dictVersion := ""
	dictVersionMatched := false
	var ledgerPtr *evidence.ConservationLedger
	var accounting map[string]any
	var balancedPtr *bool
	runtimeVerifyQueueCount := 0
	hasRuntimeReconcile := false
	legacyV3Detected := false

	if idxV3 := artifacts.EvidenceV3; idxV3 != nil {
		evidenceReady = true
		evidenceSchema = idxV3.SchemaVersion
		dictVersion = idxV3.DictVersion
		dictVersionMatched = idxV3.DictVersion == assets.DictVersion()
		controlsCount = len(idxV3.Controls)
		gapsCount = len(idxV3.RuntimeVerifyQueue)
		evidenceCount = controlsCount + gapsCount
		runtimeVerifyQueueCount = len(idxV3.RuntimeVerifyQueue)
		l := idxV3.ConservationLedger
		ledgerPtr = &l
		acc, bal := buildAccountingMap(l)
		accounting = acc
		balancedPtr = &bal
		if idxV3.RuntimeReconcile != nil {
			hasRuntimeReconcile = true
		}
	} else if idx := artifacts.LegacyEvidence; idx != nil {
		evidenceReady = true
		evidenceSchema = idx.SchemaVersion
		controlsCount = idx.Summary.TotalControls
		gapsCount = idx.Summary.TotalGaps
		evidenceCount = controlsCount + gapsCount
	}

	semanticSchema := ""
	semanticPages := 0
	semanticControls := 0
	if docV4 := artifacts.SemanticV4; docV4 != nil {
		semanticApplied = true
		semanticSchema = docV4.SchemaVersion
		semanticPages = len(docV4.Pages)
		semanticControls = len(docV4.Controls)
		dictVersion = docV4.DictVersion
		dictVersionMatched = docV4.DictVersion == assets.DictVersion()
		l := docV4.ConservationLedger
		ledgerPtr = &l
		acc, bal := buildAccountingMap(l)
		accounting = acc
		balancedPtr = &bal
		if docV4.RuntimeReconcile != nil {
			hasRuntimeReconcile = true
		}
	} else {
		semInput := artifacts.SemanticV3
		if semInput == nil {
			semInput = artifacts.LegacySemantic
		}
		if semInput != nil {
			semanticApplied = true
			semanticSchema = semInput.SchemaVersion
			if agentproto.IsV3Schema(semInput.SchemaVersion) {
				semanticPages = len(semInput.Pages)
				semanticControls = len(semInput.Controls)
				legacyV3Detected = true
			}
		}
	}

	eventsPath := filepath.Join(contextsDir, fmt.Sprintf("%s.events.json", appId))
	if _, err := os.Stat(eventsPath); err == nil && semanticApplied {
		if data, err := os.ReadFile(eventsPath); err == nil {
			var contract contextgen.EventContract
			if json.Unmarshal(data, &contract) == nil {
				for _, ev := range contract.Events {
					if strings.EqualFold(strings.TrimSpace(ev.Status), "verified") {
						verified = true
						break
					}
				}
			}
		}
	}

	relEvidence, _ := filepath.Rel(wd, evidencePath)
	relSemantic, _ := filepath.Rel(wd, semanticPath)

	conflictsReport, _ := contextgen.LoadPendingConflicts(wd)
	hasConflicts := conflictsReport != nil && conflictsReport.HasUnresolvedConflicts
	conflictsList := []contextgen.AssetConflict{}
	if hasConflicts {
		conflictsList = conflictsReport.Conflicts
	}

	semanticState := "none"
	if verified {
		semanticState = "verified"
	} else if semanticApplied {
		semanticState = "semantic_applied"
	} else if evidenceReady {
		semanticState = "evidence_ready"
	}

	res := map[string]interface{}{
		"ok":                         true,
		"action":                     "status",
		"app_id":                     appId,
		"state":                      semanticState,
		"evidence_ready":             evidenceReady,
		"semantic_applied":           semanticApplied,
		"verified":                   verified,
		"context_completed":          evidenceReady, // backward-compatible alias
		"evidence_count":             evidenceCount,
		"controls_count":             controlsCount,
		"gaps_count":                 gapsCount,
		"evidence_file":              filepath.ToSlash(relEvidence),
		"semantic_file":              filepath.ToSlash(relSemantic),
		"evidence_schema_version":    evidenceSchema,
		"semantic_schema_version":    semanticSchema,
		"dict_version":               dictVersion,
		"dict_version_matched":       dictVersionMatched,
		"runtime_verify_queue_count": runtimeVerifyQueueCount,
		"has_runtime_reconcile":      hasRuntimeReconcile,
		"legacy_v3_detected":         legacyV3Detected,
		"semantic_pages_count":       semanticPages,
		"semantic_controls_count":    semanticControls,
		"has_unresolved_conflicts":   hasConflicts,
		"pending_conflicts":          conflictsList,
		"sub_states": map[string]interface{}{
			"evidence_ready":   evidenceReady,
			"semantic_applied": semanticApplied,
			"verified":         verified,
			"semantic_state":   semanticState,
		},
	}
	if ledgerPtr != nil {
		res["conservation_ledger"] = *ledgerPtr
		res["accounting"] = accounting
	}
	if balancedPtr != nil {
		res["balanced"] = *balancedPtr
	}
	if legacyV3Detected {
		unavailable := dashboard.LegacyDegradedUnavailableDimensions(dictVersion, ledgerPtr != nil, false, false)
		feasible := semanticPages > 0 || semanticControls > 0
		res["legacy_degraded"] = true
		res["analysis_feasible"] = feasible
		if feasible {
			res["degradation_mode"] = "partial"
		} else {
			res["degradation_mode"] = "infeasible"
			res["infeasible_reason"] = "Legacy semantic file lacks usable page or control definitions and is missing v4 fields; full dimensional analysis cannot be performed without guessing."
		}
		res["unavailable_dimensions"] = unavailable
		res["upgrade_hint"] = legacyUpgradeHintMessage
	}

	if isJSONOutput {
		return output.PrintJSON(res)
	}

	conflictMsg := ""
	if hasConflicts {
		conflictMsg = fmt.Sprintf("  ⚠️ Unresolved Conflicts: %d (check .loopie/pending-conflicts.json)\n", len(conflictsList))
	}

	fmt.Printf("Context Status for %s:\n  State:            %s\n  Evidence Ready:   %v (%d controls, %d gaps)\n  Semantic Applied: %v\n  Verified:         %v\n%s", appId, semanticState, evidenceReady, controlsCount, gapsCount, semanticApplied, verified, conflictMsg)
	return nil
}

var contextGenCmd = &cobra.Command{
	Use:   "generate",
	Short: "Scan application workspace and generate local business context and UI dictionary",
	RunE:  runContextGenerate,
}

var contextPushCmd = &cobra.Command{
	Use:   "push",
	Short: "Upload local application business context to cloud",
	RunE:  runContextPush,
}

var contextPullCmd = &cobra.Command{
	Use:   "pull",
	Short: "Download application business context from cloud",
	RunE:  runContextPull,
}

var contextShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Display application business context",
	RunE:  runContextShow,
}

var contextExportCmd = &cobra.Command{
	Use:   "export",
	Short: "Export application structured EvidenceIndex or the applied semantic manual",
	Long:  "Export application structured EvidenceIndex (code facts, routes, controls, handlers, and gaps) or the applied v3 semantic document as JSON/Markdown spec (--source semantic).",
	RunE:  runContextExport,
}

var contextReadCmd = &cobra.Command{
	Use:   "read",
	Short: "Read single evidence item, paginated route controls, or source code slice",
	Long:  "Read single evidence item, paginated route controls, or source code slice without context bloat.",
	RunE:  runContextRead,
}

var contextApplyCmd = &cobra.Command{
	Use:   "apply",
	Short: "Validate and apply external Agent semantic JSON contract",
	Long:  "Validate and apply external Agent semantic JSON contract with strict schema, evidence ID, and content hash verification.",
	RunE:  runContextApply,
}

var contextStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show three-state context and evidence progress report",
	Long:  "Show three-state context and evidence progress report (evidence_ready, semantic_applied, verified).",
	RunE:  runContextStatus,
}

var contextDeleteCmd = &cobra.Command{
	Use:   "delete",
	Short: "Delete the cloud application context while preserving all local files",
	Long:  "Delete the remote application context via DELETE /api/apps/{app_id}/context. Local .loopie/contexts assets are never removed.",
	RunE:  runContextDelete,
}

func init() {
	contextCmd.PersistentFlags().StringVar(&contextFile, "file", "", "Path to custom context markdown file")
	contextCmd.PersistentFlags().BoolVar(&contextForce, "force", false, "Force overwrite existing file")
	contextCmd.PersistentFlags().BoolVar(&contextCloud, "cloud", false, "Fetch directly from cloud rather than local file")
	contextCmd.PersistentFlags().StringVar(&contextName, "name", "", "Application name override")
	contextCmd.PersistentFlags().StringVar(&contextFramework, "framework", "", "Framework override")

	// generate flags
	contextGenCmd.Flags().StringVar(&contextGenProject, "project", "", "Project root directory to scan (defaults to current working directory)")
	contextGenCmd.Flags().StringVar(&contextGenOutputDir, "output-dir", "", "Optional output workspace directory for .loopie/contexts (defaults to --project)")
	contextGenCmd.Flags().BoolVar(&contextGenStrictAccounting, "strict-accounting", true, "Enforce conservation denominator ledger check (exit 10 on imbalance)")

	// export flags
	contextExportCmd.Flags().StringVar(&contextExportOutput, "output", "", "Output file destination for the export")
	contextExportCmd.Flags().StringVar(&contextExportFormat, "format", "json", "Output format: json, yaml, or markdown (markdown requires --source semantic)")
	contextExportCmd.Flags().StringVar(&contextExportAppID, "app-id", "", "Application ID override")
	contextExportCmd.Flags().StringVar(&contextExportSource, "source", "evidence", "Export source: evidence, semantic, or bundle")
	contextExportCmd.Flags().BoolVar(&contextExportIncludeRuntime, "include-runtime", true, "Include runtime_reconcile extension when present")
	contextExportCmd.Flags().StringVar(&contextExportContextVersion, "context-version", "", "Optional context_version override for --source bundle")
	contextExportCmd.Flags().BoolVar(&contextExportArchive, "archive", true, "Archive exported bundle snapshot into .loopie/contexts/archive/<app_id>/")
	contextExportCmd.Flags().StringVar(&contextExportInputFile, "input", "", "Optional external bundle JSON file to validate, export, and archive (--source bundle)")

	// bundle flags (convenience alias sharing export --source bundle behavior)
	contextBundleCmd.Flags().StringVar(&contextExportOutput, "output", "", "Output file destination for the single-file bundle")
	contextBundleCmd.Flags().StringVar(&contextExportAppID, "app-id", "", "Application ID override")
	contextBundleCmd.Flags().StringVar(&contextExportContextVersion, "context-version", "", "Optional context_version override")
	contextBundleCmd.Flags().BoolVar(&contextExportArchive, "archive", true, "Archive exported bundle snapshot into .loopie/contexts/archive/<app_id>/")
	contextBundleCmd.Flags().StringVar(&contextExportInputFile, "input", "", "Optional external bundle JSON file to validate, export, and archive")

	// read flags
	contextReadCmd.Flags().StringVar(&contextReadAppID, "app-id", "", "Application ID override")
	contextReadCmd.Flags().StringVar(&contextReadEvidenceID, "evidence-id", "", "Evidence ID to read")
	contextReadCmd.Flags().StringVar(&contextReadEvidenceID, "id", "", "Evidence ID alias")
	contextReadCmd.Flags().StringVar(&contextReadRoute, "route", "", "Route path to list controls")
	contextReadCmd.Flags().StringVar(&contextReadQueue, "queue", "", "Read paginated queue (supported: runtime_verify)")
	contextReadCmd.Flags().IntVar(&contextReadPage, "page", 1, "Page number for route controls query")
	contextReadCmd.Flags().IntVar(&contextReadPageSize, "page-size", 20, "Page size for route controls query")
	contextReadCmd.Flags().IntVar(&contextReadPageSize, "limit", 20, "Limit alias for page-size")
	contextReadCmd.Flags().StringVar(&contextReadFilePath, "file", "", "Relative file path for safe line slicing")
	contextReadCmd.Flags().IntVar(&contextReadStartLine, "start", 1, "Start line number for code slicing")
	contextReadCmd.Flags().IntVar(&contextReadEndLine, "end", 0, "End line number for code slicing")

	// apply flags
	contextApplyCmd.Flags().StringVar(&contextApplyFile, "file", "", "Path to agent semantic JSON file")
	contextApplyCmd.Flags().StringVar(&contextApplyAppID, "app-id", "", "Application ID override")
	contextApplyCmd.Flags().BoolVar(&contextApplyAllowLegacyV3, "allow-legacy-v3", true, "Permanently allow legacy Semantic v3 inputs via compatibility path (default true; pass --allow-legacy-v3=false to strictly require v4)")

	// status flags
	contextStatusCmd.Flags().StringVar(&contextStatusAppID, "app-id", "", "Application ID override")

	// delete flags
	contextDeleteCmd.Flags().StringVar(&contextDeleteAppID, "app-id", "", "Application ID override")

	contextCmd.AddCommand(contextGenCmd)
	contextCmd.AddCommand(contextPushCmd)
	contextCmd.AddCommand(contextPullCmd)
	contextCmd.AddCommand(contextShowCmd)
	contextCmd.AddCommand(contextExportCmd)
	contextCmd.AddCommand(contextBundleCmd)
	contextCmd.AddCommand(contextReadCmd)
	contextCmd.AddCommand(contextApplyCmd)
	contextCmd.AddCommand(contextStatusCmd)
	contextCmd.AddCommand(contextDeleteCmd)

	RootCmd.AddCommand(contextCmd)
}
