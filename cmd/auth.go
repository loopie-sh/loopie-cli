package cmd

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/loopie/cli/pkg/account"
	"github.com/loopie/cli/pkg/api"
	"github.com/loopie/cli/pkg/auth"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/deviceenv"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/spf13/cobra"
)

var (
	authVerifyFlag      bool
	authSecretStdinFlag bool
	authSecretFlag      string
	authSetOfflineFlag  bool
	authSetEmailFlag    string
	authEmailFlag       string
	authScopesFlag      string
	authExpiresFlag     string
	authKeyIDFlag       string
	authSecretSaveFlag  bool
	authLogoutAllFlag   bool
	authLoginBrowser    bool
	authLoginPort       int
	authLoginTimeout    = 120 * time.Second
)

var authCmd = &cobra.Command{
	Use:   "auth",
	Short: "Manage account credentials, health checks, and authentication",
}

var authStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Check credential status (offline by default, --verify for online check)",
	RunE: func(cmd *cobra.Command, args []string) error {
		resolution := auth.ResolveSecret(secretFlag)
		gCfg, _ := config.GetGlobalConfig()

		if !authVerifyFlag {
			// Fast local offline health check (< 2ms)
			if resolution.IsPresent {
				resp := map[string]interface{}{
					"ok":            true,
					"configured":    true,
					"source":        resolution.Source,
					"masked_secret": resolution.MaskedSecret,
					"api_url":       resolveBaseURL(),
					"next_action":   "ready",
				}
				if resolution.DeviceStatus != "" {
					resp["device_status"] = resolution.DeviceStatus
					if resolution.DeviceStatus == account.DeviceStatusPendingActivation || resolution.DeviceStatus == "pending" {
						resp["device_status"] = account.DeviceStatusPendingActivation
						resp["next_action"] = "approve_device_token"
						resp["remedy"] = "Device token pending activation. Click Magic Link in your email or log in via browser: loopie auth login"
					}
				}
				if gCfg != nil && gCfg.LastVerifiedAt > 0 {
					resp["last_verified_at"] = gCfg.LastVerifiedAt
				}
				if output.IsJSONMode() {
					return output.PrintJSON(resp)
				}
				output.PrintTextLine("Credentials configured (source: %s, secret: %s)", resolution.Source, resolution.MaskedSecret)
				if resolution.DeviceStatus != "" {
					output.PrintTextLine("Device Token Status: %s", resolution.DeviceStatus)
				}
				return nil
			}

			devEnv := deviceenv.GetDeviceEnv()
			if devEnv != nil {
				resp := map[string]interface{}{
					"ok":          true,
					"configured":  false,
					"device_env":  "present",
					"mcp_url":     devEnv["LOOPIE_MCP_URL"],
					"api_url":     resolveBaseURL(),
					"next_action": "configure_mcp",
				}
				if output.IsJSONMode() {
					return output.PrintJSON(resp)
				}
				output.PrintTextLine("Detected local loopie.env, MCP URL: %s", devEnv["LOOPIE_MCP_URL"])
				return nil
			}

			resp := map[string]interface{}{
				"ok":            true,
				"configured":    false,
				"source":        "none",
				"masked_secret": "",
				"api_url":       resolveBaseURL(),
				"next_action":   "request_access_secret",
			}
			if output.IsJSONMode() {
				return output.PrintJSON(resp)
			}
			output.PrintTextLine("No credentials configured. Run: loopie auth set")
			return nil
		}

		// Online credential verification state machine (--verify)
		if !resolution.IsPresent {
			return exitcode.NewAuthRequired("No credentials configured. Cannot perform online verification. Run: loopie auth set")
		}

		client, err := RequireAuthenticatedClient()
		if err != nil {
			return err
		}

		// When using a device_token, probe its online approval status via /api/auth/email-status?token=.
		if resolution.Source == "account_device_token" {
			statusResp, errStatus := client.CheckEmailStatus(resolution.Secret)
			if errStatus == nil && statusResp != nil {
				deviceStatus, _ := statusResp["status"].(string)
				if deviceStatus == "" {
					if approved, ok := statusResp["approved"].(bool); ok && approved {
						deviceStatus = account.DeviceStatusApproved
					} else {
						deviceStatus = account.DeviceStatusPendingActivation
					}
				} else if deviceStatus == "pending" {
					deviceStatus = account.DeviceStatusPendingActivation
				}
				entry, _ := account.GetCurrentEntry()
				if entry != nil {
					_ = account.SetDeviceTokenStatus(entry.Email, deviceStatus)
				}
				if deviceStatus == account.DeviceStatusPendingActivation {
					resp := map[string]interface{}{
						"ok":            true,
						"configured":    true,
						"verified":      false,
						"device_status": account.DeviceStatusPendingActivation,
						"source":        resolution.Source,
						"masked_secret": resolution.MaskedSecret,
						"api_url":       resolveBaseURL(),
						"message":       "Device token is pending activation. Please check your email and click the Magic Link to approve.",
						"remedy":        "Run: loopie auth login (Recommended for web) or click the Magic Link in your email",
						"next_action":   "approve_device_token",
					}
					if output.IsJSONMode() {
						return output.PrintJSON(resp)
					}
					output.PrintTextLine("Device token is pending activation (unapproved)")
					output.PrintTextLine("Remedy: Please check your email and click the Magic Link to approve this device,")
					output.PrintTextLine("or authenticate directly via browser: loopie auth login")
					return nil
				}
			}
		}

		whoamiResp, err := client.Whoami()
		if err != nil {
			return err
		}

		now := time.Now().Unix()
		if gCfg != nil {
			gCfg.LastVerifiedAt = now
			_ = config.SaveGlobalConfig(gCfg)
		}

		resp := map[string]interface{}{
			"ok":            true,
			"configured":    true,
			"verified":      true,
			"source":        resolution.Source,
			"masked_secret": resolution.MaskedSecret,
			"api_url":       resolveBaseURL(),
			"identity":      whoamiResp,
			"verified_at":   now,
			"next_action":   "ready",
		}

		if output.IsJSONMode() {
			return output.PrintJSON(resp)
		}

		output.PrintTextLine("Credential online verification succeeded")
		output.PrintTextLine("Source: %s (%s)", resolution.Source, resolution.MaskedSecret)
		if whoamiResp != nil {
			output.PrintTextLine("User ID: %v | Email: %v", whoamiResp["user_id"], whoamiResp["email"])
		}
		return nil
	},
}

