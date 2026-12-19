package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/loopie/cli/pkg/account"
	"github.com/loopie/cli/pkg/auth"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
)

func TestValidateBrowserURL(t *testing.T) {
	for _, okURL := range []string{
		"https://loopie.one/login?cli_port=1234&state=abc",
		"http://127.0.0.1:14188",
		"http://localhost:8080/callback",
	} {
		if err := validateBrowserURL(okURL); err != nil {
			t.Errorf("validateBrowserURL(%q) returned unexpected error: %v", okURL, err)
		}
	}

	for _, badURL := range []string{
		"",
		"javascript:alert(1)",
		"file:///C:/Windows/System32/calc.exe",
		"cmd://whoami",
		"https://loopie.one/login\r\n&calc.exe",
		"https://loopie.one/login\x00",
		"https:///missing-host",
		"https://loopie.one/login?a=1 2",
		`https://loopie.one/login?a="1"`,
		`https://loopie.one/login\evil`,
		"https://loopie.one/login?a=<script>",
		"https://loopie.one/login?a=1>2",
	} {
		if err := validateBrowserURL(badURL); err == nil {
			t.Errorf("validateBrowserURL(%q) should have failed", badURL)
		}
	}
}

func TestOAuthLoginHandlerStateAndIdempotency(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	resChan := make(chan authCallbackResult, 2)
	errChan := make(chan error, 2)
	handler := newAuthLoginHandler("expected_high_entropy_state", resChan, errChan)

	// 1. Missing or wrong state -> 403, does not abort listener (errChan/resChan empty)
	for _, urlPath := range []string{
		"/?secret=sk_live_1234567890",
		"/?secret=sk_live_1234567890&state=wrong_state",
	} {
		req := httptest.NewRequest(http.MethodGet, urlPath, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("GET %s: expected 403, got %d", urlPath, rec.Code)
		}
		select {
		case e := <-errChan:
			t.Fatalf("state mismatch should not send to errChan: %v", e)
		case r := <-resChan:
			t.Fatalf("state mismatch should not send to resChan: %+v", r)
		default:
		}
	}

	// 2. Valid state + valid secret -> 200 and saves credentials
	reqOK := httptest.NewRequest(http.MethodGet, "/callback?secret=sk_oauth_secret_123&email=user@example.com&user_id=u_1&state=expected_high_entropy_state", nil)
	recOK := httptest.NewRecorder()
	handler.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK || !strings.Contains(recOK.Body.String(), "Authorization Successful") {
		t.Fatalf("expected 200 Authorization Successful, got %d %s", recOK.Code, recOK.Body.String())
	}
	select {
	case got := <-resChan:
		if got.Secret != "sk_oauth_secret_123" || got.Email != "user@example.com" {
			t.Fatalf("unexpected callback result: %+v", got)
		}
	default:
		t.Fatal("expected resChan to receive auth result")
	}

	// 3. Replay with valid state -> 409 conflict, does not overwrite
	reqReplay := httptest.NewRequest(http.MethodGet, "/callback?secret=sk_other_secret&email=other@example.com&state=expected_high_entropy_state", nil)
	recReplay := httptest.NewRecorder()
	handler.ServeHTTP(recReplay, reqReplay)
	if recReplay.Code != http.StatusConflict {
		t.Fatalf("expected 409 on replay, got %d", recReplay.Code)
	}
}

