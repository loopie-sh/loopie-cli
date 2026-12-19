package cmd

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/injector"
	"github.com/loopie/cli/pkg/output"
)

var (
	cleanForce  bool
	cleanYes    bool
	cleanDryRun bool
)

// confirmDestructiveAction enforces explicit confirmation before deleting files:
// - --force or --yes bypasses prompting;
// - non-interactive stdin (non-TTY) without --force/--yes is rejected with INVALID_ARGS (exit code 2);
// - interactive TTY prompts the user (y/N).
func confirmDestructiveAction(prompt string, force bool) (bool, error) {
	if force {
		return true, nil
	}
	if !output.IsTTY(os.Stdin) {
		return false, exitcode.NewInvalidArgs("Destructive operation requires confirmation in non-interactive mode. Preview with --dry-run or pass --force / --yes.")
	}
	fmt.Print(prompt)
	reader := bufio.NewReader(os.Stdin)
	ans, _ := reader.ReadString('\n')
	ans = strings.TrimSpace(strings.ToLower(ans))
	if ans != "y" && ans != "yes" {
		if isJSONOutput {
			_ = output.PrintJSON(map[string]interface{}{
				"ok":        false,
				"cancelled": true,
				"message":   "Operation cancelled.",
			})
			return false, nil
		}
		fmt.Println("Operation cancelled.")
		return false, nil
	}
	return true, nil
}