// validateAuthMeResponse verifies that /api/me confirmed an authenticated session before persisting credentials.
func validateAuthMeResponse(meResp map[string]interface{}) (string, string, error) {
	if meResp == nil {
		return "", "", exitcode.NewAuthRequired("Credential verification failed: empty response from /api/me. Local credentials were not modified.")
	}
	if authRaw, hasAuth := meResp["authenticated"]; hasAuth {
		authed, ok := authRaw.(bool)
		if !ok || !authed {
			return "", "", exitcode.NewAuthRequired("Invalid or expired credential rejected by /api/me (authenticated=false). Local credentials were not modified.")
		}
	}
	email := ""
	userID := ""
	if e, ok := meResp["email"].(string); ok {
		email = strings.ToLower(strings.TrimSpace(e))
	}
	if u, ok := meResp["user_id"].(string); ok {
		userID = strings.TrimSpace(u)
	}
	if _, hasAuth := meResp["authenticated"]; !hasAuth && email == "" && userID == "" {
		return "", "", exitcode.NewAuthRequired("Credential verification failed: /api/me did not return an authenticated identity. Local credentials were not modified.")
	}
	return email, userID, nil
}

var authSetCmd = &cobra.Command{
	Use:   "set",
	Short: "Configure Loopie access secret",
	RunE: func(cmd *cobra.Command, args []string) error {
		secret := ""
		if authSecretStdinFlag {
			scanner := bufio.NewScanner(os.Stdin)
			if scanner.Scan() {
				secret = strings.TrimSpace(scanner.Text())
			}
		} else if authSecretFlag != "" {
			secret = strings.TrimSpace(authSecretFlag)
		} else if secretFlag != "" {
			secret = strings.TrimSpace(secretFlag)
		} else if len(args) > 0 {
			secret = strings.TrimSpace(args[0])
		}

		if secret == "" {
			return exitcode.NewInvalidArgs("Access Secret cannot be empty. Pass as argument or pipe via --secret-stdin.")
		}

		email := strings.ToLower(strings.TrimSpace(authSetEmailFlag))
		userId := ""
		if authSetOfflineFlag {
			if email == "" || !strings.Contains(email, "@") {
				return exitcode.NewInvalidArgs("Offline mode (--offline) requires a valid --email <email>.")
			}
		} else {
			if err := api.ValidateBaseURL(resolveBaseURL(), allowInsecureHTTPFlag); err != nil {
				return err
			}
			client := GetClientWithSecret(secret)
			meResp, err := client.Me()
			if err != nil {
				return err
			}
			verifiedEmail, verifiedUserID, err := validateAuthMeResponse(meResp)
			if err != nil {
				return err
			}
			if verifiedEmail != "" {
				email = verifiedEmail
			}
			if verifiedUserID != "" {
				userId = verifiedUserID
			}
		}

		if err := auth.SaveSecretToGlobal(secret, email, userId); err != nil {
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to save config: %v", err))
		}
		if email != "" {
			if err := account.SwitchAccount(email); err != nil {
				return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to switch active account: %v", err))
			}
		}

		masked := auth.MaskSecret(secret)
		resp := map[string]interface{}{
			"ok":            true,
			"masked_secret": masked,
			"email":         email,
			"user_id":       userId,
			"offline":       authSetOfflineFlag,
			"message":       "Access Secret securely saved to ~/.loopie/credentials",
		}

		if output.IsJSONMode() {
			return output.PrintJSON(resp)
		}

		output.PrintTextLine("Access Secret securely saved: %s", masked)
		if email != "" {
			output.PrintTextLine("Associated user: %s (%s)", email, userId)
		}
		return nil
	},
}

