package cmd

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/output"
)

func TestProbeCurrentStatus(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}

	status := probeCurrentStatus(wd)
	if status.Scenario == "" {
		t.Errorf("expected non-empty scenario, got empty")
	}

	validScenarios := map[string]bool{
		"cli_ready":               true,
		"auth_pending":            true,
		"code_ready_auth_pending": true,
		"sdk_pending":             true,
		"context_pending":         true,
		"all_completed":           true,
	}

	if !validScenarios[status.Scenario] {
		t.Errorf("unexpected scenario: %s", status.Scenario)
	}

	if status.Account.Status == "" {
		t.Errorf("expected non-empty account status")
	}

	if len(status.InitSteps) != 3 {
		t.Errorf("expected 3 init steps, got %d", len(status.InitSteps))
	}

	if status.InitSteps[0].ID != "init_cli_install" || status.InitSteps[0].State != "completed" {
		t.Errorf("expected first step to be init_cli_install completed, got %+v", status.InitSteps[0])
	}
	if status.InitSteps[1].ID != "init_register_sdk" {
		t.Errorf("expected second step to be init_register_sdk, got %+v", status.InitSteps[1])
	}
	if status.InitSteps[2].ID != "init_bind_account" {
		t.Errorf("expected third step to be init_bind_account, got %+v", status.InitSteps[2])
	}

	if len(status.ManagedFiles) < 4 || len(status.ManagedFiles) > 8 {
		t.Errorf("expected between 4 and 8 managed files, got %d", len(status.ManagedFiles))
	}

	if status.UpdatedAt == "" {
		t.Errorf("expected non-empty UpdatedAt")
	}
}

func TestManualEndpoints(t *testing.T) {
	wd := t.TempDir()
	origActive := activeProjectDir
	t.Cleanup(func() { setActiveProjectDir(origActive) })

	mux := http.NewServeMux()
	registerManualRoutes(mux, wd)

	// Test GET /
	reqIndex := httptest.NewRequest("GET", "/", nil)
	reqIndex.Host = "127.0.0.1:14188"
	wIndex := httptest.NewRecorder()
	mux.ServeHTTP(wIndex, reqIndex)

	if wIndex.Code != http.StatusOK {
		t.Fatalf("GET / expected 200, got %d", wIndex.Code)
	}
	if wIndex.Header().Get("X-Frame-Options") != "DENY" {
		t.Errorf("GET / missing X-Frame-Options: DENY")
	}

	// Test GET /api/status
	reqStatus := httptest.NewRequest("GET", "/api/status", nil)
	reqStatus.Host = "127.0.0.1:14188"
	wStatus := httptest.NewRecorder()
	mux.ServeHTTP(wStatus, reqStatus)

	if wStatus.Code != http.StatusOK {
		t.Fatalf("GET /api/status expected 200, got %d", wStatus.Code)
	}
	if wStatus.Header().Get("X-Frame-Options") != "DENY" {
		t.Errorf("GET /api/status missing X-Frame-Options: DENY")
	}

	var resp UIStatusResponse
	if err := json.Unmarshal(wStatus.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to parse /api/status JSON: %v", err)
	}

	if resp.Scenario == "" {
		t.Errorf("expected non-empty scenario from /api/status")
	}
}

