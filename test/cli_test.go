package test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/loopie/cli/cmd"
	"github.com/loopie/cli/pkg/auth"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/deviceenv"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/extractor"
	"github.com/loopie/cli/pkg/injector"
	"github.com/loopie/cli/pkg/scanner"
	"github.com/loopie/cli/pkg/taxonomy"
)

var testCLIBinPath string

func TestMain(m *testing.M) {
	tmpDir, err := os.MkdirTemp("", "loopie-cli-test-bin-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "TestMain MkdirTemp failed: %v\n", err)
		os.Exit(1)
	}
	binName := "loopie"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	testCLIBinPath = filepath.Join(tmpDir, binName)
	buildCmd := exec.Command("go", "build", "-o", testCLIBinPath, "..")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "TestMain failed to compile real CLI binary: %v\n%s\n", err, string(out))
		_ = os.RemoveAll(tmpDir)
		os.Exit(1)
	}

	code := m.Run()
	_ = os.RemoveAll(tmpDir)
	os.Exit(code)
}

func TestMaskSecret(t *testing.T) {
	masked1 := auth.MaskSecret("sk_live_1234567890abcdef")
	if masked1 != "sk_live...cdef" {
		t.Fatalf("Expected sk_live...cdef, got %s", masked1)
	}

	maskedShort := auth.MaskSecret("1234")
	if maskedShort != "******" {
		t.Fatalf("Expected ******, got %s", maskedShort)
	}
}

func TestLocalConfigReadWrite(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-cfg-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	err = config.SaveLocalConfig(&config.LocalConfig{
		AppID:        "app_test_12345",
		AppName:      "Test Project",
		Industry:     "tools",
		Description:  "Testing local config",
		GenreID:      "developer_tools",
		SubgenreID:   "devtools_api",
		FeatureTags:  []string{"api_mocking", "rest_client"},
		ApiURL:       "https://api.loopie.one",
		LastSyncedAt: time.Now().UTC().Format(time.RFC3339),
	}, tempDir)
	if err != nil {
		t.Fatalf("Failed to save config: %v", err)
	}

	cfg, err := config.GetLocalConfig(tempDir)
	if err != nil || cfg == nil {
		t.Fatalf("Failed to read config: %v", err)
	}
	if cfg.AppID != "app_test_12345" {
		t.Errorf("Expected app_test_12345, got %s", cfg.AppID)
	}
	if cfg.AppName != "Test Project" {
		t.Errorf("Expected Test Project, got %s", cfg.AppName)
	}
	if cfg.GenreID != "developer_tools" {
		t.Errorf("Expected developer_tools, got %s", cfg.GenreID)
	}
	if len(cfg.FeatureTags) != 2 {
		t.Errorf("Expected 2 feature tags, got %d", len(cfg.FeatureTags))
	}
}