var cleanCmd = &cobra.Command{
	Use:   "clean [target]",
	Short: "Clean up Loopie SDK tracking code, local configurations, or context files",
	Long:  "Clean up Loopie SDK tracking code, local configurations, context files, or AI Agent skills.\nSupported targets: sdk, context, skill, all",
	RunE: func(cmd *cobra.Command, args []string) error {
		target := "all"
		if len(args) > 0 {
			target = args[0]
		}
		wd, _ := os.Getwd()
		if wd == "" {
			wd = "."
		}

		// Handle --dry-run preview mode
		if cleanDryRun {
			plan := previewCleanPlan(wd, target)
			if isJSONOutput {
				return output.PrintJSON(map[string]interface{}{
					"ok":      true,
					"dry_run": true,
					"target":  target,
					"actions": plan,
				})
			}
			fmt.Println("🔍 Loopie Clean --dry-run (Preview of planned actions):")
			if willDelete, ok := plan["will_delete"].([]string); ok && len(willDelete) > 0 {
				fmt.Printf("  Files to be deleted (%d):\n", len(willDelete))
				for _, f := range willDelete {
					fmt.Printf("    - %s\n", f)
				}
			}
			if willRevert, ok := plan["will_revert"].([]string); ok && len(willRevert) > 0 {
				fmt.Printf("  Code entries to be reverted (%d):\n", len(willRevert))
				for _, r := range willRevert {
					fmt.Printf("    - %s\n", r)
				}
			}
			if willCleanIgnore, _ := plan["will_clean_gitignore"].(bool); willCleanIgnore {
				fmt.Println("  .gitignore: Will revert Loopie ignore blocks")
			}
			if pkg, _ := plan["will_uninstall"].(string); pkg != "" {
				fmt.Printf("  Package to be uninstalled: %s\n", pkg)
			}
			fmt.Println("\nDry run completed. No files were modified.")
			return nil
		}

		confirmedForce := cleanForce || cleanYes
		switch target {
		case "sdk":
			ok, err := confirmDestructiveAction("Are you sure you want to remove @loopie-sh/sdk and revert tracking code in this project? (y/N): ", confirmedForce)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}

			res := injector.EjectSDKOnly(wd)
			residual := injector.ResidualCheck(wd)

			if isJSONOutput {
				return output.PrintJSON(map[string]interface{}{
					"ok":               res.Success,
					"action":           "clean_sdk",
					"modified_files":   res.ModifiedFiles,
					"deleted_files":    res.DeletedFiles,
					"uninstall_result": res.UninstallResult,
					"residual_check":   residual,
					"message":          "Successfully removed @loopie-sh/sdk dependency and reverted tracking code.",
				})
			}
			fmt.Println("Cleaned up Loopie SDK and tracking code:")
			if len(res.DeletedFiles) > 0 {
				fmt.Printf("  Deleted files: %s\n", strings.Join(res.DeletedFiles, ", "))
			}
			if len(res.ModifiedFiles) > 0 {
				fmt.Printf("  Reverted code in: %s\n", strings.Join(res.ModifiedFiles, ", "))
			}
			fmt.Println("  Uninstalled @loopie-sh/sdk package.")
			if residual.Clean {
				fmt.Println("✨ Residual check passed: 100% clean.")
			}
			return nil

		case "context":
			ok, err := confirmDestructiveAction("Are you sure you want to delete local business context files in .loopie/contexts? (y/N): ", confirmedForce)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}

			contextDir := filepath.Join(wd, ".loopie", "contexts")
			var deleted []string
			if entries, err := os.ReadDir(contextDir); err == nil {
				for _, entry := range entries {
					p := filepath.Join(contextDir, entry.Name())
					if os.RemoveAll(p) == nil {
						deleted = append(deleted, fmt.Sprintf(".loopie/contexts/%s", entry.Name()))
					}
				}
				_ = os.RemoveAll(contextDir)
			}

			if isJSONOutput {
				return output.PrintJSON(map[string]interface{}{
					"ok":            true,
					"action":        "clean_context",
					"deleted_files": deleted,
					"message":       fmt.Sprintf("Successfully deleted %d business context file(s).", len(deleted)),
				})
			}

			if len(deleted) > 0 {
				fmt.Printf("Deleted business context files:\n  %s\n", strings.Join(deleted, "\n  "))
			} else {
				fmt.Println("No business context files found to delete.")
			}
			return nil

		case "skill":
			ok, err := confirmDestructiveAction("Are you sure you want to remove Loopie AI Agent skill assets in this application workspace? (y/N): ", confirmedForce)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}

			deleted := cleanProjectSkill(wd)
			if isJSONOutput {
				return output.PrintJSON(map[string]interface{}{
					"ok":            true,
					"action":        "clean_skill",
					"deleted_files": deleted,
					"message":       fmt.Sprintf("Successfully removed %d AI Agent skill and rule asset(s).", len(deleted)),
				})
			}
			if len(deleted) > 0 {
				fmt.Printf("Cleaned up AI Agent skill assets:\n  %s\n", strings.Join(deleted, "\n  "))
			} else {
				fmt.Println("No Loopie AI Agent skill assets found to clean.")
			}
			return nil

		case "all":
			ok, err := confirmDestructiveAction("Are you sure you want to clean up all local Loopie configurations, SDK code, and context files? (y/N): ", confirmedForce)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}

			cleanRes := executeCleanAll(wd)

			if isJSONOutput {
				return output.PrintJSON(map[string]interface{}{
					"ok":                 true,
					"action":             "clean_all",
					"sdk_ejected":        cleanRes.SDKResult,
					"skill_deleted":      cleanRes.SkillDeleted,
					"gitignore_reverted": cleanRes.GitignoreReverted,
					"deleted_contexts":   cleanRes.DeletedContexts,
					"config_deleted":     cleanRes.ConfigDeleted,
					"device_env_deleted": cleanRes.DeviceEnvDeleted,
					"residual_check":     cleanRes.Residual,
					"message":            "Successfully removed all local Loopie files, tracking code, and configurations.",
				})
			}

			fmt.Println("All local Loopie configurations and tracking code have been cleaned up:")
			fmt.Printf("  SDK reverted: %d file(s) modified, %d file(s) removed.\n", len(cleanRes.SDKResult.ModifiedFiles), len(cleanRes.SDKResult.DeletedFiles))
			if len(cleanRes.SkillDeleted) > 0 {
				fmt.Printf("  Agent skill: %d file/dir removed.\n", len(cleanRes.SkillDeleted))
			}
			if cleanRes.GitignoreReverted {
				fmt.Println("  Reverted .gitignore rules")
			}
			fmt.Printf("  Contexts: %d file(s) removed.\n", len(cleanRes.DeletedContexts))
			if cleanRes.ConfigDeleted {
				fmt.Println("  Removed .loopie.json")
			}
			if cleanRes.DeviceEnvDeleted {
				fmt.Println("  Removed loopie.env")
			}
			if cleanRes.Residual.Clean {
				fmt.Println("✨ Residual check passed: application workspace is completely clean.")
			} else {
				fmt.Println("⚠️  Notice: Some occurrences could not be fully cleaned:")
				for _, occ := range cleanRes.Residual.RemainingOccurrences {
					fmt.Printf("    - %s\n", occ)
				}
			}
			return nil

		default:
			return fmt.Errorf("unknown clean target: %s. Supported: sdk, context, skill, all", target)
		}
	},
}

