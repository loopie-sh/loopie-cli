package cmd

import (
	"os"
	"testing"
	"time"

	"github.com/loopie/cli/pkg/config"
)

func TestResolveBaseURLPrecedence(t *testing.T) {
	// Clean env and flags before test
	origEnv := os.Getenv("LOOPIE_API_URL")
	defer func() {
		_ = os.Setenv("LOOPIE_API_URL", origEnv)
		apiURLFlag = ""
	}()

	// 1. Default fallback
	_ = os.Unsetenv("LOOPIE_API_URL")
	apiURLFlag = ""
	u := resolveBaseURL()
	if u != config.DEFAULT_API_URL {
		t.Errorf("Expected default URL %s, got %s", config.DEFAULT_API_URL, u)
	}

	// 2. Env variable precedence over default
	_ = os.Setenv("LOOPIE_API_URL", "http://env.example.com")
	u = resolveBaseURL()
	if u != "http://env.example.com" {
		t.Errorf("Expected env URL http://env.example.com, got %s", u)
	}

	// 3. Flag precedence over env
	apiURLFlag = "http://flag.example.com"
	u = resolveBaseURL()
	if u != "http://flag.example.com" {
		t.Errorf("Expected flag URL http://flag.example.com, got %s", u)
	}
}

func TestResolveBaseURLLocalConfig(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-url-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	origWd, _ := os.Getwd()
	defer func() { _ = os.Chdir(origWd) }()
	_ = os.Chdir(tempDir)

	origEnv := os.Getenv("LOOPIE_API_URL")
	_ = os.Unsetenv("LOOPIE_API_URL")
	apiURLFlag = ""
	defer func() {
		_ = os.Setenv("LOOPIE_API_URL", origEnv)
		apiURLFlag = ""
	}()

	// Write local config with api_url
	cfg := &config.LocalConfig{
		AppID:  "app_test_resilience",
		ApiURL: "http://local-config.example.com",
	}
	if err := config.SaveLocalConfig(cfg, tempDir); err != nil {
		t.Fatal(err)
	}

	u := resolveBaseURL()
	if u != "http://local-config.example.com" {
		t.Errorf("Expected local config URL http://local-config.example.com, got %s", u)
	}
}

func TestGetAPIClientTimeoutFlag(t *testing.T) {
	timeoutFlag = 7 * time.Second
	defer func() { timeoutFlag = 0 }()

	client, err := GetAPIClient()
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}

	if client.HTTPClient.Timeout != 7*time.Second {
		t.Errorf("Expected client timeout 7s, got %v", client.HTTPClient.Timeout)
	}
}