func TestFrameworkDetectionAndInjection(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-inject-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	// 1. Next.js App Router
	nextAppDir := filepath.Join(tempDir, "next-app")
	_ = os.MkdirAll(filepath.Join(nextAppDir, "src", "app"), 0755)
	_ = os.WriteFile(filepath.Join(nextAppDir, "package.json"), []byte(`{"name":"my-next-app","dependencies":{"next":"14.0.0"}}`), 0644)
	_ = os.WriteFile(filepath.Join(nextAppDir, "src", "app", "layout.tsx"), []byte("export default function RootLayout({ children }: { children: React.ReactNode }) { return <html><body>{children}</body></html>; }"), 0644)

	nextDetect := scanner.DetectProject(nextAppDir)
	if nextDetect.Framework != scanner.FrameworkNextApp {
		t.Errorf("Expected framework %s, got %s", scanner.FrameworkNextApp, nextDetect.Framework)
	}

	injectedNext := injector.InjectSDKWithOptions(nextAppDir, injector.InjectOptions{Framework: scanner.FrameworkNextApp, AppID: "app_test_next123", Token: "app_test_next123", CollectorHost: "https://api.loopie.one"}).InjectedFile
	if injectedNext == "" {
		t.Errorf("Failed to inject Next.js SDK")
	}
	layoutData, _ := os.ReadFile(filepath.Join(nextAppDir, "src", "app", "layout.tsx"))
	if !strings.Contains(string(layoutData), "LoopieTracker") {
		t.Errorf("Expected LoopieTracker in layout.tsx")
	}

	// 2. Vite + React
	viteDir := filepath.Join(tempDir, "vite-app")
	_ = os.MkdirAll(filepath.Join(viteDir, "src"), 0755)
	_ = os.WriteFile(filepath.Join(viteDir, "package.json"), []byte(`{"name":"my-vite-app","dependencies":{"react":"18.0.0","vite":"5.0.0"}}`), 0644)
	_ = os.WriteFile(filepath.Join(viteDir, "src", "main.tsx"), []byte("import React from 'react';\nReactDOM.createRoot(document.getElementById('root')!).render(<App />);"), 0644)

	viteDetect := scanner.DetectProject(viteDir)
	if viteDetect.Framework != scanner.FrameworkVite {
		t.Errorf("Expected framework %s, got %s", scanner.FrameworkVite, viteDetect.Framework)
	}

	injectedVite := injector.InjectSDKWithOptions(viteDir, injector.InjectOptions{Framework: scanner.FrameworkVite, AppID: "app_test_vite123", Token: "app_test_vite123", CollectorHost: "https://api.loopie.one"}).InjectedFile
	if injectedVite != "src/main.tsx" {
		t.Errorf("Expected src/main.tsx, got %s", injectedVite)
	}
	mainData, _ := os.ReadFile(filepath.Join(viteDir, "src", "main.tsx"))
	if !strings.Contains(string(mainData), "loopie.init") {
		t.Errorf("Expected loopie.init import in main.tsx")
	}
	initData, err := os.ReadFile(filepath.Join(viteDir, "src", "loopie.init.ts"))
	if err != nil || !strings.Contains(string(initData), "@loopie-sh/sdk") || !strings.Contains(string(initData), "app_test_vite123") {
		t.Errorf("Expected dedicated loopie.init.ts with SDK config")
	}

	// 3. Create React App (CRA)
	craDir := filepath.Join(tempDir, "cra-app")
	_ = os.MkdirAll(filepath.Join(craDir, "src"), 0755)
	_ = os.WriteFile(filepath.Join(craDir, "package.json"), []byte(`{"name":"my-cra-app","dependencies":{"react-scripts":"5.0.1","react":"18.2.0"}}`), 0644)
	_ = os.WriteFile(filepath.Join(craDir, "src", "index.js"), []byte("import React from 'react';\nimport ReactDOM from 'react-dom/client';\nconst root = ReactDOM.createRoot(document.getElementById('root'));\nroot.render(<App />);"), 0644)

	craDetect := scanner.DetectProject(craDir)
	if craDetect.Framework != scanner.FrameworkCRA {
		t.Errorf("Expected framework %s, got %s", scanner.FrameworkCRA, craDetect.Framework)
	}

	injectedCRA := injector.InjectSDKWithOptions(craDir, injector.InjectOptions{Framework: scanner.FrameworkCRA, AppID: "app_test_cra123", Token: "app_test_cra123", CollectorHost: "https://api.loopie.one"}).InjectedFile
	if injectedCRA != "src/index.js" {
		t.Errorf("Expected src/index.js, got %s", injectedCRA)
	}
	craData, _ := os.ReadFile(filepath.Join(craDir, "src", "index.js"))
	if !strings.Contains(string(craData), "loopie.init") {
		t.Errorf("Expected loopie.init import in index.js")
	}
	craInitData, err := os.ReadFile(filepath.Join(craDir, "src", "loopie.init.js"))
	if err != nil || !strings.Contains(string(craInitData), "@loopie-sh/sdk") || !strings.Contains(string(craInitData), "app_test_cra123") {
		t.Errorf("Expected dedicated loopie.init.js with SDK config")
	}

	// 4. Plain HTML
	htmlDir := filepath.Join(tempDir, "html-app")
	_ = os.MkdirAll(htmlDir, 0755)
	_ = os.WriteFile(filepath.Join(htmlDir, "index.html"), []byte("<!DOCTYPE html><html><head><title>Test</title></head><body><h1>Hello</h1></body></html>"), 0644)

	htmlDetect := scanner.DetectProject(htmlDir)
	if htmlDetect.Framework != scanner.FrameworkHTML {
		t.Errorf("Expected framework %s, got %s", scanner.FrameworkHTML, htmlDetect.Framework)
	}

	injectedHTML := injector.InjectSDKWithOptions(htmlDir, injector.InjectOptions{Framework: scanner.FrameworkHTML, AppID: "app_test_html123", Token: "app_test_html123", CollectorHost: "https://api.loopie.one"}).InjectedFile
	if injectedHTML != "index.html" {
		t.Errorf("Expected index.html, got %s", injectedHTML)
	}
	htmlData, _ := os.ReadFile(filepath.Join(htmlDir, "index.html"))
	if (!strings.Contains(string(htmlData), "tracker.global.js") && !strings.Contains(string(htmlData), "cdn.loopie.one/sdk.js")) || !strings.Contains(string(htmlData), "app_test_html123") {
		t.Errorf("Expected CDN tag in index.html")
	}
}

