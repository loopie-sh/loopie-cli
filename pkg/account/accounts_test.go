package account

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func setupTestDir(t *testing.T) (string, func()) {
	t.Helper()
	dir := t.TempDir()
	origHome := os.Getenv("HOME")
	origUserProfile := os.Getenv("USERPROFILE")
	os.Setenv("HOME", dir)
	os.Setenv("USERPROFILE", dir)
	// Create the .loopie directory.
	_ = os.MkdirAll(filepath.Join(dir, ".loopie"), 0700)
	return dir, func() {
		os.Setenv("HOME", origHome)
		os.Setenv("USERPROFILE", origUserProfile)
	}
}

func TestSaveAndLoadAccounts(t *testing.T) {
	_, cleanup := setupTestDir(t)
	defer cleanup()

	err := SaveDeviceToken("alice@test.com", "mcp_token_alice", "user_alice")
	if err != nil {
		t.Fatalf("SaveDeviceToken failed: %v", err)
	}

	err = SaveAccessSecret("alice@test.com", "sk-alice-secret", "")
	if err != nil {
		t.Fatalf("SaveAccessSecret failed: %v", err)
	}

	reg, err := Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(reg.Accounts) != 1 {
		t.Fatalf("expected 1 account, got %d", len(reg.Accounts))
	}
	entry := reg.Accounts["alice@test.com"]
	if entry == nil {
		t.Fatal("alice account not found")
	}
	if entry.DeviceToken != "mcp_token_alice" {
		t.Errorf("device_token = %q, want mcp_token_alice", entry.DeviceToken)
	}
	if entry.AccessSecret != "sk-alice-secret" {
		t.Errorf("access_secret = %q, want sk-alice-secret", entry.AccessSecret)
	}
	if entry.UserID != "user_alice" {
		t.Errorf("user_id = %q, want user_alice", entry.UserID)
	}
}

func TestIndependentUpdate(t *testing.T) {
	_, cleanup := setupTestDir(t)
	defer cleanup()

	_ = SaveDeviceToken("bob@test.com", "mcp_bob", "user_bob")
	_ = SaveAccessSecret("bob@test.com", "sk-bob", "")

	// Updating the device token must preserve the access secret.
	_ = SaveDeviceToken("bob@test.com", "mcp_bob_v2", "")

	reg, _ := Load()
	entry := reg.Accounts["bob@test.com"]
	if entry.DeviceToken != "mcp_bob_v2" {
		t.Errorf("device_token = %q, want mcp_bob_v2", entry.DeviceToken)
	}
	if entry.AccessSecret != "sk-bob" {
		t.Errorf("access_secret should not change, got %q", entry.AccessSecret)
	}
}

func TestRemoveDeviceOnly(t *testing.T) {
	_, cleanup := setupTestDir(t)
	defer cleanup()

	_ = SaveDeviceToken("charlie@test.com", "mcp_charlie", "")
	_ = SaveAccessSecret("charlie@test.com", "sk-charlie", "")

	err := RemoveAccount("charlie@test.com", true)
	if err != nil {
		t.Fatalf("RemoveAccount device-only failed: %v", err)
	}

	reg, _ := Load()
	entry := reg.Accounts["charlie@test.com"]
	if entry == nil {
		t.Fatal("account should still exist")
	}
	if entry.DeviceToken != "" {
		t.Errorf("device_token should be cleared, got %q", entry.DeviceToken)
	}
	if entry.AccessSecret != "sk-charlie" {
		t.Errorf("access_secret should be preserved, got %q", entry.AccessSecret)
	}
}

func TestRemoveAccountFull(t *testing.T) {
	_, cleanup := setupTestDir(t)
	defer cleanup()

	_ = SaveAccessSecret("del@test.com", "sk-del", "")
	err := RemoveAccount("del@test.com", false)
	if err != nil {
		t.Fatalf("RemoveAccount full failed: %v", err)
	}
	reg, _ := Load()
	if _, ok := reg.Accounts["del@test.com"]; ok {
		t.Error("account should be removed")
	}
}