func TestOAuthLoginHandlerSaveFailureDoesNotReportSuccess(t *testing.T) {
	blockerDir := t.TempDir()
	// Create a regular file at .loopie so SaveSecretToGlobal fails on MkdirAll/WriteFile
	if err := os.WriteFile(filepath.Join(blockerDir, ".loopie"), []byte("not-a-dir"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", blockerDir)
	t.Setenv("USERPROFILE", blockerDir)

	resChan := make(chan authCallbackResult, 1)
	errChan := make(chan error, 1)
	handler := newAuthLoginHandler("state123", resChan, errChan)

	req := httptest.NewRequest(http.MethodGet, "/?secret=sk_fail&email=a@b.com&state=state123", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 when credential write fails, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "Authorization Successful") {
		t.Fatal("returned Authorization Successful despite write failure")
	}
	select {
	case <-errChan:
	default:
		t.Fatal("expected error in errChan when credential write fails")
	}
}

func TestAuthLogoutClearsAllCredentialsAndCaches(t *testing.T) {
	home := t.TempDir()
	work := t.TempDir()
	origWd, _ := os.Getwd()
	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWd) })

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOOPIE_ACCESS_SECRET", "")
	t.Setenv("LOOPIE_MCP_TOKEN", "")

	if err := auth.SaveSecretToGlobal("sk_active_secret_1234", "active@example.com", "u_1"); err != nil {
		t.Fatal(err)
	}
	if err := account.SaveAccessSecret("second@example.com", "sk_second_secret_5678", "u_2"); err != nil {
		t.Fatal(err)
	}
	if err := account.SwitchAccount("active@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := account.SaveCachedApps([]account.CachedApp{{AppID: "app_1", AppName: "App 1"}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "loopie.env"), []byte("LOOPIE_ACCESS_SECRET=sk_env\n"), 0600); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	output.SetWriters(&buf, &buf)
	origJSON := output.IsJSONMode()
	output.SetJSONMode(true)
	t.Cleanup(func() {
		output.SetJSONMode(origJSON)
		output.SetWriters(os.Stdout, os.Stderr)
		authLogoutAllFlag = false
	})

	// 1. Single logout removes active account and puts CLI into logged-out state
	authLogoutAllFlag = false
	if err := authLogoutCmd.RunE(authLogoutCmd, nil); err != nil {
		t.Fatalf("authLogoutCmd failed: %v", err)
	}
	if res := auth.ResolveSecret(""); res.IsPresent {
		t.Fatalf("expected unauthenticated state after logout, got %+v", res)
	}
	if _, err := os.Stat(filepath.Join(work, "loopie.env")); !os.IsNotExist(err) {
		t.Fatal("expected loopie.env to be removed on logout")
	}
	if apps := account.GetCachedApps(); len(apps) != 0 {
		t.Fatalf("expected apps cache to be cleared on logout, got %+v", apps)
	}

	// 2. Logout --all clears remaining accounts
	if err := account.SwitchAccount("second@example.com"); err != nil {
		t.Fatal(err)
	}
	authLogoutAllFlag = true
	if err := authLogoutCmd.RunE(authLogoutCmd, nil); err != nil {
		t.Fatalf("authLogoutCmd --all failed: %v", err)
	}
	reg, err := account.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Accounts) != 0 || reg.CurrentAccount != "" {
		t.Fatalf("expected all accounts cleared after --all, got %+v", reg)
	}
}

