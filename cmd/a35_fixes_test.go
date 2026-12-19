package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/loopie/cli/pkg/account"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/exitcode"
)

func TestValidateAuthMeResponseRejectsForgedCredentials(t *testing.T) {
	cases := []struct {
		name string
		resp map[string]interface{}
	}{
		{"nil response", nil},
		{"authenticated false", map[string]interface{}{"authenticated": false}},
		{"empty map", map[string]interface{}{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := validateAuthMeResponse(tc.resp)
			if err == nil {
				t.Fatalf("expected AUTH_REQUIRED error for %s", tc.name)
			}
			var appErr *exitcode.AppError
			if !errors.As(err, &appErr) || appErr.ExitCode != exitcode.ExitAuthRequired || appErr.Code != "AUTH_REQUIRED" {
				t.Fatalf("expected AUTH_REQUIRED (exit 3), got %v", err)
			}
		})
	}

	email, uid, err := validateAuthMeResponse(map[string]interface{}{
		"authenticated": true,
		"email":         "Owner@Example.com",
		"user_id":       "usr_123",
	})
	if err != nil {
		t.Fatalf("expected valid /api/me to pass, got %v", err)
	}
	if email != "owner@example.com" || uid != "usr_123" {
		t.Fatalf("unexpected identity: email=%q uid=%q", email, uid)
	}
}

func TestTruncateUTF8RunesPreservesMultibyteBoundary(t *testing.T) {
	raw := strings.Repeat("éñü🚀", 600) // 2400 runes
	got := truncateUTF8Runes(raw, maxInitDescriptionRunes)
	if !utf8.ValidString(got) {
		t.Fatal("truncated string is not valid UTF-8")
	}
	if len([]rune(got)) != maxInitDescriptionRunes {
		t.Fatalf("expected %d runes, got %d", maxInitDescriptionRunes, len([]rune(got)))
	}
}

func TestConfirmDestructiveActionRejectsNonTTY(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	origStdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = origStdin }()

	ok, err := confirmDestructiveAction("Delete?", false)
	if ok || err == nil {
		t.Fatalf("expected non-TTY rejection without --force/--yes, got ok=%v err=%v", ok, err)
	}
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) || appErr.ExitCode != exitcode.ExitInvalidArgs {
		t.Fatalf("expected ExitInvalidArgs (2), got %v", err)
	}

	okForce, errForce := confirmDestructiveAction("Delete?", true)
	if !okForce || errForce != nil {
		t.Fatalf("expected force=true to allow action, got ok=%v err=%v", okForce, errForce)
	}
}

func TestReadDashboardJSONCorruptReturnsStructuredError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dashboard.json")
	if err := os.WriteFile(path, []byte(`{"version": 1, broken`), 0644); err != nil {
		t.Fatal(err)
	}
	var target map[string]any
	err := readDashboardJSON(path, &target)
	if err == nil {
		t.Fatal("expected error for corrupt dashboard.json")
	}
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected *exitcode.AppError, got %T: %v", err, err)
	}
	if appErr.Code != "CORRUPT_DASHBOARD_CONFIG" || !strings.Contains(appErr.Message, path) || appErr.Remedy == "" {
		t.Fatalf("expected CORRUPT_DASHBOARD_CONFIG with path and remedy, got %+v", appErr)
	}
}

func TestContextReadMissingFileReturnsFileNotFoundNotSecurityViolation(t *testing.T) {
	dir := t.TempDir()
	origWD, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	origPath := contextReadFilePath
	origEvi := contextReadEvidenceID
	origRoute := contextReadRoute
	origQueue := contextReadQueue
	origFile := contextFile
	defer func() {
		contextReadFilePath = origPath
		contextReadEvidenceID = origEvi
		contextReadRoute = origRoute
		contextReadQueue = origQueue
		contextFile = origFile
	}()

	contextReadFilePath = "src/does_not_exist.tsx"
	contextReadEvidenceID = ""
	contextReadRoute = ""
	contextReadQueue = ""
	contextFile = ""

	err := runContextRead(contextReadCmd, nil)
	if err == nil {
		t.Fatal("expected error for missing file")
	}
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) || appErr.Code != "FILE_NOT_FOUND" {
		t.Fatalf("expected FILE_NOT_FOUND (not SECURITY_VIOLATION), got %v", err)
	}
}

func TestSyncGlobalAccountPointerTracksSwitchAndRemove(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	if err := account.SaveAccessSecret("alice@example.com", "lp_alice_12345678", "usr_alice"); err != nil {
		t.Fatal(err)
	}
	if err := account.SaveAccessSecret("bob@example.com", "lp_bob_12345678", "usr_bob"); err != nil {
		t.Fatal(err)
	}
	if err := account.SwitchAccount("alice@example.com"); err != nil {
		t.Fatal(err)
	}
	syncGlobalAccountPointer()

	gCfg, err := config.GetGlobalConfig()
	if err != nil {
		t.Fatal(err)
	}
	if gCfg.Email != "alice@example.com" || gCfg.UserID != "usr_alice" {
		t.Fatalf("expected global config synced to alice, got %+v", gCfg)
	}

	if err := account.RemoveAccount("alice@example.com", false); err != nil {
		t.Fatal(err)
	}
	if err := account.RemoveAccount("bob@example.com", false); err != nil {
		t.Fatal(err)
	}
	syncGlobalAccountPointer()

	gCfg, err = config.GetGlobalConfig()
	if err != nil {
		t.Fatal(err)
	}
	if gCfg.Email != "" || gCfg.UserID != "" {
		t.Fatalf("expected global config email/user_id cleared after removing all accounts, got %+v", gCfg)
	}
}

func TestLocalManualBaseURLReadsDynamicPort(t *testing.T) {
	origPort := manualPort
	defer func() { manualPort = origPort }()

	manualPort = 15299
	if got := localManualBaseURL(); got != "http://127.0.0.1:15299" {
		t.Fatalf("expected http://127.0.0.1:15299, got %q", got)
	}
}
