//go:build dev

package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/loopie/cli/pkg/exitcode"
	"github.com/spf13/cobra"
)

func findSubcommand(parent *cobra.Command, name string) *cobra.Command {
	for _, sub := range parent.Commands() {
		if sub.Name() == name {
			return sub
		}
	}
	return nil
}

func TestDevBuildRegistersLabCommandAndFlags(t *testing.T) {
	labCmd := findSubcommand(RootCmd, "lab")
	if labCmd == nil {
		t.Fatalf("dev build must register 'lab' subcommand on RootCmd")
	}

	runCmd := findSubcommand(labCmd, "run")
	if runCmd == nil {
		t.Fatalf("dev build must register 'lab run' subcommand")
	}
	for _, flagName := range []string{"project", "no-screenshots", "screenshots", "output-dir", "output", "lab-dir", "lab-root", "webpack-l2", "runtime-root"} {
		if runCmd.Flags().Lookup(flagName) == nil {
			t.Errorf("lab run missing expected flag --%s", flagName)
		}
	}

	verifyCmd := findSubcommand(labCmd, "verify")
	if verifyCmd == nil {
		t.Fatalf("dev build must register 'lab verify' subcommand")
	}
	for _, flagName := range []string{"lab-dir", "lab-root", "include-prod", "runtime-root", "run-root", "cdp-endpoint"} {
		if verifyCmd.Flags().Lookup(flagName) == nil {
			t.Errorf("lab verify missing expected flag --%s", flagName)
		}
	}
}

func TestLabRunFlagValidation(t *testing.T) {
	err := executeLabRun(newLabRunCommand(), &labRunOptions{
		project:       ".",
		screenshots:   true,
		noScreenshots: true,
	})
	appErr, ok := err.(*exitcode.AppError)
	if !ok || appErr.ExitCode != exitcode.ExitInvalidArgs {
		t.Fatalf("expected ExitInvalidArgs for mutually exclusive flags, got %v", err)
	}

	err = executeLabRun(newLabRunCommand(), &labRunOptions{})
	appErr, ok = err.(*exitcode.AppError)
	if !ok || appErr.ExitCode != exitcode.ExitInvalidArgs {
		t.Fatalf("expected ExitInvalidArgs for missing --project, got %v", err)
	}
}

func TestResolveLabDirExplicit(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "verify.mjs"), []byte("console.log('ok')\n"), 0o600); err != nil {
		t.Fatalf("write temp verify.mjs: %v", err)
	}
	got, err := resolveLabDir(tmp, "verify.mjs")
	if err != nil {
		t.Fatalf("resolveLabDir failed for valid dir: %v", err)
	}
	if got != tmp {
		t.Fatalf("expected %q, got %q", tmp, got)
	}

	_, err = resolveLabDir(tmp, "missing.mjs")
	appErr, ok := err.(*exitcode.AppError)
	if !ok || appErr.ExitCode != exitcode.ExitEnvUnavailable {
		t.Fatalf("expected ExitEnvUnavailable for missing entry, got %v", err)
	}
}