func TestAuthLoginReadsPersistentSecretFlag(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOOPIE_ACCESS_SECRET", "")

	var buf bytes.Buffer
	output.SetWriters(&buf, &buf)
	origJSON := output.IsJSONMode()
	output.SetJSONMode(true)
	oldSecret := secretFlag
	oldAuthSecret := authSecretFlag
	oldAPI := apiURLFlag
	t.Cleanup(func() {
		secretFlag = oldSecret
		authSecretFlag = oldAuthSecret
		apiURLFlag = oldAPI
		output.SetJSONMode(origJSON)
		output.SetWriters(os.Stdout, os.Stderr)
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"email":"flag@example.com","user_id":"u_flag"}`))
	}))
	defer srv.Close()

	apiURLFlag = srv.URL
	secretFlag = "sk_persistent_flag_secret_123456"
	authSecretFlag = ""

	if err := authLoginCmd.RunE(authLoginCmd, nil); err != nil {
		t.Fatalf("authLoginCmd with persistent --secret failed: %v", err)
	}
	var outMap map[string]any
	if err := json.Unmarshal(buf.Bytes(), &outMap); err != nil {
		t.Fatalf("expected JSON output, got %q: %v", buf.String(), err)
	}
	if outMap["ok"] != true || outMap["email"] != "flag@example.com" {
		t.Fatalf("unexpected login output: %+v", outMap)
	}
	if got := auth.ResolveSecret(""); !got.IsPresent || got.Secret != "sk_persistent_flag_secret_123456" {
		t.Fatalf("expected saved secret, got %+v", got)
	}
}

func TestPlaintextHTTPBlockedByDefault(t *testing.T) {
	oldAPI := apiURLFlag
	oldAllow := allowInsecureHTTPFlag
	t.Cleanup(func() {
		apiURLFlag = oldAPI
		allowInsecureHTTPFlag = oldAllow
	})
	t.Setenv("LOOPIE_ALLOW_INSECURE_HTTP", "")

	apiURLFlag = "http://remote-test.example.com"
	allowInsecureHTTPFlag = false
	if _, err := GetAPIClient(); err == nil {
		t.Fatal("expected non-loopback http:// to be rejected by default")
	}

	allowInsecureHTTPFlag = true
	if _, err := GetAPIClient(); err != nil {
		t.Fatalf("expected --allow-insecure-http to permit http://, got %v", err)
	}

	allowInsecureHTTPFlag = false
	t.Setenv("LOOPIE_ALLOW_INSECURE_HTTP", "1")
	if _, err := GetAPIClient(); err != nil {
		t.Fatalf("expected LOOPIE_ALLOW_INSECURE_HTTP=1 to permit http://, got %v", err)
	}

	t.Setenv("LOOPIE_ALLOW_INSECURE_HTTP", "")
	apiURLFlag = "http://127.0.0.1:8080"
	if _, err := GetAPIClient(); err != nil {
		t.Fatalf("expected loopback http://127.0.0.1 to be permitted by default, got %v", err)
	}
}

func TestAuthBindThreeStateAndNoFakeOffline(t *testing.T) {
	home := t.TempDir()
	work := t.TempDir()
	origWd, _ := os.Getwd()
	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWd) })

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOOPIE_ACCESS_SECRET", "")
	t.Setenv("LOOPIE_MCP_TOKEN", "")

	var capturedBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &capturedBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"loopie_env":"LOOPIE_MCP_TOKEN=mcp_bind_tok_123\n"}`))
	}))
	defer srv.Close()

	var buf bytes.Buffer
	output.SetWriters(&buf, &buf)
	origJSON := output.IsJSONMode()
	output.SetJSONMode(true)
	oldAPI := apiURLFlag
	oldEmail := authEmailFlag
	t.Cleanup(func() {
		apiURLFlag = oldAPI
		authEmailFlag = oldEmail
		output.SetJSONMode(origJSON)
		output.SetWriters(os.Stdout, os.Stderr)
	})

	// Seed another active account first to verify SwitchAccount switches to newly bound email
	_ = account.SaveAccessSecret("prev@example.com", "sk_prev_123", "u_prev")
	_ = account.SwitchAccount("prev@example.com")

	apiURLFlag = srv.URL
	authEmailFlag = "newmagic@example.com"
	if err := authBindCmd.RunE(authBindCmd, nil); err != nil {
		t.Fatalf("authBindCmd failed: %v", err)
	}

	if capturedBody["device_os"] != runtime.GOOS {
		t.Errorf("expected device_os %q, got %v", runtime.GOOS, capturedBody["device_os"])
	}
	reg, err := account.Load()
	if err != nil {
		t.Fatal(err)
	}
	if reg.CurrentAccount != "newmagic@example.com" {
		t.Fatalf("expected CurrentAccount switched to newmagic@example.com, got %q", reg.CurrentAccount)
	}
	entry := reg.Accounts["newmagic@example.com"]
	if entry == nil || entry.DeviceToken != "mcp_bind_tok_123" || entry.AccessSecret != "" {
		t.Fatalf("expected mcp token strictly in DeviceToken and empty AccessSecret, got %+v", entry)
	}
	if entry.DeviceTokenStatus != account.DeviceStatusPendingActivation {
		t.Fatalf("expected status %s right after bind, got %q", account.DeviceStatusPendingActivation, entry.DeviceTokenStatus)
	}

	// Offline / unreachable server must return ExitNetworkError and must NOT pollute .loopie.json
	apiURLFlag = "http://127.0.0.1:59998"
	err = authBindCmd.RunE(authBindCmd, nil)
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) || appErr.ExitCode != exitcode.ExitNetworkError {
		t.Fatalf("expected ExitNetworkError when offline, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(work, config.LOCAL_CONFIG_FILE)); !os.IsNotExist(statErr) {
		t.Fatalf("offline auth bind must not write .loopie.json")
	}
}

