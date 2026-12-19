package cmd

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
)

var (
	skillLocal  bool
	skillGlobal bool
	skillTarget string
	skillForce  bool
	skillAll    bool
)

type ideTarget struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ParentDir string `json:"-"`
	SkillDir  string `json:"skill_dir"`
}

func getIdeDefinitions() map[string]ideTarget {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	return map[string]ideTarget{
		"antigravity": {
			ID:        "antigravity",
			Name:      "Google Antigravity / Gemini CLI",
			ParentDir: filepath.Join(home, ".gemini"),
			SkillDir:  filepath.Join(home, ".gemini", "config", "skills", "loopie"),
		},
		"cursor": {
			ID:        "cursor",
			Name:      "Cursor",
			ParentDir: filepath.Join(home, ".cursor"),
			SkillDir:  filepath.Join(home, ".cursor", "skills", "loopie"),
		},
		"windsurf": {
			ID:        "windsurf",
			Name:      "Windsurf",
			ParentDir: filepath.Join(home, ".codeium"),
			SkillDir:  filepath.Join(home, ".codeium", "windsurf", "skills", "loopie"),
		},
		"claude": {
			ID:        "claude",
			Name:      "Claude Desktop / Claude Code",
			ParentDir: filepath.Join(home, ".claude"),
			SkillDir:  filepath.Join(home, ".claude", "skills", "loopie"),
		},
	}
}

func resolveSkillTargets(args []string) ([]ideTarget, error) {
	wd, _ := os.Getwd()
	if wd == "" {
		wd = "."
	}

	if skillLocal {
		return []ideTarget{
			{
				ID:       "local",
				Name:     "Local Workspace (.agents)",
				SkillDir: filepath.Join(wd, ".agents", "skills", "loopie"),
			},
		}, nil
	}

	targetName := strings.ToLower(skillTarget)
	if targetName == "" && len(args) > 0 {
		targetName = strings.ToLower(args[0])
	}

	ideDefs := getIdeDefinitions()

	if skillAll || targetName == "all" {
		ordered := []string{"antigravity", "cursor", "windsurf", "claude"}
		var res []ideTarget
		for _, k := range ordered {
			res = append(res, ideDefs[k])
		}
		if skillAll {
			res = append(res, ideTarget{
				ID:       "local",
				Name:     "Local Workspace (.agents)",
				SkillDir: filepath.Join(wd, ".agents", "skills", "loopie"),
			})
		}
		return res, nil
	}

	if targetName != "" {
		matched, exists := ideDefs[targetName]
		if !exists {
			var valid []string
			for k := range ideDefs {
				valid = append(valid, k)
			}
			valid = append(valid, "all")
			return nil, fmt.Errorf("unknown target IDE: '%s'. Supported: %s", targetName, strings.Join(valid, ", "))
		}
		return []ideTarget{matched}, nil
	}

	// Auto-detect installed IDEs in --global / default mode (never force-create ~/.gemini when absent)
	var detected []ideTarget
	ordered := []string{"antigravity", "cursor", "windsurf", "claude"}
	for _, k := range ordered {
		def := ideDefs[k]
		if _, err := os.Stat(def.ParentDir); err == nil {
			detected = append(detected, def)
		}
	}

	if len(detected) == 0 && !skillGlobal {
		// Fall back to local workspace if no global IDE directory exists and --global was not explicitly forced
		return []ideTarget{
			{
				ID:       "local",
				Name:     "Local Workspace (.agents)",
				SkillDir: filepath.Join(wd, ".agents", "skills", "loopie"),
			},
		}, nil
	}

	return detected, nil
}

func copyEmbeddedSkill(destDir string, force bool) (int, error) {
	copiedCount := 0
	err := fs.WalkDir(assets.SkillTemplateFS, "skill-template", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel("skill-template", path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}

		targetPath := filepath.Join(destDir, rel)
		if d.IsDir() {
			return os.MkdirAll(targetPath, 0755)
		}

		if _, err := os.Stat(targetPath); err == nil && !force {
			return nil
		}

		data, err := assets.SkillTemplateFS.ReadFile(path)
		if err != nil {
			return err
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			return err
		}

		if err := os.WriteFile(targetPath, data, 0644); err != nil {
			return err
		}
		copiedCount++
		return nil
	})
	return copiedCount, err
}

var skillCmd = &cobra.Command{
	Use:   "skill",
	Short: "Manage Loopie AI Agent Skill distribution and status across IDEs",
}