func TestEjectSDK(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-eject-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	_ = os.MkdirAll(filepath.Join(tempDir, "src"), 0755)
	_ = os.WriteFile(filepath.Join(tempDir, "package.json"), []byte(`{"name":"test-app","dependencies":{"@loopie-sh/sdk":"^1.0.3"}}`), 0644)
	_ = os.WriteFile(filepath.Join(tempDir, "src", "main.tsx"), []byte("import { initLoopie } from '@loopie-sh/sdk';\ninitLoopie({ appId: 'app_test_123' });\nReactDOM.render(<App />);"), 0644)
	_ = os.WriteFile(filepath.Join(tempDir, "loopie.config.ts"), []byte("export const loopie = true;"), 0644)

	res := injector.EjectSDK(tempDir)
	if !res.Success {
		t.Fatalf("EjectSDK returned false")
	}

	// Verify loopie.config.ts removed
	if _, err := os.Stat(filepath.Join(tempDir, "loopie.config.ts")); err == nil {
		t.Errorf("loopie.config.ts should have been deleted")
	}

	// Verify main.tsx cleaned
	mainData, _ := os.ReadFile(filepath.Join(tempDir, "src", "main.tsx"))
	if strings.Contains(string(mainData), "@loopie-sh/sdk") {
		t.Errorf("Tracking code not cleaned from main.tsx")
	}

	// Verify package.json cleaned
	pkgData, _ := os.ReadFile(filepath.Join(tempDir, "package.json"))
	if strings.Contains(string(pkgData), "@loopie-sh/sdk") {
		t.Errorf("@loopie-sh/sdk dependency not removed from package.json")
	}
}

func TestColdRepositoryDetectionAndManifestOnly(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-cold-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	_ = os.WriteFile(filepath.Join(tempDir, "package.json"), []byte(`{"name":"cold-repo","dependencies":{}}`), 0644)

	isCold := injector.IsProjectCold(tempDir)
	if !isCold {
		t.Errorf("Expected project to be cold (no node_modules)")
	}

	res := injector.InstallSDKDependency(tempDir, "npm")
	if !res.Success || res.Method != "manifest_only" {
		t.Errorf("Expected manifest_only install method for cold repo, got %s", res.Method)
	}

	pkgData, _ := os.ReadFile(filepath.Join(tempDir, "package.json"))
	if !strings.Contains(string(pkgData), "@loopie-sh/sdk") {
		t.Errorf("Manifest package.json should contain @loopie-sh/sdk")
	}
}

func TestDeviceEnvAndGitignore(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-dev-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	envContent := "LOOPIE_ACCESS_SECRET=sk_live_test123\nLOOPIE_MCP_URL=http://localhost:3000/mcp\nLOOPIE_MCP_TOKEN=mcp_token_abc\n"
	savedFile := deviceenv.SaveDeviceEnv(envContent, tempDir)
	if savedFile == "" {
		t.Fatalf("Failed to save device env")
	}

	envMap := deviceenv.GetDeviceEnv(tempDir)
	if envMap == nil || envMap["LOOPIE_ACCESS_SECRET"] != "sk_live_test123" {
		t.Fatalf("Failed to retrieve device env")
	}

	giData, err := os.ReadFile(filepath.Join(tempDir, ".gitignore"))
	if err != nil || !strings.Contains(string(giData), "loopie.env") {
		t.Fatalf(".gitignore should contain loopie.env rule")
	}
}

