package cmd

import (
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/output"
)

var (
	uninstallSelf  bool
	uninstallForce bool
	uninstallYes   bool
)

var uninstallCmd = &cobra.Command{
	Use:   "uninstall",
	Short: "Uninstall Loopie integration from current application and workspace or uninstall CLI itself (--self)",
	Long:  "Uninstall Loopie integration from current application and workspace (equivalent to clean all) or uninstall CLI itself with --self.",
	RunE: func(cmd *cobra.Command, args []string) error {
		confirmed := uninstallForce || uninstallYes
		if !uninstallSelf {
			// Delegate application-level uninstallation to cleanCmd, forwarding --force/--yes
			prevForce, prevYes := cleanForce, cleanYes
			defer func() {
				cleanForce, cleanYes = prevForce, prevYes
			}()
			cleanForce = confirmed
			cleanYes = confirmed
			cleanTarget := []string{"all"}
			if len(args) > 0 {
				cleanTarget = args
			}
			return cleanCmd.RunE(cmd, cleanTarget)
		}

		// Self-uninstallation mode
		ok, err := confirmDestructiveAction("Are you sure you want to uninstall Loopie CLI and purge local configuration caches? (y/N): ", confirmed)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}

		execPath, _ := os.Executable()
		lowerPath := strings.ToLower(execPath)

		channel := "standalone"
		var instruction string
		binaryRemoved := false

		if strings.Contains(lowerPath, "node_modules") || strings.Contains(lowerPath, "npm") {
			channel = "npm"
			instruction = "npm uninstall -g @loopie-sh/cli"
		} else if strings.Contains(lowerPath, "pnpm") {
			channel = "pnpm"
			instruction = "pnpm remove -g @loopie-sh/cli"
		} else if strings.Contains(lowerPath, "yarn") {
			channel = "yarn"
			instruction = "yarn global remove @loopie-sh/cli"
		} else if strings.Contains(lowerPath, "cellar") || strings.Contains(lowerPath, "homebrew") {
			channel = "brew"
			instruction = "brew uninstall loopie"
		} else if strings.Contains(lowerPath, "scoop") {
			channel = "scoop"
			instruction = "scoop uninstall loopie"
		} else {
			channel = "standalone"
			if runtime.GOOS != "windows" && execPath != "" {
				if err := os.Remove(execPath); err == nil {
					binaryRemoved = true
				}
			} else if execPath != "" {
				instruction = fmt.Sprintf("Remove-Item -Path '%s' -Force", execPath)
			}
		}

		// Purge global configuration directory ~/.loopie
		globalDir := config.GetGlobalConfigDir()
		globalDirPurged := false
		if _, err := os.Stat(globalDir); err == nil {
			if os.RemoveAll(globalDir) == nil {
				globalDirPurged = true
			}
		}

		if isJSONOutput {
			return output.PrintJSON(map[string]interface{}{
				"ok":                 true,
				"action":             "self_uninstall",
				"channel":            channel,
				"executable_path":    execPath,
				"binary_removed":     binaryRemoved,
				"global_dir_purged":  globalDirPurged,
				"uninstall_command":  instruction,
				"message":            "Loopie CLI global configuration purged.",
			})
		}

		fmt.Println("\n🧹 Loopie CLI Self-Uninstall Summary:")
		if globalDirPurged {
			fmt.Printf("  ✅ Purged global configuration directory: %s\n", globalDir)
		}
		if binaryRemoved {
			fmt.Printf("  ✅ Successfully deleted executable: %s\n", execPath)
		} else if instruction != "" {
			fmt.Printf("  📦 Installation source detected: %s\n", channel)
			fmt.Println("  👉 Run the following command to finalize CLI binary removal:")
			fmt.Printf("     %s\n", instruction)
		}
		fmt.Println()
		return nil
	},
}

func init() {
	uninstallCmd.Flags().BoolVar(&uninstallSelf, "self", false, "Uninstall CLI tool and purge global configuration")
	uninstallCmd.Flags().BoolVar(&uninstallForce, "force", false, "Skip confirmation prompts")
	uninstallCmd.Flags().BoolVarP(&uninstallYes, "yes", "y", false, "Skip confirmation prompts (alias for --force)")
	RootCmd.AddCommand(uninstallCmd)
}