var authWhoamiCmd = &cobra.Command{
	Use:   "whoami",
	Short: "Query current authenticated account identity and details",
	RunE: func(cmd *cobra.Command, args []string) error {
		client, err := RequireAuthenticatedClient()
		if err != nil {
			return err
		}

		// Prefer /api/ai/whoami, falling back to /api/me on failure.
		resp, err := client.Whoami()
		if err != nil {
			resp, err = client.Me()
			if err != nil {
				return err
			}
		}

		if output.IsJSONMode() {
			return output.PrintJSON(resp)
		}

		output.PrintTextLine("User ID:  %v", resp["user_id"])
		output.PrintTextLine("Email:    %v", resp["email"])
		if ac, ok := resp["app_count"]; ok {
			output.PrintTextLine("Applications: %v", ac)
		} else if pc, ok := resp["project_count"]; ok {
			output.PrintTextLine("Applications: %v", pc)
		}
		return nil
	},
}

var authLogoutCmd = &cobra.Command{
	Use:   "logout",
	Short: "Log out and clear locally stored credentials",
	RunE: func(cmd *cobra.Command, args []string) error {
		if authLogoutAllFlag {
			if err := account.ClearAll(); err != nil {
				return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to clear all account credentials: %v", err))
			}
		} else {
			if err := account.LogoutCurrent(); err != nil {
				return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to clear current account credential: %v", err))
			}
		}

		if err := auth.ClearGlobalSecret(); err != nil {
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to clear global config credentials: %v", err))
		}
		if err := account.ClearCachedApps(); err != nil {
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to clear cached apps: %v", err))
		}
		if err := os.Remove("loopie.env"); err != nil && !os.IsNotExist(err) {
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to remove loopie.env: %v", err))
		}

		msg := "Successfully logged out. Active local credentials have been cleared."
		if authLogoutAllFlag {
			msg = "Successfully logged out. All local credentials have been cleared."
		}
		resp := map[string]interface{}{
			"ok":      true,
			"all":     authLogoutAllFlag,
			"message": msg,
		}

		if output.IsJSONMode() {
			return output.PrintJSON(resp)
		}

		output.PrintTextLine(msg)
		return nil
	},
}

