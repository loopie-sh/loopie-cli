package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalConfigWithAssets(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-assets-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	cfg := &LocalConfig{
		AppID:   "app_test_asset_1",
		AppName: "Asset Test App",
		Assets: &AssetManifest{
			CreatedFiles: []string{
				"src/loopie.init.ts",
				".agents/skills/loopie/SKILL.md",
				".cursor/rules/loopie.mdc",
			},
			EntryInjections: []EntryInjection{
				{
					File: "src/main.ts",
					Line: "import './loopie.init';",
				},
			},
			GitignoreBlock: true,
			PackageManager: "pnpm",
		},
	}

	if err := SaveLocalConfig(cfg, tempDir); err != nil {
		t.Fatalf("Failed to save config with assets: %v", err)
	}

	loaded, err := GetLocalConfig(tempDir)
	if err != nil {
		t.Fatalf("Failed to read config with assets: %v", err)
	}

	if loaded.AppID != "app_test_asset_1" {
		t.Errorf("Expected app_test_asset_1, got %s", loaded.AppID)
	}
	if loaded.Assets == nil {
		t.Fatalf("Expected Assets to be non-nil")
	}
	if len(loaded.Assets.CreatedFiles) != 3 {
		t.Errorf("Expected 3 created files, got %d", len(loaded.Assets.CreatedFiles))
	}
	if len(loaded.Assets.EntryInjections) != 1 {
		t.Errorf("Expected 1 entry injection, got %d", len(loaded.Assets.EntryInjections))
	}
	if loaded.Assets.EntryInjections[0].File != "src/main.ts" {
		t.Errorf("Expected src/main.ts, got %s", loaded.Assets.EntryInjections[0].File)
	}
	if loaded.Assets.PackageManager != "pnpm" {
		t.Errorf("Expected pnpm, got %s", loaded.Assets.PackageManager)
	}
}

func TestLocalConfigPendingActivation(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-pending-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	cfg := &LocalConfig{
		AppID:   "app_test_pending_1",
		AppName: "Pending Project",
		PendingActivation: map[string]interface{}{
			"email":        "offline@example.com",
			"requested_at": "2026-09-28T00:00:00Z",
		},
	}

	if err := SaveLocalConfig(cfg, tempDir); err != nil {
		t.Fatalf("Failed to save config: %v", err)
	}

	loaded, err := GetLocalConfig(tempDir)
	if err != nil {
		t.Fatalf("Failed to read config: %v", err)
	}

	if loaded.PendingActivation == nil {
		t.Fatalf("Expected PendingActivation to be preserved")
	}

	pendingMap, ok := loaded.PendingActivation.(map[string]interface{})
	if !ok {
		t.Fatalf("Expected PendingActivation to be map[string]interface{}, got %T", loaded.PendingActivation)
	}
	if pendingMap["email"] != "offline@example.com" {
		t.Errorf("Expected offline@example.com, got %v", pendingMap["email"])
	}
}

func TestCorruptedConfigJSONReturnsError(t *testing.T) {
	tempDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tempDir, LOCAL_CONFIG_FILE), []byte(`{"app_id":`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := GetLocalConfig(tempDir); err == nil {
		t.Fatal("expected GetLocalConfig to return error on corrupted JSON")
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.MkdirAll(filepath.Join(home, GLOBAL_CONFIG_DIR), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, GLOBAL_CONFIG_DIR, GLOBAL_CONFIG_FILE), []byte(`{corrupt`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := GetGlobalConfig(); err == nil {
		t.Fatal("expected GetGlobalConfig to return error on corrupted JSON")
	}
}
