package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/injector"
	"github.com/loopie/cli/pkg/output"
)

func TestCleanSDKPreservesConfigGitignoreAndSkill(t *testing.T) {
	tmpDir := t.TempDir()
	origWD, _ := os.Getwd()
	_ = os.Chdir(tmpDir)
	defer func() { _ = os.Chdir(origWD) }()

	// Set up HTML entrypoint + .loopie.json + .gitignore + local skill + context subdir
	_ = os.WriteFile(filepath.Join(tmpDir, "index.html"), []byte("<html><head></head><body></body></html>"), 0644)
	_ = os.WriteFile(filepath.Join(tmpDir, ".gitignore"), []byte("node_modules/\n"), 0644)
	injector.EnsureGitignore(tmpDir)
	skillFile := injector.InjectSkill(tmpDir)
	if skillFile == "" {
		t.Fatal("InjectSkill returned empty")
	}

	_ = config.SaveLocalConfig(&config.LocalConfig{
		AppID:     "app_clean_boundary",
		AppName:   "Boundary",
		Framework: "html",
		Assets: &config.AssetManifest{
			CreatedFiles:   []string{".loopie.json", ".agents/skills/loopie/SKILL.md", ".cursor/rules/loopie.mdc"},
			GitignoreBlock: true,
		},
	}, tmpDir)
	if _, err := executeInjectOnly(tmpDir); err != nil {
		t.Fatalf("executeInjectOnly failed: %v", err)
	}

	// Verify clean --dry-run context does not report uninstalling SDK or touching gitignore
	planCtx := previewCleanPlan(tmpDir, "context")
	if planCtx["will_uninstall"] != "" || planCtx["will_clean_gitignore"] == true {
		t.Fatalf("context dry-run plan polluted by SDK/gitignore actions: %#v", planCtx)
	}

	// Run `clean sdk`
	origForce := cleanForce
	origDryRun := cleanDryRun
	origJSON := isJSONOutput
	defer func() {
		cleanForce = origForce
		cleanDryRun = origDryRun
		isJSONOutput = origJSON
	}()
	cleanForce = true
	cleanDryRun = false
	isJSONOutput = false

	if err := cleanCmd.RunE(cleanCmd, []string{"sdk"}); err != nil {
		t.Fatalf("clean sdk failed: %v", err)
	}

	// Verify .loopie.json, .gitignore sentinel, and AI skill are all preserved!
	if _, err := os.Stat(filepath.Join(tmpDir, ".loopie.json")); err != nil {
		t.Errorf("clean sdk deleted .loopie.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, ".agents", "skills", "loopie", "SKILL.md")); err != nil {
		t.Errorf("clean sdk deleted AI skill: %v", err)
	}
	gi, _ := os.ReadFile(filepath.Join(tmpDir, ".gitignore"))
	if !strings.Contains(string(gi), injector.GitignoreBlockStart) {
		t.Errorf("clean sdk removed .gitignore sentinel block")
	}
	htmlAfter, _ := os.ReadFile(filepath.Join(tmpDir, "index.html"))
	if strings.Contains(string(htmlAfter), "tracker.global.js") {
		t.Errorf("clean sdk failed to remove HTML tracker script:\n%s", string(htmlAfter))
	}

	// Verify `clean context` cleans nested subdirectories inside .loopie/contexts
	nested := filepath.Join(tmpDir, ".loopie", "contexts", "archive")
	_ = os.MkdirAll(nested, 0755)
	_ = os.WriteFile(filepath.Join(nested, "old.json"), []byte("{}"), 0644)
	if err := cleanCmd.RunE(cleanCmd, []string{"context"}); err != nil {
		t.Fatalf("clean context failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, ".loopie", "contexts")); !os.IsNotExist(err) {
		t.Errorf("expected .loopie/contexts and nested dirs removed, err=%v", err)
	}
}

func TestSkillGlobalDoesNotForceCreateGeminiAndReportsMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	origLocal, origGlobal, origAll, origTarget, origForce, origJSON := skillLocal, skillGlobal, skillAll, skillTarget, skillForce, isJSONOutput
	defer func() {
		skillLocal, skillGlobal, skillAll, skillTarget, skillForce, isJSONOutput = origLocal, origGlobal, origAll, origTarget, origForce, origJSON
	}()

	// Case 1: Empty home + --global (no IDE dirs exist) -> must NOT create ~/.gemini, must return error
	skillLocal, skillGlobal, skillAll, skillTarget, skillForce, isJSONOutput = false, true, false, "", true, false
	if err := skillInstallCmd.RunE(skillInstallCmd, nil); err == nil {
		t.Fatalf("expected error when --global finds no installed IDE dirs")
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini")); !os.IsNotExist(err) {
		t.Fatalf("unexpectedly force-created ~/.gemini when absent")
	}

	// Case 2: Only ~/.claude exists + --global -> installs ONLY to ~/.claude, still no ~/.gemini
	_ = os.MkdirAll(filepath.Join(home, ".claude"), 0755)
	if err := skillInstallCmd.RunE(skillInstallCmd, nil); err != nil {
		t.Fatalf("expected install to detected ~/.claude to succeed, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", "loopie", "SKILL.md")); err != nil {
		t.Fatalf("expected SKILL.md installed under ~/.claude: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini")); !os.IsNotExist(err) {
		t.Fatalf("unexpectedly created ~/.gemini when only ~/.claude exists")
	}

	// Case 3: Empty home + --global + JSON mode -> returns error with empty stdout so handleError emits single JSON envelope
	emptyHome := t.TempDir()
	t.Setenv("HOME", emptyHome)
	t.Setenv("USERPROFILE", emptyHome)
	var buf bytes.Buffer
	output.SetWriters(&buf, &buf)
	origOutJSON := output.IsJSONMode()
	output.SetJSONMode(true)
	isJSONOutput = true
	defer func() {
		output.SetJSONMode(origOutJSON)
		output.SetWriters(os.Stdout, os.Stderr)
	}()
	if err := skillInstallCmd.RunE(skillInstallCmd, nil); err == nil {
		t.Fatalf("expected error in JSON mode when --global finds no installed IDE dirs")
	}
	if strings.TrimSpace(buf.String()) != "" {
		t.Fatalf("expected no pre-printed JSON before handleError, got: %q", buf.String())
	}
}