func TestSwitchAccount(t *testing.T) {
	_, cleanup := setupTestDir(t)
	defer cleanup()

	_ = SaveAccessSecret("a@test.com", "sk-a", "")
	_ = SaveAccessSecret("b@test.com", "sk-b", "")

	err := SwitchAccount("b@test.com")
	if err != nil {
		t.Fatalf("SwitchAccount failed: %v", err)
	}

	reg, _ := Load()
	if reg.CurrentAccount != "b@test.com" {
		t.Errorf("current_account = %q, want b@test.com", reg.CurrentAccount)
	}
}

func TestSwitchAccountNotFound(t *testing.T) {
	_, cleanup := setupTestDir(t)
	defer cleanup()

	err := SwitchAccount("nonexist@test.com")
	if err == nil {
		t.Fatal("expected error for non-existent account")
	}
	if _, ok := err.(*AccountNotFoundError); !ok {
		t.Errorf("expected AccountNotFoundError, got %T", err)
	}
}

func TestDeviceTokenStatusLifecycle(t *testing.T) {
	_, cleanup := setupTestDir(t)
	defer cleanup()

	err := SaveDeviceToken("status@test.com", "mcp_token_status", "")
	if err != nil {
		t.Fatalf("SaveDeviceToken failed: %v", err)
	}

	reg, _ := Load()
	entry := reg.Accounts["status@test.com"]
	if entry.DeviceTokenStatus != DeviceStatusPendingActivation {
		t.Errorf("expected initial status %s, got %q", DeviceStatusPendingActivation, entry.DeviceTokenStatus)
	}

	err = SetDeviceTokenStatus("status@test.com", "approved")
	if err != nil {
		t.Fatalf("SetDeviceTokenStatus failed: %v", err)
	}

	reg, _ = Load()
	entry = reg.Accounts["status@test.com"]
	if entry.DeviceTokenStatus != "approved" {
		t.Errorf("expected status approved, got %q", entry.DeviceTokenStatus)
	}
}

func TestLoadDoesNotScanSiblingUserDirectories(t *testing.T) {
	usersRoot := t.TempDir()
	aliceHome := filepath.Join(usersRoot, "alice")
	bobLoopieDir := filepath.Join(usersRoot, "bob", ".loopie")
	if err := os.MkdirAll(aliceHome, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bobLoopieDir, 0700); err != nil {
		t.Fatal(err)
	}
	bobCred := `{"version":"1.0.0","current_account":"bob@test.com","accounts":{"bob@test.com":{"email":"bob@test.com","access_secret":"sk-bob-secret"}}}`
	if err := os.WriteFile(filepath.Join(bobLoopieDir, "credentials"), []byte(bobCred), 0600); err != nil {
		t.Fatal(err)
	}

	origHome := os.Getenv("HOME")
	origUserProfile := os.Getenv("USERPROFILE")
	t.Cleanup(func() {
		os.Setenv("HOME", origHome)
		os.Setenv("USERPROFILE", origUserProfile)
	})
	os.Setenv("HOME", aliceHome)
	os.Setenv("USERPROFILE", aliceHome)

	reg, err := Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(reg.Accounts) != 0 || reg.CurrentAccount != "" {
		t.Fatalf("Load unexpectedly read credentials from sibling user directory: %+v", reg)
	}
	if _, err := os.Stat(filepath.Join(aliceHome, ".loopie", "credentials")); !os.IsNotExist(err) {
		t.Fatalf("credentials file should not be auto-healed from another user")
	}
}

func TestLogoutCurrentAndClearAll(t *testing.T) {
	_, cleanup := setupTestDir(t)
	defer cleanup()

	if err := SaveAccessSecret("a@test.com", "sk-a", "u_a"); err != nil {
		t.Fatal(err)
	}
	if err := SaveAccessSecret("b@test.com", "sk-b", "u_b"); err != nil {
		t.Fatal(err)
	}
	if err := SwitchAccount("a@test.com"); err != nil {
		t.Fatal(err)
	}

	if err := LogoutCurrent(); err != nil {
		t.Fatalf("LogoutCurrent failed: %v", err)
	}
	entry, err := GetCurrentEntry()
	if err != nil {
		t.Fatalf("GetCurrentEntry failed: %v", err)
	}
	if entry != nil {
		t.Fatalf("expected nil current entry after LogoutCurrent, got %+v", entry)
	}
	reg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Accounts["a@test.com"]; ok {
		t.Fatalf("expected a@test.com to be removed")
	}
	if _, ok := reg.Accounts["b@test.com"]; !ok {
		t.Fatalf("expected non-active b@test.com to remain until --all")
	}

	if err := ClearAll(); err != nil {
		t.Fatalf("ClearAll failed: %v", err)
	}
	reg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Accounts) != 0 || reg.CurrentAccount != "" {
		t.Fatalf("expected empty registry after ClearAll, got %+v", reg)
	}
}

