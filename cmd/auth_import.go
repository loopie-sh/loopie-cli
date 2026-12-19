package cmd

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/loopie/cli/pkg/account"
	"github.com/loopie/cli/pkg/auth"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/spf13/cobra"
)

var authImportCleanFlag bool

var authImportCmd = &cobra.Command{
	Use:   "import [path]",
	Short: "Securely import .env credential file into credentials registry (zero plaintext exposure)",
	Long:  "Parse LOOPIE_ACCOUNT_EMAIL and LOOPIE_ACCESS_SECRET / LOOPIE_MCP_TOKEN from .env file, validate online, and save to ~/.loopie/credentials with full desensitization.",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		envPath := ""
		if len(args) > 0 {
			envPath = args[0]
		}
		if envPath == "" {
			// Search for default .env files in the current directory.
			candidates := []string{"loopie.env", ".loopie.env", ".env"}
			for _, c := range candidates {
				if _, err := os.Stat(c); err == nil {
					envPath = c
					break
				}
			}
		}
		if envPath == "" {
			return exitcode.NewInvalidArgs("No .env file found. Specify path: loopie auth import <path>")
		}

		// Stream-parse in memory without printing secrets, and close the file immediately so --clean can delete it on Windows.
		file, err := os.Open(envPath)
		if err != nil {
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Cannot open file: %v", err))
		}

		var email, accessSecret, mcpToken string
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if strings.HasPrefix(line, "#") || !strings.Contains(line, "=") {
				continue
			}
			parts := strings.SplitN(line, "=", 2)
			key := strings.TrimSpace(parts[0])
			val := strings.TrimSpace(parts[1])
			val = strings.Trim(val, `"'`)

			switch key {
			case "LOOPIE_ACCOUNT_EMAIL":
				email = val
			case "LOOPIE_ACCESS_SECRET":
				accessSecret = val
			case "LOOPIE_MCP_TOKEN":
				mcpToken = val
			}
		}
		scanErr := scanner.Err()
		_ = file.Close()
		if scanErr != nil {
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to read file: %v", scanErr))
		}

		if accessSecret == "" && mcpToken == "" {
			return exitcode.NewInvalidArgs("Neither LOOPIE_ACCESS_SECRET nor LOOPIE_MCP_TOKEN found in " + envPath)
		}
		if email == "" {
			return exitcode.NewInvalidArgs("LOOPIE_ACCOUNT_EMAIL not found in " + envPath + ". Both email and credential are required.")
		}

		email = strings.ToLower(strings.TrimSpace(email))
		accessSecret = strings.TrimSpace(accessSecret)
		mcpToken = strings.TrimSpace(mcpToken)

		// Validate the primary credential online (prefer access_secret; fall back to mcp_token).
		primarySecret := accessSecret
		if primarySecret == "" {
			primarySecret = mcpToken
		}
		client := GetClientWithSecret(primarySecret)
		meResp, err := client.Me()
		if err != nil {
			return err
		}
		verifiedEmail, userID, err := validateAuthMeResponse(meResp)
		if err != nil {
			return err
		}
		if verifiedEmail != "" {
			email = verifiedEmail
		}

		// Keep credential roles strictly separated on disk: never mix access_secret and device_token.
		if accessSecret != "" {
			if err := auth.SaveSecretToGlobal(accessSecret, email, userID); err != nil {
				return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to save access secret: %v", err))
			}
		}
		if mcpToken != "" {
			if err := account.SaveDeviceToken(email, mcpToken, userID); err != nil {
				return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to save device token: %v", err))
			}
			if accessSecret == "" {
				// Only mcp_token was provided and it passed client.Me(), so mark it approved.
				_ = account.SetDeviceTokenStatus(email, account.DeviceStatusApproved)
			}
		}
		if err := account.SwitchAccount(email); err != nil {
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to activate imported account: %v", err))
		}
		syncGlobalAccountPointer()

		masked := auth.MaskSecret(primarySecret)

		// Remove the imported .env file when --clean is set; never report cleaned: true if deletion fails.
		cleaned := false
		cleanErrMsg := ""
		if authImportCleanFlag {
			if rmErr := os.Remove(envPath); rmErr != nil {
				cleanErrMsg = rmErr.Error()
			} else {
				cleaned = true
			}
		}

		resp := map[string]interface{}{
			"ok":            true,
			"email":         email,
			"masked_secret": masked,
			"source_file":   envPath,
			"cleaned":       cleaned,
			"has_secret":    accessSecret != "",
			"has_device":    mcpToken != "",
			"message":       fmt.Sprintf("Credentials for %s imported securely into ~/.loopie/credentials", email),
		}
		if cleanErrMsg != "" {
			resp["clean_error"] = cleanErrMsg
		}
		if userID != "" {
			resp["user_id"] = userID
		}

		if output.IsJSONMode() {
			return output.PrintJSON(resp)
		}

		output.PrintTextLine("✅ Credential imported: %s (%s)", email, masked)
		if userID != "" {
			output.PrintTextLine("   User ID: %s", userID)
		}
		if authImportCleanFlag {
			if cleaned {
				output.PrintTextLine("   Source file cleaned: %s", envPath)
			} else {
				output.PrintTextLine("   Warning: failed to remove source file %s: %s", envPath, cleanErrMsg)
			}
		}
		return nil
	},
}

func init() {
	authImportCmd.Flags().BoolVar(&authImportCleanFlag, "clean", false, "Remove source .env file after successful import")
}