func TestOptimisticFirstTryPromotionAnd401Isolation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOOPIE_ACCESS_SECRET", "")
	t.Setenv("LOOPIE_MCP_TOKEN", "")

	email := "optimistic@example.com"
	if err := account.SaveDeviceToken(email, "mcp_opt_tok_12345", ""); err != nil {
		t.Fatal(err)
	}
	if err := account.SwitchAccount(email); err != nil {
		t.Fatal(err)
	}

	var statusCode atomicInt
	var meAuthenticated atomicInt
	statusCode.Store(http.StatusUnauthorized)
	meAuthenticated.Store(0)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/me" {
			w.WriteHeader(http.StatusOK)
			if meAuthenticated.Load() == 1 {
				_, _ = w.Write([]byte(`{"authenticated":true,"user_id":"u_opt","email":"optimistic@example.com"}`))
			} else {
				_, _ = w.Write([]byte(`{"authenticated":false,"user_id":null,"email":null}`))
			}
			return
		}
		code := int(statusCode.Load())
		w.WriteHeader(code)
		if code >= 400 {
			_, _ = w.Write([]byte(`{"error":"Unauthorized"}`))
			return
		}
		_, _ = w.Write([]byte(`{"apps":[{"app_id":"app_1"}]}`))
	}))
	defer srv.Close()

	oldAPI := apiURLFlag
	oldSecret := secretFlag
	t.Cleanup(func() {
		apiURLFlag = oldAPI
		secretFlag = oldSecret
	})
	apiURLFlag = srv.URL
	secretFlag = ""

	// 1. Pending activation + 401 -> stays pending_activation and returns helpful guidance
	client, err := RequireAuthenticatedClient()
	if err != nil {
		t.Fatalf("pending_activation should not be blocked locally: %v", err)
	}
	_, err = client.ListApps()
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) || appErr.ExitCode != exitcode.ExitAuthRequired {
		t.Fatalf("expected ExitAuthRequired on 401, got %v", err)
	}
	if !strings.Contains(appErr.Message, "loopie auth login") {
		t.Errorf("expected guidance mentioning loopie auth login, got %q", appErr.Message)
	}
	entry, _ := account.GetCurrentEntry()
	if entry.DeviceTokenStatus != account.DeviceStatusPendingActivation {
		t.Fatalf("expected status to remain pending_activation after 401, got %q", entry.DeviceTokenStatus)
	}

	// 1b. Pending activation + 200 on /api/apps BUT /api/me authenticated=false -> MUST stay pending_activation
	statusCode.Store(http.StatusOK)
	meAuthenticated.Store(0)
	client, err = RequireAuthenticatedClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListApps(); err != nil {
		t.Fatalf("expected ListApps call to return response: %v", err)
	}
	entry, _ = account.GetCurrentEntry()
	if entry.DeviceTokenStatus != account.DeviceStatusPendingActivation {
		t.Fatalf("expected status to remain pending_activation when /api/me authenticated=false, got %q", entry.DeviceTokenStatus)
	}

	// 2. Pending activation + 200 + /api/me authenticated=true -> automatically promoted to approved
	meAuthenticated.Store(1)
	client, err = RequireAuthenticatedClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.ListApps(); err != nil {
		t.Fatalf("expected ListApps to succeed on 200: %v", err)
	}
	entry, _ = account.GetCurrentEntry()
	if entry.DeviceTokenStatus != account.DeviceStatusApproved {
		t.Fatalf("expected optimistic promotion to approved, got %q", entry.DeviceTokenStatus)
	}

	// 3. Explicit --secret <wrong> getting 401 must NOT mark approved account as expired
	statusCode.Store(http.StatusUnauthorized)
	secretFlag = "sk_wrong_probe"
	client, err = RequireAuthenticatedClient()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = client.ListApps()
	entry, _ = account.GetCurrentEntry()
	if entry.DeviceTokenStatus != account.DeviceStatusApproved {
		t.Fatalf("wrong --secret 401 must not damage approved account, got %q", entry.DeviceTokenStatus)
	}

	// 4. Approved device_token getting 401 DOES transition to expired
	secretFlag = ""
	client, err = RequireAuthenticatedClient()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = client.ListApps()
	entry, _ = account.GetCurrentEntry()
	if entry.DeviceTokenStatus != account.DeviceStatusExpired {
		t.Fatalf("expected approved device_token 401 to mark expired, got %q", entry.DeviceTokenStatus)
	}
}