func TestManualSecurityBoundaries(t *testing.T) {
	wd := t.TempDir()
	otherDir := t.TempDir()
	origActive := activeProjectDir
	setActiveProjectDir(wd)
	t.Cleanup(func() {
		activeProjectMu.Lock()
		activeProjectDir = origActive
		activeProjectMu.Unlock()
	})

	mux := http.NewServeMux()
	registerManualRoutes(mux, wd)

	// 1. DNS Rebinding protection: non-loopback Host rejected
	for _, p := range []string{"/", "/api/status", "/locales/en.json"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Host = "evil.example.com"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("GET %s with non-loopback Host: expected 403, got %d", p, rec.Code)
		}
	}

	// 2. GET /api/status?dir=... must NOT mutate active directory
	reqMut := httptest.NewRequest(http.MethodGet, "/api/status?dir="+otherDir, nil)
	reqMut.Host = "127.0.0.1:14188"
	recMut := httptest.NewRecorder()
	mux.ServeHTTP(recMut, reqMut)
	if recMut.Code != http.StatusOK {
		t.Fatalf("GET /api/status expected 200, got %d", recMut.Code)
	}
	if got := getActiveProjectDir(wd); got != wd {
		t.Fatalf("GET /api/status mutated activeProjectDir to %q (want %q)", got, wd)
	}

	// 3. POST /api/active-project security checks
	for _, tc := range []struct {
		name        string
		origin      string
		contentType string
		body        string
		want        int
	}{
		{"cross_origin", "http://evil.invalid", "application/json", `{"dir":"` + filepath.ToSlash(otherDir) + `"}`, 403},
		{"non_json", "", "text/plain", `{"dir":"` + filepath.ToSlash(otherDir) + `"}`, 415},
		{"unc_backslash", "http://127.0.0.1:14188", "application/json", `{"dir":"\\\\192.0.2.1\\share"}`, 400},
		{"unc_slash", "http://127.0.0.1:14188", "application/json", `{"dir":"//192.0.2.1/share"}`, 400},
		{"missing_dir", "http://127.0.0.1:14188", "application/json", `{"dir":"` + filepath.ToSlash(filepath.Join(wd, "nonexistent")) + `"}`, 400},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/active-project", strings.NewReader(tc.body))
		req.Host = "127.0.0.1:14188"
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		req.Header.Set("Content-Type", tc.contentType)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s: expected %d, got %d (%s)", tc.name, tc.want, rec.Code, rec.Body.String())
		}
	}

	// Valid POST /api/active-project updates activeProjectDir
	validBody, _ := json.Marshal(map[string]string{"dir": otherDir})
	reqValid := httptest.NewRequest(http.MethodPost, "/api/active-project", strings.NewReader(string(validBody)))
	reqValid.Host = "127.0.0.1:14188"
	reqValid.Header.Set("Origin", "http://127.0.0.1:14188")
	reqValid.Header.Set("Content-Type", "application/json")
	recValid := httptest.NewRecorder()
	mux.ServeHTTP(recValid, reqValid)
	if recValid.Code != http.StatusOK {
		t.Fatalf("valid POST /api/active-project failed: %d %s", recValid.Code, recValid.Body.String())
	}
	if got := getActiveProjectDir(wd); got != otherDir {
		t.Fatalf("expected activeProjectDir %q, got %q", otherDir, got)
	}
}

func TestManualHTMLPrivacyAndXSSSanitization(t *testing.T) {
	htmlStr := string(assets.ManualHTML)
	for _, forbidden := range []string{
		"121." + "43.31.96",
		"121324219" + "@qq.com",
		"medusa-next",
		"localhost:3001/dashboard?tab=prompts",
		"initSwitcherWrap",
		"PRESET_INIT_STATES",
		"catch (_) {}",
	} {
		if strings.Contains(htmlStr, forbidden) {
			t.Errorf("ManualHTML still contains forbidden artifact %q", forbidden)
		}
	}
	for _, required := range []string{
		"offlineStatusBanner",
		"isSafeHttpURL",
		"renderOfflineDisconnectedState",
	} {
		if !strings.Contains(htmlStr, required) {
			t.Errorf("ManualHTML missing required hardening symbol %q", required)
		}
	}
}

func TestListenOnAvailablePort(t *testing.T) {
	listener, port, err := listenOnAvailablePort(14188)
	if err != nil {
		t.Fatalf("listenOnAvailablePort failed: %v", err)
	}
	defer listener.Close()

	if port < 14188 {
		t.Errorf("expected port >= 14188, got %d", port)
	}
}

func TestIsManualRunning(t *testing.T) {
	// 1. Closed port should return false.
	if isManualRunning(59987) {
		t.Errorf("expected false for closed port, got true")
	}

	// 2. Mock Loopie manual server should return true.
	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"scenario": "cli_ready",
		})
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	// Extract dynamically allocated port.
	addr := ts.Listener.Addr().(*net.TCPAddr)
	if !isManualRunning(addr.Port) {
		t.Errorf("expected true for active mock server port %d, got false", addr.Port)
	}

	// 3. Non-Loopie HTTP response should return false.
	nonLoopieMux := http.NewServeMux()
	nonLoopieMux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("Hello World"))
	})
	nonLoopieTs := httptest.NewServer(nonLoopieMux)
	defer nonLoopieTs.Close()

	nonAddr := nonLoopieTs.Listener.Addr().(*net.TCPAddr)
	if isManualRunning(nonAddr.Port) {
		t.Errorf("expected false for non-Loopie server on port %d, got true", nonAddr.Port)
	}
}

