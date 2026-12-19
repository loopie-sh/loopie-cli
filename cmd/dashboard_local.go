package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/dashboard"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/loopie/cli/pkg/scanner"
	"github.com/spf13/cobra"
)

var dashboardMu sync.Mutex

const dashboardConfigName = "dashboard.json"
const dashboardWorkflowName = "dashboard-workflow.json"

func loadDashboardWorkflow(dir string) (dashboard.Workflow, error) {
	var wf dashboard.Workflow
	err := readDashboardJSON(dashboardPath(dir, dashboardWorkflowName), &wf)
	return wf, err
}

func saveDashboardWorkflow(dir string, wf dashboard.Workflow) error {
	wf.UpdatedAt = time.Now().UTC()
	return writeDashboardJSON(dashboardPath(dir, dashboardWorkflowName), wf)
}

type pendingDashboardChange struct {
	Digest           string                            `json:"digest"`
	BaseRevision     int                               `json:"base_revision"`
	ConfirmationText string                            `json:"confirmation_text"`
	Changes          []dashboard.InstrumentationChange `json:"changes"`
	Config           dashboard.Config                  `json:"config"`
}

func dashboardPath(dir, name string) string { return filepath.Join(dir, ".loopie", name) }

func isDashboardNotFoundErr(err error) bool {
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	var appErr *exitcode.AppError
	return errors.As(err, &appErr) && appErr.Code == "FILE_NOT_FOUND"
}

func readDashboardJSON(path string, value any) error {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			appErr := exitcode.NewFileNotFound(fmt.Sprintf("Dashboard file not found: %s", path))
			appErr.Remedy = "Run 'loopie dashboard init --json' in the project directory to initialize the local dashboard."
			return appErr
		}
		return err
	}
	defer f.Close()
	dec := json.NewDecoder(io.LimitReader(f, 2<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(value); err != nil {
		appErr := exitcode.New("cli", "CORRUPT_DASHBOARD_CONFIG", fmt.Sprintf("Corrupt dashboard JSON in %s: %v", path, err), exitcode.ExitInvalidArgs)
		appErr.Remedy = fmt.Sprintf("Repair the invalid JSON syntax in %s, restore a previous revision from .loopie/dashboard-history/, or re-initialize with 'loopie dashboard init --json'.", path)
		return appErr
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		appErr := exitcode.New("cli", "CORRUPT_DASHBOARD_CONFIG", fmt.Sprintf("Corrupt dashboard JSON in %s: expected one JSON document", path), exitcode.ExitInvalidArgs)
		appErr.Remedy = fmt.Sprintf("Remove trailing data in %s or restore a previous revision from .loopie/dashboard-history/.", path)
		return appErr
	}
	return nil
}

func writeDashboardJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".dashboard-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func loadLocalDashboard(dir string) (dashboard.Config, error) {
	var cfg dashboard.Config
	if err := readDashboardJSON(dashboardPath(dir, dashboardConfigName), &cfg); err != nil {
		return cfg, err
	}
	local, err := config.GetLocalConfig(dir)
	if err != nil {
		return cfg, err
	}
	if cfg.AppID != local.AppID {
		return cfg, fmt.Errorf("dashboard App ID differs from this project's App ID")
	}
	return cfg, dashboard.Validate(cfg)
}

func loadDashboardCommandTarget(resolve func() (string, error)) (string, dashboard.Config, error) {
	dir, err := resolve()
	if err != nil {
		return "", dashboard.Config{}, err
	}
	cfg, err := loadLocalDashboard(dir)
	if err != nil {
		return "", dashboard.Config{}, err
	}
	return dir, cfg, nil
}

func localDashboardRegistry() string {
	return filepath.Join(config.GetGlobalConfigDir(), "local-dashboard-projects.json")
}

func registeredDashboards() map[string]string {
	paths := map[string]string{}
	// Invalid registry entries never become arbitrary path fallbacks.
	if err := readDashboardJSON(localDashboardRegistry(), &paths); err != nil {
		return map[string]string{}
	}
	return paths
}

