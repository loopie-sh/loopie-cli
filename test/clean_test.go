package test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/git"
	"github.com/loopie/cli/pkg/injector"
	"github.com/loopie/cli/pkg/scanner"
)

func TestGitCleanGuard(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-git-guard-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	// Initialize a real git repo
	cmd := exec.Command("git", "init")
	cmd.Dir = tempDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v\n%s", err, string(out))
	}

	// Clean state
	res, err := git.CheckGitClean(tempDir)
	if err != nil {
		t.Fatalf("CheckGitClean error: %v", err)
	}
	if !res.IsGitRepo || !res.IsClean {
		t.Errorf("Expected clean git repo, got IsGitRepo=%v, IsClean=%v", res.IsGitRepo, res.IsClean)
	}

	// Create an untracked file -> dirty
	_ = os.WriteFile(filepath.Join(tempDir, "untracked.txt"), []byte("hello"), 0644)
	resDirty, err := git.CheckGitClean(tempDir)
	if err != nil {
		t.Fatalf("CheckGitClean error: %v", err)
	}
	if resDirty.IsClean {
		t.Errorf("Expected dirty git repo after adding untracked.txt")
	}
	if len(resDirty.UncommittedFiles) == 0 {
		t.Errorf("Expected uncommitted files list to be non-empty")
	}
}

func TestDedicatedInitModuleAndCleanSymmetry(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-symmetry-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	srcDir := filepath.Join(tempDir, "src")
	_ = os.MkdirAll(srcDir, 0755)

	mainContent := "import React from 'react';\nimport ReactDOM from 'react-dom/client';\n\nReactDOM.createRoot(document.getElementById('root')!).render(<App />);\n"
	mainFile := filepath.Join(srcDir, "main.tsx")
	_ = os.WriteFile(mainFile, []byte(mainContent), 0644)
	_ = os.WriteFile(filepath.Join(tempDir, "package.json"), []byte(`{"name":"test-app","dependencies":{"@loopie-sh/sdk":"^1.0.0"}}`), 0644)

	// 1. Inject SDK
	detail := injector.InjectSDKWithOptions(tempDir, injector.InjectOptions{Framework: scanner.FrameworkVite, AppID: "app_test_123", Token: "app_test_123", CollectorHost: "https://api.loopie.one"})
	if len(detail.CreatedFiles) == 0 || detail.InjectedFile != "src/main.tsx" {
		t.Fatalf("Expected dedicated init file creation and main.tsx injection, got: %+v", detail)
	}

	// Verify init file exists
	initFile := filepath.Join(tempDir, "src", "loopie.init.ts")
	if _, err := os.Stat(initFile); err != nil {
		t.Fatalf("Expected %s to exist", initFile)
	}

	// Verify entry file contains single-line import
	mainData, _ := os.ReadFile(mainFile)
	if !strings.Contains(string(mainData), "import './loopie.init';") {
		t.Fatalf("Expected main.tsx to contain single-line import, got:\n%s", string(mainData))
	}

	// Inject AI Skill
	skillFile := injector.InjectSkill(tempDir)
	if skillFile == "" {
		t.Fatalf("Failed to inject skill")
	}

	// Verify gitignore has sentinel block
	gitIgnoreData, _ := os.ReadFile(filepath.Join(tempDir, ".gitignore"))
	if !strings.Contains(string(gitIgnoreData), injector.GitignoreBlockStart) {
		t.Errorf("Expected sentinel start block in .gitignore")
	}

	// Persist Manifest into .loopie.json
	_ = config.SaveLocalConfig(&config.LocalConfig{
		AppID: "app_test_123",
		Assets: &config.AssetManifest{
			CreatedFiles: []string{
				"src/loopie.init.ts",
				".agents/skills/loopie/SKILL.md",
				".cursor/rules/loopie.mdc",
			},
			EntryInjections: []config.EntryInjection{
				{
					File: "src/main.tsx",
					Line: "import './loopie.init';",
				},
			},
			GitignoreBlock: true,
		},
	}, tempDir)

	// 2. Perform EjectSDK
	ejectRes := injector.EjectSDK(tempDir)
	if !ejectRes.Success {
		t.Fatalf("EjectSDK failed")
	}

	// Verify dedicated init file deleted
	if _, err := os.Stat(initFile); err == nil {
		t.Errorf("loopie.init.ts was not deleted")
	}

	// Verify skill & cursor rules deleted
	if _, err := os.Stat(filepath.Join(tempDir, ".agents", "skills", "loopie")); err == nil {
		t.Errorf(".agents/skills/loopie was not deleted")
	}
	if _, err := os.Stat(filepath.Join(tempDir, ".cursor", "rules", "loopie.mdc")); err == nil {
		t.Errorf(".cursor/rules/loopie.mdc was not deleted")
	}

	// Verify gitignore block reverted
	gitIgnoreReverted, _ := os.ReadFile(filepath.Join(tempDir, ".gitignore"))
	if strings.Contains(string(gitIgnoreReverted), injector.GitignoreBlockStart) {
		t.Errorf("Sentinel block was not reverted from .gitignore")
	}

	// Verify main.tsx restored
	restoredMain, _ := os.ReadFile(mainFile)
	if strings.Contains(string(restoredMain), "loopie") {
		t.Errorf("main.tsx still has loopie reference: %s", string(restoredMain))
	}

	// Clean local config file (as performed in clean all)
	_ = os.Remove(filepath.Join(tempDir, ".loopie.json"))

	// Verify residual check
	residual := injector.ResidualCheck(tempDir)
	if !residual.Clean {
		t.Errorf("ResidualCheck reported remaining occurrences: %v", residual.RemainingOccurrences)
	}
}

