package auth

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/loopie/cli/pkg/account"
)

func setupAuthTestDir(t *testing.T) (string, func()) {
	t.Helper()
	dir := t.TempDir()
	origHome := os.Getenv("HOME")
	origUserProfile := os.Getenv("USERPROFILE")
	origEnvSecret := os.Getenv("LOOPIE_ACCESS_SECRET")
	origEnvToken := os.Getenv("LOOPIE_MCP_TOKEN")

	os.Setenv("HOME", dir)
	os.Setenv("USERPROFILE", dir)
	os.Unsetenv("LOOPIE_ACCESS_SECRET")
	os.Unsetenv("LOOPIE_MCP_TOKEN")
	_ = os.MkdirAll(filepath.Join(dir, ".loopie"), 0700)

	return dir, func() {
		os.Setenv("HOME", origHome)
		os.Setenv("USERPROFILE", origUserProfile)
		if origEnvSecret != "" {
			os.Setenv("LOOPIE_ACCESS_SECRET", origEnvSecret)
		} else {
			os.Unsetenv("LOOPIE_ACCESS_SECRET")
		}
		if origEnvToken != "" {
			os.Setenv("LOOPIE_MCP_TOKEN", origEnvToken)
		} else {
			os.Unsetenv("LOOPIE_MCP_TOKEN")
		}
	}
}

func TestResolveSecretFlagPriority(t *testing.T) {
	_, cleanup := setupAuthTestDir(t)
	defer cleanup()

	res := ResolveSecret("explicit_flag_secret")
	if res.Source != "flag" || res.Secret != "explicit_flag_secret" {
		t.Errorf("expected flag priority, got source: %s, secret: %s", res.Source, res.Secret)
	}
}

func TestResolveSecretAccessSecretOverDeviceToken(t *testing.T) {
	_, cleanup := setupAuthTestDir(t)
	defer cleanup()

	email := "user@example.com"
	_ = account.SaveDeviceToken(email, "mcp_unapproved_device_token", "")
	_ = account.SaveAccessSecret(email, "sk_valid_owner_secret", "")

	res := ResolveSecret("")
	if res.Source != "account_access_secret" {
		t.Errorf("expected account_access_secret to have priority, got source: %s", res.Source)
	}
	if res.Secret != "sk_valid_owner_secret" {
		t.Errorf("expected sk_valid_owner_secret, got: %s", res.Secret)
	}
}

func TestResolveSecretDeviceTokenWhenNoAccessSecret(t *testing.T) {
	_, cleanup := setupAuthTestDir(t)
	defer cleanup()

	email := "headless@example.com"
	_ = account.SaveDeviceToken(email, "mcp_device_token_only", "")

	res := ResolveSecret("")
	if res.Source != "account_device_token" {
		t.Errorf("expected account_device_token, got source: %s", res.Source)
	}
	if res.Secret != "mcp_device_token_only" {
		t.Errorf("expected mcp_device_token_only, got: %s", res.Secret)
	}
	if res.DeviceStatus != account.DeviceStatusPendingActivation {
		t.Errorf("expected DeviceStatus to be %s, got: %s", account.DeviceStatusPendingActivation, res.DeviceStatus)
	}
}

func TestMaskSecretSecurity(t *testing.T) {
	for _, short := range []string{"", "a", "1234", "1234567"} {
		if got := MaskSecret(short); got != "******" {
			t.Errorf("MaskSecret(%q) = %q, want ******", short, got)
		}
	}

	for l := 8; l <= 32; l++ {
		secret := ""
		for i := 0; i < l; i++ {
			secret += string(rune('a' + (i % 26)))
		}
		masked := MaskSecret(secret)
		parts := len(masked) - 3 // excluding "..."
		if parts > l/2 {
			t.Errorf("MaskSecret(len=%d) exposed %d chars (>50%%): %q", l, parts, masked)
		}
	}

	if got := MaskSecret("sk_live_1234567890abcdef"); got != "sk_live...cdef" {
		t.Errorf("MaskSecret(24) = %q, want sk_live...cdef", got)
	}
}

func TestResolveSecretEnvOverridesCredentials(t *testing.T) {
	_, cleanup := setupAuthTestDir(t)
	defer cleanup()

	if err := account.SaveAccessSecret("cred@example.com", "sk_from_credentials", "u1"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOOPIE_ACCESS_SECRET", "sk_from_env")

	res := ResolveSecret("")
	if res.Source != "environment" || res.Secret != "sk_from_env" {
		t.Fatalf("expected environment to override credentials, got %+v", res)
	}

	resFlag := ResolveSecret("sk_from_flag")
	if resFlag.Source != "flag" || resFlag.Secret != "sk_from_flag" {
		t.Fatalf("expected flag to override environment, got %+v", resFlag)
	}
}

func TestExtractAndSaveEnvSecretDoesNotMixMCPToken(t *testing.T) {
	_, cleanup := setupAuthTestDir(t)
	defer cleanup()

	ExtractAndSaveEnvSecret("LOOPIE_MCP_TOKEN=mcp_only_123\n", "magic@example.com")

	reg, err := account.Load()
	if err != nil {
		t.Fatal(err)
	}
	entry := reg.Accounts["magic@example.com"]
	if entry == nil {
		t.Fatal("expected magic@example.com entry")
	}
	if entry.DeviceToken != "mcp_only_123" {
		t.Errorf("expected DeviceToken mcp_only_123, got %q", entry.DeviceToken)
	}
	if entry.AccessSecret != "" {
		t.Errorf("LOOPIE_MCP_TOKEN must NOT be written into AccessSecret, got %q", entry.AccessSecret)
	}
	if entry.DeviceTokenStatus != account.DeviceStatusPendingActivation {
		t.Errorf("expected status %s, got %q", account.DeviceStatusPendingActivation, entry.DeviceTokenStatus)
	}
	if reg.CurrentAccount != "magic@example.com" {
		t.Errorf("expected CurrentAccount magic@example.com, got %q", reg.CurrentAccount)
	}
}
