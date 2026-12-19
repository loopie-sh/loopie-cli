package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/config"
)

func TestExecuteInjectOnly_NoConfig(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-inject-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	_, err = executeInjectOnly(tempDir)
	if err == nil {
		t.Fatalf("expected error when no .loopie.json exists, got nil")
	}
}

func TestExecuteInjectOnly_Success(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-inject-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	// Create package.json and src/main.tsx
	srcDir := filepath.Join(tempDir, "src")
	_ = os.MkdirAll(srcDir, 0755)
	_ = os.WriteFile(filepath.Join(tempDir, "package.json"), []byte(`{"name":"test-app","dependencies":{"react":"^18.0.0"}}`), 0644)
	_ = os.WriteFile(filepath.Join(srcDir, "main.tsx"), []byte("import React from 'react';\nconsole.log('hello');\n"), 0644)

	// Create valid .loopie.json
	cfg := &config.LocalConfig{
		AppID:     "app_test_123",
		AppName:   "test-app",
		Framework: "react",
		ApiURL:    "https://test.loopie.one",
	}
	if err := config.SaveLocalConfig(cfg, tempDir); err != nil {
		t.Fatal(err)
	}

	detail, err := executeInjectOnly(tempDir)
	if err != nil {
		t.Fatalf("executeInjectOnly failed: %v", err)
	}

	if detail.InjectedFile == "" {
		t.Errorf("expected InjectedFile to be non-empty")
	}

	// Verify .gitignore exists and contains loopie
	gitIgnorePath := filepath.Join(tempDir, ".gitignore")
	data, err := os.ReadFile(gitIgnorePath)
	if err != nil {
		t.Fatalf("failed to read .gitignore: %v", err)
	}
	if !strings.Contains(string(data), "loopie") {
		t.Errorf("expected .gitignore to contain loopie, got: %s", string(data))
	}

	// Verify .loopie.json was updated with Assets
	updatedCfg, err := config.GetLocalConfig(tempDir)
	if err != nil || updatedCfg == nil || updatedCfg.Assets == nil {
		t.Fatalf("expected updatedCfg to have Assets")
	}
	if !updatedCfg.Assets.GitignoreBlock {
		t.Errorf("expected GitignoreBlock to be true")
	}
}

func TestExtractCollectorTokenAndInjectAppToken(t *testing.T) {
	signedTok := "app_" + "testPlaceholderPayload0001" + "." + "testPlaceholderSig000001"

	if got := extractCollectorToken(map[string]interface{}{"app_token": signedTok}, "app_plain"); got != signedTok {
		t.Fatalf("expected app_token priority, got %q", got)
	}
	if got := extractCollectorToken(map[string]interface{}{
		"sdk_code": `<script defer src="https://loopie.one/sdk.js" data-token="` + signedTok + `"></script>`,
	}, "app_plain"); got != signedTok {
		t.Fatalf("expected sdk_code data-token extraction, got %q", got)
	}
	if got := extractCollectorToken(map[string]interface{}{}, "app_fallback"); got != "app_fallback" {
		t.Fatalf("expected fallback app_id, got %q", got)
	}

	tempDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(tempDir, "index.html"), []byte("<html><head></head><body></body></html>"), 0644)
	cfg := &config.LocalConfig{
		AppID:     "app_internal_123",
		AppToken:  signedTok,
		AppName:   "html-app",
		Framework: "html",
		ApiURL:    "https://collector.example.com",
	}
	if err := config.SaveLocalConfig(cfg, tempDir); err != nil {
		t.Fatal(err)
	}

	if _, err := executeInjectOnly(tempDir); err != nil {
		t.Fatalf("executeInjectOnly failed: %v", err)
	}
	htmlBytes, err := os.ReadFile(filepath.Join(tempDir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	html := string(htmlBytes)
	if !strings.Contains(html, `data-token="`+signedTok+`"`) {
		t.Fatalf("expected signed app_token in HTML data-token, got:\n%s", html)
	}
	if !strings.Contains(html, `data-host="https://collector.example.com"`) {
		t.Fatalf("expected data-host in HTML, got:\n%s", html)
	}
	if strings.Contains(html, "data-app-id") {
		t.Fatalf("data-app-id must not be written into HTML:\n%s", html)
	}
}