func TestLiveManualServer(t *testing.T) {
	wd := t.TempDir()
	origActive := activeProjectDir
	setActiveProjectDir(wd)
	t.Cleanup(func() { setActiveProjectDir(origActive) })

	mux := http.NewServeMux()
	registerManualRoutes(mux, wd)

	listener, port, err := listenOnAvailablePort(14188)
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer listener.Close()

	server := &http.Server{Handler: mux}
	errChan := make(chan error, 1)
	go func() {
		errChan <- server.Serve(listener)
	}()
	defer server.Close()

	select {
	case err := <-errChan:
		t.Fatalf("server.Serve exited early with error: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	if !isManualRunning(port) {
		t.Fatalf("expected isManualRunning to be true on live production routes port %d", port)
	}
}

func TestEmbeddedLocales(t *testing.T) {
	expectedLocales := []string{
		"en", "ja", "ko",
		"es", "pt-BR", "fr", "de", "it",
		"vi", "id-ID", "ar",
	}

	for _, lang := range expectedLocales {
		data, err := assets.GetLocale(lang)
		if err != nil {
			t.Errorf("GetLocale(%s) returned error: %v", lang, err)
			continue
		}
		if len(data) == 0 {
			t.Errorf("GetLocale(%s) returned empty data", lang)
		}

		var parsed map[string]interface{}
		if err := json.Unmarshal(data, &parsed); err != nil {
			t.Errorf("GetLocale(%s) failed to parse JSON: %v", lang, err)
		}
	}
}

func TestLocalesEndpoint(t *testing.T) {
	wd := t.TempDir()
	mux := http.NewServeMux()
	registerManualRoutes(mux, wd)

	// 1. Test 200 for en.json via production handler
	reqOK := httptest.NewRequest("GET", "/locales/en.json", nil)
	reqOK.Host = "127.0.0.1:14188"
	wOK := httptest.NewRecorder()
	mux.ServeHTTP(wOK, reqOK)

	if wOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for /locales/en.json, got %d", wOK.Code)
	}
	if ct := wOK.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("expected Content-Type application/json; charset=utf-8, got %s", ct)
	}

	// 2. Test 404 for nonexistent locale
	req404 := httptest.NewRequest("GET", "/locales/nonexistent.json", nil)
	req404.Host = "127.0.0.1:14188"
	w404 := httptest.NewRecorder()
	mux.ServeHTTP(w404, req404)
	if w404.Code != http.StatusNotFound {
		t.Errorf("expected 404 for nonexistent locale, got %d", w404.Code)
	}

	// 3. Test non-.json is rejected
	reqNonJSON := httptest.NewRequest("GET", "/locales/index.html", nil)
	reqNonJSON.Host = "127.0.0.1:14188"
	wNonJSON := httptest.NewRecorder()
	mux.ServeHTTP(wNonJSON, reqNonJSON)
	if wNonJSON.Code != http.StatusNotFound {
		t.Errorf("expected 404 for non-json file, got %d", wNonJSON.Code)
	}
}

