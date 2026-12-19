package contextgen

import (
	"os"
	"path/filepath"
	"testing"
)

func TestContextMetaInjectionAndGet(t *testing.T) {
	tempDir := t.TempDir()
	contextsDir := filepath.Join(tempDir, ".loopie", "contexts")
	if err := os.MkdirAll(contextsDir, 0755); err != nil {
		t.Fatalf("failed to create contexts dir: %v", err)
	}

	appId := "test_app_123"
	mdPath := filepath.Join(contextsDir, appId+".md")
	if err := os.WriteFile(mdPath, []byte("# Test"), 0644); err != nil {
		t.Fatalf("failed to write test md: %v", err)
	}

	// 1. Test InjectContextMeta
	resp := map[string]interface{}{"data": "value"}
	injected := InjectContextMeta(appId, resp, tempDir)
	meta, ok := injected["context_meta"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected context_meta to be map[string]interface{}, got: %#v", injected["context_meta"])
	}

	if meta["files_command"] != "loopie files --json" {
		t.Errorf("expected files_command to be 'loopie files --json', got: %v", meta["files_command"])
	}
	editGuide, ok := meta["edit_guide"].(string)
	if !ok || editGuide == "" {
		t.Errorf("expected non-empty edit_guide, got: %v", meta["edit_guide"])
	}

	// 2. Test GetContextMeta
	getRes := GetContextMeta(appId, tempDir)
	if getRes["files_command"] != "loopie files --json" {
		t.Errorf("expected files_command in GetContextMeta to be 'loopie files --json', got: %v", getRes["files_command"])
	}
	if getEditGuide, ok := getRes["edit_guide"].(string); !ok || getEditGuide == "" {
		t.Errorf("expected non-empty edit_guide in GetContextMeta, got: %v", getRes["edit_guide"])
	}
}