func TestPrettierFormatImmunity(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-prettier-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	srcDir := filepath.Join(tempDir, "src")
	_ = os.MkdirAll(srcDir, 0755)

	// Simulate a main.tsx after Prettier or ESLint simple-import-sort reordered imports
	formattedContent := "// User header comment\nimport './loopie.init';\nimport React from 'react';\nimport { createRoot } from 'react-dom/client';\n\n// Application entry\ncreateRoot(document.getElementById('root')!).render(<App />);\n"
	mainFile := filepath.Join(srcDir, "main.tsx")
	_ = os.WriteFile(mainFile, []byte(formattedContent), 0644)
	_ = os.WriteFile(filepath.Join(srcDir, "loopie.init.ts"), []byte("// init"), 0644)

	ejectRes := injector.EjectSDK(tempDir)
	if !ejectRes.Success {
		t.Fatalf("EjectSDK failed")
	}

	cleanedContent, _ := os.ReadFile(mainFile)
	cleanedStr := string(cleanedContent)

	if strings.Contains(cleanedStr, "loopie.init") {
		t.Errorf("Expected loopie.init to be removed from formatted main.tsx")
	}
	if !strings.Contains(cleanedStr, "// User header comment") {
		t.Errorf("User comment was accidentally removed")
	}
	if !strings.Contains(cleanedStr, "// Application entry") {
		t.Errorf("Application comment was accidentally removed")
	}
	if !strings.Contains(cleanedStr, "createRoot(document.getElementById('root')!).render(<App />);") {
		t.Errorf("Business code was corrupted")
	}
}

func TestResidualCheckDetection(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-residual-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	// Fresh empty directory should be clean
	initial := injector.ResidualCheck(tempDir)
	if !initial.Clean {
		t.Errorf("Expected empty dir to be clean, got: %v", initial.RemainingOccurrences)
	}

	// Create residual file
	_ = os.WriteFile(filepath.Join(tempDir, "loopie.init.js"), []byte("// residual"), 0644)
	afterFile := injector.ResidualCheck(tempDir)
	if afterFile.Clean {
		t.Errorf("Expected ResidualCheck to detect loopie.init.js")
	}

	// Clean it up
	_ = os.Remove(filepath.Join(tempDir, "loopie.init.js"))
	finalCheck := injector.ResidualCheck(tempDir)
	if !finalCheck.Clean {
		t.Errorf("Expected clean after removing residual file")
	}
}

