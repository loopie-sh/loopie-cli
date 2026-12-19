package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/loopie/cli/pkg/account"
	"github.com/loopie/cli/pkg/auth"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/spf13/cobra"
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Run full-stack health checks and environment diagnostics",
	RunE: func(cmd *cobra.Command, args []string) error {
		rawWd, _ := os.Getwd()
		wd := resolveProjectDirectory(rawWd)
		checks := make(map[string]interface{})
		hasFail := false
		hasWarn := false

		// 1. local_config check
		localCfg, localErr := config.GetLocalConfig(wd)
		if localErr == nil && localCfg != nil && localCfg.AppID != "" {
			checks["local_config"] = map[string]interface{}{
				"status":      "pass",
				"app_id":      localCfg.AppID,
				"project_dir": wd,
			}
		} else {
			hasFail = true
			msg := "Missing .loopie.json or unconfigured app_id in project directory"
			if localErr != nil && !os.IsNotExist(localErr) {
				msg = fmt.Sprintf("Failed to read .loopie.json: %v", localErr)
			}
			checks["local_config"] = map[string]interface{}{
				"status":      "fail",
				"project_dir": wd,
				"message":     msg,
			}
		}

		// 2. sdk_dependency check
		sdkCheck := map[string]interface{}{"status": "pass"}
		pkgPath := filepath.Join(wd, "package.json")
		if pkgData, err := os.ReadFile(pkgPath); err == nil {
			var pkgMap map[string]interface{}
			if err := json.Unmarshal(pkgData, &pkgMap); err == nil {
				deps, _ := pkgMap["dependencies"].(map[string]interface{})
				devDeps, _ := pkgMap["devDependencies"].(map[string]interface{})
				allDeps := make(map[string]interface{})
				for k, v := range deps {
					allDeps[k] = v
				}
				for k, v := range devDeps {
					allDeps[k] = v
				}

				if v, ok := allDeps["@loopie-sh/sdk"]; ok {
					sdkCheck["version"] = v
				} else {
					sdkCheck["status"] = "warn"
					sdkCheck["message"] = "@loopie-sh/sdk is not declared in package.json dependencies"
					hasWarn = true
				}
			} else {
				sdkCheck["status"] = "warn"
				sdkCheck["message"] = "Failed to parse package.json"
				hasWarn = true
			}
		} else {
			// Check if this is a static HTML project with CDN tag
			isStaticCDN := false
			for _, htmlFile := range []string{"index.html", "public/index.html", "src/index.html"} {
				if content, err := os.ReadFile(filepath.Join(wd, htmlFile)); err == nil {
					str := string(content)
					lowerStr := strings.ToLower(str)
					if strings.Contains(str, "tracker.global.js") || strings.Contains(str, "cdn.loopie.one/sdk.js") || (strings.Contains(lowerStr, "data-token=") && strings.Contains(lowerStr, "loopie")) {
						isStaticCDN = true
						break
					}
				}
			}
			if isStaticCDN {
				sdkCheck["status"] = "pass"
				sdkCheck["mode"] = "static_cdn"
				sdkCheck["message"] = "Using standalone public CDN script tag"
			} else {
				sdkCheck["status"] = "warn"
				sdkCheck["message"] = "package.json not found (static HTML or non-Node app/workspace)"
				hasWarn = true
			}
		}
		checks["sdk_dependency"] = sdkCheck

		// 3. code_injection check
		injectedFile := ""
		// Prefer checking the unified asset manifest (Assets.EntryInjections / CreatedFiles) as the single source of truth.
		if localCfg != nil && localCfg.Assets != nil {
			for _, inj := range localCfg.Assets.EntryInjections {
				if inj.File != "" {
					p := filepath.Join(wd, inj.File)
					if content, err := os.ReadFile(p); err == nil {
						str := string(content)
						lowerStr := strings.ToLower(str)
						if strings.Contains(str, "initLoopie") || strings.Contains(str, "tracker.global.js") || strings.Contains(str, "cdn.loopie.one/sdk.js") || (strings.Contains(lowerStr, "data-token=") && strings.Contains(lowerStr, "loopie")) || (inj.Line != "" && strings.Contains(str, inj.Line)) {
							injectedFile = inj.File
							break
						}
					}
				}
			}
			if injectedFile == "" {
				for _, cf := range localCfg.Assets.CreatedFiles {
					p := filepath.Join(wd, cf)
					if content, err := os.ReadFile(p); err == nil {
						str := string(content)
						lowerStr := strings.ToLower(str)
						if strings.Contains(str, "initLoopie") || strings.Contains(str, "tracker.global.js") || strings.Contains(str, "cdn.loopie.one/sdk.js") || (strings.Contains(lowerStr, "data-token=") && strings.Contains(lowerStr, "loopie")) {
							injectedFile = cf
							break
						}
					}
				}
			}
		}

		// Fall back to scanning common entry-file candidates if the manifest is missing or unmatched.
		if injectedFile == "" {
			candidates := []string{
				"src/app/layout.tsx", "app/layout.tsx", "src/app/layout.js", "app/layout.js",
				"src/pages/_app.tsx", "pages/_app.tsx", "src/pages/_app.js", "pages/_app.js",
				"src/main.tsx", "src/main.ts", "src/main.jsx", "src/main.js",
				"src/index.tsx", "src/index.ts", "src/index.jsx", "src/index.js",
				"src/App.vue", "index.html", "public/index.html", "loopie.config.ts",
				"src/components/LoopieTracker.tsx", "components/LoopieTracker.tsx",
			}
			for _, cand := range candidates {
				p := filepath.Join(wd, cand)
				if content, err := os.ReadFile(p); err == nil {
					str := string(content)
					lowerStr := strings.ToLower(str)
					if strings.Contains(str, "initLoopie") || strings.Contains(str, "tracker.global.js") || strings.Contains(str, "cdn.loopie.one/sdk.js") || (strings.Contains(lowerStr, "data-token=") && strings.Contains(lowerStr, "loopie")) {
						injectedFile = cand
						break
					}
				}
			}
		}

		if injectedFile != "" {
			injectionCheck := map[string]interface{}{
				"status": "pass",
				"file":   injectedFile,
			}
			if content, err := os.ReadFile(filepath.Join(wd, injectedFile)); err == nil {
				str := string(content)
				if strings.Contains(str, "data-app-id=") || (strings.Contains(str, "initLoopie") && strings.Contains(str, "appId:")) {
					injectionCheck["legacy_attributes_detected"] = true
					injectionCheck["upgrade_hint"] = "Legacy data-app-id/appId detected; re-run 'loopie init inject' to align with data-token/token and data-host/host."
				}
			}
			checks["code_injection"] = injectionCheck
		} else {
			hasWarn = true
			checks["code_injection"] = map[string]interface{}{
				"status":  "warn",
				"message": "initLoopie initialization call or data-token script tag not detected in entry file",
			}
		}

		// 4. ingestion_connectivity check
		client, clientErr := GetAPIClient()
		if clientErr != nil {
			hasFail = true
			remedy := "Check your --api-url format or switch to HTTPS. If plaintext HTTP is required in a controlled test environment, pass --allow-insecure-http or set LOOPIE_ALLOW_INSECURE_HTTP=1."
			checks["ingestion_connectivity"] = map[string]interface{}{
				"status":     "fail",
				"target_url": resolveBaseURL(),
				"reason":     "invalid_api_url",
				"message":    fmt.Sprintf("API client initialization failed: %v", clientErr),
				"detail":     clientErr.Error(),
				"remedy":     remedy,
			}
		} else {
			targetURL := client.BaseURL
			latency, err := client.TestConnectivity()
			if err == nil {
				checks["ingestion_connectivity"] = map[string]interface{}{
					"status":     "pass",
					"target_url": targetURL,
					"latency_ms": latency,
				}
			} else {
				hasFail = true
				errMsg := err.Error()
				errLower := strings.ToLower(errMsg)

				reason := "network_error"
				remedy := "Check your network connection or specify a valid server URL via --api-url."

				if strings.Contains(errLower, "refused") || strings.Contains(errLower, "connection refused") || strings.Contains(errLower, "connectex") {
					reason = "connection_refused"
					remedy = "Target port is not listening; check the server process and firewall/security group rules."
				} else if strings.Contains(errLower, "timeout") || strings.Contains(errLower, "timed out") || strings.Contains(errLower, "deadline") {
					reason = "tcp_timeout"
					remedy = "TCP handshake timed out; check your network, firewall, or proxy settings, or pass a valid HTTPS endpoint via --api-url."
				}

				checks["ingestion_connectivity"] = map[string]interface{}{
					"status":     "fail",
					"target_url": targetURL,
					"reason":     reason,
					"message":    fmt.Sprintf("API connection failed: %v", err),
					"detail":     errMsg,
					"remedy":     remedy,
				}
			}
		}

		// 5. auth_credential check
		res := auth.ResolveSecret(secretFlag)
		if res.IsPresent {
			checks["auth_credential"] = map[string]interface{}{
				"status": "pass",
				"source": res.Source,
			}
		} else {
			hasWarn = true
			checks["auth_credential"] = map[string]interface{}{
				"status":  "warn",
				"message": "No Access Secret configured (queries and analytics require credentials)",
				"remedy":  "Run: loopie auth login (Recommended for web users) or loopie auth bind --email <email> (For headless/SSH)",
				"recommendations": map[string]string{
					"web":      "loopie auth login",
					"headless": "loopie auth bind --email <email>",
					"env":      "loopie.env in workspace root",
				},
			}
		}

		// 6. email_binding check (prefer active account in credentials, then .loopie.json, then legacy config.json)
		entry, _ := account.GetCurrentEntry()
		gCfg, _ := config.GetGlobalConfig()
		boundEmail := ""
		if entry != nil && entry.Email != "" {
			boundEmail = entry.Email
		} else if localCfg != nil {
			if e, ok := localCfg.Extra["bound_email"].(string); ok && e != "" {
				boundEmail = e
			}
		}
		if boundEmail == "" && gCfg != nil && gCfg.Email != "" {
			boundEmail = gCfg.Email
		}

		if boundEmail != "" {
			if entry != nil && entry.AccessSecret == "" && (entry.DeviceTokenStatus == account.DeviceStatusPendingActivation || entry.DeviceTokenStatus == "pending") {
				hasWarn = true
				checks["email_binding"] = map[string]interface{}{
					"status":        "warn",
					"email":         boundEmail,
					"device_status": account.DeviceStatusPendingActivation,
					"message":       "Email bound, pending Magic Link activation",
					"remedy":        "Click the Magic Link in your email or run: loopie auth login",
				}
			} else {
				checks["email_binding"] = map[string]interface{}{
					"status": "pass",
					"email":  boundEmail,
				}
			}
		} else {
			hasWarn = true
			checks["email_binding"] = map[string]interface{}{
				"status":  "warn",
				"message": "Account not logged in. Run: loopie auth login (Recommended for web) or loopie auth bind --email <email> (Headless/SSH)",
				"remedy":  "Run: loopie auth login (Recommended for web users) or loopie auth bind --email <email> (For headless/SSH)",
			}
		}

		// 7. schema_freshness check
		var schemaTs int64 = 0
		if localCfg != nil {
			if ts, ok := localCfg.Extra["schema_last_modified_at"].(float64); ok {
				schemaTs = int64(ts)
			}
		}
		if schemaTs > 0 {
			ageDays := float64(time.Now().Unix()-schemaTs) / 86400.0
			if ageDays > 7.0 {
				hasWarn = true
				checks["schema_freshness"] = map[string]interface{}{
					"status":   "warn",
					"age_days": int(ageDays),
					"message":  fmt.Sprintf("Local UI context generated %d days ago, refresh recommended", int(ageDays)),
				}
			} else {
				checks["schema_freshness"] = map[string]interface{}{
					"status":                  "pass",
					"age_days":                int(ageDays),
					"schema_last_modified_at": schemaTs,
				}
			}
		} else {
			hasWarn = true
			checks["schema_freshness"] = map[string]interface{}{
				"status":  "warn",
				"message": "Missing schema_last_modified_at in context. Run: loopie context generate",
			}
		}

		overall := "healthy"
		if hasFail {
			overall = "unhealthy"
		} else if hasWarn {
			overall = "warning"
		}

		binaryPath, _ := os.Executable()

		report := map[string]interface{}{
			"ok":            !hasFail,
			"installed":     true,
			"binary_path":   binaryPath,
			"version":       config.Version,
			"checks":        checks,
			"overall":       overall,
			"doctor_ran_at": time.Now().UTC().Format(time.RFC3339),
		}

		doctorExitErr := func() error {
			if clientErr == nil {
				return nil
			}
			code := exitcode.ExitInvalidArgs
			if appErr, ok := clientErr.(*exitcode.AppError); ok && appErr.ExitCode > 0 {
				code = appErr.ExitCode
			}
			return &silentExitError{code: code}
		}()

		if output.IsJSONMode() {
			if err := output.PrintJSON(report); err != nil {
				return err
			}
			return doctorExitErr
		}

		output.PrintTextLine("Loopie Full-Stack Health & Environment Diagnostics Report")
		output.PrintTextLine("==================================================")
		for name, item := range checks {
			m, _ := item.(map[string]interface{})
			status := m["status"]
			icon := "[OK]"
			if status == "warn" {
				icon = "[WARN]"
			} else if status == "fail" {
				icon = "[FAIL]"
			}
			output.PrintTextLine("%s [%s]: %v", icon, name, status)
			if target, ok := m["target_url"].(string); ok && target != "" {
				output.PrintTextLine("    Target:  %s", target)
			}
			if msg, ok := m["message"].(string); ok && msg != "" {
				output.PrintTextLine("    Details: %s", msg)
			}
			if remedy, ok := m["remedy"].(string); ok && remedy != "" {
				output.PrintTextLine("    Remedy:  %s", remedy)
			}
			if file, ok := m["file"].(string); ok && file != "" {
				output.PrintTextLine("    Entry:   %s", file)
			}
		}
		output.PrintTextLine("--------------------------------------------------")
		output.PrintTextLine("Overall Health Status: %s", overall)
		return doctorExitErr
	},
}

func init() {
	RootCmd.AddCommand(doctorCmd)
}
