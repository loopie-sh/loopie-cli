package git

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func runGitFixture(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "core.autocrlf=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return string(out)
}

func initCommittedRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGitFixture(t, dir, "init")
	runGitFixture(t, dir, "config", "user.email", "test@loopie.invalid")
	runGitFixture(t, dir, "config", "user.name", "Loopie Test")
	runGitFixture(t, dir, "config", "core.autocrlf", "false")

	if err := os.MkdirAll(filepath.Join(dir, "src"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>\n  <body>hello</body>\n</html>\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "app.tsx"), []byte("export const a = 1;\nexport const b = 2;\n"), 0644); err != nil {
		t.Fatal(err)
	}
	runGitFixture(t, dir, "add", "-A")
	runGitFixture(t, dir, "commit", "-m", "init")
	return dir
}

func convertToCRLF(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	crlf := bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n"))
	if err := os.WriteFile(path, crlf, 0644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckGitClean(t *testing.T) {
	tempDir := t.TempDir()

	// In a fresh temp directory without git, it should degrade gracefully
	res, err := CheckGitClean(tempDir)
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if res.IsGitRepo {
		t.Errorf("Expected IsGitRepo to be false in tempDir without git")
	}
	if !res.IsClean {
		t.Errorf("Expected IsClean to be true when not a git repo")
	}
}

func TestCheckGitClean_CRLFAndDirtyScenarios(t *testing.T) {
	t.Run("1_pure_clean_repo", func(t *testing.T) {
		dir := initCommittedRepo(t)
		res, err := CheckGitClean(dir)
		if err != nil {
			t.Fatalf("CheckGitClean error: %v", err)
		}
		if !res.IsGitRepo || !res.IsClean || res.State != "clean" {
			t.Fatalf("expected clean repo, got %+v", res)
		}
		if len(res.UncommittedFiles) != 0 || len(res.EOLOnlyPaths) != 0 {
			t.Fatalf("expected no uncommitted/eol paths, got %+v", res)
		}
	})

	t.Run("2_crlf_only_diff_is_clean_with_eol_normalization", func(t *testing.T) {
		dir := initCommittedRepo(t)
		convertToCRLF(t, filepath.Join(dir, "index.html"))
		convertToCRLF(t, filepath.Join(dir, "src", "app.tsx"))

		porcelain := runGitFixture(t, dir, "status", "--porcelain")
		if porcelain == "" {
			t.Fatal("precondition failed: git status --porcelain should report CRLF differences")
		}

		res, err := CheckGitClean(dir)
		if err != nil {
			t.Fatalf("CheckGitClean error: %v", err)
		}
		if !res.IsGitRepo || !res.IsClean {
			t.Fatalf("expected CRLF-only repo to be clean, got %+v", res)
		}
		if res.State != "clean_with_eol_normalization" {
			t.Fatalf("expected state clean_with_eol_normalization, got %q", res.State)
		}
		want := []string{"index.html", "src/app.tsx"}
		if !reflect.DeepEqual(res.EOLOnlyPaths, want) {
			t.Fatalf("expected EOLOnlyPaths=%v, got %v", want, res.EOLOnlyPaths)
		}
		if len(res.RealChangePaths) != 0 || len(res.UntrackedPaths) != 0 {
			t.Fatalf("expected no real/untracked paths, got %+v", res)
		}
	})

	t.Run("3_real_content_change_is_still_dirty", func(t *testing.T) {
		dir := initCommittedRepo(t)
		indexPath := filepath.Join(dir, "index.html")
		convertToCRLF(t, indexPath)
		raw, err := os.ReadFile(indexPath)
		if err != nil {
			t.Fatal(err)
		}
		modified := bytes.ReplaceAll(raw, []byte("hello"), []byte("hellp"))
		if err := os.WriteFile(indexPath, modified, 0644); err != nil {
			t.Fatal(err)
		}

		res, err := CheckGitClean(dir)
		if err != nil {
			t.Fatalf("CheckGitClean error: %v", err)
		}
		if res.IsClean || res.State != "dirty" {
			t.Fatalf("expected real 1-byte change to be dirty, got %+v", res)
		}
		if !reflect.DeepEqual(res.RealChangePaths, []string{"index.html"}) {
			t.Fatalf("expected RealChangePaths=[index.html], got %v", res.RealChangePaths)
		}
	})

	t.Run("4_untracked_file_is_still_dirty", func(t *testing.T) {
		dir := initCommittedRepo(t)
		convertToCRLF(t, filepath.Join(dir, "index.html"))
		if err := os.WriteFile(filepath.Join(dir, "extra.txt"), []byte("new file\n"), 0644); err != nil {
			t.Fatal(err)
		}

		res, err := CheckGitClean(dir)
		if err != nil {
			t.Fatalf("CheckGitClean error: %v", err)
		}
		if res.IsClean || res.State != "dirty" {
			t.Fatalf("expected untracked file to mark repo dirty, got %+v", res)
		}
		if !reflect.DeepEqual(res.UntrackedPaths, []string{"extra.txt"}) {
			t.Fatalf("expected UntrackedPaths=[extra.txt], got %v", res.UntrackedPaths)
		}
	})
}
