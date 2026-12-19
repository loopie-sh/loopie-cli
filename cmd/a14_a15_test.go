package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/exitcode"
)

func TestA14_ContextBundleExportIdempotentAndInvalidDoesNotOverwrite(t *testing.T) {
	appID := "app_a14_bundle_cli"
	tmpDir, cleanup := setupV4TestWorkspace(t, appID)
	defer cleanup()
	defer func() {
		contextExportContextVersion = ""
		contextExportArchive = true
		contextExportInputFile = ""
	}()

	// 1. Generate v3 evidence & apply valid v4 semantic doc
	if _, err := captureJSON(t, func() error {
		return runContextGenerate(contextGenCmd, nil)
	}); err != nil {
		t.Fatalf("context generate failed: %v", err)
	}
	evPath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".evidence.json")
	idxV3, isV3, err := loadEvidenceIndexV3(evPath)
	if err != nil || !isV3 || idxV3 == nil {
		t.Fatalf("load evidence v3 failed: isV3=%v err=%v", isV3, err)
	}
	docV4 := buildValidV4Doc(appID, idxV3)
	inPath := filepath.Join(tmpDir, "v4-input.json")
	rawV4, _ := json.MarshalIndent(docV4, "", "  ")
	if err := os.WriteFile(inPath, rawV4, 0644); err != nil {
		t.Fatal(err)
	}
	contextApplyFile = inPath
	if _, err := captureJSON(t, func() error {
		return runContextApply(contextApplyCmd, nil)
	}); err != nil {
		t.Fatalf("context apply v4 failed: %v", err)
	}

	// 2. Export single-file bundle + local archive
	bundleOut := filepath.Join(tmpDir, "deploy", "semantic-bundle.json")
	contextExportSource = "bundle"
	contextExportOutput = bundleOut
	contextExportArchive = true
	contextExportInputFile = ""
	res1, err := captureJSON(t, func() error {
		return runContextExport(contextExportCmd, nil)
	})
	if err != nil {
		t.Fatalf("context export --source bundle failed: %v", err)
	}
	if res1["ok"] != true || res1["idempotent"] != false {
		t.Fatalf("unexpected first bundle export response: %+v", res1)
	}
	hash1, _ := res1["content_hash"].(string)
	ver1, _ := res1["context_version"].(string)
	if hash1 == "" || ver1 == "" {
		t.Fatalf("expected non-empty content_hash & context_version, got %+v", res1)
	}

	validBundleBytes, err := os.ReadFile(bundleOut)
	if err != nil {
		t.Fatalf("expected exported bundle at %s: %v", bundleOut, err)
	}

	// 3. Re-run -> idempotent
	res2, err := captureJSON(t, func() error {
		return runContextExport(contextExportCmd, nil)
	})
	if err != nil {
		t.Fatalf("second context export --source bundle failed: %v", err)
	}
	if res2["idempotent"] != true || res2["content_hash"] != hash1 || res2["context_version"] != ver1 {
		t.Fatalf("expected idempotent re-run with same hash/version, got %+v", res2)
	}

	// 4. Inject invalid contract via --input -> must abort with exit code 2 and NOT overwrite existing valid file
	invalidContractPath := filepath.Join(tmpDir, "invalid-bundle.json")
	invalidBundle := contextgen.SemanticBundle{
		Schema: contextgen.SemanticBundleSchema,
		AppID:  appID,
		Routes: []contextgen.BundleRoute{{RouteTemplate: "/"}},
		Bindings: []contextgen.BundleBinding{
			{SemanticEventID: "dup_id", Kind: "control_action", RouteTemplate: "/", Anchors: contextgen.BundleAnchors{Role: "button"}},
			{SemanticEventID: "dup_id", Kind: "control_action", RouteTemplate: "/", Anchors: contextgen.BundleAnchors{Role: "button"}},
		},
	}
	rawInvalid, _ := json.MarshalIndent(invalidBundle, "", "  ")
	if err := os.WriteFile(invalidContractPath, rawInvalid, 0644); err != nil {
		t.Fatal(err)
	}
	contextExportInputFile = invalidContractPath
	_, err = captureJSON(t, func() error {
		return runContextExport(contextExportCmd, nil)
	})
	if err == nil {
		t.Fatalf("expected invalid bundle contract to fail")
	}
	var cliErr *exitcode.AppError
	if !errors.As(err, &cliErr) || cliErr.ExitCode != exitcode.ExitInvalidArgs || cliErr.Code != "INVALID_BUNDLE_CONTRACT" {
		t.Fatalf("expected INVALID_BUNDLE_CONTRACT exit 2, got %T: %v", err, err)
	}
	afterBytes, err := os.ReadFile(bundleOut)
	if err != nil || string(afterBytes) != string(validBundleBytes) {
		t.Fatalf("existing valid bundle file must NOT be overwritten when invalid contract fails")
	}
}