func TestTaxonomyInferenceAndValidation(t *testing.T) {
	// 1. Perfectly valid taxonomy
	validCheck := taxonomy.ValidateTaxonomy("utilities", "net_vpn_proxy", []string{"split_tunneling", "kill_switch"})
	if !validCheck.Valid {
		t.Errorf("Expected valid taxonomy, got invalid: %v", validCheck.Errors)
	}
	if len(validCheck.ValidTagIDs) != 2 {
		t.Errorf("Expected 2 valid tags, got %d", len(validCheck.ValidTagIDs))
	}

	// 2. Hallucinated / Non-existent subgenre
	invalidSub := taxonomy.ValidateTaxonomy("utilities", "fake_subgenre_123", nil)
	if invalidSub.Valid {
		t.Errorf("Expected invalid subgenre to fail validation")
	}

	// 3. Hallucinated tag under valid subgenre
	invalidTag := taxonomy.ValidateTaxonomy("utilities", "net_vpn_proxy", []string{"split_tunneling", "hallucinated_tag_xyz"})
	if invalidTag.Valid {
		t.Errorf("Expected invalid tag to cause validation failure")
	}
	if len(invalidTag.ValidTagIDs) != 1 || invalidTag.ValidTagIDs[0] != "split_tunneling" {
		t.Errorf("Expected only split_tunneling to be retained as valid tag")
	}

	// 4. Automatic healing in ResolveTaxonomyFromIDs
	healed := taxonomy.ResolveTaxonomyFromIDs("wrong_genre", "net_vpn_proxy", []string{"split_tunneling", "bad_tag"})
	if !healed.IsValid {
		t.Errorf("Expected healed taxonomy to be valid")
	}
	if healed.Genre == nil || healed.Genre.ID != "utilities" {
		t.Errorf("Expected auto-corrected genre utilities, got %v", healed.Genre)
	}
	if healed.Subgenre == nil || healed.Subgenre.ID != "net_vpn_proxy" {
		t.Errorf("Expected subgenre net_vpn_proxy, got %v", healed.Subgenre)
	}
	if len(healed.FeatureTagIDs) != 1 || healed.FeatureTagIDs[0] != "split_tunneling" {
		t.Errorf("Expected 1 healed tag split_tunneling, got %v", healed.FeatureTagIDs)
	}
}

func TestUIDictionaryDeterministicGeneration(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-uidict-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	_ = os.MkdirAll(filepath.Join(tempDir, "src", "pages"), 0755)
	_ = os.WriteFile(filepath.Join(tempDir, "src", "pages", "index.tsx"), []byte(`
		export default function Home() {
			return (
				<div>
					<h1>Home</h1>
					<button onClick={() => {}} id="btn-save">Save Settings</button>
					<button onClick={() => {}} id="btn-cancel">Cancel</button>
					<a href="/checkout">Proceed to Checkout</a>
				</div>
			);
		}
	`), 0644)

	res1, err := contextgen.GenerateProjectContextChecked(tempDir, "test_app_uidict", "TestApp", scanner.FrameworkNextPages)
	if err != nil {
		t.Fatal(err)
	}
	hash1 := contextgen.HashFileSHA256(res1.JsonPath)
	eventHash1 := contextgen.HashFileSHA256(filepath.Join(tempDir, ".loopie", "contexts", "test_app_uidict.events.json"))

	res2, err := contextgen.GenerateProjectContextChecked(tempDir, "test_app_uidict", "TestApp", scanner.FrameworkNextPages)
	if err != nil {
		t.Fatal(err)
	}
	hash2 := contextgen.HashFileSHA256(res2.JsonPath)
	eventHash2 := contextgen.HashFileSHA256(filepath.Join(tempDir, ".loopie", "contexts", "test_app_uidict.events.json"))

	res3, err := contextgen.GenerateProjectContextChecked(tempDir, "test_app_uidict", "TestApp", scanner.FrameworkNextPages)
	if err != nil {
		t.Fatal(err)
	}
	hash3 := contextgen.HashFileSHA256(res3.JsonPath)
	eventHash3 := contextgen.HashFileSHA256(filepath.Join(tempDir, ".loopie", "contexts", "test_app_uidict.events.json"))

	if hash1 == "" || hash1 != hash2 || hash2 != hash3 {
		t.Fatalf("UI Dictionary generation is not deterministic: %s vs %s vs %s", hash1, hash2, hash3)
	}
	if eventHash1 == "" || eventHash1 != eventHash2 || eventHash2 != eventHash3 {
		t.Fatalf("event contract generation is not deterministic: %s vs %s vs %s", eventHash1, eventHash2, eventHash3)
	}
	contractData, err := os.ReadFile(filepath.Join(tempDir, ".loopie", "contexts", "test_app_uidict.events.json"))
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Events []struct {
			EventID   string `json:"event_id"`
			SourceRef string `json:"source_ref"`
		} `json:"events"`
	}
	if err := json.Unmarshal(contractData, &contract); err != nil {
		t.Fatal(err)
	}
	projectPrefix := filepath.ToSlash(filepath.Clean(tempDir)) + "/"
	for _, event := range contract.Events {
		if event.EventID == "" {
			t.Fatal("event contract contains an empty event_id")
		}
		if strings.HasPrefix(strings.ToLower(event.SourceRef), strings.ToLower(projectPrefix)) {
			t.Fatalf("event source_ref leaked project absolute path: %q", event.SourceRef)
		}
	}
	uiData, err := os.ReadFile(res1.JsonPath)
	if err != nil {
		t.Fatal(err)
	}
	var ui contextgen.UIDictionary
	if err := json.Unmarshal(uiData, &ui); err != nil {
		t.Fatal(err)
	}
	uiEventIDs := map[string]bool{}
	for _, route := range ui.Routes {
		for _, control := range route.ControlsByID {
			eventID := control.EventID
			if eventID == "" {
				eventID = control.ID
			}
			uiEventIDs[eventID] = true
		}
	}
	mdData, err := os.ReadFile(res1.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	contractEventIDs := map[string]bool{}
	for _, event := range contract.Events {
		contractEventIDs[event.EventID] = true
		if !strings.Contains(string(mdData), "`"+event.EventID+"`") {
			t.Fatalf("markdown context omitted event_id %q", event.EventID)
		}
	}
	if len(uiEventIDs) != len(contractEventIDs) {
		t.Fatalf("semantic JSON and event contract ID counts differ: %d != %d", len(uiEventIDs), len(contractEventIDs))
	}
	for eventID := range uiEventIDs {
		if !contractEventIDs[eventID] {
			t.Fatalf("semantic JSON event_id %q missing from event contract", eventID)
		}
	}
}