type atomicInt struct {
	v int32
}

func (a *atomicInt) Store(v int32) { a.v = v }
func (a *atomicInt) Load() int32   { return a.v }

func TestAuthSetValidationOfflineAndSecretSaveFlag(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOOPIE_ACCESS_SECRET", "")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/me" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid secret"}`))
			return
		}
		if r.URL.Path == "/api/auth/api-keys" && r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"api_key":"sk_created_999","api_key_id":"k_1","api_key_preview":"sk_cre...999"}`))
			return
		}
	}))
	defer srv.Close()

	var buf bytes.Buffer
	output.SetWriters(&buf, &buf)
	origJSON := output.IsJSONMode()
	output.SetJSONMode(true)
	oldAPI := apiURLFlag
	oldAuthSec := authSecretFlag
	oldOff := authSetOfflineFlag
	oldSetEmail := authSetEmailFlag
	oldSave := authSecretSaveFlag
	t.Cleanup(func() {
		apiURLFlag = oldAPI
		authSecretFlag = oldAuthSec
		authSetOfflineFlag = oldOff
		authSetEmailFlag = oldSetEmail
		authSecretSaveFlag = oldSave
		output.SetJSONMode(origJSON)
		output.SetWriters(os.Stdout, os.Stderr)
	})

	apiURLFlag = srv.URL

	// Invalid secret online -> rejected, nothing saved
	authSetOfflineFlag = false
	authSecretFlag = "sk_invalid_test"
	if err := authSetCmd.RunE(authSetCmd, nil); err == nil {
		t.Fatal("expected auth set with invalid secret to fail")
	}
	if res := auth.ResolveSecret(""); res.IsPresent {
		t.Fatalf("invalid secret must not be saved, got %+v", res)
	}

	// Offline without email -> rejected
	authSetOfflineFlag = true
	authSetEmailFlag = ""
	if err := authSetCmd.RunE(authSetCmd, nil); err == nil {
		t.Fatal("expected auth set --offline without --email to fail")
	}

	// Offline with email -> saved & active
	authSetEmailFlag = "offline@example.com"
	authSecretFlag = "sk_offline_valid_123"
	if err := authSetCmd.RunE(authSetCmd, nil); err != nil {
		t.Fatalf("auth set --offline --email failed: %v", err)
	}
	if res := auth.ResolveSecret(""); !res.IsPresent || res.Secret != "sk_offline_valid_123" {
		t.Fatalf("expected offline secret saved, got %+v", res)
	}

	// auth secret create without --save -> does NOT overwrite sk_offline_valid_123
	authSecretSaveFlag = false
	if err := authSecretCmd.RunE(authSecretCmd, []string{"create"}); err != nil {
		t.Fatalf("auth secret create failed: %v", err)
	}
	if res := auth.ResolveSecret(""); res.Secret != "sk_offline_valid_123" {
		t.Fatalf("auth secret create without --save overwrote credential: %+v", res)
	}

	// auth secret create --save -> updates current account
	authSecretSaveFlag = true
	if err := authSecretCmd.RunE(authSecretCmd, []string{"create"}); err != nil {
		t.Fatalf("auth secret create --save failed: %v", err)
	}
	if res := auth.ResolveSecret(""); res.Secret != "sk_created_999" {
		t.Fatalf("auth secret create --save did not update current account: %+v", res)
	}
}

func TestAuthImportRolesAndClean(t *testing.T) {
	home := t.TempDir()
	work := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOOPIE_ACCESS_SECRET", "")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer sk_bad" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"bad key"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"email":"imported@example.com","user_id":"u_imp"}`))
	}))
	defer srv.Close()

	var buf bytes.Buffer
	output.SetWriters(&buf, &buf)
	origJSON := output.IsJSONMode()
	output.SetJSONMode(true)
	oldAPI := apiURLFlag
	oldClean := authImportCleanFlag
	t.Cleanup(func() {
		apiURLFlag = oldAPI
		authImportCleanFlag = oldClean
		output.SetJSONMode(origJSON)
		output.SetWriters(os.Stdout, os.Stderr)
	})
	apiURLFlag = srv.URL

	badEnv := filepath.Join(work, "bad.env")
	_ = os.WriteFile(badEnv, []byte("LOOPIE_ACCOUNT_EMAIL=imported@example.com\nLOOPIE_ACCESS_SECRET=sk_bad\n"), 0600)
	authImportCleanFlag = true
	if err := authImportCmd.RunE(authImportCmd, []string{badEnv}); err == nil {
		t.Fatal("expected auth import with invalid secret to fail")
	}
	if _, statErr := os.Stat(badEnv); os.IsNotExist(statErr) {
		t.Fatal("failed import must not delete source env file")
	}

	goodEnv := filepath.Join(work, "good.env")
	_ = os.WriteFile(goodEnv, []byte("LOOPIE_ACCOUNT_EMAIL=imported@example.com\nLOOPIE_ACCESS_SECRET=sk_good_123\nLOOPIE_MCP_TOKEN=mcp_good_456\n"), 0600)
	buf.Reset()
	if err := authImportCmd.RunE(authImportCmd, []string{goodEnv}); err != nil {
		t.Fatalf("auth import failed: %v", err)
	}
	var outMap map[string]any
	if err := json.Unmarshal(buf.Bytes(), &outMap); err != nil {
		t.Fatalf("invalid JSON from auth import: %v (%s)", err, buf.String())
	}
	if outMap["cleaned"] != true {
		t.Fatalf("expected cleaned=true, got %+v", outMap)
	}
	if _, statErr := os.Stat(goodEnv); !os.IsNotExist(statErr) {
		t.Fatal("expected good.env to be removed after --clean")
	}
	entry, _ := account.GetCurrentEntry()
	if entry == nil || entry.AccessSecret != "sk_good_123" || entry.DeviceToken != "mcp_good_456" {
		t.Fatalf("expected separated AccessSecret and DeviceToken, got %+v", entry)
	}
}