var authBindCmd = &cobra.Command{
	Use:   "bind",
	Short: "Send passwordless Magic Link to activate account via email",
	RunE: func(cmd *cobra.Command, args []string) error {
		email := authEmailFlag
		if email == "" && len(args) > 0 {
			email = args[0]
		}
		if email == "" || !strings.Contains(email, "@") {
			return exitcode.NewInvalidArgs("Please provide a valid email address, e.g. loopie auth bind --email you@company.com")
		}

		email = strings.ToLower(strings.TrimSpace(email))
		wd, _ := os.Getwd()
		projDir := resolveProjectDirectory(wd)
		localCfg, _ := config.GetLocalConfig(projDir)
		appId := appIDFlag
		appName := ""
		if localCfg != nil {
			if appId == "" {
				appId = localCfg.AppID
			}
			appName = localCfg.AppName
		}

		hostname, _ := os.Hostname()
		payload := map[string]interface{}{
			"email":       email,
			"client_name": "Loopie CLI",
			"device_os":   runtime.GOOS,
			"device_name": hostname,
		}
		if appId != "" {
			payload["app_id"] = appId
			payload["project_id"] = appId
		}
		if appName != "" {
			payload["app_name"] = appName
			payload["project_name"] = appName
		}

		client, err := GetAPIClient()
		if err != nil {
			return err
		}
		resp, err := client.StartEmailWithRetry(payload, 0, 500)
		if err != nil {
			return err
		}

		deviceToken := ""
		if envStr, ok := resp["loopie_env"].(string); ok && envStr != "" {
			for _, line := range strings.Split(envStr, "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "LOOPIE_MCP_TOKEN=") {
					deviceToken = strings.Trim(strings.TrimPrefix(line, "LOOPIE_MCP_TOKEN="), `"' `)
					break
				}
			}
		}
		if deviceToken == "" {
			if tok, ok := resp["device_token"].(string); ok && strings.TrimSpace(tok) != "" {
				deviceToken = strings.TrimSpace(tok)
			}
		}
		if deviceToken != "" {
			if err := account.SaveDeviceToken(email, deviceToken, ""); err != nil {
				return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to save device token: %v", err))
			}
			if err := account.SwitchAccount(email); err != nil {
				return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to activate account: %v", err))
			}
		}

		outResp := map[string]interface{}{
			"ok":              true,
			"magic_link_sent": true,
			"email":           email,
			"device_status":   account.DeviceStatusPendingActivation,
			"message":         "After clicking the link in your email, let me know so I can verify that your app is linked to your account and start analyzing your data.",
		}
		if appId != "" {
			outResp["app_id"] = appId
		}
		if appName != "" {
			outResp["app_name"] = appName
		}

		if output.IsJSONMode() {
			return output.PrintJSON(outResp)
		}

		output.PrintTextLine("Activation email sent to: %s", email)
		if appId != "" {
			output.PrintTextLine("Bound App ID: %s", appId)
		}
		output.PrintTextLine("After clicking the link in your email, let me know so I can verify that your app is linked to your account and start analyzing your data.")
		return nil
	},
}