func TestActionLibraryPresetsAndFuzzyMatch(t *testing.T) {
	actions := cmd.LoadActions()
	if len(actions) < 40 {
		t.Errorf("Expected at least 40 actions in embedded actions library, got %d", len(actions))
	}

	// Verify specific action
	found := false
	for _, a := range actions {
		if a.ID == "customer_ltv" {
			found = true
			if len(a.Commands) == 0 {
				t.Errorf("customer_ltv should contain prescribed commands")
			}
			break
		}
	}
	if !found {
		t.Errorf("customer_ltv action not found in library")
	}

	// Verify real fuzzy matching across hyphen/underscore variants and partial title/ID queries
	hyphenMatches := cmd.FindSimilarActions("customer-ltv", actions)
	if len(hyphenMatches) == 0 || hyphenMatches[0] != "customer_ltv" {
		t.Errorf("expected fuzzy match for 'customer-ltv' to return customer_ltv, got %v", hyphenMatches)
	}
	partialMatches := cmd.FindSimilarActions("funnel", actions)
	if len(partialMatches) == 0 {
		t.Errorf("expected fuzzy match for 'funnel' to return at least 1 action, got none")
	}
	noMatches := cmd.FindSimilarActions("zzz_nonexistent_action_999", actions)
	if len(noMatches) != 0 {
		t.Errorf("expected 0 fuzzy matches for bogus query, got %v", noMatches)
	}
}

func TestExitCodeMatrix(t *testing.T) {
	if exitcode.ExitSuccess != 0 {
		t.Errorf("ExitSuccess should be 0")
	}
	if exitcode.ExitInvalidArgs != 2 {
		t.Errorf("ExitInvalidArgs should be 2")
	}
	if exitcode.ExitAuthRequired != 3 {
		t.Errorf("ExitAuthRequired should be 3")
	}
	if exitcode.ExitRateLimited != 4 {
		t.Errorf("ExitRateLimited should be 4")
	}
	if exitcode.ExitNetworkError != 5 {
		t.Errorf("ExitNetworkError should be 5")
	}
	if exitcode.ExitUpstreamError != 6 {
		t.Errorf("ExitUpstreamError should be 6")
	}
	if exitcode.ExitEnvUnavailable != 7 {
		t.Errorf("ExitEnvUnavailable should be 7")
	}
}

func TestBinarySelfInspectionCapabilities(t *testing.T) {
	start := time.Now()
	c := exec.Command(testCLIBinPath, "capabilities", "--json")
	out, err := c.Output()
	duration := time.Since(start)

	if err != nil {
		t.Fatalf("Failed to execute capabilities --json: %v", err)
	}

	if duration > 500*time.Millisecond {
		t.Logf("Warning: capabilities --json took %v", duration)
	}

	var caps map[string]interface{}
	if err := json.Unmarshal(out, &caps); err != nil {
		t.Fatalf("Output is not valid JSON: %v, raw: %s", err, string(out))
	}

	if caps["$schema"] != "https://loopie.one/schema/cli/capabilities.v1.json" {
		t.Errorf("Unexpected capabilities schema: %v", caps["$schema"])
	}
	if caps["cli_version"] != config.Version {
		t.Errorf("Expected cli_version == %q, got %v", config.Version, caps["cli_version"])
	}
	features, ok := caps["features"].(map[string]interface{})
	if !ok || features["native_binary"] != true {
		t.Errorf("Expected features.native_binary = true")
	}
}