func TestAuthLoginTimeoutJSONSingleCleanLine(t *testing.T) {
	var buf bytes.Buffer
	output.SetWriters(&buf, &buf)
	origJSON := output.IsJSONMode()
	output.SetJSONMode(true)
	oldAPI := apiURLFlag
	oldSecret := secretFlag
	oldAuthSec := authSecretFlag
	oldBrowser := authLoginBrowser
	oldTimeout := authLoginTimeout
	t.Cleanup(func() {
		apiURLFlag = oldAPI
		secretFlag = oldSecret
		authSecretFlag = oldAuthSec
		authLoginBrowser = oldBrowser
		authLoginTimeout = oldTimeout
		output.SetJSONMode(origJSON)
		output.SetWriters(os.Stdout, os.Stderr)
	})

	apiURLFlag = "https://loopie.one"
	secretFlag = ""
	authSecretFlag = ""
	authLoginBrowser = false
	authLoginTimeout = 50 * time.Millisecond

	err := authLoginCmd.RunE(authLoginCmd, nil)
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) || appErr.ExitCode != exitcode.ExitNetworkError {
		t.Fatalf("expected ExitNetworkError on timeout, got %v", err)
	}

	// Stdout must contain ONLY the listening JSON line (no duplicate failEvent before handleError)
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected exactly 1 JSON line before handleError, got %d: %q", len(lines), buf.String())
	}
	var ev map[string]any
	if jErr := json.Unmarshal([]byte(lines[0]), &ev); jErr != nil || ev["event"] != "listening" {
		t.Fatalf("expected valid listening JSON line, got %q (err=%v)", lines[0], jErr)
	}
}

