package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/evidence"
)

func TestInitLocalDashboardPrefersSemanticOutput(t *testing.T) {
	dir := t.TempDir()
	appID := "app_dash_consumer_test"
	appName := "Consumer Test App"

	// 1. Setup local config
	if err := config.SaveLocalConfig(&config.LocalConfig{
		AppID:    appID,
		AppName:  appName,
		Industry: "productivity",
	}, dir); err != nil {
		t.Fatal(err)
	}

	// 2. Setup mock .semantic.json
	semInput := &agentproto.AgentSemanticInput{
		SchemaVersion: agentproto.SchemaVersion,
		AppID:         appID,
		GeneratedBy:   "agent:expert-analytics-v2",
		ProductProfile: agentproto.ProductProfile{
			AppType:        "developer_tools",
			TargetAudience: "Full-stack engineers and DevOps",
			CoreValueProp:  "One-click CI/CD orchestration and metrics diagnostics",
			AhaMoment:      "First successful pipeline run with real-time confirmation",
		},
		CoreTasks: []agentproto.CoreTaskItem{
			{
				TaskID:      "task_pipeline_run",
				Name:        "Trigger automated pipeline build",
				Description: "User clicks Run to trigger backend pipeline execution",
			},
		},
		ControlSemantics: []agentproto.ControlSemanticItem{
			{
				EvidenceID:       "evi:control:root:src/pages/index.tsx:10:btn_run",
				EvidenceHash:     "hash123",
				ActionRole:       string(agentproto.ActionRoleActionTrigger),
				BusinessBoundary: "runtime_required",
				ConversionRole:   string(agentproto.ConversionRoleOECCandidate),
			},
		},
	}

	if _, err := agentproto.SaveSemanticOutput(dir, appID, semInput); err != nil {
		t.Fatalf("failed to save mock semantic output: %v", err)
	}

	// 3. Call initLocalDashboard
	cfg, err := initLocalDashboard(dir)
	if err != nil {
		t.Fatalf("initLocalDashboard failed: %v", err)
	}

	// 4. Verify product profile consumed from .semantic.json
	if cfg.Product.Type != "developer_tools" {
		t.Errorf("expected product type 'developer_tools' from semantic profile, got %q", cfg.Product.Type)
	}
	if cfg.Product.Audience != "Full-stack engineers and DevOps" {
		t.Errorf("expected audience from semantic profile, got %q", cfg.Product.Audience)
	}
	if cfg.Product.CoreValue != "One-click CI/CD orchestration and metrics diagnostics" {
		t.Errorf("expected core value from semantic profile, got %q", cfg.Product.CoreValue)
	}
	if cfg.Product.Aha != "First successful pipeline run with real-time confirmation" {
		t.Errorf("expected aha moment from semantic profile, got %q", cfg.Product.Aha)
	}

	// 5. Verify instrumentation bound from ControlSemantics
	foundBinding := false
	for _, inst := range cfg.Instrumentation {
		if inst.SourceLocation == "evi:control:root:src/pages/index.tsx:10:btn_run" {
			foundBinding = true
			break
		}
	}
	if !foundBinding {
		t.Errorf("expected instrumentation to bind evidence ID from control semantics")
	}
}

func TestInitLocalDashboardFallsBackGracefullyWithoutSemanticOutput(t *testing.T) {
	dir := t.TempDir()
	appID := "app_dash_fallback_test"
	appName := "Fallback Test App"

	// 1. Setup minimal project and local config without .semantic.json
	srcDir := filepath.Join(dir, "src", "pages")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "index.tsx"), []byte(`
export default function Home() {
  return <button>Click</button>;
}
`), 0644); err != nil {
		t.Fatal(err)
	}

	if err := config.SaveLocalConfig(&config.LocalConfig{
		AppID:       appID,
		AppName:     appName,
		Description: "Fallback description",
		Industry:    "utilities",
	}, dir); err != nil {
		t.Fatal(err)
	}

	// 2. Call initLocalDashboard (should fall back to a minimal generic product)
	cfg, err := initLocalDashboard(dir)
	if err != nil {
		t.Fatalf("initLocalDashboard fallback failed: %v", err)
	}

	// 3. Verify minimal generic Product without fabricated legacy hints
	if cfg.Product.Type != "utilities" {
		t.Errorf("expected fallback product type = utilities, got %q", cfg.Product.Type)
	}
	if cfg.Product.Summary != "Fallback description" {
		t.Errorf("expected fallback summary from local description, got %q", cfg.Product.Summary)
	}
	if cfg.Product.CoreValue != "Fallback description" {
		t.Errorf("expected fallback core value from local description, got %q", cfg.Product.CoreValue)
	}
	if strings.Contains(cfg.Product.Aha, "legacy_hint") || strings.Contains(cfg.Product.CoreValue, "legacy_hint") {
		t.Errorf("fallback product must not fabricate legacy_hint hints: %+v", cfg.Product)
	}
	rawCfg, _ := json.Marshal(cfg)
	for _, forbidden := range []string{"handleAddToCart", "cart_add_succeeded", "Shoppers", "add it to cart", "mobile-actions", "ecommerce"} {
		if strings.Contains(string(rawCfg), forbidden) {
			t.Errorf("fallback dashboard config must not contain hardcoded ecommerce string %q: %s", forbidden, string(rawCfg))
		}
	}
}