func TestPureJSONErrorOutputAndExitCode(t *testing.T) {
	c := exec.Command(testCLIBinPath, "action", "nonexistent_action_id_xyz", "--json")
	out, err := c.Output()

	// Should exit with non-zero (exit code 2)
	exitErr, isExitErr := err.(*exec.ExitError)
	if !isExitErr || exitErr.ExitCode() != 2 {
		t.Fatalf("Expected exit code 2, got: %v", err)
	}

	// Stdout must be pure JSON with no stderr/stdout pollution
	var errResp map[string]interface{}
	if err := json.Unmarshal(out, &errResp); err != nil {
		t.Fatalf("Stdout must be parseable as pure JSON: %v, raw: %s", err, string(out))
	}

	if errResp["ok"] != false {
		t.Errorf("Expected ok = false")
	}
	code, _ := errResp["code"].(string)
	if code == "" {
		if errMap, ok := errResp["error"].(map[string]interface{}); ok {
			code, _ = errMap["code"].(string)
		}
	}
	if code != "INVALID_ARGS" {
		t.Errorf("Expected code = INVALID_ARGS, got %v", errResp)
	}
}

func TestASTExtractorDeepVerification(t *testing.T) {
	code := `
		import React from 'react';
		export function CheckoutView() {
			return (
				<div>
					<button onClick={() => {}} id="btn-pay" className="btn-primary">Complete Purchase</button>
					<a href="/pricing" data-loopie-label="Upgrade Plan">View Pricing</a>
					<input type="submit" value="Submit Form" />
				</div>
			);
		}
	`
	elements := extractor.ExtractInteractiveElementsWithCatalog(code, "CheckoutView.tsx", nil)
	if len(elements) < 3 {
		t.Fatalf("Expected at least 3 interactive elements, got %d", len(elements))
	}

	foundPay := false
	for _, el := range elements {
		if strings.Contains(el.Text, "Complete Purchase") || el.ID == "btn-pay" {
			foundPay = true
			if el.RoleType != "button" {
				t.Errorf("Expected role_type button, got %s", el.RoleType)
			}
		}
	}
	if !foundPay {
		t.Errorf("Did not find Complete Purchase button in extracted elements")
	}
}

func TestOfflineAuthStatusSpeed(t *testing.T) {
	start := time.Now()
	c := exec.Command(testCLIBinPath, "auth", "status", "--json")
	out, err := c.Output()
	duration := time.Since(start)

	if err != nil {
		t.Fatalf("Failed to execute auth status --json: %v", err)
	}

	if duration > 500*time.Millisecond {
		t.Logf("Warning: offline auth status took %v", duration)
	}

	var statusResp map[string]interface{}
	if err := json.Unmarshal(out, &statusResp); err != nil {
		t.Fatalf("Failed to parse auth status output as JSON: %v", err)
	}
	if statusResp["ok"] != true {
		t.Errorf("Expected ok = true in offline auth status")
	}
}

func TestHostEnvironmentDetection(t *testing.T) {
	env := scanner.DetectHostEnvironment()
	if env.PackageManager == "" {
		t.Errorf("Expected non-empty package manager string in HostEnvironment")
	}
	validPMs := map[string]bool{"bun": true, "pnpm": true, "yarn": true, "npm": true, "none": true}
	if !validPMs[env.PackageManager] {
		t.Errorf("Unexpected package manager: %s", env.PackageManager)
	}
}

