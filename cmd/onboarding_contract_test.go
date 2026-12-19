package cmd

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/output"
)

// These artifacts are the protocol the installing Agent receives. A generic
// stop directive must not override the user's explicit SDK onboarding request.
func TestInstallIntentRoutingContracts(t *testing.T) {
	for _, name := range []string{"init.ps1", "init.sh"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("..", name))
			if err != nil {
				t.Fatal(err)
			}
			text := string(data)
			for _, marker := range []string{"Intent Routing", "install_and_onboard", "guide-only"} {
				if !strings.Contains(text, marker) {
					t.Errorf("installer is missing Agent routing contract %q", marker)
				}
			}
			for _, directive := range []string{"STOP inspection immediately", "Deliver ONLY the User Guide card below"} {
				if strings.Contains(text, directive) {
					t.Errorf("installer still overrides onboarding intent with %q", directive)
				}
			}
			// Both prompts share this installer. Project changes must be driven
			// by the Agent's selected workflow after installation, not by the script.
			projectCommand := regexp.MustCompile(`(?m)^\s*(?:&\s+\$BinaryPath|"\$BINARY_PATH")\s+(?:init|auth|context)\b`)
			if projectCommand.MatchString(text) {
				t.Error("shared installer executes project onboarding commands without knowing the user's intent")
			}
		})
	}
	for _, name := range []string{"SKILL.md"} {
		t.Run(name, func(t *testing.T) {
			data, err := assets.SkillTemplateFS.ReadFile("skill-template/" + name)
			if err != nil {
				t.Fatal(err)
			}
			for _, marker := range []string{"Intent Routing", "install_and_onboard", "guide-only", "context generate", "auth bind"} {
				if !strings.Contains(string(data), marker) {
					t.Errorf("embedded Skill is missing onboarding contract %q", marker)
				}
			}
		})
	}
}

// Keep registration and manual refreshes local, and never send email or invoke a
// package manager. Tests run serially because Cobra flags and cwd are global.
func prepareOnboardingTest(t *testing.T) (string, *bytes.Buffer, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	dir := t.TempDir()
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldDir) })
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("LOOPIE_ACCESS_SECRET", "")
	t.Setenv("LOOPIE_MCP_TOKEN", "")
	connects, emails := &atomic.Int32{}, &atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/connect":
			connects.Add(1)
			_, _ = w.Write([]byte(`{"ok":true,"app_id":"app_new_test","unlinked":true}`))
		case "/api/auth/email/start":
			emails.Add(1)
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"ok":false,"message":"Email must not be sent by this test"}`))
		case "/api/status":
			_, _ = w.Write([]byte(`{"scenario":"cli_ready"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	oldName, oldFramework, oldEmail := initName, initFramework, initEmail
	oldNoInstall, oldForce := initNoInstall, initForce
	oldURL, oldSecret, oldPort := apiURLFlag, secretFlag, manualPort
	oldJSON, oldJSONFlag, oldFormat := isJSONOutput, jsonFlag, output.GetOutputFormat()
	initName, initFramework, initEmail = "onboarding-test", "html", ""
	initNoInstall, initForce = true, false
	apiURLFlag, secretFlag = server.URL, ""
	manualPort = server.Listener.Addr().(*net.TCPAddr).Port
	isJSONOutput, jsonFlag = true, true
	output.SetJSONMode(true)
	var stdout bytes.Buffer
	output.SetWriters(&stdout, &stdout)
	t.Cleanup(func() {
		initName, initFramework, initEmail = oldName, oldFramework, oldEmail
		initNoInstall, initForce = oldNoInstall, oldForce
		apiURLFlag, secretFlag, manualPort = oldURL, oldSecret, oldPort
		isJSONOutput, jsonFlag = oldJSON, oldJSONFlag
		output.SetOutputFormat(string(oldFormat))
		output.SetWriters(os.Stdout, os.Stderr)
	})
	return dir, &stdout, connects, emails
}

func TestOnboardingInitWithoutEmailDoesNotStartRegistration(t *testing.T) {
	dir, stdout, connects, emails := prepareOnboardingTest(t)
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html><head></head><body>Test</body></html>"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := initCmd.RunE(initCmd, nil); err != nil {
		t.Fatalf("init failed: %v", err)
	}
	var result map[string]interface{}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("expected JSON result, got %q: %v", stdout.String(), err)
	}
	if result["ok"] != true || result["app_id"] != "app_new_test" {
		t.Errorf("unexpected initialization result: %v", result)
	}
	if result["auth_status"] != "pending" || result["bound_email"] != nil {
		t.Errorf("missing user email must remain pending: %v", result)
	}
	if connects.Load() != 1 || emails.Load() != 0 {
		t.Errorf("expected one App registration and no email requests, got connect=%d email=%d", connects.Load(), emails.Load())
	}
}

