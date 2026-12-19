package semanticv4

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathGuardTraversalPrefixAndReadonlyPrecedence(t *testing.T) {
	base := t.TempDir()
	readonlyDir := filepath.Join(base, "readonly_src")
	writableA := filepath.Join(base, "a")
	siblingAB := filepath.Join(base, "ab")
	nestedReadonly := filepath.Join(writableA, "locked_sub")
	tempDir := filepath.Join(base, "tmp_area")

	for _, d := range []string{readonlyDir, writableA, siblingAB, nestedReadonly, tempDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	guard := NewPathGuard(
		[]string{readonlyDir, nestedReadonly},
		[]string{writableA},
		[]string{tempDir},
		"test-sandbox",
	)

	// 1. Path traversal escaping writableA into readonly or outside.
	traversalTarget := filepath.Join(writableA, "..", "..", "etc", "passwd")
	if err := guard.CheckWrite(traversalTarget, "traversal"); err == nil {
		t.Fatalf("expected traversal target %q to be blocked", traversalTarget)
	} else {
		var sbErr *PathSandboxError
		if !errors.As(err, &sbErr) || sbErr.ExitCode != ExitCodeWriteGate {
			t.Fatalf("expected PathSandboxError with exit code %d, got %T (%v)", ExitCodeWriteGate, err, err)
		}
	}

	// 2. Sibling prefix spoofing: "ab/file.json" must NOT match allowed root "a".
	spoofTarget := filepath.Join(siblingAB, "file.json")
	if err := guard.CheckWrite(spoofTarget, "sibling-prefix"); err == nil {
		t.Fatalf("expected sibling prefix %q to be blocked against root %q", spoofTarget, writableA)
	}

	// 3. Nested readonly root inside writable root: readonly MUST win.
	nestedTarget := filepath.Join(nestedReadonly, "out.json")
	if err := guard.CheckWrite(nestedTarget, "nested-readonly"); err == nil {
		t.Fatalf("expected nested readonly target %q to be blocked", nestedTarget)
	}
	if err := AtomicWriteJSON(guard, nestedTarget, map[string]string{"x": "1"}, "nested"); err == nil {
		t.Fatalf("expected AtomicWriteJSON to block nested readonly write")
	}
	if _, err := os.Stat(nestedTarget); !os.IsNotExist(err) {
		t.Fatalf("blocked target %q must not be created on disk", nestedTarget)
	}

	// 4. Direct readonly target blocked by AssertNotReadonly and CheckWrite.
	roTarget := filepath.Join(readonlyDir, "app.tsx")
	if err := guard.AssertNotReadonly(roTarget, "ro"); err == nil {
		t.Fatalf("expected AssertNotReadonly to block %q", roTarget)
	}

	// 5. Positive control: writing inside writableA and tempDir succeeds atomically.
	okTarget := filepath.Join(writableA, "sub", "artifact.json")
	if err := AtomicWriteJSON(guard, okTarget, struct {
		HTML string `json:"html"`
		Text string `json:"text"`
	}{HTML: "<button>&</button>", Text: "Café button"}, "ok-write"); err != nil {
		t.Fatalf("expected writable target %q to succeed, got: %v", okTarget, err)
	}
	raw, err := os.ReadFile(okTarget)
	if err != nil {
		t.Fatalf("read written artifact: %v", err)
	}
	if !strings.Contains(string(raw), "<button>&</button>") || !strings.Contains(string(raw), "Café button") {
		t.Fatalf("expected unescaped HTML and Unicode in atomic JSON, got: %s", string(raw))
	}

	tmpTarget := filepath.Join(tempDir, "scratch.json")
	if err := guard.CheckWrite(tmpTarget, "temp-ok"); err != nil {
		t.Fatalf("expected temp target %q to be allowed, got: %v", tmpTarget, err)
	}
}

func TestPathGuardSymlinkEscapeBlocked(t *testing.T) {
	base := t.TempDir()
	readonlyDir := filepath.Join(base, "readonly")
	writableDir := filepath.Join(base, "writable")
	if err := os.MkdirAll(readonlyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(writableDir, 0o755); err != nil {
		t.Fatal(err)
	}

	linkPath := filepath.Join(writableDir, "escape_link")
	if err := os.Symlink(readonlyDir, linkPath); err != nil {
		t.Skipf("symlink creation unavailable in this environment: %v", err)
	}

	guard := NewPathGuard([]string{readonlyDir}, []string{writableDir}, nil, "symlink-test")
	escapedFile := filepath.Join(linkPath, "not_yet_created", "evil.json")
	if err := guard.CheckWrite(escapedFile, "symlink-escape"); err == nil {
		t.Fatalf("expected symlink escape %q -> readonly to be blocked", escapedFile)
	}
	if err := AtomicWriteJSON(guard, escapedFile, map[string]string{"bad": "1"}, "symlink-write"); err == nil {
		t.Fatalf("expected AtomicWriteJSON through symlink to fail")
	}
	if _, err := os.Stat(filepath.Join(readonlyDir, "not_yet_created", "evil.json")); !os.IsNotExist(err) {
		t.Fatalf("file must not be written into readonly dir via symlink")
	}
}

func TestPathGuardIsolatedRootAndEnvRoundtrip(t *testing.T) {
	base := t.TempDir()
	srcDir := filepath.Join(base, "src")
	outDir := filepath.Join(base, "out")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	guard := NewPathGuard([]string{srcDir}, []string{outDir}, nil, "iso")

	// Disjoint writable isolated root -> allowed.
	if err := guard.CheckIsolatedRoot(filepath.Join(outDir, "copy"), srcDir); err != nil {
		t.Fatalf("expected disjoint isolated root to pass, got: %v", err)
	}
	// Overlapping with source -> rejected.
	if err := guard.CheckIsolatedRoot(filepath.Join(srcDir, "nested"), srcDir); err == nil {
		t.Fatalf("expected isolated root inside source to fail")
	}

	// Env roundtrip.
	encoded, err := guard.ExportEnv()
	if err != nil {
		t.Fatalf("ExportEnv: %v", err)
	}
	parsed := ParsePathGuardEnv(encoded)
	if parsed == nil || parsed.Label != "iso" || len(parsed.Readonly) != 1 || len(parsed.Writable) != 1 {
		t.Fatalf("unexpected ParsePathGuardEnv result: %+v", parsed)
	}
	if bad := ParsePathGuardEnv("{not-json"); bad != nil {
		t.Fatalf("expected malformed env json to return nil, got %+v", bad)
	}
}

func TestPathGuardSymlinkCycleDepthLimit(t *testing.T) {
	// 1. Direct depth-limit guard verification (works regardless of OS symlink permissions).
	if _, err := evalSymlinksWithMissingTailDepth(filepath.Join(t.TempDir(), "x"), maxSymlinkEvalDepth+1); err == nil || !strings.Contains(err.Error(), "too many levels of symbolic links") {
		t.Fatalf("expected symlink depth limit error, got: %v", err)
	}

	// 2. Real cyclic symlink test when os.Symlink is permitted.
	base := t.TempDir()
	linkA := filepath.Join(base, "link_a")
	linkB := filepath.Join(base, "link_b")
	if err := os.Symlink(linkB, linkA); err != nil {
		t.Skipf("symlink creation unavailable in this environment: %v", err)
	}
	if err := os.Symlink(linkA, linkB); err != nil {
		t.Skipf("second symlink creation unavailable: %v", err)
	}

	target := filepath.Join(linkA, "missing_leaf.json")
	if _, err := evalSymlinksWithMissingTail(target); err == nil {
		t.Fatalf("expected cyclic symlink %q to fail with error, got nil", target)
	}
	guard := NewPathGuard(nil, []string{base}, nil, "cycle-test")
	if err := guard.CheckWrite(target, "cycle"); err == nil {
		t.Fatalf("expected PathGuard.CheckWrite to fail closed on cyclic symlink %q", target)
	}
}