var skillInstallCmd = &cobra.Command{
	Use:   "install [target]",
	Short: "Install Loopie AI skill into target IDEs or local workspace",
	RunE: func(cmd *cobra.Command, args []string) error {
		targets, err := resolveSkillTargets(args)
		if err != nil {
			return err
		}

		type installResult struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			SkillDir   string `json:"skill_dir"`
			Installed  bool   `json:"installed"`
			FilesCount int    `json:"files_count,omitempty"`
			SkillMd    string `json:"skill_md,omitempty"`
			Error      string `json:"error,omitempty"`
		}

		var results []installResult
		var installErrors []string
		for _, t := range targets {
			filesCount, err := copyEmbeddedSkill(t.SkillDir, skillForce)
			if err == nil {
				results = append(results, installResult{
					ID:         t.ID,
					Name:       t.Name,
					SkillDir:   t.SkillDir,
					Installed:  true,
					FilesCount: filesCount,
					SkillMd:    filepath.Join(t.SkillDir, "SKILL.md"),
				})
			} else {
				installErrors = append(installErrors, fmt.Sprintf("%s: %v", t.ID, err))
				results = append(results, installResult{
					ID:        t.ID,
					Name:      t.Name,
					SkillDir:  t.SkillDir,
					Installed: false,
					Error:     err.Error(),
				})
			}
		}

		if len(targets) == 0 && len(installErrors) == 0 {
			installErrors = append(installErrors, "no installed IDE directories found (~/.gemini, ~/.cursor, ~/.windsurf, ~/.claude); pass --target <ide> or --all")
		}

		if isJSONOutput {
			if len(installErrors) > 0 {
				return exitcode.NewInstallFailed(fmt.Sprintf("skill install failed: %s", strings.Join(installErrors, "; ")))
			}
			return output.PrintJSON(map[string]interface{}{
				"ok":      true,
				"action":  "install",
				"global":  !skillLocal,
				"targets": results,
			})
		}

		fmt.Print("\n🚀 Loopie Agent Skill Installation Summary:\n\n")
		for idx, r := range results {
			if r.Installed {
				fmt.Printf("  [%d] ✅ %s\n", idx+1, r.Name)
				fmt.Printf("      Path: %s\n", r.SkillDir)
				fmt.Printf("      Files: %d installed (SKILL.md, manifest, scripts, references)\n\n", r.FilesCount)
			} else {
				fmt.Printf("  [%d] ❌ %s\n", idx+1, r.Name)
				fmt.Printf("      Path: %s\n", r.SkillDir)
				fmt.Printf("      Error: %s\n\n", r.Error)
			}
		}
		if len(installErrors) > 0 {
			return exitcode.NewInstallFailed(fmt.Sprintf("skill install failed: %s", strings.Join(installErrors, "; ")))
		}
		fmt.Println("💡 Verification:")
		fmt.Println("  Ask your AI Agent (e.g. Antigravity / Cursor): \"Check website PV and bounce rate with loopie\"")
		fmt.Println("  Agent will automatically activate the loopie skill and query real telemetry data.")
		return nil
	},
}

var skillStatusCmd = &cobra.Command{
	Use:   "status [target]",
	Short: "Check installed status of Loopie AI skill in IDEs",
	RunE: func(cmd *cobra.Command, args []string) error {
		targets, err := resolveSkillTargets(args)
		if err != nil {
			return err
		}

		type statusResult struct {
			ID        string  `json:"id"`
			Name      string  `json:"name"`
			SkillDir  string  `json:"skill_dir"`
			Installed bool    `json:"installed"`
			Version   *string `json:"version"`
		}

		var results []statusResult
		for _, t := range targets {
			skillMd := filepath.Join(t.SkillDir, "SKILL.md")
			manifest := filepath.Join(t.SkillDir, "manifest.json")
			_, statErr := os.Stat(skillMd)
			installed := statErr == nil

			var ver *string
			if mData, err := os.ReadFile(manifest); err == nil {
				var mMap map[string]interface{}
				if json.Unmarshal(mData, &mMap) == nil {
					if v, ok := mMap["version"].(string); ok {
						ver = &v
					}
				}
			}

			results = append(results, statusResult{
				ID:        t.ID,
				Name:      t.Name,
				SkillDir:  t.SkillDir,
				Installed: installed,
				Version:   ver,
			})
		}

		if isJSONOutput {
			return output.PrintJSON(map[string]interface{}{
				"ok":      true,
				"action":  "status",
				"targets": results,
			})
		}

		fmt.Print("\n📋 Loopie Agent Skill Status:\n\n")
		for idx, s := range results {
			statusTag := "⚪ Not installed"
			if s.Installed {
				v := "unknown"
				if s.Version != nil {
					v = *s.Version
				}
				statusTag = fmt.Sprintf("✅ Installed (v%s)", v)
			}
			fmt.Printf("  [%d] %s - %s\n", idx+1, statusTag, s.Name)
			fmt.Printf("      Path: %s\n", s.SkillDir)
		}
		fmt.Println()
		return nil
	},
}