func TestInitLocalDashboardFallbackDoesNotGuessEcommerce(t *testing.T) {
	dir := t.TempDir()
	appID := "app_dash_no_ecommerce_guess"
	if err := config.SaveLocalConfig(&config.LocalConfig{
		AppID:    appID,
		AppName:  "Retail App",
		Industry: "retail",
	}, dir); err != nil {
		t.Fatal(err)
	}
	contextsDir := filepath.Join(dir, ".loopie", "contexts")
	if err := os.MkdirAll(contextsDir, 0755); err != nil {
		t.Fatal(err)
	}
	dictionary := contextgen.UIDictionary{
		AppID: appID,
		Routes: map[string]contextgen.RouteDict{
			"/products/widget": {
				RoutePath: "/products/widget",
				ControlsByID: map[string]contextgen.ControlItem{
					"btn_add": {ID: "btn_add", Tag: "button", Handler: "handleAddToCart", SourceLoc: "src/actions/mobile-actions.ts:12"},
				},
			},
			"/cart":     {RoutePath: "/cart"},
			"/checkout": {RoutePath: "/checkout"},
		},
	}
	raw, _ := json.Marshal(dictionary)
	if err := os.WriteFile(filepath.Join(contextsDir, appID+".json"), raw, 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := initLocalDashboard(dir)
	if err != nil {
		t.Fatalf("initLocalDashboard fallback failed: %v", err)
	}
	if cfg.Product.Type == "ecommerce" {
		t.Fatalf("fallback guessed ecommerce product type from routes: %+v", cfg.Product)
	}
	if cfg.Product.Type != "retail" {
		t.Errorf("expected product type from local config, got %q", cfg.Product.Type)
	}
	if strings.Contains(cfg.Product.Audience, "Shoppers") || strings.Contains(cfg.Product.CoreValue, "add it to cart") {
		t.Errorf("fallback fabricated ecommerce copy: %+v", cfg.Product)
	}
	for _, inst := range cfg.Instrumentation {
		if strings.Contains(inst.SourceLocation, "mobile-actions") {
			t.Errorf("fallback bound handleAddToCart handler: %+v", inst)
		}
	}
	rawCfg, _ := json.Marshal(cfg)
	for _, forbidden := range []string{"handleAddToCart", "cart_add_succeeded", "Shoppers", "add it to cart", "mobile-actions"} {
		if strings.Contains(string(rawCfg), forbidden) {
			t.Errorf("fallback dashboard config must not contain hardcoded ecommerce string %q: %s", forbidden, string(rawCfg))
		}
	}
}

func TestInitLocalDashboardConsumesV4SemanticAndDegasD2(t *testing.T) {
	dir := t.TempDir()
	appID := "app_dash_v4_consumer"
	appName := "V4 Dashboard App"

	if err := config.SaveLocalConfig(&config.LocalConfig{
		AppID:    appID,
		AppName:  appName,
		Industry: "developer_tools",
	}, dir); err != nil {
		t.Fatal(err)
	}

	contextsDir := filepath.Join(dir, ".loopie", "contexts")
	if err := os.MkdirAll(contextsDir, 0755); err != nil {
		t.Fatal(err)
	}

	docV4 := &agentproto.SemanticV4Document{
		VersionContentLock: evidence.NewVersionContentLock(agentproto.SchemaVersionV4, "abc123treehash"),
		AppID:              appID,
		GeneratedBy:        "agent:v4-dashboard-test",
		GeneratedAt:        "2026-12-07T00:00:00Z",
		ConservationLedger: evidence.ConservationLedger{
			Participating: 3,
			Expected:      2,
			Processed:     2,
			SilentSkipped: 0,
			DisplayOnly:   1,
		},
		ProductProfile: agentproto.ProductProfile{
			AppType:        "developer_tools",
			TargetAudience: "Frontend and platform engineering teams",
			CoreValueProp:  "Release console with real-time build log tracking",
			AhaMoment:      "First release completed in the console with confirmed build logs",
		},
		Pages: []agentproto.SemanticPage{
			{
				Key:         "home",
				Name:        "Release Console",
				Paths:       []string{"/"},
				UserNeed:    "Trigger builds and follow live deployment logs",
				Description: "Engineers trigger release builds, monitor progress, and filter live logs on this page.",
			},
		},
		Controls: []agentproto.SemanticV4Control{
			{
				SemanticControl: agentproto.SemanticControl{
					EvidenceID: "ctrl:bubble_wrapper",
					PageKey:    "home",
					Title:      "Top Toolbar",
					Purpose:    "Bubbling layout container wrapping multiple action buttons",
					Kind:       "div",
				},
				ThreeEvidence: evidence.StaticThreeEvidence{
					ClickBinding:       evidence.EvidenceStateConfirmed,
					InteractiveRole:    evidence.EvidenceStateAbsent,
					KeyboardFocusable:  evidence.EvidenceStateAbsent,
					BubblingContainer:  true,
					StaticStatus:       evidence.StaticStatusDisplayOnly,
					NeedsRuntimeVerify: false,
				},
				Locator: evidence.PenetrationLocator{LocatorType: evidence.LocatorTypeRoleName},
			},
			{
				SemanticControl: agentproto.SemanticControl{
					EvidenceID: "ctrl:btn_publish_v4",
					PageKey:    "home",
					Title:      `Trigger "PublishButton" release`,
					Purpose:    "Start a production build for the current branch and update pipeline status",
					Kind:       "button",
				},
				ThreeEvidence: evidence.StaticThreeEvidence{
					ClickBinding:       evidence.EvidenceStateConfirmed,
					InteractiveRole:    evidence.EvidenceStateConfirmed,
					KeyboardFocusable:  evidence.EvidenceStateConfirmed,
					BubblingContainer:  false,
					StaticStatus:       evidence.StaticStatusConfirmedInteractive,
					NeedsRuntimeVerify: false,
				},
				Locator: evidence.PenetrationLocator{LocatorType: evidence.LocatorTypeRoleName},
			},
			{
				SemanticControl: agentproto.SemanticControl{
					EvidenceID: "ctrl:link_logs_v4",
					PageKey:    "home",
					Title:      "View Logs",
					Purpose:    "Navigate to the live build log view for the active job",
					Kind:       "a",
				},
				ThreeEvidence: evidence.StaticThreeEvidence{
					ClickBinding:       evidence.EvidenceStateUnknown,
					InteractiveRole:    evidence.EvidenceStateConfirmed,
					KeyboardFocusable:  evidence.EvidenceStateConfirmed,
					BubblingContainer:  false,
					StaticStatus:       evidence.StaticStatusUnknown,
					NeedsRuntimeVerify: true,
				},
				Locator: evidence.PenetrationLocator{LocatorType: evidence.LocatorTypeRoleName},
			},
		},
	}

	raw, _ := json.MarshalIndent(docV4, "", "  ")
	if err := os.WriteFile(filepath.Join(contextsDir, appID+".semantic.json"), raw, 0644); err != nil {
		t.Fatal(err)
	}

	// 1. dashboard init consumes v4 product profile and skips bubbling_container / display_only
	cfg, err := initLocalDashboard(dir)
	if err != nil {
		t.Fatalf("initLocalDashboard v4 failed: %v", err)
	}
	if cfg.Product.CoreValue != "Release console with real-time build log tracking" {
		t.Fatalf("expected v4 core value, got %q", cfg.Product.CoreValue)
	}
	boundPublish := false
	boundBubble := false
	for _, inst := range cfg.Instrumentation {
		if inst.SourceLocation == "ctrl:btn_publish_v4" {
			boundPublish = true
		}
		if inst.SourceLocation == "ctrl:bubble_wrapper" {
			boundBubble = true
		}
	}
	if !boundPublish {
		t.Fatalf("expected interactive v4 control ctrl:btn_publish_v4 to bind instrumentation")
	}
	if boundBubble {
		t.Fatalf("bubbling_container ctrl:bubble_wrapper must NOT bind instrumentation")
	}

	// 2. dashboard context (localDashboardView) surfaces dict_version, conservation ledger, three-evidence, and DegasReport.D2
	view := localDashboardView(appID, dir)
	if view.SemanticSummary == nil {
		t.Fatalf("expected SemanticSummary in localDashboardView")
	}
	if view.SemanticSummary.DictVersion != assets.DictVersion() || !view.SemanticSummary.DictVersionMatched {
		t.Fatalf("expected matched dict_version %q, got %+v", assets.DictVersion(), view.SemanticSummary)
	}
	if view.SemanticSummary.ConservationLedger == nil || view.SemanticSummary.Balanced == nil || !*view.SemanticSummary.Balanced {
		t.Fatalf("expected balanced conservation ledger in SemanticSummary, got %+v", view.SemanticSummary)
	}
	if view.SemanticSummary.ThreeEvidence == nil ||
		view.SemanticSummary.ThreeEvidence.ConfirmedInteractive != 1 ||
		view.SemanticSummary.ThreeEvidence.Unknown != 1 ||
		view.SemanticSummary.ThreeEvidence.DisplayOnly != 1 ||
		view.SemanticSummary.ThreeEvidence.BubblingContainer != 1 {
		t.Fatalf("unexpected three_evidence_summary: %+v", view.SemanticSummary.ThreeEvidence)
	}
	if view.SemanticSummary.Degas == nil || view.SemanticSummary.Degas.D2Passed || view.SemanticSummary.Degas.D2Hits == 0 {
		t.Fatalf("expected DegasReport.D2 sub-dimension to flag component-shaped token PublishButton, got %+v", view.SemanticSummary.Degas)
	}
}