func TestLayoutIndentationByteExactSymmetry(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-indent-symmetry-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	layoutDir := filepath.Join(tempDir, "src", "app")
	_ = os.MkdirAll(layoutDir, 0755)

	originalLayout := `import "./globals.css"

export default function RootLayout(props: { children: React.ReactNode }) {
  return (
    <html lang="en" data-mode="light">
      <body>
        <main className="relative">{props.children}</main>
      </body>
    </html>
  )
}
`
	layoutFile := filepath.Join(layoutDir, "layout.tsx")
	_ = os.WriteFile(layoutFile, []byte(originalLayout), 0644)

	// Inject SDK
	detail := injector.InjectSDKWithOptions(tempDir, injector.InjectOptions{Framework: scanner.FrameworkNextApp, AppID: "app_test_layout", Token: "app_test_layout", CollectorHost: "https://api.loopie.one"})
	if detail == nil || detail.InjectedFile != "src/app/layout.tsx" {
		t.Fatalf("Expected injection into src/app/layout.tsx")
	}

	injectedData, _ := os.ReadFile(layoutFile)
	injectedStr := string(injectedData)

	// Verify that </body> still has exact 6 spaces indentation
	if !strings.Contains(injectedStr, "      </body>") {
		t.Fatalf("Expected </body> to retain exact 6-space indentation, got:\n%s", injectedStr)
	}
	// Verify tracker is indented with 8 spaces
	if !strings.Contains(injectedStr, "        <LoopieTracker />") {
		t.Fatalf("Expected LoopieTracker to be indented with 8 spaces, got:\n%s", injectedStr)
	}

	// Eject SDK
	ejectRes := injector.EjectSDK(tempDir)
	if !ejectRes.Success {
		t.Fatalf("EjectSDK failed")
	}

	cleanedData, _ := os.ReadFile(layoutFile)
	cleanedStr := string(cleanedData)

	if cleanedStr != originalLayout {
		t.Fatalf("Expected byte-exact symmetry restoration of layout.tsx.\nExpected:\n%s\nGot:\n%s", originalLayout, cleanedStr)
	}
}

func TestNonDestructiveManifestClean(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-manifest-clean-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	originalPkg := `{
  "author": "Alice Example <alice@example.com> & Bob Example <bob@example.com>",
  "name": "sample-storefront",
  "version": "1.0.3",
  "dependencies": {
    "@headlessui/react": "^2.2.0",
    "@loopie-sh/sdk": "^1.0.3",
    "tailwindcss-radix": "^2.8.0"
  },
  "scripts": {
    "dev": "next dev"
  }
}
`
	pkgPath := filepath.Join(tempDir, "package.json")
	_ = os.WriteFile(pkgPath, []byte(originalPkg), 0644)

	res := injector.UninstallSDKDependency(tempDir, "npm")
	if !res.Success || !res.PackageRemoved {
		t.Fatalf("UninstallSDKDependency failed: %+v", res)
	}

	cleanedData, _ := os.ReadFile(pkgPath)
	cleanedStr := string(cleanedData)

	// Verify @loopie-sh/sdk removed
	if strings.Contains(cleanedStr, "@loopie-sh/sdk") {
		t.Errorf("@loopie-sh/sdk still present in package.json")
	}

	// Verify author field and < > not escaped to \u003c
	if !strings.Contains(cleanedStr, `"author": "Alice Example <alice@example.com> & Bob Example <bob@example.com>"`) {
		t.Errorf("Author field corrupted or HTML-escaped: %s", cleanedStr)
	}

	// Verify original key ordering preserved: "author" comes before "name"
	authorIdx := strings.Index(cleanedStr, `"author"`)
	nameIdx := strings.Index(cleanedStr, `"name"`)
	if authorIdx == -1 || nameIdx == -1 || authorIdx >= nameIdx {
		t.Errorf("Key ordering was mutated, expected author before name: %s", cleanedStr)
	}
}