func TestRemoveActiveAccountClearsCurrentAccountAndDeviceStatus(t *testing.T) {
	_, cleanup := setupTestDir(t)
	defer cleanup()

	if err := SaveDeviceToken("active@test.com", "mcp_1", "u1"); err != nil {
		t.Fatal(err)
	}
	if err := SaveAccessSecret("other@test.com", "sk_2", "u2"); err != nil {
		t.Fatal(err)
	}
	if err := SwitchAccount("active@test.com"); err != nil {
		t.Fatal(err)
	}

	// --device-only clears both DeviceToken and DeviceTokenStatus
	if err := RemoveAccount("active@test.com", true); err != nil {
		t.Fatal(err)
	}
	reg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if e := reg.Accounts["active@test.com"]; e == nil || e.DeviceToken != "" || e.DeviceTokenStatus != "" {
		t.Fatalf("expected device token and status cleared, got %+v", e)
	}

	// Removing active account must clear CurrentAccount instead of picking another random account
	if err := RemoveAccount("active@test.com", false); err != nil {
		t.Fatal(err)
	}
	reg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if reg.CurrentAccount != "" {
		t.Fatalf("expected CurrentAccount to be empty after removing active account, got %q", reg.CurrentAccount)
	}
}

func TestAppsCacheAccountIsolation(t *testing.T) {
	_, cleanup := setupTestDir(t)
	defer cleanup()

	if err := SaveAccessSecret("alice@test.com", "sk_alice", "u1"); err != nil {
		t.Fatal(err)
	}
	if err := SaveAccessSecret("bob@test.com", "sk_bob", "u2"); err != nil {
		t.Fatal(err)
	}
	if err := SwitchAccount("alice@test.com"); err != nil {
		t.Fatal(err)
	}
	if err := SaveCachedApps([]CachedApp{{AppID: "app_alice", AppName: "Alice App"}}); err != nil {
		t.Fatal(err)
	}

	if apps := GetCachedApps(); len(apps) != 1 || apps[0].AppID != "app_alice" {
		t.Fatalf("expected Alice's cached apps, got %+v", apps)
	}

	// Switch to Bob: must not see Alice's cached apps
	if err := SwitchAccount("bob@test.com"); err != nil {
		t.Fatal(err)
	}
	if apps := GetCachedApps(); len(apps) != 0 {
		t.Fatalf("expected empty cached apps for Bob, got %+v", apps)
	}

	if err := SaveCachedApps([]CachedApp{{AppID: "app_bob", AppName: "Bob App"}}); err != nil {
		t.Fatal(err)
	}
	if err := SwitchAccount("alice@test.com"); err != nil {
		t.Fatal(err)
	}
	if apps := GetCachedApps(); len(apps) != 1 || apps[0].AppID != "app_alice" {
		t.Fatalf("expected Alice's apps isolated from Bob, got %+v", apps)
	}
}

func TestConcurrentCredentialsWrites(t *testing.T) {
	_, cleanup := setupTestDir(t)
	defer cleanup()

	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			email := "user" + string(rune('a'+idx)) + "@test.com"
			if err := SaveDeviceToken(email, "mcp_"+email, ""); err != nil {
				t.Errorf("concurrent SaveDeviceToken failed: %v", err)
			}
		}(i)
	}
	wg.Wait()

	reg, err := Load()
	if err != nil {
		t.Fatalf("Load after concurrent writes failed: %v", err)
	}
	if len(reg.Accounts) != 12 {
		t.Fatalf("expected 12 accounts after concurrent writes, got %d", len(reg.Accounts))
	}
}