var authSecretCmd = &cobra.Command{
	Use:   "secret",
	Short: "Manage offline Access Secrets (list, create, revoke)",
	RunE: func(cmd *cobra.Command, args []string) error {
		action := "list"
		if len(args) > 0 {
			action = args[0]
		}

		client, err := RequireAuthenticatedClient()
		if err != nil {
			return err
		}

		switch action {
		case "list":
			res, err := client.ListAccessSecrets()
			if err != nil {
				return err
			}
			if output.IsJSONMode() {
				return output.PrintJSON(res)
			}
			keys, _ := res["api_keys"].([]interface{})
			output.PrintTextLine("Issued Access Secrets (%d total):", len(keys))
			for i, k := range keys {
				if km, ok := k.(map[string]interface{}); ok {
					output.PrintTextLine("[%d] ID: %v | Preview: %v", i+1, km["api_key_id"], km["api_key_preview"])
				}
			}
			return nil

		case "create":
			req := map[string]interface{}{}
			if appIDFlag != "" {
				req["app_id"] = appIDFlag
			}
			if authScopesFlag != "" {
				req["scopes"] = strings.Split(authScopesFlag, ",")
			}
			if authExpiresFlag != "" {
				req["expires_at"] = authExpiresFlag
			}
			res, err := client.CreateAccessSecret(req)
			if err != nil {
				return err
			}
			if authSecretSaveFlag {
				if key, ok := res["api_key"].(string); ok && key != "" {
					email := ""
					userID := ""
					if entry, eErr := account.GetCurrentEntry(); eErr == nil && entry != nil {
						email = entry.Email
						userID = entry.UserID
					} else if meResp, mErr := GetClientWithSecret(key).Me(); mErr == nil && meResp != nil {
						email, _ = meResp["email"].(string)
						userID, _ = meResp["user_id"].(string)
					}
					if err := auth.SaveSecretToGlobal(key, email, userID); err != nil {
						return exitcode.NewEnvUnavailable(fmt.Sprintf("Secret created, but failed to save locally: %v", err))
					}
					res["saved"] = true
				}
			}
			if output.IsJSONMode() {
				return output.PrintJSON(res)
			}
			output.PrintTextLine("New secret created successfully: %v (ID: %v)", res["api_key_preview"], res["api_key_id"])
			return nil

		case "revoke":
			keyId := authKeyIDFlag
			if keyId == "" && len(args) > 1 {
				keyId = args[1]
			}
			if keyId == "" {
				return exitcode.NewInvalidArgs("Please specify the key ID to revoke: --key-id <id>")
			}
			res, err := client.RevokeAccessSecret(keyId)
			if err != nil {
				return err
			}
			if output.IsJSONMode() {
				return output.PrintJSON(res)
			}
			output.PrintTextLine("Secret revoked: %s", keyId)
			return nil

		default:
			return exitcode.NewInvalidArgs(fmt.Sprintf("Unknown secret subcommand: %s. Supported: list, create, revoke", action))
		}
	},
}

func validateBrowserURL(targetUrl string) error {
	if targetUrl == "" {
		return fmt.Errorf("empty URL")
	}
	for _, r := range targetUrl {
		if r < 0x20 || r == 0x7f || r == ' ' || r == '"' || r == '\\' || r == '<' || r == '>' {
			return fmt.Errorf("URL contains disallowed character")
		}
	}
	u, err := url.Parse(targetUrl)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return fmt.Errorf("disallowed URL scheme %q: only http and https are permitted", u.Scheme)
	}
	if u.Host == "" {
		return fmt.Errorf("URL missing host")
	}
	return nil
}

func openBrowser(targetUrl string) error {
	if err := validateBrowserURL(targetUrl); err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", targetUrl)
	case "darwin":
		cmd = exec.Command("open", targetUrl)
	default:
		cmd = exec.Command("xdg-open", targetUrl)
	}
	return cmd.Start()
}

func generateOAuthState() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

type authCallbackResult struct {
	Secret string
	Email  string
	UserID string
}