func registerLocalDashboard(dir, appID string) error {
	paths := registeredDashboards()
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	paths[appID] = abs
	return writeDashboardJSON(localDashboardRegistry(), paths)
}

func resolveLocalDashboard(appID, activeDir string) (string, error) {
	if appID == "" {
		return "", fmt.Errorf("missing app_id")
	}
	for _, candidate := range []string{activeDir, registeredDashboards()[appID]} {
		if candidate == "" {
			continue
		}
		local, err := config.GetLocalConfig(candidate)
		if err == nil && local.AppID == appID {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("this App is not linked to a local project yet; run `loopie dashboard init` in the project directory")
}

func applyLocalOnboardingSummary(p *UIProjectStatus, local *config.LocalConfig) {
	p.SDKInstalled = local.Onboarding != nil && local.Onboarding.SDKInstalled
	p.ContextCompleted = local.Onboarding != nil && local.Onboarding.ContextCompleted
}

func mergeLocalDashboardProjects(projects []UIProjectStatus) []UIProjectStatus {
	paths := registeredDashboards()
	ids := make([]string, 0, len(paths))
	for id := range paths {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		dir := paths[id]
		local, err := config.GetLocalConfig(dir)
		if err != nil || local.AppID != id {
			continue
		}
		found := false
		for i := range projects {
			if projects[i].AppID == id {
				found = true
				if projects[i].Path == "" {
					projects[i].Path = dir
					projects[i].StatusMode = "registered_local"
					applyLocalOnboardingSummary(&projects[i], local)
				}
				break
			}
		}
		if !found {
			p := UIProjectStatus{ID: local.AppName, AppID: id, Path: dir, StatusMode: "registered_local"}
			applyLocalOnboardingSummary(&p, local)
			projects = append(projects, p)
		}
	}
	return projects
}

func buildDashboardProduct(profile agentproto.ProductProfile, firstPageDesc, industry, description, framework string, applyDefaults bool) dashboard.Product {
	product := dashboard.Product{
		Summary:   profile.CoreValueProp,
		Audience:  profile.TargetAudience,
		CoreValue: profile.CoreValueProp,
		Aha:       profile.AhaMoment,
		Carrier:   "web",
		Type:      profile.AppType,
	}
	if applyDefaults {
		if product.Summary == "" && firstPageDesc != "" {
			product.Summary = strings.TrimSpace(firstPageDesc)
		}
		if product.Audience == "" {
			product.Audience = "Target audience pending developer input"
		}
		if product.CoreValue == "" {
			product.CoreValue = product.Summary
		}
		if product.Aha == "" {
			product.Aha = "To be confirmed from page specs and real data"
		}
	}
	if product.Type == "" {
		product.Type = industry
	}
	if product.Summary == "" {
		product.Summary = description
	}
	framework = strings.ToLower(framework)
	if strings.Contains(framework, "react-native") || strings.Contains(framework, "flutter") {
		product.Carrier = "native_app"
	}
	return product
}

func emptySourceLocation(inst dashboard.Instrumentation) bool {
	return inst.SourceLocation == ""
}

func plannedOrEmptySourceLocation(inst dashboard.Instrumentation) bool {
	return inst.Status == "planned" || inst.SourceLocation == ""
}

func bindInstrumentationSource(cfg *dashboard.Config, evidenceID string, match func(dashboard.Instrumentation) bool) {
	for i := range cfg.Instrumentation {
		if match(cfg.Instrumentation[i]) {
			cfg.Instrumentation[i].SourceLocation = evidenceID
			return
		}
	}
}

func initLocalDashboard(dir string) (dashboard.Config, error) {
	dashboardMu.Lock()
	defer dashboardMu.Unlock()
	local, err := config.GetLocalConfig(dir)
	if err != nil || local.AppID == "" {
		return dashboard.Config{}, fmt.Errorf("complete SDK onboarding in the target project first to obtain an app_id; this command does not auto-create apps")
	}
	if appIDFlag != "" && appIDFlag != local.AppID {
		return dashboard.Config{}, fmt.Errorf("--app-id does not match project")
	}
	if existing, err := loadLocalDashboard(dir); err == nil {
		wf, werr := loadDashboardWorkflow(dir)
		if werr != nil {
			wf = dashboard.DetermineInitialWorkflow(existing)
			_ = saveDashboardWorkflow(dir, wf)
		}
		return existing, registerLocalDashboard(dir, local.AppID)
	} else if !isDashboardNotFoundErr(err) {
		return dashboard.Config{}, err
	}
	var product dashboard.Product
	var cfg dashboard.Config

	if docV4, isV4, v4Err := loadSemanticV4Document(dir, local.AppID); v4Err == nil && isV4 && docV4 != nil && docV4.AppID == local.AppID {
		// 0. Prefer consuming Schema v4 semantic output (.semantic.json).
		firstPageDesc := ""
		if len(docV4.Pages) > 0 {
			firstPageDesc = docV4.Pages[0].Description
		}
		product = buildDashboardProduct(docV4.ProductProfile, firstPageDesc, local.Industry, local.Description, local.Framework, true)
		cfg = dashboard.DefaultConfig(local.AppID, local.AppName, product)

		for _, ctrl := range docV4.Controls {
			eid := strings.TrimSpace(ctrl.Identify())
			if eid == "" || strings.EqualFold(strings.TrimSpace(ctrl.Kind), "display") ||
				ctrl.ThreeEvidence.StaticStatus == evidence.StaticStatusDisplayOnly ||
				ctrl.ThreeEvidence.BubblingContainer {
				continue
			}
			bindInstrumentationSource(&cfg, eid, emptySourceLocation)
		}
	} else if semInput, semErr := agentproto.LoadSemanticOutput(dir, local.AppID); semErr == nil && semInput != nil && semInput.AppID == local.AppID {
		// 1. Prefer consuming external Agent semantic output (.semantic.json); v2 and v3 share this entry point.
		isV3 := agentproto.IsV3Schema(semInput.SchemaVersion) || len(semInput.Pages) > 0
		firstPageDesc := ""
		if len(semInput.Pages) > 0 {
			firstPageDesc = semInput.Pages[0].Description
		}
		product = buildDashboardProduct(semInput.ProductProfile, firstPageDesc, local.Industry, local.Description, local.Framework, isV3)
		cfg = dashboard.DefaultConfig(local.AppID, local.AppName, product)

		if isV3 {
			// Bind v3 controls by evidence_id; skip display-only elements (including kind_overrides).
			for _, sem := range semInput.Controls {
				eid := strings.TrimSpace(sem.Identify())
				kind := strings.TrimSpace(sem.Kind)
				if kind == "" && semInput.KindOverrides != nil {
					if ov, ok := semInput.KindOverrides[eid]; ok {
						kind = strings.TrimSpace(ov)
					}
				}
				if strings.EqualFold(kind, "display") || eid == "" {
					continue
				}
				bindInstrumentationSource(&cfg, eid, plannedOrEmptySourceLocation)
			}
		} else {
			// Consume CoreTasks and ControlSemantics to populate conversion events and metrics.
			for _, sem := range semInput.ControlSemantics {
				if sem.ConversionRole == string(agentproto.ConversionRoleOECCandidate) || sem.ActionRole == string(agentproto.ActionRoleActionTrigger) {
					bindInstrumentationSource(&cfg, sem.EvidenceID, plannedOrEmptySourceLocation)
				}
			}
		}
	} else {
		// 2. Fallback: load structured evidence index (UIDictionary) only to count routes.
		// Build a minimal generic product without inferring an industry profile or binding handlers.
		semanticPath := dashboardPath(dir, filepath.Join("contexts", local.AppID+".json"))
		if _, err := os.Stat(semanticPath); errors.Is(err, os.ErrNotExist) {
			framework := local.Framework
			if framework == "" {
				detected := scanner.DetectProject(dir)
				framework = detected.Framework
			}
			if _, err = contextgen.GenerateProjectContextChecked(dir, local.AppID, local.AppName, framework); err != nil {
				return dashboard.Config{}, err
			}
		}
		var dictionary contextgen.UIDictionary
		data, err := os.ReadFile(semanticPath)
		if err != nil {
			return dashboard.Config{}, err
		}
		if err = json.Unmarshal(data, &dictionary); err != nil {
			return dashboard.Config{}, err
		}
		if dictionary.AppID != local.AppID {
			return dashboard.Config{}, fmt.Errorf("semantic App ID mismatch")
		}
		product = buildDashboardProduct(agentproto.ProductProfile{AppType: local.Industry}, "", local.Industry, local.Description, local.Framework, true)
		if product.Summary == "" {
			product.Summary = fmt.Sprintf("%s: %d route(s) detected in structured evidence; awaiting external Agent semantic analysis.", local.AppName, len(dictionary.Routes))
		}
		if product.CoreValue == "" {
			product.CoreValue = product.Summary
		}
		cfg = dashboard.DefaultConfig(local.AppID, local.AppName, product)
	}
	if err = dashboard.Validate(cfg); err != nil {
		return cfg, err
	}
	if err = writeDashboardJSON(dashboardPath(dir, dashboardConfigName), cfg); err != nil {
		return cfg, err
	}
	wf := dashboard.DetermineInitialWorkflow(cfg)
	if err = saveDashboardWorkflow(dir, wf); err != nil {
		return cfg, err
	}
	if err = registerLocalDashboard(dir, local.AppID); err != nil {
		return cfg, err
	}
	return cfg, nil
}

var dashboardResultCacheFiles = []string{
	"dashboard-results.json",
	"dashboard-results-production.json",
	"dashboard-results-staging.json",
}

func removeDashboardResultCaches(dir string, includePending bool) {
	// Cached numbers belong to the old metric definition and must never be relabelled.
	for _, name := range dashboardResultCacheFiles {
		_ = os.Remove(dashboardPath(dir, name))
	}
	if includePending {
		_ = os.Remove(dashboardPath(dir, "dashboard-pending.json"))
	}
}

func dashboardConfigDigest(cfg dashboard.Config) (string, error) {
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func saveLocalDashboard(dir string, old, next dashboard.Config) error {
	if err := dashboard.Validate(next); err != nil {
		return err
	}
	if next.AppID != old.AppID || next.Revision != old.Revision {
		return fmt.Errorf("App ID or revision mismatch; reload current configuration before editing")
	}
	next.Revision = old.Revision + 1
	next.UpdatedAt = time.Now().UTC()
	if err := writeDashboardJSON(dashboardPath(dir, fmt.Sprintf("dashboard-history/%d.json", old.Revision)), old); err != nil {
		return err
	}
	if err := writeDashboardJSON(dashboardPath(dir, dashboardConfigName), next); err != nil {
		return err
	}
	wf, _ := loadDashboardWorkflow(dir)
	nextWf := dashboard.DetermineInitialWorkflow(next)
	nextWf.WorkflowRevision = next.Revision
	if wf.State == dashboard.WorkflowStateBlocked {
		nextWf.State = dashboard.WorkflowStateBlocked
		nextWf.BlockReason = wf.BlockReason
	}
	_ = saveDashboardWorkflow(dir, nextWf)
	removeDashboardResultCaches(dir, true)
	return nil
}

func proposeLocalDashboard(dir string, next dashboard.Config) (*pendingDashboardChange, error) {
	dashboardMu.Lock()
	defer dashboardMu.Unlock()
	old, err := loadLocalDashboard(dir)
	if err != nil {
		return nil, err
	}
	if err = dashboard.Validate(next); err != nil {
		return nil, err
	}
	if next.AppID != old.AppID || next.Revision != old.Revision {
		return nil, fmt.Errorf("App ID or revision mismatch; reload before applying")
	}
	changes := dashboard.DeletionDiff(old, next)
	if len(changes) == 0 {
		return nil, saveLocalDashboard(dir, old, next)
	}
	digest, err := dashboardConfigDigest(next)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(changes))
	for _, change := range changes {
		ids = append(ids, change.ID)
	}
	sort.Strings(ids)
	pending := &pendingDashboardChange{Digest: digest, BaseRevision: old.Revision, ConfirmationText: "Confirm remove or replace " + strings.Join(ids, ", "), Changes: changes, Config: next}
	return pending, writeDashboardJSON(dashboardPath(dir, "dashboard-pending.json"), pending)
}

func confirmLocalDashboard(dir, digest, confirmation string) error {
	dashboardMu.Lock()
	defer dashboardMu.Unlock()
	var pending pendingDashboardChange
	if err := readDashboardJSON(dashboardPath(dir, "dashboard-pending.json"), &pending); err != nil {
		return err
	}
	configDigest, err := dashboardConfigDigest(pending.Config)
	if err != nil {
		return err
	}
	if digest != pending.Digest || configDigest != digest || confirmation != pending.ConfirmationText {
		return fmt.Errorf("confirmation text does not match the pending removal list")
	}
	old, err := loadLocalDashboard(dir)
	if err != nil {
		return err
	}
	if old.Revision != pending.BaseRevision {
		return fmt.Errorf("configuration changed; re-check the pending removal list")
	}
	// This receipt authorizes only the listed changes, never unrelated source deletion.
	if err = writeDashboardJSON(dashboardPath(dir, "dashboard-deletion-approval.json"), map[string]any{"digest": digest, "changes": pending.Changes, "confirmed_at": time.Now().UTC(), "base_revision": old.Revision}); err != nil {
		return err
	}
	return saveLocalDashboard(dir, old, pending.Config)
}

func dashboardPrompts(dir, appID string, cfg *dashboard.Config, realCount int) map[string]string {
	context := fmt.Sprintf("Project directory: %s\nApp ID: %s\nConfig: %s\n", dir, appID, dashboardPath(dir, dashboardConfigName))
	if cfg != nil {
		context += fmt.Sprintf("Metric revision: %d; Timezone: %s; Identity: %s.\n", cfg.Revision, cfg.Timezone, cfg.Identity)
	}
	adjust := context + `Please set up or adjust the Loopie local analytics dashboard for this project. If not configured yet, run ` + "`loopie dashboard init --json`" + ` here first. Read the app's local semantic JSON, page Markdown, and event contract, and run ` + "`loopie dashboard capabilities --json`" + ` to verify SDK capabilities. Refine the product profile, core action, Aha candidate, metrics, and interpretation rules based on my notes. Only ask clarifying questions when ambiguity would change metric calculation.
When additional frontend measurement is needed, add custom tracking only on explicit success branches; reuse the singleton SDK, never substitute button clicks for business success, ensure failures never break app logic, and do not re-initialize the SDK. Verify success, failure, and re-render paths before marking instrumentation as installed or verified. Keep the existing assets manifest updated.
Edit a copy of the config and apply it via ` + "`loopie dashboard apply --file <config-copy> --json`" + `, preserving the current revision and app_id. Never overwrite dashboard.json directly to bypass validation. You may adjust thresholds, direction, rating explanations, and threshold source; 45/35/25 are provisional user examples, not industry benchmarks. Changing rating rules alone requires no instrumentation changes. Clarify whether historical data can be recomputed and when new events take effect.
Before removing, disabling, or replacing any existing instrumentation, submit the full impact list and wait for the user to manually type the confirmation in the local dashboard. Never type confirmation or call the confirm endpoint on the user's behalf, and never bypass approval by overwriting or renaming. Only execute changes listed in the approval receipt, and preserve historical events.
v1.0 supports frontend collection only—do not install backend SDKs, and do not infer company stage or PMF from DAU tiers. Do not query the backend when no data exists yet; when done, share the dashboard URL and any remaining items.
My notes:`
	review := context + fmt.Sprintf("Current local cache covers %d real event(s); verify cache timestamp, completeness, and evaluation window first.\n", realCount) + `Please read the available real Loopie data for this project and check sample size, cohort maturity, coverage, and identity mode. Tailor your focus to the evidence: at small scale prioritize recruitment, user observation, activation, and early validation; at larger scale deepen segmentation, feedback, and satisfaction—without labeling stage solely by visitor count. Propose a few concrete actions with re-test criteria, and only set experiment targets when a baseline exists.
Evaluate whether each metric's rating thresholds fit the current goals and explain why; never lower thresholds just to make scores look better. Apply config changes with ` + "`dashboard apply`" + `; you may add frontend instrumentation if needed, while any removal requires manual user confirmation.`
	backend := context + `Unavailable: Loopie v1.0 does not instrument user backend services yet. For future planning only—do not execute now.
Once authorized and supported in future releases, identify metrics that require server-side ground truth (charges, refunds, fulfillment). Instrument authoritative state transitions, link users and orders, handle retries and deduplication, and add them to the dashboard after verification. Explain business definitions, numerators/denominators, and limitations; never treat frontend clicks or confirmation pages as proof of payment or fulfillment. Removing existing instrumentation still requires manual user confirmation.`
	redesign := context + `Please redesign the local analytics dashboard for this app. First run ` + "`loopie dashboard context --json`" + ` to read the product profile, metric definitions, interpretation rules, real results, daily series, data state, SDK capabilities, and existing pages. Use ` + "`loopie dashboard view --json`" + ` to inspect the presentation config; if keeping the base template, edit a copy and apply via ` + "`loopie dashboard view --file <copy> --json`" + ` (card fields: id/hidden/pinned/chart/display_days; chart: line/area/bar/channels/table; display_days: 1/7/30).
You are free to customize visuals, layout, theme, charts, framework, and interactions—the base template is not a constraint. Place static build output under ` + "`.loopie/dashboard-pages/<page-id>/`" + ` using relative asset paths (e.g. Vite ` + "`base: './'`" + `) and register it with ` + "`loopie dashboard page --id <page-id> --title <title> --entry index.html --json`" + `. For server-rendered or other dynamic services, start a local server and register it with ` + "`--url http://127.0.0.1:<port>/`" + `, setting the server asset base to the output page URL so assets proxy cleanly through the same origin. Use ` + "`dashboard page --json`" + ` to get entry details and share the direct URL and any run instructions with the user.
Pages read cached data from same-origin GET /api/local-dashboard?app_id=` + url.QueryEscape(appID) + ` (without querying cloud) and refresh via POST /api/local-dashboard/refresh with JSON {"app_id":"` + appID + `","days":7|30|90}. Credentials stay in the CLI and must never be embedded in pages. Include a link back to the base template.
Preserve statistical integrity and traceable definitions: never zero-fill or mock missing, uncollected, incomplete, or immature data. Summary card periods are independent of the trend window, and rate changes must be labeled in percentage points. To change calculation logic, update the metric definition via ` + "`dashboard apply`" + ` and recompute; if a new metric type exceeds the current evaluator, extend the data layer instead of editing display copy. Removing instrumentation still requires manual user confirmation.
My page requirements:`
	return map[string]string{"adjust": adjust, "review": review, "backend": backend, "redesign": redesign}
}

func init() {
	var project, file string
	localCmd := &cobra.Command{Use: "dashboard", Short: "Local semantic metrics, interpretation rules and project dashboard"}
	localCmd.PersistentFlags().StringVar(&project, "project", "", "Explicit local project directory")
	resolve := func() (string, error) {
		dir := project
		if dir == "" {
			dir, _ = os.Getwd()
			dir = resolveProjectDirectory(dir)
		}
		return filepath.Abs(dir)
	}
	localCmd.AddCommand(&cobra.Command{Use: "init", Short: "Prepare local dashboard and Agent instrumentation workflow without querying backend", RunE: func(cmd *cobra.Command, args []string) error {
		dir, err := resolve()
		if err != nil {
			return err
		}
		cfg, err := initLocalDashboard(dir)
		if err != nil {
			return err
		}
		notifyManualServer(dir)
		wf, _ := loadDashboardWorkflow(dir)
		initResp := map[string]any{"ok": true, "app_id": cfg.AppID, "config_file": dashboardPath(dir, dashboardConfigName), "config": cfg, "workflow": wf, "workflow_status": wf.State, "next_action": wf.NextAction, "sdk_capabilities": dashboard.Capabilities(), "url": localManualBaseURL() + "/dashboard?app_id=" + url.QueryEscape(cfg.AppID), "agent_prompt": dashboardPrompts(dir, cfg.AppID, &cfg, 0)["adjust"]}
		if semSummary := buildDashboardSemanticSummary(dir, cfg.AppID); semSummary != nil {
			initResp["semantic_summary"] = semSummary
		}
		return output.PrintJSON(initResp)
	}})
	localCmd.AddCommand(&cobra.Command{Use: "status", Short: "Display current dashboard configuration and workflow lifecycle state", RunE: func(cmd *cobra.Command, args []string) error {
		dir, cfg, err := loadDashboardCommandTarget(resolve)
		if err != nil {
			return err
		}
		wf, werr := loadDashboardWorkflow(dir)
		if werr != nil {
			wf = dashboard.DetermineInitialWorkflow(cfg)
			_ = saveDashboardWorkflow(dir, wf)
		}
		statusResp := map[string]any{"app_id": cfg.AppID, "revision": cfg.Revision, "workflow": wf, "instrumentation": cfg.Instrumentation}
		if semSummary := buildDashboardSemanticSummary(dir, cfg.AppID); semSummary != nil {
			statusResp["semantic_summary"] = semSummary
		}
		return output.PrintJSON(statusResp)
	}})
	apply := &cobra.Command{Use: "apply", Short: "Validate and apply a config revision; removals require human confirmation in the dashboard", RunE: func(cmd *cobra.Command, args []string) error {
		dir, err := resolve()
		if err != nil {
			return err
		}
		targetFile := file
		if targetFile == "" {
			targetFile = dashboardPath(dir, dashboardConfigName)
		}
		var next dashboard.Config
		if err = readDashboardJSON(targetFile, &next); err != nil {
			return err
		}
		pending, err := proposeLocalDashboard(dir, next)
		if err != nil {
			return err
		}
		notifyManualServer(dir)
		return output.PrintJSON(map[string]any{"ok": pending == nil, "confirmation_required": pending != nil, "pending_change": pending, "config_file": dashboardPath(dir, dashboardConfigName)})
	}}
	apply.Flags().StringVar(&file, "file", "", "Edited configuration JSON (retain current revision)")
	localCmd.AddCommand(apply)
	localCmd.AddCommand(&cobra.Command{Use: "show", Short: "Read local dashboard without contacting backend", RunE: func(cmd *cobra.Command, args []string) error {
		dir, cfg, err := loadDashboardCommandTarget(resolve)
		if err != nil {
			return err
		}
		return output.PrintJSON(struct {
			dashboard.Config
			SemanticSummary *dashboardSemanticSummary `json:"semantic_summary,omitempty"`
		}{
			Config:          cfg,
			SemanticSummary: buildDashboardSemanticSummary(dir, cfg.AppID),
		})
	}})
	localCmd.AddCommand(&cobra.Command{Use: "capabilities", Short: "Show bundled frontend SDK measurement capabilities", RunE: func(cmd *cobra.Command, args []string) error { return output.PrintJSON(dashboard.Capabilities()) }})
	addDashboardPresentationCommands(localCmd, resolve)
	RootCmd.AddCommand(localCmd)
}