func previewCleanPlan(dir, target string) map[string]interface{} {
	var willDelete []string
	var willRevert []string
	willCleanGitignore := false
	pkgManager := "npm"
	willUninstall := ""

	isSDKFile := func(rel string) bool {
		norm := filepath.ToSlash(filepath.Clean(rel))
		return norm != ".loopie.json" && norm != "loopie.env" &&
			!strings.HasPrefix(norm, ".agents/") && !strings.HasPrefix(norm, ".cursor/") &&
			!strings.HasSuffix(norm, "SKILL.md") && !strings.HasSuffix(norm, ".mdc")
	}

	// 1. SDK / Manifest inspection
	if target == "all" || target == "sdk" {
		if cfg, err := config.GetLocalConfig(dir); err == nil && cfg != nil {
			if cfg.Assets != nil {
				for _, cf := range cfg.Assets.CreatedFiles {
					if target == "sdk" && !isSDKFile(cf) {
						continue
					}
					if cf != ".loopie.json" {
						willDelete = append(willDelete, cf)
					}
				}
				for _, inj := range cfg.Assets.EntryInjections {
					willRevert = append(willRevert, fmt.Sprintf("%s (%s)", inj.File, inj.Line))
				}
				if target == "all" && cfg.Assets.GitignoreBlock {
					willCleanGitignore = true
				}
				if cfg.Assets.PackageManager != "" {
					pkgManager = cfg.Assets.PackageManager
				}
			}
		}

		checkFiles := []string{
			"src/loopie.init.ts", "src/loopie.init.js",
			"loopie.init.ts", "loopie.init.js",
			"src/components/LoopieTracker.tsx", "components/LoopieTracker.tsx",
			"src/components/LoopieTracker.jsx", "components/LoopieTracker.jsx",
			"src/components/LoopieTracker.js", "components/LoopieTracker.js",
			"loopie.config.ts", "loopie.config.js",
		}
		for _, cf := range checkFiles {
			if _, err := os.Stat(filepath.Join(dir, cf)); err == nil {
				if !injector.ContainsString(willDelete, cf) {
					willDelete = append(willDelete, cf)
				}
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "package.json")); err == nil && injector.IsSDKDependencyInstalled(dir) {
			willUninstall = "@loopie-sh/sdk"
		}
	}

	if target == "all" || target == "context" {
		contextDir := filepath.Join(dir, ".loopie", "contexts")
		if entries, err := os.ReadDir(contextDir); err == nil {
			for _, entry := range entries {
				willDelete = append(willDelete, fmt.Sprintf(".loopie/contexts/%s", entry.Name()))
			}
		}
	}

	if target == "all" || target == "skill" {
		skillDir := filepath.Join(dir, ".agents", "skills", "loopie")
		if _, err := os.Stat(skillDir); err == nil {
			if !injector.ContainsString(willDelete, ".agents/skills/loopie") {
				willDelete = append(willDelete, ".agents/skills/loopie")
			}
		}
		cursorRule := filepath.Join(dir, ".cursor", "rules", "loopie.mdc")
		if _, err := os.Stat(cursorRule); err == nil {
			if !injector.ContainsString(willDelete, ".cursor/rules/loopie.mdc") {
				willDelete = append(willDelete, ".cursor/rules/loopie.mdc")
			}
		}
	}

	if target == "all" {
		if _, err := os.Stat(filepath.Join(dir, ".loopie.json")); err == nil {
			if !injector.ContainsString(willDelete, ".loopie.json") {
				willDelete = append(willDelete, ".loopie.json")
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "loopie.env")); err == nil {
			if !injector.ContainsString(willDelete, "loopie.env") {
				willDelete = append(willDelete, "loopie.env")
			}
		}
	}

	return map[string]interface{}{
		"will_delete":          willDelete,
		"will_revert":          willRevert,
		"will_clean_gitignore": willCleanGitignore,
		"will_uninstall":       willUninstall,
		"package_manager":      pkgManager,
	}
}