func newAuthLoginHandler(oauthState string, resChan chan<- authCallbackResult, errChan chan<- error) http.Handler {
	var callbackOnce sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/callback" {
			http.NotFound(w, r)
			return
		}

		gotState := r.URL.Query().Get("state")
		if gotState == "" || subtle.ConstantTimeCompare([]byte(gotState), []byte(oauthState)) != 1 {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, "<h1>Invalid or missing OAuth state</h1>")
			return
		}

		secret := r.URL.Query().Get("secret")
		if secret == "" {
			secret = r.URL.Query().Get("token")
		}
		email := r.URL.Query().Get("email")
		userId := r.URL.Query().Get("user_id")

		if secret == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, "<h1>Missing authentication token</h1>")
			return
		}

		// If the callback omitted email, look up /api/me with the new secret to avoid silently keeping an old account.
		if strings.TrimSpace(email) == "" {
			meResp, mErr := GetClientWithSecret(secret).Me()
			if mErr == nil && meResp != nil {
				if e, ok := meResp["email"].(string); ok {
					email = strings.TrimSpace(e)
				}
				if userId == "" {
					if uid, ok := meResp["user_id"].(string); ok {
						userId = strings.TrimSpace(uid)
					}
				}
			}
			if email == "" {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, "<h1>Unable to verify account identity for callback token</h1>")
				callbackOnce.Do(func() {
					errChan <- fmt.Errorf("OAuth callback missing email and /api/me identity lookup failed")
				})
				return
			}
		}

		consumed := false
		callbackOnce.Do(func() {
			consumed = true
			if err := auth.SaveSecretToGlobal(secret, email, userId); err != nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				fmt.Fprint(w, "<h1>Failed to save credentials</h1>")
				errChan <- fmt.Errorf("failed to save credentials: %w", err)
				return
			}
			if email != "" {
				if err := account.SwitchAccount(email); err != nil {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.WriteHeader(http.StatusInternalServerError)
					fmt.Fprint(w, "<h1>Failed to activate account</h1>")
					errChan <- fmt.Errorf("failed to switch active account: %w", err)
					return
				}
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			fmt.Fprint(w, `<!DOCTYPE html>
<html>
  <head><title>Loopie CLI Authorized</title></head>
  <body style="font-family: system-ui, -apple-system, sans-serif; text-align: center; padding: 50px; background: #0b0f19; color: #f3f4f6;">
    <div style="max-width: 500px; margin: 0 auto; background: #111827; padding: 40px; border-radius: 12px; border: 1px solid #374151;">
      <h1 style="color: #10b981;">Authorization Successful</h1>
      <p style="color: #9ca3af;">You have successfully authenticated Loopie CLI. You may close this tab and return to your terminal.</p>
    </div>
  </body>
</html>`)
			resChan <- authCallbackResult{Secret: secret, Email: email, UserID: userId}
		})

		if !consumed {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, "<h1>Authorization already processed</h1>")
		}
	})
	return mux
}

var authLoginCmd = &cobra.Command{
	Use:   "login [secret]",
	Short: "Authenticate CLI via web browser authorization or direct access secret",
	RunE: func(cmd *cobra.Command, args []string) error {
		if secretFlag != "" || authSecretFlag != "" || len(args) > 0 {
			// Direct secret login fallback
			return authSetCmd.RunE(cmd, args)
		}

		baseURL := strings.TrimRight(resolveBaseURL(), "/")
		if err := api.ValidateBaseURL(baseURL, allowInsecureHTTPFlag); err != nil {
			return err
		}

		oauthState, err := generateOAuthState()
		if err != nil {
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to generate OAuth state: %v", err))
		}

		listenAddr := "127.0.0.1:0"
		if authLoginPort > 0 {
			listenAddr = fmt.Sprintf("127.0.0.1:%d", authLoginPort)
		}
		listener, err := net.Listen("tcp", listenAddr)
		if err != nil && authLoginPort > 0 {
			listener, err = net.Listen("tcp", "127.0.0.1:0")
		}
		if err != nil {
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to start local callback listener: %v", err))
		}
		actualPort := listener.Addr().(*net.TCPAddr).Port

		loginURL := fmt.Sprintf("%s/login?cli_port=%d&cli_mode=true&state=%s", baseURL, actualPort, url.QueryEscape(oauthState))

		resChan := make(chan authCallbackResult, 1)
		errChan := make(chan error, 1)

		server := &http.Server{Handler: newAuthLoginHandler(oauthState, resChan, errChan)}

		go func() {
			if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
				errChan <- err
			}
		}()

		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = server.Shutdown(ctx)
		}()

		var browserErr error
		if authLoginBrowser {
			browserErr = openBrowser(loginURL)
		}

		if output.IsJSONMode() {
			readyEvent := map[string]interface{}{
				"event":    "listening",
				"port":     actualPort,
				"auth_url": loginURL,
			}
			if browserErr != nil {
				readyEvent["browser_open_error"] = browserErr.Error()
				readyEvent["manual_action_required"] = true
			}
			_ = output.PrintJSONLine(readyEvent)
			_ = os.Stdout.Sync()
		} else {
			if browserErr != nil {
				output.PrintTextLine("Unable to launch browser automatically (%v).", browserErr)
				output.PrintTextLine("Please open this URL manually in your browser: %s", loginURL)
			} else {
				output.PrintTextLine("Opening browser for Loopie web authorization...")
				output.PrintTextLine("Authorization URL: %s", loginURL)
			}
			output.PrintTextLine("Waiting for login completion...")
		}

		select {
		case res := <-resChan:
			masked := auth.MaskSecret(res.Secret)
			resp := map[string]interface{}{
				"event":         "authenticated",
				"ok":            true,
				"authenticated": true,
				"masked_secret": masked,
				"message":       "Web browser authorization successful.",
			}
			if res.Email != "" {
				resp["email"] = res.Email
			}
			if res.UserID != "" {
				resp["user_id"] = res.UserID
			}

			if output.IsJSONMode() {
				return output.PrintJSONLine(resp)
			}
			output.PrintTextLine("\nAuthentication successful")
			if res.Email != "" {
				output.PrintTextLine("Bound User: %s", res.Email)
			}
			output.PrintTextLine("Access Secret saved: %s", masked)
			return nil

		case err := <-errChan:
			return exitcode.NewAuthRequired(fmt.Sprintf("Authentication failed: %v", err))

		case <-time.After(authLoginTimeout):
			return exitcode.NewNetworkError(fmt.Sprintf("Browser authorization timed out (%s). Please try again.", authLoginTimeout))
		}
	},
}