func TestDualTrackSentryManifestPattern(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-sentry-manifest-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	_ = os.MkdirAll(filepath.Join(tempDir, "src"), 0755)
	_ = os.WriteFile(filepath.Join(tempDir, "package.json"), []byte(`{"name":"modern-app","dependencies":{"react":"18.2.0"}}`), 0644)
	_ = os.WriteFile(filepath.Join(tempDir, "src", "main.tsx"), []byte("import React from 'react';"), 0644)

	// Simulate manifest-only injection (no node required)
	written := injector.WriteSDKToManifest(tempDir, "^1.0.0")
	if !written {
		t.Fatalf("Failed to write SDK to package.json manifest")
	}

	pkgData, _ := os.ReadFile(filepath.Join(tempDir, "package.json"))
	var pkg map[string]interface{}
	_ = json.Unmarshal(pkgData, &pkg)
	deps, _ := pkg["dependencies"].(map[string]interface{})
	if deps["@loopie-sh/sdk"] != "^1.0.0" {
		t.Errorf("Expected @loopie-sh/sdk ^1.0.0 in dependencies, got %v", deps["@loopie-sh/sdk"])
	}

	detail := injector.InjectSDKWithOptions(tempDir, injector.InjectOptions{Framework: scanner.FrameworkVite, AppID: "app_sentry_test", Token: "app_sentry_test", CollectorHost: "https://api.loopie.one"})
	if detail == nil || len(detail.CreatedFiles) == 0 {
		t.Errorf("Expected dedicated init file to be created")
	}

	// Verify cleanup restores cleanliness
	ejectRes := injector.EjectSDK(tempDir)
	if !ejectRes.Success {
		t.Errorf("Expected successful eject")
	}
	residual := injector.ResidualCheck(tempDir)
	if !residual.Clean {
		t.Errorf("Expected clean directory after eject, got residuals: %v", residual.RemainingOccurrences)
	}
}

func TestPureStaticCDNEndToEnd(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-static-cdn-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	htmlContent := "<!DOCTYPE html><html><head><title>Landing</title></head><body><h1>Welcome</h1></body></html>"
	_ = os.WriteFile(filepath.Join(tempDir, "index.html"), []byte(htmlContent), 0644)

	// Inject CDN tag
	detail := injector.InjectSDKWithOptions(tempDir, injector.InjectOptions{Framework: scanner.FrameworkHTML, AppID: "app_static_test", Token: "app_static_test", CollectorHost: "https://collector.loopie.one"})
	if detail == nil || detail.InjectedFile != "index.html" {
		t.Fatalf("Expected injected file index.html, got %v", detail)
	}

	injectedHTML, _ := os.ReadFile(filepath.Join(tempDir, "index.html"))
	strHTML := string(injectedHTML)
	if !strings.Contains(strHTML, "tracker.global.js") || !strings.Contains(strHTML, "app_static_test") {
		t.Errorf("Expected tracker.global.js and app_static_test in index.html, got: %s", strHTML)
	}
	if !strings.Contains(strHTML, "data-event-contract-url=\"/.loopie/contexts/app_static_test.events.json\"") {
		t.Errorf("Expected injected HTML tracker to load the event contract, got: %s", strHTML)
	}

	// Eject and verify zero residuals
	ejectRes := injector.EjectSDK(tempDir)
	if !ejectRes.Success {
		t.Errorf("Expected eject success")
	}
	residual := injector.ResidualCheck(tempDir)
	if !residual.Clean {
		t.Errorf("Expected clean directory after eject, got residuals: %v", residual.RemainingOccurrences)
	}
}

func TestCapabilitiesIncludesFiles(t *testing.T) {
	foundFiles := false
	for _, c := range cmd.RootCmd.Commands() {
		if c.Name() == "files" {
			foundFiles = true
			break
		}
	}
	if !foundFiles {
		t.Errorf("expected files command to be registered on RootCmd")
	}
}

func TestFilesCommandCatalog(t *testing.T) {
	tempDir := t.TempDir()

	err := config.SaveLocalConfig(&config.LocalConfig{
		AppID:   "app_files_test",
		AppName: "Files Test",
		Assets: &config.AssetManifest{
			CreatedFiles: []string{
				".agents/skills/loopie/SKILL.md",
				".cursor/rules/loopie.mdc",
			},
		},
	}, tempDir)
	if err != nil {
		t.Fatal(err)
	}

	contextsDir := filepath.Join(tempDir, ".loopie", "contexts")
	_ = os.MkdirAll(contextsDir, 0755)
	_ = os.WriteFile(filepath.Join(contextsDir, "app_files_test.md"), []byte("# Context"), 0644)
	_ = os.WriteFile(filepath.Join(contextsDir, "app_files_test.json"), []byte("{}"), 0644)

	skillDir := filepath.Join(tempDir, ".agents", "skills", "loopie")
	_ = os.MkdirAll(skillDir, 0755)
	_ = os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# Skill"), 0644)

	c := exec.Command(testCLIBinPath, "files", "--json")
	c.Dir = tempDir
	out, err := c.Output()
	if err != nil {
		t.Fatalf("files --json failed: %v", err)
	}

	var resp cmd.FilesCatalogResponse
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatalf("expected valid JSON from files --json, got %q: %v", string(out), err)
	}
	if !resp.OK || resp.AppID != "app_files_test" || resp.TotalFiles == 0 {
		t.Fatalf("unexpected files catalog response: %+v", resp)
	}
	foundPaths := map[string]bool{}
	for _, f := range resp.Files {
		foundPaths[f.Path] = true
	}
	for _, want := range []string{".loopie.json", ".loopie/contexts/app_files_test.md", ".agents/skills/loopie/SKILL.md"} {
		if !foundPaths[want] {
			t.Errorf("expected files catalog to include %q, got %+v", want, foundPaths)
		}
	}
}