func cleanProjectSkill(dir string) []string {
	var deleted []string
	skillDir := filepath.Join(dir, ".agents", "skills", "loopie")
	if fi, err := os.Stat(skillDir); err == nil && fi.IsDir() {
		if os.RemoveAll(skillDir) == nil {
			deleted = append(deleted, ".agents/skills/loopie")
		}
	}
	cursorRule := filepath.Join(dir, ".cursor", "rules", "loopie.mdc")
	if _, err := os.Stat(cursorRule); err == nil {
		if os.Remove(cursorRule) == nil {
			deleted = append(deleted, ".cursor/rules/loopie.mdc")
		}
	}
	_ = os.Remove(filepath.Join(dir, ".agents", "skills"))
	_ = os.Remove(filepath.Join(dir, ".agents"))
	_ = os.Remove(filepath.Join(dir, ".cursor", "rules"))
	_ = os.Remove(filepath.Join(dir, ".cursor"))
	return deleted
}

func init() {
	cleanCmd.Flags().BoolVar(&cleanForce, "force", false, "Skip confirmation prompts")
	cleanCmd.Flags().BoolVarP(&cleanYes, "yes", "y", false, "Skip confirmation prompts (alias for --force)")
	cleanCmd.Flags().BoolVar(&cleanDryRun, "dry-run", false, "Preview actions without modifying files")
	RootCmd.AddCommand(cleanCmd)
}

type CleanAllResult struct {
	SDKResult         *injector.EjectResult
	SkillDeleted      []string
	GitignoreReverted bool
	DeletedContexts   []string
	ConfigDeleted     bool
	DeviceEnvDeleted  bool
	Residual          *injector.ResidualCheckResult
}

// executeCleanAll performs a full cleanup and rollback of Loopie injected code, config files, skills, and contexts.
func executeCleanAll(wd string) *CleanAllResult {
	sdkResult := injector.EjectSDK(wd)
	skillDeleted := cleanProjectSkill(wd)
	gitignoreReverted := injector.RevertGitignore(wd)

	contextDir := filepath.Join(wd, ".loopie", "contexts")
	var deletedContexts []string
	if entries, err := os.ReadDir(contextDir); err == nil {
		for _, entry := range entries {
			p := filepath.Join(contextDir, entry.Name())
			if os.RemoveAll(p) == nil {
				deletedContexts = append(deletedContexts, fmt.Sprintf(".loopie/contexts/%s", entry.Name()))
			}
		}
		_ = os.RemoveAll(contextDir)
	}

	cfgPath := filepath.Join(wd, ".loopie.json")
	configDeleted := false
	if _, err := os.Stat(cfgPath); err == nil {
		if os.Remove(cfgPath) == nil {
			configDeleted = true
		}
	}

	envPath := filepath.Join(wd, "loopie.env")
	envDeleted := false
	if _, err := os.Stat(envPath); err == nil {
		if os.Remove(envPath) == nil {
			envDeleted = true
		}
	}

	_ = os.Remove(filepath.Join(wd, ".loopie"))
	residual := injector.ResidualCheck(wd)

	return &CleanAllResult{
		SDKResult:         sdkResult,
		SkillDeleted:      skillDeleted,
		GitignoreReverted: gitignoreReverted,
		DeletedContexts:   deletedContexts,
		ConfigDeleted:     configDeleted,
		DeviceEnvDeleted:  envDeleted,
		Residual:          residual,
	}
}