func GetClientWithSecret(secret string) *api.APIClient {
	c := api.NewClient(resolveBaseURL(), secret)
	c.AllowInsecureHTTP = allowInsecureHTTPFlag
	return c
}

func init() {
	authStatusCmd.Flags().BoolVar(&authVerifyFlag, "verify", false, "Initiate online credential verification")
	authLoginCmd.Flags().BoolVar(&authLoginBrowser, "browser", true, "Automatically open default browser for web authorization")
	authLoginCmd.Flags().IntVar(&authLoginPort, "port", 0, "Local callback server port (0 for random port)")
	authSetCmd.Flags().BoolVar(&authSecretStdinFlag, "secret-stdin", false, "Read secret from standard input")
	authSetCmd.Flags().StringVar(&authSecretFlag, "secret", "", "Specify access secret")
	authSetCmd.Flags().BoolVar(&authSetOfflineFlag, "offline", false, "Save secret offline without calling /api/me (requires --email)")
	authSetCmd.Flags().StringVar(&authSetEmailFlag, "email", "", "Account email address (required with --offline)")
	authLogoutCmd.Flags().BoolVar(&authLogoutAllFlag, "all", false, "Clear credentials for all locally stored accounts")
	authBindCmd.Flags().StringVar(&authEmailFlag, "email", "", "Account email address")
	authSecretCmd.Flags().StringVar(&authScopesFlag, "scopes", "", "Secret permission scopes (comma-separated)")
	authSecretCmd.Flags().StringVar(&authExpiresFlag, "expires", "", "Secret expiration timestamp")
	authSecretCmd.Flags().StringVar(&authKeyIDFlag, "key-id", "", "Target secret ID")
	authSecretCmd.Flags().BoolVar(&authSecretSaveFlag, "save", false, "Save newly created Access Secret to current account")

	authCmd.AddCommand(authStatusCmd)
	authCmd.AddCommand(authLoginCmd)
	authCmd.AddCommand(authSetCmd)
	authCmd.AddCommand(authWhoamiCmd)
	authCmd.AddCommand(authLogoutCmd)
	authCmd.AddCommand(authBindCmd)
	authCmd.AddCommand(authSecretCmd)
	authCmd.AddCommand(authImportCmd)
	authCmd.AddCommand(authAccountsCmd)

	RootCmd.AddCommand(authCmd)
}
