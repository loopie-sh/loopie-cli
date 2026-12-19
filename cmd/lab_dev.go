//go:build dev

package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/spf13/cobra"
)

type labRunOptions struct {
	project       string
	noScreenshots bool
	screenshots   bool
	outputDir     string
	outputAlias   string
	labDir        string
	labRootAlias  string
	webpackL2     bool
	runtimeRoot   string
	chromium      string
	cdp           string
}

type labVerifyOptions struct {
	labDir       string
	labRootAlias string
	includeProd  bool
	runtimeRoot  string
	runRoot      string
	cdpEndpoint  string
}

func registerLabCommands(root *cobra.Command) {
	if root == nil {
		return
	}
	root.AddCommand(newLabCommand())
}

func newLabCommand() *cobra.Command {
	labCmd := &cobra.Command{
		Use:   "lab",
		Short: "Internal semantic lab testbed commands (dev build only)",
		Long:  "Internal development-only semantic lab commands. Physically stripped from default production builds.",
	}
	labCmd.AddCommand(newLabRunCommand())
	labCmd.AddCommand(newLabVerifyCommand())
	return labCmd
}

func newLabRunCommand() *cobra.Command {
	opts := &labRunOptions{}
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run the end-to-end semantic lab pipeline against a target project",
		RunE: func(cmd *cobra.Command, args []string) error {
			return executeLabRun(cmd, opts)
		},
	}
	cmd.Flags().StringVar(&opts.project, "project", "", "Target frontend project directory (read-only input)")
	cmd.Flags().BoolVar(&opts.noScreenshots, "no-screenshots", false, "Disable screenshot capture and HTML album rendering")
	cmd.Flags().BoolVar(&opts.screenshots, "screenshots", false, "Enable screenshot capture and offline HTML album rendering")
	cmd.Flags().StringVar(&opts.outputDir, "output-dir", "", "Output directory for lab artifacts and reports")
	cmd.Flags().StringVar(&opts.outputAlias, "output", "", "Alias for --output-dir")
	cmd.Flags().StringVar(&opts.labDir, "lab-dir", "", "Override semantic_lab script directory")
	cmd.Flags().StringVar(&opts.labRootAlias, "lab-root", "", "Alias for --lab-dir")
	cmd.Flags().BoolVar(&opts.webpackL2, "webpack-l2", false, "Enable Webpack L2 tagging check in isolated sandbox")
	cmd.Flags().StringVar(&opts.runtimeRoot, "runtime-root", "", "Override Playwright runtime root directory")
	cmd.Flags().StringVar(&opts.chromium, "chromium", "", "Override Chromium executable path")
	cmd.Flags().StringVar(&opts.cdp, "cdp", "", "Override Chrome DevTools Protocol endpoint")
	return cmd
}

func newLabVerifyCommand() *cobra.Command {
	opts := &labVerifyOptions{}
	cmd := &cobra.Command{
		Use:   "verify",
		Short: "Run semantic lab self-verification suites (R5 batches + lie detector + answer card gate)",
		RunE: func(cmd *cobra.Command, args []string) error {
			return executeLabVerify(cmd, opts)
		},
	}
	cmd.Flags().StringVar(&opts.labDir, "lab-dir", "", "Override semantic_lab script directory")
	cmd.Flags().StringVar(&opts.labRootAlias, "lab-root", "", "Alias for --lab-dir")
	cmd.Flags().BoolVar(&opts.includeProd, "include-prod", false, "Also run R5 prod core and SDK verification batches")
	cmd.Flags().StringVar(&opts.runtimeRoot, "runtime-root", "", "Override Playwright runtime root directory")
	cmd.Flags().StringVar(&opts.runRoot, "run-root", "", "Override temporary run root directory")
	cmd.Flags().StringVar(&opts.cdpEndpoint, "cdp-endpoint", "", "Override Chrome DevTools Protocol endpoint")
	return cmd
}

func executeLabRun(cmd *cobra.Command, opts *labRunOptions) error {
	if opts.screenshots && opts.noScreenshots {
		return exitcode.NewInvalidArgs("--screenshots and --no-screenshots are mutually exclusive")
	}
	if strings.TrimSpace(opts.project) == "" {
		return exitcode.NewInvalidArgs("Missing required argument: --project <dir>")
	}
	explicitLabDir := firstNonEmpty(opts.labDir, opts.labRootAlias)
	labDir, err := resolveLabDir(explicitLabDir, "run.mjs")
	if err != nil {
		return err
	}
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		return exitcode.NewEnvUnavailable("Node.js runtime not found in PATH (required for loopie lab)")
	}

	scriptPath := filepath.Join(labDir, "run.mjs")
	nodeArgs := []string{scriptPath, "--project", opts.project}
	if opts.noScreenshots {
		nodeArgs = append(nodeArgs, "--no-screenshots")
	} else if opts.screenshots {
		nodeArgs = append(nodeArgs, "--screenshots")
	}
	if outDir := firstNonEmpty(opts.outputDir, opts.outputAlias); outDir != "" {
		nodeArgs = append(nodeArgs, "--output", outDir)
	}
	if opts.webpackL2 {
		nodeArgs = append(nodeArgs, "--webpack-l2")
	}
	if opts.runtimeRoot != "" {
		nodeArgs = append(nodeArgs, "--runtime-root", opts.runtimeRoot)
	}
	if opts.chromium != "" {
		nodeArgs = append(nodeArgs, "--chromium", opts.chromium)
	}
	if opts.cdp != "" {
		nodeArgs = append(nodeArgs, "--cdp", opts.cdp)
	}
	var extraEnv []string
	if selfExe, exeErr := os.Executable(); exeErr == nil && selfExe != "" {
		nodeArgs = append(nodeArgs, "--cli-bin", selfExe)
		extraEnv = append(extraEnv, "LOOPIE_CLI_BIN="+selfExe)
	}
	if output.IsJSONMode() {
		nodeArgs = append(nodeArgs, "--json")
	}

	return runLabNodeScript(cmd, nodeBin, nodeArgs, labDir, extraEnv)
}

