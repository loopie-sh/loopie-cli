package account

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndGetCachedApps(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-apps-cache-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	origHome := os.Getenv("USERPROFILE")
	os.Setenv("USERPROFILE", tempDir)
	defer os.Setenv("USERPROFILE", origHome)

	// The cache starts empty.
	initial := GetCachedApps()
	if len(initial) != 0 {
		t.Fatalf("Expected empty apps cache, got %d items", len(initial))
	}

	testApps := []CachedApp{
		{
			AppID:        "app_test_123",
			AppName:      "test-app",
			DashboardURL: "http://example.com/app/app_test_123",
		},
		{
			AppID:        "app_test_456",
			AppName:      "another-app",
			DashboardURL: "http://example.com/app/app_test_456",
		},
	}

	if err := SaveCachedApps(testApps); err != nil {
		t.Fatalf("SaveCachedApps failed: %v", err)
	}

	cached := GetCachedApps()
	if len(cached) != 2 {
		t.Fatalf("Expected 2 cached apps, got %d", len(cached))
	}
	if cached[0].AppID != "app_test_123" || cached[0].AppName != "test-app" {
		t.Errorf("Unexpected first app: %+v", cached[0])
	}
	if cached[1].DashboardURL != "http://example.com/app/app_test_456" {
		t.Errorf("Unexpected dashboard URL: %s", cached[1].DashboardURL)
	}

	// Verify the file on disk.
	cachePath := filepath.Join(tempDir, ".loopie", "apps_cache.json")
	if _, err := os.Stat(cachePath); os.IsNotExist(err) {
		t.Fatalf("Expected cache file at %s, but does not exist", cachePath)
	}
}