func TestOnboardingInitReusesAppIDAndTracking(t *testing.T) {
	dir, stdout, connects, emails := prepareOnboardingTest(t)
	entry := filepath.Join(dir, "index.html")
	if err := os.WriteFile(entry, []byte("<html><head></head><body>Test</body></html>"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.LocalConfig{
		AppID: "app_existing_test", AppName: "existing-app", Framework: "html",
		Onboarding: &config.OnboardingStatus{ContextCompleted: true},
		Assets:     &config.AssetManifest{CreatedFiles: []string{"custom-context.json"}},
	}
	if err := config.SaveLocalConfig(cfg, dir); err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		stdout.Reset()
		if err := initCmd.RunE(initCmd, nil); err != nil {
			t.Fatalf("init attempt %d failed: %v", attempt+1, err)
		}
		var result map[string]interface{}
		if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
			t.Fatalf("expected JSON result, got %q: %v", stdout.String(), err)
		}
		if result["app_id"] != cfg.AppID {
			t.Errorf("init replaced existing App ID: %v", result)
		}
	}
	if connects.Load() != 0 || emails.Load() != 0 {
		t.Errorf("repeat initialization must not create an App or start email registration: connect=%d email=%d", connects.Load(), emails.Load())
	}
	data, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "tracker.global.js") != 1 || !strings.Contains(string(data), cfg.AppID) {
		t.Errorf("tracking must use the existing App ID exactly once: %s", data)
	}
	saved, err := config.GetLocalConfig(dir)
	if err != nil || saved == nil {
		t.Fatalf("load saved config: %v", err)
	}
	if saved.AppID != cfg.AppID || saved.Onboarding == nil || !saved.Onboarding.ContextCompleted {
		t.Errorf("repeat init lost existing project state: %+v", saved)
	}
	if saved.Assets == nil || !strings.Contains(strings.Join(saved.Assets.CreatedFiles, "\n"), "custom-context.json") {
		t.Error("repeat init discarded the existing asset manifest")
	}
}

func TestOnboardingInitMissingEntrypointIsNotSuccess(t *testing.T) {
	dir, stdout, _, emails := prepareOnboardingTest(t)
	if err := initCmd.RunE(initCmd, nil); err == nil {
		t.Fatal("init must fail when no executable frontend entrypoint was found")
	}
	if strings.Contains(stdout.String(), `"ok":true`) {
		t.Errorf("failed initialization emitted a successful result: %s", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".loopie.json")); err == nil {
		t.Error("failed entrypoint injection must not leave a partial .loopie.json behind")
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if emails.Load() != 0 {
		t.Error("failed initialization started email registration")
	}
}

func TestOnboardingInitManifestOnlyReportsIncompleteSDK(t *testing.T) {
	dir, stdout, _, _ := prepareOnboardingTest(t)
	initFramework = "vite"
	if err := os.Mkdir(filepath.Join(dir, "src"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"package.json": `{"name":"manifest-test","dependencies":{"vite":"^5.0.0"}}`,
		"src/main.ts":  "console.log('test');\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := initCmd.RunE(initCmd, nil); err != nil {
		t.Fatalf("manifest-only configuration failed: %v", err)
	}
	var result map[string]interface{}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["sdk_installed"] != false || result["setup_complete"] != false || result["warning"] == "" || result["warning"] == nil {
		t.Errorf("declaring a dependency must not report SDK installation as complete: %v", result)
	}
	saved, err := config.GetLocalConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved != nil && saved.Onboarding != nil && saved.Onboarding.SDKInstalled {
		t.Error("manifest-only mode marked the SDK installed before dependencies were installed")
	}
	if _, err := executeInjectOnly(dir); err != nil {
		t.Fatalf("entrypoint reinjection failed: %v", err)
	}
	saved, err = config.GetLocalConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved != nil && saved.Onboarding != nil && saved.Onboarding.SDKInstalled {
		t.Error("entrypoint injection marked a manifest-only SDK installed")
	}
	status := probeCurrentStatus(dir)
	if status.Project.SDKInstalled {
		t.Error("manual probe marked the declared but uninstalled SDK installed")
	}
	saved, err = config.GetLocalConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved != nil && saved.Onboarding != nil && saved.Onboarding.SDKInstalled {
		t.Error("manual probe persisted a false SDK installation state")
	}
	// Once the user's normal dependency installation completes, the dashboard
	// can recover from manifest-only mode using the physical package evidence.
	packageDir := filepath.Join(dir, "node_modules", "@loopie-sh", "sdk")
	if err := os.MkdirAll(packageDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packageDir, "package.json"), []byte(`{"name":"@loopie-sh/sdk","version":"1.0.0"}`), 0644); err != nil {
		t.Fatal(err)
	}
	status = probeCurrentStatus(dir)
	if !status.Project.SDKInstalled {
		t.Error("manual probe did not detect the subsequently installed SDK")
	}
	saved, err = config.GetLocalConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved != nil && saved.Onboarding != nil && saved.Onboarding.SDKInstalled {
		t.Error("manual probe persisted the recovered SDK installation state without an explicit write path")
	}
	// Explicit write paths (manual startup / active-project switch) persist the
	// recovered state; the read-only probe itself must not write to disk.
	backfillLocalOnboarding(dir)
	saved, err = config.GetLocalConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved == nil || saved.Onboarding == nil || !saved.Onboarding.SDKInstalled {
		t.Error("explicit onboarding backfill did not persist the recovered SDK installation state")
	}
}