func TestDoctorLocalConfigFailAndCredentialsEmail(t *testing.T) {
	home := t.TempDir()
	work := t.TempDir()
	origWd, _ := os.Getwd()
	if err := os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWd) })

	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	_ = account.SaveAccessSecret("cred@example.com", "sk_doc_123", "u_doc")
	_ = account.SwitchAccount("cred@example.com")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	var buf bytes.Buffer
	output.SetWriters(&buf, &buf)
	origJSON := output.IsJSONMode()
	output.SetJSONMode(true)
	oldAPI := apiURLFlag
	t.Cleanup(func() {
		apiURLFlag = oldAPI
		output.SetJSONMode(origJSON)
		output.SetWriters(os.Stdout, os.Stderr)
	})
	apiURLFlag = srv.URL

	if err := doctorCmd.RunE(doctorCmd, nil); err != nil {
		t.Fatalf("doctorCmd failed: %v", err)
	}
	var report map[string]any
	if err := json.Unmarshal(buf.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	checks := report["checks"].(map[string]any)
	localCheck := checks["local_config"].(map[string]any)
	if localCheck["status"] == "fail" && report["ok"] == true {
		t.Fatalf("contradiction: local_config is fail but ok is true: %+v", report)
	}
	if report["ok"] != false || report["overall"] != "unhealthy" {
		t.Fatalf("expected ok=false, overall=unhealthy when local_config fails, got ok=%v overall=%v", report["ok"], report["overall"])
	}
	emailCheck := checks["email_binding"].(map[string]any)
	if emailCheck["status"] != "pass" || emailCheck["email"] != "cred@example.com" {
		t.Fatalf("expected email_binding to read from credentials, got %+v", emailCheck)
	}
}

func TestOAuthLoginHandlerResolvesMissingEmailViaMeOrRejects(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOOPIE_ACCESS_SECRET", "")
	t.Setenv("LOOPIE_MCP_TOKEN", "")

	// Seed an older active account to ensure missing email never leaves old account active
	if err := auth.SaveSecretToGlobal("sk_old_123", "old@example.com", "u_old"); err != nil {
		t.Fatal(err)
	}
	if err := account.SwitchAccount("old@example.com"); err != nil {
		t.Fatal(err)
	}

	oldAPI := apiURLFlag
	t.Cleanup(func() { apiURLFlag = oldAPI })

	// Case 1: /api/me returns valid email -> resolves email & switches active account
	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"email":"resolved@example.com","user_id":"u_new"}`))
	}))
	defer srvOK.Close()
	apiURLFlag = srvOK.URL

	resChan := make(chan authCallbackResult, 1)
	errChan := make(chan error, 1)
	hOK := newAuthLoginHandler("st_ok", resChan, errChan)
	recOK := httptest.NewRecorder()
	hOK.ServeHTTP(recOK, httptest.NewRequest(http.MethodGet, "/callback?secret=sk_new_secret_456&state=st_ok", nil))
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 when /api/me resolves email, got %d: %s", recOK.Code, recOK.Body.String())
	}
	entry, err := account.GetCurrentEntry()
	if err != nil || entry == nil || entry.Email != "resolved@example.com" || entry.AccessSecret != "sk_new_secret_456" {
		t.Fatalf("expected active account switched to resolved@example.com, got %+v (err=%v)", entry, err)
	}

	// Case 2: /api/me fails -> callback rejected with 401 and old account not falsely replaced/activated as new
	srvFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid token"}`))
	}))
	defer srvFail.Close()
	apiURLFlag = srvFail.URL

	resChan2 := make(chan authCallbackResult, 1)
	errChan2 := make(chan error, 1)
	hFail := newAuthLoginHandler("st_fail", resChan2, errChan2)
	recFail := httptest.NewRecorder()
	hFail.ServeHTTP(recFail, httptest.NewRequest(http.MethodGet, "/callback?secret=sk_bad_secret&state=st_fail", nil))
	if recFail.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when email missing and /api/me fails, got %d", recFail.Code)
	}
	select {
	case <-errChan2:
	default:
		t.Fatal("expected error sent to errChan2 when /api/me fails")
	}
}