func TestSpawnDetachedServerAndManualStop(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	binDir := t.TempDir()
	binName := "loopie"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(binDir, binName)
	buildCmd := exec.Command("go", "build", "-o", binPath, "..")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to compile real CLI binary for detached manual test: %v\n%s", err, string(out))
	}

	// Find a free ephemeral port
	l, testPort, err := listenOnAvailablePort(14299)
	if err != nil {
		t.Fatalf("listenOnAvailablePort failed: %v", err)
	}
	_ = l.Close()

	wd := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "manual.log")
	pid, err := spawnDetachedServer(binPath, testPort, wd, logPath)
	if err != nil {
		t.Fatalf("spawnDetachedServer failed: %v", err)
	}
	if pid <= 0 {
		t.Fatalf("expected positive child PID, got %d", pid)
	}
	t.Cleanup(func() {
		_ = stopProcessByPID(pid)
	})

	ready := false
	for i := 0; i < 25; i++ {
		if isManualRunning(testPort) {
			ready = true
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !ready {
		logBytes, _ := os.ReadFile(logPath)
		t.Fatalf("detached manual server (PID %d) did not become ready on port %d; log:\n%s", pid, testPort, string(logBytes))
	}

	if err := writeManualState(manualState{
		PID:        pid,
		Port:       testPort,
		StartedAt:  time.Now().UTC().Format(time.RFC3339),
		Executable: binPath,
	}); err != nil {
		t.Fatalf("writeManualState failed: %v", err)
	}

	// Test manual stop lifecycle
	var buf bytes.Buffer
	output.SetWriters(&buf, &buf)
	origJSON := output.IsJSONMode()
	output.SetJSONMode(true)
	t.Cleanup(func() {
		output.SetJSONMode(origJSON)
		output.SetWriters(os.Stdout, os.Stderr)
	})

	if err := manualStopCmd.RunE(manualStopCmd, nil); err != nil {
		t.Fatalf("manualStopCmd failed: %v", err)
	}
	var stopRes map[string]interface{}
	if err := json.Unmarshal(buf.Bytes(), &stopRes); err != nil {
		t.Fatalf("failed to parse manual stop JSON (%q): %v", buf.String(), err)
	}
	if stopRes["stopped"] != true || stopRes["status"] != "stopped" {
		t.Fatalf("expected stopped=true, got %+v", stopRes)
	}
	if isManualRunning(testPort) {
		t.Fatalf("expected manual server on port %d to be stopped", testPort)
	}
	if _, err := os.Stat(getManualStatePath()); !os.IsNotExist(err) {
		t.Fatalf("expected manual.state.json to be deleted after stop")
	}

	// Second stop when not running should honestly report stopped=false
	buf.Reset()
	if err := manualStopCmd.RunE(manualStopCmd, nil); err != nil {
		t.Fatalf("manualStopCmd when not running failed: %v", err)
	}
	var secondRes map[string]interface{}
	if err := json.Unmarshal(buf.Bytes(), &secondRes); err != nil {
		t.Fatalf("failed to parse second stop JSON: %v", err)
	}
	if secondRes["stopped"] != false || secondRes["status"] != "not_running" {
		t.Fatalf("expected stopped=false, status=not_running, got %+v", secondRes)
	}

	// manualCmd must reject unknown positional arguments
	if err := manualCmd.Args(manualCmd, []string{"bogus-subcommand"}); err == nil {
		t.Fatalf("expected manualCmd.Args to reject unknown positional argument")
	}
}

func TestProbeAutoResolvesWorkspaceSubproject(t *testing.T) {
	parentDir := t.TempDir()
	subDir := filepath.Join(parentDir, "09_nextjs-starter-medusa")
	if err := os.MkdirAll(filepath.Join(subDir, "node_modules", "@loopie-sh", "sdk"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "package.json"), []byte(`{"name":"sub-web","dependencies":{"@loopie-sh/sdk":"^1.0.0"}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "node_modules", "@loopie-sh", "sdk", "package.json"), []byte(`{"name":"@loopie-sh/sdk","version":"1.0.0"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "loopie.init.ts"), []byte(`import '@loopie-sh/sdk';`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveLocalConfig(&config.LocalConfig{
		AppID:   "app_sub_fixture",
		AppName: "Sub Fixture",
	}, subDir); err != nil {
		t.Fatal(err)
	}

	st := probeCurrentStatus(parentDir)
	if st.Project.Path != subDir {
		t.Errorf("expected Project.Path to be %s, got %s", subDir, st.Project.Path)
	}
	if !st.Project.SDKInstalled {
		t.Errorf("expected Project.SDKInstalled = true")
	}
}

func flattenLocaleKeys(prefix string, obj map[string]interface{}, out map[string]string, t *testing.T, lang string) {
	t.Helper()
	for k, v := range obj {
		fullKey := k
		if prefix != "" {
			fullKey = prefix + "." + k
		}
		switch val := v.(type) {
		case string:
			out[fullKey] = val
		case map[string]interface{}:
			flattenLocaleKeys(fullKey, val, out, t, lang)
		default:
			t.Errorf("locale %s key %q has unexpected JSON type %T", lang, fullKey, v)
		}
	}
}

func TestManualLocalesKeyAlignment(t *testing.T) {
	enRaw, err := assets.GetLocale("en")
	if err != nil {
		t.Fatalf("GetLocale(en) failed: %v", err)
	}
	var enObj map[string]interface{}
	if err := json.Unmarshal(enRaw, &enObj); err != nil {
		t.Fatalf("unmarshal en.json failed: %v", err)
	}
	enMap := make(map[string]string)
	flattenLocaleKeys("", enObj, enMap, t, "en")
	if len(enMap) == 0 {
		t.Fatal("en.json is empty")
	}

	locales := []string{"ar", "de", "en", "es", "fr", "id-ID", "it", "ja", "ko", "pt-BR", "vi"}
	for _, lang := range locales {
		raw, err := assets.GetLocale(lang)
		if err != nil {
			t.Fatalf("GetLocale(%s) failed: %v", lang, err)
		}
		var obj map[string]interface{}
		if err := json.Unmarshal(raw, &obj); err != nil {
			t.Fatalf("unmarshal %s.json failed: %v", lang, err)
		}
		m := make(map[string]string)
		flattenLocaleKeys("", obj, m, t, lang)
		for k := range enMap {
			v, ok := m[k]
			if !ok {
				t.Errorf("locale %s missing key %q", lang, k)
			} else if strings.TrimSpace(v) == "" {
				t.Errorf("locale %s has empty value for key %q", lang, k)
			}
		}
		for k := range m {
			if _, ok := enMap[k]; !ok {
				t.Errorf("locale %s has extra key %q not in en.json", lang, k)
			}
			if strings.HasPrefix(k, "pipeline.debug_") {
				t.Errorf("locale %s still contains leftover debug key %q", lang, k)
			}
		}
	}
}

func TestDualTrackOnboardingProbe(t *testing.T) {
	// 1. Track 1: explicit onboarding flags only (completed without physical artifacts).
	t.Run("FlagOnly", func(t *testing.T) {
		tempDir, err := os.MkdirTemp("", "loopie-dualtrack-flagonly-*")
		if err != nil {
			t.Fatalf("MkdirTemp failed: %v", err)
		}
		defer os.RemoveAll(tempDir)

		cfg := &config.LocalConfig{
			AppID:   "app_flag_test",
			AppName: "flag-test",
			Onboarding: &config.OnboardingStatus{
				SDKInstalled:     true,
				ContextCompleted: true,
			},
		}
		if err := config.SaveLocalConfig(cfg, tempDir); err != nil {
			t.Fatalf("SaveLocalConfig failed: %v", err)
		}

		st := probeCurrentStatus(tempDir)
		if !st.Project.SDKInstalled {
			t.Errorf("expected Project.SDKInstalled = true based on parameter flag")
		}
		if !st.Project.ContextCompleted {
			t.Errorf("expected Project.ContextCompleted = true based on parameter flag")
		}
		if st.InitSteps[1].State != "completed" {
			t.Errorf("expected init_register_sdk step to be completed, got %s", st.InitSteps[1].State)
		}
	})

	// 2. Track 2: physical artifact probe + self-healing (existing/cloned repo without flags).
	t.Run("FactWithSelfHealing", func(t *testing.T) {
		tempDir, err := os.MkdirTemp("", "loopie-dualtrack-fact-*")
		if err != nil {
			t.Fatalf("MkdirTemp failed: %v", err)
		}
		defer os.RemoveAll(tempDir)

		// Only app_id is present; no onboarding flags.
		cfg := &config.LocalConfig{
			AppID:   "app_fact_test",
			AppName: "fact-test",
		}
		if err := config.SaveLocalConfig(cfg, tempDir); err != nil {
			t.Fatalf("SaveLocalConfig failed: %v", err)
		}

		// Simulate real project with package.json dependency and context file.
		_ = os.WriteFile(filepath.Join(tempDir, "package.json"), []byte(`{"name":"fact-test","dependencies":{"@loopie-sh/sdk":"^1.0.0"}}`), 0644)
		sdkDir := filepath.Join(tempDir, "node_modules", "@loopie-sh", "sdk")
		if err := os.MkdirAll(sdkDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sdkDir, "package.json"), []byte(`{"name":"@loopie-sh/sdk","version":"1.0.0"}`), 0644); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(tempDir, "loopie.init.ts"), []byte(`import '@loopie-sh/sdk';`), 0644)
		contextsDir := filepath.Join(tempDir, ".loopie", "contexts")
		_ = os.MkdirAll(contextsDir, 0755)
		_ = os.WriteFile(filepath.Join(contextsDir, "app_fact_test.json"), []byte(`{}`), 0644)

		st := probeCurrentStatus(tempDir)
		if !st.Project.SDKInstalled {
			t.Errorf("expected Project.SDKInstalled = true based on physical files")
		}
		if !st.Project.ContextCompleted {
			t.Errorf("expected Project.ContextCompleted = true based on physical files")
		}
		if st.InitSteps[1].State != "completed" {
			t.Errorf("expected init_register_sdk step to be completed, got %s", st.InitSteps[1].State)
		}

		// Status probing must stay read-only: no onboarding fields were persisted.
		savedCfg, err := config.GetLocalConfig(tempDir)
		if err != nil {
			t.Fatalf("GetLocalConfig failed: %v", err)
		}
		if savedCfg.Onboarding != nil && (savedCfg.Onboarding.SDKInstalled || savedCfg.Onboarding.ContextCompleted) {
			t.Fatalf("probeCurrentStatus persisted onboarding state: %+v", savedCfg.Onboarding)
		}

		// Explicit write paths (manual startup / active-project switch) backfill onboarding.
		backfillLocalOnboarding(tempDir)
		savedCfg, err = config.GetLocalConfig(tempDir)
		if err != nil {
			t.Fatalf("GetLocalConfig failed: %v", err)
		}
		if savedCfg.Onboarding == nil {
			t.Fatalf("expected Onboarding status to be backfilled, got nil")
		}
		if !savedCfg.Onboarding.SDKInstalled || !savedCfg.Onboarding.ContextCompleted {
			t.Errorf("expected backfilled Onboarding fields to be true, got %+v", savedCfg.Onboarding)
		}
	})
}

func TestActiveProjectSwitchBackfillsOnboarding(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	wd := t.TempDir()
	other := t.TempDir()
	appID := "app_switch_backfill"
	if err := config.SaveLocalConfig(&config.LocalConfig{AppID: appID, AppName: "Switch App"}, other); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "package.json"), []byte(`{"name":"switch","dependencies":{"@loopie-sh/sdk":"^1.0.0"}}`), 0644); err != nil {
		t.Fatal(err)
	}
	sdkDir := filepath.Join(other, "node_modules", "@loopie-sh", "sdk")
	if err := os.MkdirAll(sdkDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdkDir, "package.json"), []byte(`{"name":"@loopie-sh/sdk","version":"1.0.0"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "loopie.init.ts"), []byte(`import '@loopie-sh/sdk';`), 0644); err != nil {
		t.Fatal(err)
	}
	contextsDir := filepath.Join(other, ".loopie", "contexts")
	if err := os.MkdirAll(contextsDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(contextsDir, appID+".json"), []byte(`{}`), 0644); err != nil {
		t.Fatal(err)
	}

	origActive := activeProjectDir
	setActiveProjectDir(wd)
	t.Cleanup(func() {
		activeProjectMu.Lock()
		activeProjectDir = origActive
		activeProjectMu.Unlock()
	})

	mux := http.NewServeMux()
	registerManualRoutes(mux, wd)

	// GET /api/status alone stays read-only.
	reqStatus := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	reqStatus.Host = "127.0.0.1:14188"
	recStatus := httptest.NewRecorder()
	mux.ServeHTTP(recStatus, reqStatus)
	if recStatus.Code != http.StatusOK {
		t.Fatalf("GET /api/status expected 200, got %d", recStatus.Code)
	}

	// Switching the active project explicitly backfills onboarding flags.
	body, _ := json.Marshal(map[string]string{"dir": other})
	req := httptest.NewRequest(http.MethodPost, "/api/active-project", strings.NewReader(string(body)))
	req.Host = "127.0.0.1:14188"
	req.Header.Set("Origin", "http://127.0.0.1:14188")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/active-project expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	saved, err := config.GetLocalConfig(other)
	if err != nil {
		t.Fatalf("GetLocalConfig failed: %v", err)
	}
	if saved.Onboarding == nil || !saved.Onboarding.SDKInstalled || !saved.Onboarding.ContextCompleted {
		t.Fatalf("expected active-project switch to backfill onboarding, got %+v", saved.Onboarding)
	}
}

func TestM53_StatusEndpointDoesNotWriteDisk(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	dir := t.TempDir()
	appID := "app_status_readonly"
	// Legacy project: .loopie.json exists but carries no onboarding flags.
	if err := config.SaveLocalConfig(&config.LocalConfig{AppID: appID, AppName: "Readonly Status App"}, dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"readonly","dependencies":{"@loopie-sh/sdk":"^1.0.0"}}`), 0644); err != nil {
		t.Fatal(err)
	}
	sdkDir := filepath.Join(dir, "node_modules", "@loopie-sh", "sdk")
	if err := os.MkdirAll(sdkDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdkDir, "package.json"), []byte(`{"name":"@loopie-sh/sdk","version":"1.0.0"}`), 0644); err != nil {
		t.Fatal(err)
	}
	contextsDir := filepath.Join(dir, ".loopie", "contexts")
	if err := os.MkdirAll(contextsDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(contextsDir, appID+".json"), []byte(`{}`), 0644); err != nil {
		t.Fatal(err)
	}

	origActive := activeProjectDir
	setActiveProjectDir(dir)
	t.Cleanup(func() {
		activeProjectMu.Lock()
		activeProjectDir = origActive
		activeProjectMu.Unlock()
	})

	mux := http.NewServeMux()
	registerManualRoutes(mux, dir)

	before := snapshotTree(t, dir)
	reqStatus := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	reqStatus.Host = "127.0.0.1:14188"
	recStatus := httptest.NewRecorder()
	mux.ServeHTTP(recStatus, reqStatus)
	if recStatus.Code != http.StatusOK {
		t.Fatalf("GET /api/status expected 200, got %d: %s", recStatus.Code, recStatus.Body.String())
	}
	assertSameTree(t, before, snapshotTree(t, dir))

	saved, err := config.GetLocalConfig(dir)
	if err != nil {
		t.Fatalf("GetLocalConfig failed: %v", err)
	}
	if saved.Onboarding != nil && (saved.Onboarding.SDKInstalled || saved.Onboarding.ContextCompleted) {
		t.Fatalf("GET /api/status persisted onboarding flags: %+v", saved.Onboarding)
	}
}

