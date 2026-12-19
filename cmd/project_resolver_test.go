package cmd

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/loopie/cli/pkg/config"
)

func TestResolveProjectDirectory_Direct(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "loopie-resolver-direct-*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	defer os.RemoveAll(tempDir)

	_ = os.WriteFile(filepath.Join(tempDir, config.LOCAL_CONFIG_FILE), []byte(`{"app_id":"test-1"}`), 0644)

	res := resolveProjectDirectory(tempDir)
	if res != tempDir {
		t.Errorf("expected %s, got %s", tempDir, res)
	}
}

func TestResolveProjectDirectory_ChildSubproject(t *testing.T) {
	parentDir, err := os.MkdirTemp("", "loopie-resolver-parent-*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	defer os.RemoveAll(parentDir)

	subDir := filepath.Join(parentDir, "my-app")
	_ = os.MkdirAll(subDir, 0755)
	_ = os.WriteFile(filepath.Join(subDir, config.LOCAL_CONFIG_FILE), []byte(`{"app_id":"sub-app-1"}`), 0644)

	res := resolveProjectDirectory(parentDir)
	if res != subDir {
		t.Errorf("expected child %s, got %s", subDir, res)
	}
}

func TestResolveProjectDirectory_ParentTraversal(t *testing.T) {
	projDir, err := os.MkdirTemp("", "loopie-resolver-proj-*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	defer os.RemoveAll(projDir)

	_ = os.WriteFile(filepath.Join(projDir, config.LOCAL_CONFIG_FILE), []byte(`{"app_id":"parent-app"}`), 0644)

	deepDir := filepath.Join(projDir, "src", "components", "buttons")
	_ = os.MkdirAll(deepDir, 0755)

	res := resolveProjectDirectory(deepDir)
	if res != projDir {
		t.Errorf("expected parent %s, got %s", projDir, res)
	}
}

func TestResolveProjectDirectory_MonorepoGrouping(t *testing.T) {
	monoDir, err := os.MkdirTemp("", "loopie-resolver-mono-*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	defer os.RemoveAll(monoDir)

	webDir := filepath.Join(monoDir, "apps", "web")
	_ = os.MkdirAll(webDir, 0755)
	_ = os.WriteFile(filepath.Join(webDir, config.LOCAL_CONFIG_FILE), []byte(`{"app_id":"web-app"}`), 0644)

	res := resolveProjectDirectory(monoDir)
	if res != webDir {
		t.Errorf("expected apps/web %s, got %s", webDir, res)
	}
}

func TestResolveProjectDirectory_MultipleSubprojectsPicksLatest(t *testing.T) {
	parentDir, err := os.MkdirTemp("", "loopie-resolver-multi-*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	defer os.RemoveAll(parentDir)

	app1 := filepath.Join(parentDir, "app1")
	app2 := filepath.Join(parentDir, "app2")
	_ = os.MkdirAll(app1, 0755)
	_ = os.MkdirAll(app2, 0755)

	_ = os.WriteFile(filepath.Join(app1, config.LOCAL_CONFIG_FILE), []byte(`{"app_id":"app1"}`), 0644)
	time.Sleep(10 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(app2, config.LOCAL_CONFIG_FILE), []byte(`{"app_id":"app2"}`), 0644)

	res := resolveProjectDirectory(parentDir)
	if res != app2 {
		t.Errorf("expected latest modified app2 %s, got %s", app2, res)
	}
}

func TestResolveProjectDirectory_CandidateNode(t *testing.T) {
	parentDir, err := os.MkdirTemp("", "loopie-resolver-cand-*")
	if err != nil {
		t.Fatalf("MkdirTemp failed: %v", err)
	}
	defer os.RemoveAll(parentDir)

	frontendDir := filepath.Join(parentDir, "frontend")
	_ = os.MkdirAll(frontendDir, 0755)
	_ = os.WriteFile(filepath.Join(frontendDir, "package.json"), []byte(`{"name":"candidate-app"}`), 0644)

	res := resolveProjectDirectory(parentDir)
	if res != frontendDir {
		t.Errorf("expected candidate %s, got %s", frontendDir, res)
	}
}

func TestResolveProjectDirectory_WorkspaceAndProbeStatus(t *testing.T) {
	parentDir := t.TempDir()
	subDir := filepath.Join(parentDir, "web-storefront")
	if err := os.MkdirAll(filepath.Join(subDir, "node_modules", "@loopie-sh", "sdk"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(subDir, ".loopie", "contexts"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "package.json"), []byte(`{"name":"web-storefront","dependencies":{"@loopie-sh/sdk":"^1.0.0"}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "node_modules", "@loopie-sh", "sdk", "package.json"), []byte(`{"name":"@loopie-sh/sdk","version":"1.0.0"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "loopie.init.ts"), []byte(`import '@loopie-sh/sdk';`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, ".loopie", "contexts", "app_ws_probe.json"), []byte(`{"routes":{}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveLocalConfig(&config.LocalConfig{
		AppID:   "app_ws_probe",
		AppName: "Web Storefront",
	}, subDir); err != nil {
		t.Fatal(err)
	}

	res := resolveProjectDirectory(parentDir)
	if res != subDir {
		t.Errorf("expected parent workspace to resolve to %s, got %s", subDir, res)
	}

	// Probe parent directory status to verify subproject resolution marks Step 2 as completed.
	st := probeCurrentStatus(parentDir)
	if st.Project.Path != subDir {
		t.Errorf("expected Project.Path to be %s, got %s", subDir, st.Project.Path)
	}
	if !st.Project.SDKInstalled {
		t.Errorf("expected Project.SDKInstalled = true")
	}
	if !st.Project.ContextCompleted {
		t.Errorf("expected Project.ContextCompleted = true")
	}

	foundSDKStep := false
	for _, step := range st.InitSteps {
		if step.ID == "init_register_sdk" {
			foundSDKStep = true
			if step.State != "completed" {
				t.Errorf("expected init_register_sdk state to be completed, got %s", step.State)
			}
		}
	}
	if !foundSDKStep {
		t.Errorf("init_register_sdk step not found in InitSteps")
	}
}