func TestSkillUninstallCommandContract(t *testing.T) {
	tempDir := t.TempDir()
	skillDir := filepath.Join(tempDir, ".agents", "skills", "loopie")
	_ = os.MkdirAll(skillDir, 0755)
	_ = os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# Mock Skill"), 0644)
	cursorRule := filepath.Join(tempDir, ".cursor", "rules", "loopie.mdc")
	_ = os.MkdirAll(filepath.Dir(cursorRule), 0755)
	_ = os.WriteFile(cursorRule, []byte("# Mock Rule"), 0644)

	c := exec.Command(testCLIBinPath, "skill", "uninstall", "--local", "--json")
	c.Dir = tempDir
	out, err := c.Output()
	if err != nil {
		t.Fatalf("skill uninstall failed: %v", err)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatalf("expected valid JSON from skill uninstall, got %q: %v", string(out), err)
	}
	if resp["ok"] != true {
		t.Fatalf("expected ok=true from skill uninstall, got %+v", resp)
	}

	if _, err := os.Stat(skillDir); !os.IsNotExist(err) {
		t.Errorf("Expected skillDir to be removed, but it still exists")
	}
	if _, err := os.Stat(cursorRule); !os.IsNotExist(err) {
		t.Errorf("Expected cursor rule to be removed, but it still exists")
	}
}

func TestCleanSkillTargetContract(t *testing.T) {
	tempDir := t.TempDir()
	skillDir := filepath.Join(tempDir, ".agents", "skills", "loopie")
	_ = os.MkdirAll(skillDir, 0755)
	_ = os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# Mock Skill"), 0644)

	c := exec.Command(testCLIBinPath, "clean", "skill", "--force", "--json")
	c.Dir = tempDir
	out, err := c.Output()
	if err != nil {
		t.Fatalf("clean skill failed: %v", err)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatalf("expected valid JSON from clean skill, got %q: %v", string(out), err)
	}
	if resp["ok"] != true {
		t.Fatalf("expected ok=true from clean skill, got %+v", resp)
	}

	if _, err := os.Stat(skillDir); !os.IsNotExist(err) {
		t.Errorf("Expected skillDir to be removed by clean skill, but it still exists")
	}
}

func TestDoctorInsecureHTTPDoesNotPanicAndExitsNonZero(t *testing.T) {
	home := t.TempDir()
	work := t.TempDir()

	c := exec.Command(testCLIBinPath, "doctor", "--json", "--api-url", "http://203.0.113.10")
	c.Dir = work
	c.Env = append(os.Environ(),
		"HOME="+home,
		"USERPROFILE="+home,
		"LOOPIE_ALLOW_INSECURE_HTTP=",
	)
	out, err := c.CombinedOutput()
	if err == nil {
		t.Fatalf("expected non-zero exit code for disallowed plaintext HTTP api-url, got exit 0; output: %s", string(out))
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok || exitErr.ExitCode() == 0 {
		t.Fatalf("expected non-zero ExitError, got %v; output: %s", err, string(out))
	}
	if strings.Contains(string(out), "panic:") {
		t.Fatalf("doctor panicked on disallowed HTTP api-url:\n%s", string(out))
	}

	var report map[string]interface{}
	if jsonErr := json.Unmarshal(out, &report); jsonErr != nil {
		t.Fatalf("expected valid single JSON output from doctor, got error %v\nraw: %s", jsonErr, string(out))
	}
	if report["ok"] != false || report["overall"] != "unhealthy" {
		t.Fatalf("expected ok=false and overall=unhealthy, got %+v", report)
	}
	checks, _ := report["checks"].(map[string]interface{})
	conn, _ := checks["ingestion_connectivity"].(map[string]interface{})
	if conn["status"] != "fail" || conn["reason"] != "invalid_api_url" {
		t.Fatalf("expected ingestion_connectivity fail with invalid_api_url, got %+v", conn)
	}
	if remedy, _ := conn["remedy"].(string); !strings.Contains(remedy, "--allow-insecure-http") {
		t.Fatalf("expected remedy mentioning --allow-insecure-http, got %q", remedy)
	}
}

