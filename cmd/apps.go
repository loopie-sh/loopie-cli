package cmd

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/loopie/cli/pkg/account"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/spf13/cobra"
)

var (
	appNameFlag string
	appDescFlag string
	appGenre    string
	appSubgenre string
	appTags     string
	appForce    bool
)

var appsCmd = &cobra.Command{
	Use:   "apps",
	Short: "Manage registered applications (list, update, bind, delete)",
}

var appsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all applications registered under current account",
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := RequireAuthenticatedClient()
		if err != nil {
			return err
		}

		res, err := client.ListApps()
		if err != nil {
			return err
		}

		// Cache the cloud app list locally for the manual and offline lookup.
		var cachedApps []account.CachedApp
		if appsList, ok := res["apps"].([]interface{}); ok {
			for _, item := range appsList {
				if m, ok := item.(map[string]interface{}); ok {
					appId, _ := m["app_id"].(string)
					appName, _ := m["app_name"].(string)
					dashUrl, _ := m["dashboard_url"].(string)
					if appId != "" {
						cachedApps = append(cachedApps, account.CachedApp{
							AppID:        appId,
							AppName:      appName,
							DashboardURL: dashUrl,
						})
					}
				}
			}
			_ = account.SaveCachedApps(cachedApps)
		}

		if output.IsJSONMode() {
			return output.PrintJSON(res)
		}

		apps, _ := res["apps"].([]interface{})
		if len(apps) == 0 {
			output.PrintTextLine("No applications found under current account. Run loopie init to integrate.")
			return nil
		}

		output.PrintTextLine("Found %d associated applications:\n", len(apps))
		for i, p := range apps {
			if m, ok := p.(map[string]interface{}); ok {
				name := m["app_name"]
				output.PrintTextLine("[%d] %v (%v)", i+1, name, m["app_id"])
				if desc, ok := m["description"].(string); ok && desc != "" {
					output.PrintTextLine("    Description: %s", desc)
				}
				output.PrintTextLine("")
			}
		}
		return nil
	},
}

var appsBindCmd = &cobra.Command{
	Use:   "bind",
	Short: "Bind specified App ID to current account",
	RunE: func(cmd *cobra.Command, args []string) error {
		appId, err := ResolveAppID()
		if err != nil {
			return err
		}
		client, err := RequireAuthenticatedClient()
		if err != nil {
			return err
		}

		res, err := client.BindApp(appId, appNameFlag)
		if err != nil {
			return err
		}

		if output.IsJSONMode() {
			return output.PrintJSON(res)
		}

		output.PrintTextLine("Application %s bound successfully", appId)
		return nil
	},
}

var appsDeleteCmd = &cobra.Command{
	Use:   "delete",
	Short: "Delete cloud application registration and telemetry data",
	RunE: func(cmd *cobra.Command, args []string) error {
		appId, err := ResolveAppID()
		if err != nil {
			return err
		}

		if !appForce {
			if !output.IsTTY(os.Stdin) || output.IsJSONMode() {
				return exitcode.NewInvalidArgs("Confirmation required to delete application. Re-run with --force to confirm deletion in non-interactive mode.")
			}
			fmt.Printf("⚠️  Warning: Deleting application %s and all historical event data. This action cannot be undone!\n", appId)
			fmt.Printf("Enter App ID (%s) or 'yes' to confirm deletion: ", appId)
			reader := bufio.NewReader(os.Stdin)
			ans, _ := reader.ReadString('\n')
			ans = strings.TrimSpace(ans)
			if ans != "yes" && ans != appId {
				output.PrintTextLine("Operation cancelled.")
				return nil
			}
		}

		client, err := RequireAuthenticatedClient()
		if err != nil {
			return err
		}

		res, err := client.DeleteApp(appId)
		if err != nil {
			return err
		}

		wd, _ := os.Getwd()
		projDir := resolveProjectDirectory(wd)
		contextsDir := filepath.Join(projDir, ".loopie", "contexts")
		for _, suffix := range []string{".md", ".json", ".events.json", ".evidence.json", ".semantic.json", ".meta.json"} {
			_ = os.Remove(filepath.Join(contextsDir, appId+suffix))
		}

		if output.IsJSONMode() {
			return output.PrintJSON(res)
		}

		output.PrintTextLine("Application %s deleted successfully", appId)
		return nil
	},
}

var appsUpdateCmd = &cobra.Command{
	Use:     "update",
	Aliases: []string{"edit"},
	Short:   "Update cloud application name, description, and taxonomy",
	RunE: func(cmd *cobra.Command, args []string) error {
		appId, err := ResolveAppID()
		if err != nil {
			return err
		}
		client, err := RequireAuthenticatedClient()
		if err != nil {
			return err
		}

		wd, _ := os.Getwd()
		projDir := resolveProjectDirectory(wd)
		localCfg, _ := config.GetLocalConfig(projDir)
		name := appNameFlag
		if name == "" && localCfg != nil {
			name = localCfg.AppName
		}

		payload := map[string]interface{}{}
		if name != "" {
			payload["app_name"] = name
		}
		desc := ""
		if cmd.Flags().Changed("description") {
			desc = appDescFlag
			payload["description"] = desc
		}
		if appGenre != "" {
			payload["genre_id"] = appGenre
		}
		if appSubgenre != "" {
			payload["subgenre_id"] = appSubgenre
		}
		if appTags != "" {
			payload["feature_tags"] = appTags
		}

		res, err := client.UpdateTaxonomy(appId, payload)
		if err != nil {
			return err
		}

		if localCfg != nil && localCfg.AppID == appId {
			if name != "" {
				localCfg.AppName = name
			}
			if cmd.Flags().Changed("description") {
				localCfg.Description = desc
			}
			localCfg.LastSyncedAt = time.Now().UTC().Format(time.RFC3339)
			_ = config.SaveLocalConfig(localCfg, projDir)
		}

		resp := map[string]interface{}{
			"ok":       true,
			"app_id":   appId,
			"app_name": name,
			"message":  fmt.Sprintf("Application %s metadata updated successfully.", appId),
		}
		if cmd.Flags().Changed("description") {
			resp["description"] = desc
		}
		if res != nil {
			for k, v := range res {
				if k != "ok" && k != "message" {
					resp[k] = v
				}
			}
		}

		if output.IsJSONMode() {
			return output.PrintJSON(resp)
		}

		output.PrintTextLine("Application %s updated successfully", appId)
		if name != "" {
			output.PrintTextLine("Name: %s", name)
		}
		if desc != "" {
			output.PrintTextLine("Description: %s", desc)
		}
		return nil
	},
}

func init() {
	appsBindCmd.Flags().StringVar(&appNameFlag, "name", "", "Application name")
	appsDeleteCmd.Flags().BoolVar(&appForce, "force", false, "Force delete without confirmation")

	appsUpdateCmd.Flags().StringVar(&appNameFlag, "name", "", "Application name")
	appsUpdateCmd.Flags().StringVar(&appDescFlag, "description", "", "Application description")
	appsUpdateCmd.Flags().StringVar(&appGenre, "genre", "", "Genre ID")
	appsUpdateCmd.Flags().StringVar(&appSubgenre, "subgenre", "", "Subgenre ID")
	appsUpdateCmd.Flags().StringVar(&appTags, "tags", "", "Feature tag IDs (comma-separated)")

	appsCmd.AddCommand(appsListCmd)
	appsCmd.AddCommand(appsBindCmd)
	appsCmd.AddCommand(appsDeleteCmd)
	appsCmd.AddCommand(appsUpdateCmd)

	RootCmd.AddCommand(appsCmd)
}