func TestOnboardingSkipButtonInHTML(t *testing.T) {
	htmlStr := string(assets.ManualHTML)

	// Verify skip link markup and container nodes.
	if !strings.Contains(htmlStr, `id="onboardingSkipFooter"`) {
		t.Errorf("expected HTML to contain onboardingSkipFooter")
	}
	if !strings.Contains(htmlStr, `id="btnSkipOnboarding"`) {
		t.Errorf("expected HTML to contain btnSkipOnboarding")
	}
	if !strings.Contains(htmlStr, `onclick="skipOnboarding(event)"`) {
		t.Errorf("expected HTML to contain skipOnboarding click handler")
	}
	if !strings.Contains(htmlStr, `data-i18n="onboarding.skip_to_dashboard"`) {
		t.Errorf("expected HTML to contain data-i18n attribute for skip link")
	}

	// Verify all supported locale bundles include onboarding.skip_to_dashboard.
	for _, lang := range []string{"en", "ja", "ko", "fr", "es", "de", "it", "pt-BR", "ar", "id-ID", "vi"} {
		locData, err := assets.GetLocale(lang)
		if err != nil {
			t.Errorf("GetLocale(%s) failed: %v", lang, err)
			continue
		}
		var dict map[string]interface{}
		if err := json.Unmarshal(locData, &dict); err != nil {
			t.Errorf("failed to unmarshal locale %s: %v", lang, err)
			continue
		}
		if val, ok := dict["onboarding.skip_to_dashboard"].(string); !ok || val == "" {
			t.Errorf("locale %s is missing onboarding.skip_to_dashboard key", lang)
		}
	}
}