var skillUninstallCmd = &cobra.Command{
	Use:   "uninstall [target]",
	Short: "Uninstall Loopie AI skill from target IDEs or local workspace",
	RunE: func(cmd *cobra.Command, args []string) error {
		wd, _ := os.Getwd()
		if wd == "" {
			wd = "."
		}

		type uninstallResult struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			SkillDir string `json:"skill_dir"`
			Success  bool   `json:"success"`
			Existed  bool   `json:"existed"`
		}

		var targets []ideTarget
		if skillAll || (len(args) > 0 && strings.ToLower(args[0]) == "all") {
			ideDefs := getIdeDefinitions()
			ordered := []string{"antigravity", "cursor", "windsurf", "claude"}
			for _, k := range ordered {
				targets = append(targets, ideDefs[k])
			}
			targets = append(targets, ideTarget{
				ID:       "local",
				Name:     "Local Workspace (.agents)",
				SkillDir: filepath.Join(wd, ".agents", "skills", "loopie"),
			})
		} else {
			var err error
			targets, err = resolveSkillTargets(args)
			if err != nil {
				return err
			}
		}

		var results []uninstallResult
		var uninstallErrors []string
		for _, t := range targets {
			existed := false
			if fi, err := os.Stat(t.SkillDir); err == nil && fi.IsDir() {
				existed = true
			}
			success := true
			if existed {
				if err := os.RemoveAll(t.SkillDir); err != nil {
					success = false
					uninstallErrors = append(uninstallErrors, fmt.Sprintf("%s: %v", t.ID, err))
				}
			}
			// For local workspace, also clean up cursor rules and empty directories
			if t.ID == "local" {
				cursorRule := filepath.Join(wd, ".cursor", "rules", "loopie.mdc")
				if _, err := os.Stat(cursorRule); err == nil {
					if err := os.Remove(cursorRule); err != nil {
						success = false
						uninstallErrors = append(uninstallErrors, fmt.Sprintf("cursor rule: %v", err))
					}
				}
				_ = os.Remove(filepath.Join(wd, ".agents", "skills"))
				_ = os.Remove(filepath.Join(wd, ".agents"))
				_ = os.Remove(filepath.Join(wd, ".cursor", "rules"))
				_ = os.Remove(filepath.Join(wd, ".cursor"))
			}

			results = append(results, uninstallResult{
				ID:       t.ID,
				Name:     t.Name,
				SkillDir: t.SkillDir,
				Success:  success,
				Existed:  existed,
			})
		}

		if isJSONOutput {
			if len(uninstallErrors) > 0 {
				return exitcode.NewEnvUnavailable(fmt.Sprintf("skill uninstall failed: %s", strings.Join(uninstallErrors, "; ")))
			}
			return output.PrintJSON(map[string]interface{}{
				"ok":      true,
				"action":  "uninstall",
				"targets": results,
			})
		}

		fmt.Print("\n🗑️  Loopie Agent Skill Uninstallation Summary:\n\n")
		for _, r := range results {
			if !r.Existed {
				fmt.Printf("  ⚪ [Skipped] %s (Not installed)\n", r.Name)
			} else if r.Success {
				fmt.Printf("  ✅ [Removed] %s\n", r.Name)
				fmt.Printf("      Path: %s\n", r.SkillDir)
			} else {
				fmt.Printf("  ❌ [Failed]  %s\n", r.Name)
				fmt.Printf("      Path: %s\n", r.SkillDir)
			}
		}
		fmt.Println()
		if len(uninstallErrors) > 0 {
			return exitcode.NewEnvUnavailable(fmt.Sprintf("skill uninstall failed: %s", strings.Join(uninstallErrors, "; ")))
		}
		return nil
	},
}

func init() {
	skillCmd.PersistentFlags().BoolVar(&skillLocal, "local", false, "Operate on local workspace (.agents)")
	skillCmd.PersistentFlags().BoolVar(&skillGlobal, "global", false, "Operate globally across user IDE environments")
	skillCmd.PersistentFlags().StringVar(&skillTarget, "target", "", "Target IDE (antigravity, cursor, windsurf, claude, all)")
	skillCmd.PersistentFlags().BoolVar(&skillForce, "force", false, "Overwrite existing files")
	skillCmd.PersistentFlags().BoolVar(&skillAll, "all", false, "Operate across all supported IDE environments and local workspace")

	skillCmd.AddCommand(skillInstallCmd)
	skillCmd.AddCommand(skillStatusCmd)
	skillCmd.AddCommand(skillUninstallCmd)
	RootCmd.AddCommand(skillCmd)
}
