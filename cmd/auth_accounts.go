package cmd

import (
	"fmt"

	"github.com/loopie/cli/pkg/account"
	"github.com/loopie/cli/pkg/auth"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/spf13/cobra"
)

// syncGlobalAccountPointer aligns ~/.loopie/config.json email/user_id with the active credentials registry entry.
func syncGlobalAccountPointer() {
	gCfg, err := config.GetGlobalConfig()
	if err != nil || gCfg == nil {
		gCfg = &config.GlobalConfig{}
	}
	cur, err := account.GetCurrentEntry()
	if err == nil && cur != nil {
		gCfg.Email = cur.Email
		gCfg.UserID = cur.UserID
	} else {
		gCfg.Email = ""
		gCfg.UserID = ""
	}
	_ = config.SaveGlobalConfig(gCfg)
}

var accountsDeviceOnlyFlag bool

var authAccountsCmd = &cobra.Command{
	Use:   "accounts",
	Short: "Manage multi-account credential registry",
}

var authAccountsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all registered accounts and credential completeness",
	RunE: func(cmd *cobra.Command, args []string) error {
		reg, err := account.Load()
		if err != nil {
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to load accounts: %v", err))
		}

		if len(reg.Accounts) == 0 {
			resp := map[string]interface{}{
				"ok":             true,
				"total_accounts": 0,
				"accounts":       []interface{}{},
				"message":        "No accounts registered. Run: loopie auth import <path> or loopie auth login",
			}
			if output.IsJSONMode() {
				return output.PrintJSON(resp)
			}
			output.PrintTextLine("No accounts registered. Run: loopie auth import <path>")
			return nil
		}

		type accountSummary struct {
			Email          string `json:"email"`
			UserID         string `json:"user_id,omitempty"`
			HasDevice      bool   `json:"has_device_token"`
			HasSecret      bool   `json:"has_access_secret"`
			MaskedDevice   string `json:"masked_device_token,omitempty"`
			MaskedSecret   string `json:"masked_access_secret,omitempty"`
			IsCurrent      bool   `json:"is_current"`
		}

		var summaries []accountSummary
		for _, entry := range reg.Accounts {
			s := accountSummary{
				Email:     entry.Email,
				UserID:    entry.UserID,
				HasDevice: entry.DeviceToken != "",
				HasSecret: entry.AccessSecret != "",
				IsCurrent: entry.Email == reg.CurrentAccount,
			}
			if entry.DeviceToken != "" {
				s.MaskedDevice = auth.MaskSecret(entry.DeviceToken)
			}
			if entry.AccessSecret != "" {
				s.MaskedSecret = auth.MaskSecret(entry.AccessSecret)
			}
			summaries = append(summaries, s)
		}

		resp := map[string]interface{}{
			"ok":              true,
			"total_accounts":  len(summaries),
			"current_account": reg.CurrentAccount,
			"accounts":        summaries,
		}

		if output.IsJSONMode() {
			return output.PrintJSON(resp)
		}

		output.PrintTextLine("Registered accounts (%d):\n", len(summaries))
		for _, s := range summaries {
			marker := "  "
			if s.IsCurrent {
				marker = "▶ "
			}
			deviceStatus := "❌"
			if s.HasDevice {
				deviceStatus = "✅ " + s.MaskedDevice
			}
			secretStatus := "❌"
			if s.HasSecret {
				secretStatus = "✅ " + s.MaskedSecret
			}
			output.PrintTextLine("%s%s (User: %s)", marker, s.Email, s.UserID)
			output.PrintTextLine("    Device Token: %s", deviceStatus)
			output.PrintTextLine("    Access Secret: %s", secretStatus)
			output.PrintTextLine("")
		}
		return nil
	},
}

var authAccountsSwitchCmd = &cobra.Command{
	Use:   "switch <email>",
	Short: "Switch active account",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		email := args[0]
		if err := account.SwitchAccount(email); err != nil {
			if _, ok := err.(*account.AccountNotFoundError); ok {
				return exitcode.NewInvalidArgs(fmt.Sprintf("Account %s not found. Run: loopie auth accounts list", email))
			}
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to switch account: %v", err))
		}
		syncGlobalAccountPointer()

		resp := map[string]interface{}{
			"ok":              true,
			"current_account": email,
			"message":         fmt.Sprintf("Switched to account: %s", email),
		}

		if output.IsJSONMode() {
			return output.PrintJSON(resp)
		}
		output.PrintTextLine("Switched to account: %s", email)
		return nil
	},
}

var authAccountsRemoveCmd = &cobra.Command{
	Use:   "remove <email>",
	Short: "Remove account or device token only (--device-only)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		email := args[0]
		if err := account.RemoveAccount(email, accountsDeviceOnlyFlag); err != nil {
			if _, ok := err.(*account.AccountNotFoundError); ok {
				return exitcode.NewInvalidArgs(fmt.Sprintf("Account %s not found", email))
			}
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to remove: %v", err))
		}
		syncGlobalAccountPointer()

		action := "removed"
		if accountsDeviceOnlyFlag {
			action = "device token cleared"
		}

		resp := map[string]interface{}{
			"ok":          true,
			"email":       email,
			"device_only": accountsDeviceOnlyFlag,
			"message":     fmt.Sprintf("Account %s: %s", email, action),
		}

		if output.IsJSONMode() {
			return output.PrintJSON(resp)
		}
		output.PrintTextLine("Account %s: %s", email, action)
		return nil
	},
}

func init() {
	authAccountsRemoveCmd.Flags().BoolVar(&accountsDeviceOnlyFlag, "device-only", false, "Only remove device token, keep access secret")

	authAccountsCmd.AddCommand(authAccountsListCmd)
	authAccountsCmd.AddCommand(authAccountsSwitchCmd)
	authAccountsCmd.AddCommand(authAccountsRemoveCmd)
}