func executeLabVerify(cmd *cobra.Command, opts *labVerifyOptions) error {
	explicitLabDir := firstNonEmpty(opts.labDir, opts.labRootAlias)
	labDir, err := resolveLabDir(explicitLabDir, "verify.mjs")
	if err != nil {
		return err
	}
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		return exitcode.NewEnvUnavailable("Node.js runtime not found in PATH (required for loopie lab)")
	}

	scriptPath := filepath.Join(labDir, "verify.mjs")
	nodeArgs := []string{scriptPath}
	if opts.includeProd {
		nodeArgs = append(nodeArgs, "--include-prod")
	}
	if opts.runtimeRoot != "" {
		nodeArgs = append(nodeArgs, "--runtime-root", opts.runtimeRoot)
	}
	if opts.runRoot != "" {
		nodeArgs = append(nodeArgs, "--run-root", opts.runRoot)
	}
	if opts.cdpEndpoint != "" {
		nodeArgs = append(nodeArgs, "--cdp-endpoint", opts.cdpEndpoint)
	}
	if output.IsJSONMode() {
		nodeArgs = append(nodeArgs, "--json")
	}

	return runLabNodeScript(cmd, nodeBin, nodeArgs, labDir, nil)
}

func runLabNodeScript(cmd *cobra.Command, nodeBin string, args []string, workDir string, extraEnv []string) error {
	proc := exec.Command(nodeBin, args...)
	proc.Dir = workDir
	proc.Stdout = cmd.OutOrStdout()
	proc.Stderr = cmd.ErrOrStderr()
	proc.Stdin = cmd.InOrStdin()
	if len(extraEnv) > 0 {
		proc.Env = append(os.Environ(), extraEnv...)
	}
	if err := proc.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code := exitErr.ExitCode()
			if code == 0 {
				code = exitcode.ExitGateViolation
			}
			return &silentExitError{code: code}
		}
		return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to launch semantic lab script: %v", err))
	}
	return nil
}

func resolveLabDir(explicitDir string, requiredEntry string) (string, error) {
	if trimmed := strings.TrimSpace(explicitDir); trimmed != "" {
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return "", exitcode.NewInvalidArgs(fmt.Sprintf("Invalid --lab-dir path: %v", err))
		}
		if hasLabEntry(abs, requiredEntry) {
			return abs, nil
		}
		return "", exitcode.NewEnvUnavailable(fmt.Sprintf("semantic_lab entry %q not found in %s", requiredEntry, abs))
	}

	for _, envKey := range []string{"LOOPIE_LAB_DIR", "LOOPIE_LAB_ROOT"} {
		if envVal := strings.TrimSpace(os.Getenv(envKey)); envVal != "" {
			if abs, err := filepath.Abs(envVal); err == nil && hasLabEntry(abs, requiredEntry) {
				return abs, nil
			}
		}
	}

	var searchRoots []string
	if wd, err := os.Getwd(); err == nil && wd != "" {
		searchRoots = append(searchRoots, wd)
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		searchRoots = append(searchRoots, filepath.Dir(exe))
	}

	relPatterns := [][]string{
		{"semantic_lab"},
		{"tools", "semantic_lab"},
		{"Loopie_CLI", "tools", "semantic_lab"},
	}

	seen := make(map[string]struct{})
	for _, start := range searchRoots {
		cur := start
		for depth := 0; depth < 7; depth++ {
			for _, parts := range relPatterns {
				cand := filepath.Join(append([]string{cur}, parts...)...)
				if _, ok := seen[cand]; ok {
					continue
				}
				seen[cand] = struct{}{}
				if hasLabEntry(cand, requiredEntry) {
					return cand, nil
				}
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}

	return "", exitcode.NewEnvUnavailable(
		fmt.Sprintf("Unable to locate semantic_lab/%s. Pass --lab-dir <path> or set LOOPIE_LAB_ROOT.", requiredEntry),
	)
}

func hasLabEntry(dir string, entry string) bool {
	st, err := os.Stat(filepath.Join(dir, entry))
	return err == nil && !st.IsDir()
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