func writeLegacyV3SemanticFixture(t *testing.T, dir, appID string, empty bool) string {
	t.Helper()
	sem := &agentproto.AgentSemanticInput{
		SchemaVersion: agentproto.SchemaVersionV3,
		AppID:         appID,
		GeneratedBy:   "agent:legacy-v3-fixture",
	}
	if !empty {
		sem.ProductProfile = agentproto.ProductProfile{
			AppType:        "saas",
			TargetAudience: "Product managers and operations teams",
			CoreValueProp:  "Preserve historical behavior analytics via legacy semantic files",
			AhaMoment:      "First time comparing click conversions across old and new versions on the dashboard",
		}
		sem.Pages = []agentproto.SemanticPage{
			{
				Key:         "home",
				Name:        "Home",
				Paths:       []string{"/"},
				UserNeed:    "View core conversion entrypoints from the legacy release",
				Description: "Legacy home page containing the primary submit button and overview area.",
			},
		}
		sem.Controls = []agentproto.SemanticControl{
			{
				EvidenceID: "evi:control:home:btn_submit",
				PageKey:    "home",
				Title:      "Submit Order",
				Purpose:    "Trigger the legacy checkout flow and navigate to the result page",
				Kind:       "button",
			},
		}
	}
	saved, err := agentproto.SaveSemanticOutput(dir, appID, sem)
	if err != nil {
		t.Fatalf("save legacy v3 fixture: %v", err)
	}
	return saved
}

func TestA15_LegacyV3DefaultAllowedAndExplicitDisableReturnsExit2(t *testing.T) {
	appID := "app_a15_legacy_v3"
	tmpDir, cleanup := setupV4TestWorkspace(t, appID)
	defer cleanup()

	// Seed legacy v3 semantic file
	legacyPath := writeLegacyV3SemanticFixture(t, tmpDir, appID, false)

	// 1. Default --allow-legacy-v3 is true -> verify flag default is true
	if !contextApplyAllowLegacyV3 {
		t.Fatalf("expected --allow-legacy-v3 to default to true permanently")
	}

	// 2. Explicit --allow-legacy-v3=false -> must reject with exit code 2 (LEGACY_SCHEMA_MIGRATION_REQUIRED)
	contextApplyFile = legacyPath
	contextApplyAllowLegacyV3 = false
	_, err := captureJSON(t, func() error {
		return runContextApply(contextApplyCmd, nil)
	})
	if err == nil {
		t.Fatalf("expected legacy v3 apply to fail when --allow-legacy-v3=false")
	}
	var cliErr *exitcode.AppError
	if !errors.As(err, &cliErr) || cliErr.ExitCode != exitcode.ExitInvalidArgs || cliErr.Code != "LEGACY_SCHEMA_MIGRATION_REQUIRED" {
		t.Fatalf("expected LEGACY_SCHEMA_MIGRATION_REQUIRED exit 2, got %T: %v", err, err)
	}

	// 3. context status on legacy v3 -> succeeds (exit 0), surfaces legacy_degraded & upgrade_hint, never fakes conservation_ledger/balanced
	contextApplyAllowLegacyV3 = true
	statusRes, err := captureJSON(t, func() error {
		return runContextStatus(contextStatusCmd, nil)
	})
	if err != nil {
		t.Fatalf("context status on legacy v3 failed: %v", err)
	}
	if statusRes["legacy_v3_detected"] != true || statusRes["legacy_degraded"] != true {
		t.Fatalf("expected legacy_v3_detected=true & legacy_degraded=true in status, got %+v", statusRes)
	}
	if _, hasLedger := statusRes["conservation_ledger"]; hasLedger {
		t.Fatalf("must NOT fabricate conservation_ledger for legacy v3 file")
	}
	if _, hasBalanced := statusRes["balanced"]; hasBalanced {
		t.Fatalf("must NOT fabricate balanced for legacy v3 file")
	}
	if hint, _ := statusRes["upgrade_hint"].(string); hint == "" {
		t.Fatalf("expected gentle upgrade_hint in legacy status")
	}

	// 4. context export --source semantic on legacy v3 -> succeeds (exit 0) with legacy_degraded metadata
	contextExportSource = "semantic"
	contextExportFormat = "json"
	contextExportOutput = ""
	expRes, err := captureJSON(t, func() error {
		return runContextExport(contextExportCmd, nil)
	})
	if err != nil {
		t.Fatalf("context export --source semantic on legacy v3 failed: %v", err)
	}
	if expRes["legacy_degraded"] != true || expRes["degradation_mode"] != "partial" {
		t.Fatalf("expected partial legacy degradation on semantic export, got %+v", expRes)
	}
}

func TestA15_LegacyV3DashboardPartialAndInfeasibleDegradation(t *testing.T) {
	// Scenario 1: Partial available legacy v3 -> dashboard runs, surfaces available dims + upgrade_hint, omits missing v4 dims (never 0)
	dirPartial := t.TempDir()
	appPartial := "app_a15_partial"
	if err := config.SaveLocalConfig(&config.LocalConfig{
		AppID:    appPartial,
		AppName:  "Legacy Partial App",
		Industry: "saas",
	}, dirPartial); err != nil {
		t.Fatal(err)
	}
	writeLegacyV3SemanticFixture(t, dirPartial, appPartial, false)

	cfg, err := initLocalDashboard(dirPartial)
	if err != nil {
		t.Fatalf("initLocalDashboard on legacy v3 failed: %v", err)
	}
	if cfg.Product.CoreValue != "Preserve historical behavior analytics via legacy semantic files" {
		t.Fatalf("expected dashboard to consume legacy v3 product profile, got %q", cfg.Product.CoreValue)
	}

	view := localDashboardView(appPartial, dirPartial)
	if view.SemanticSummary == nil {
		t.Fatalf("expected SemanticSummary on legacy v3 dashboard")
	}
	ss := view.SemanticSummary
	if !ss.LegacyV3Detected || !ss.LegacyDegraded || ss.DegradationMode != "partial" || ss.AnalysisFeasible == nil || !*ss.AnalysisFeasible {
		t.Fatalf("expected partial legacy degradation in SemanticSummary, got %+v", ss)
	}
	if ss.ConservationLedger != nil || ss.ThreeEvidence != nil || ss.Degas != nil || ss.Balanced != nil {
		t.Fatalf("missing v4 fields MUST stay nil (never silently filled with 0): %+v", ss)
	}
	if len(ss.UnavailableDimensions) == 0 || ss.UpgradeHint == "" {
		t.Fatalf("expected unavailable_dimensions & upgrade_hint, got %+v", ss)
	}

	// Evaluating a v4-required dimension on legacy summary -> graceful structured infeasible verdict (no crash, no fake 0)
	feas := EvaluateSemanticAnalysisFeasibility(ss, []string{"conservation_ledger", "three_evidence_summary", "degas_summary"})
	if feas.Feasible || !feas.LegacyDegraded || feas.DegradationMode != "infeasible" || len(feas.MissingFields) != 3 || feas.InfeasibleReason == "" {
		t.Fatalf("expected structured infeasible verdict for v4-required dims on legacy file, got %+v", feas)
	}

	// Scenario 2: Empty/stripped legacy v3 -> completely infeasible degradation without crashing
	dirEmpty := t.TempDir()
	appEmpty := "app_a15_empty"
	if err := config.SaveLocalConfig(&config.LocalConfig{
		AppID:   appEmpty,
		AppName: "Legacy Empty App",
	}, dirEmpty); err != nil {
		t.Fatal(err)
	}
	writeLegacyV3SemanticFixture(t, dirEmpty, appEmpty, true)
	emptySummary := buildDashboardSemanticSummary(dirEmpty, appEmpty)
	if emptySummary == nil || !emptySummary.LegacyDegraded || emptySummary.DegradationMode != "infeasible" || emptySummary.AnalysisFeasible == nil || *emptySummary.AnalysisFeasible {
		t.Fatalf("expected infeasible degradation on empty legacy v3, got %+v", emptySummary)
	}
	if emptySummary.InfeasibleReason == "" {
		t.Fatalf("expected non-empty infeasible_reason on empty legacy v3")
	}

	// Scenario 3: `context read --queue runtime_verify` on legacy v3 workspace -> graceful exit 0 degradation (not crash, not fake 0 items)
	tmpDir, cleanup := setupV4TestWorkspace(t, "app_a15_queue")
	defer cleanup()
	writeLegacyV3SemanticFixture(t, tmpDir, "app_a15_queue", false)
	// Also write a legacy v2 evidence file (not v3 EvidenceIndexV3)
	legacyEvPath := filepath.Join(tmpDir, ".loopie", "contexts", "app_a15_queue.evidence.json")
	legacyEv, _ := json.Marshal(evidence.EvidenceIndex{SchemaVersion: "2.0.0", AppID: "app_a15_queue"})
	if err := os.WriteFile(legacyEvPath, legacyEv, 0644); err != nil {
		t.Fatal(err)
	}

	contextReadQueue = "runtime_verify"
	qRes, err := captureJSON(t, func() error {
		return runContextRead(contextReadCmd, nil)
	})
	if err != nil {
		t.Fatalf("context read --queue runtime_verify on legacy v3 should degrade gracefully (exit 0), got err: %v", err)
	}
	if qRes["ok"] != true || qRes["legacy_degraded"] != true || qRes["analysis_feasible"] != false || qRes["degradation_mode"] != "infeasible" {
		t.Fatalf("unexpected graceful degradation payload for runtime_verify on legacy v3: %+v", qRes)
	}
	if _, hasTotal := qRes["total"]; hasTotal {
		t.Fatalf("must NOT fabricate total=0 for unavailable runtime_verify_queue on legacy v3: %+v", qRes)
	}
}
