package cmd

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/loopie/cli/pkg/auth"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/injector"
	"github.com/loopie/cli/pkg/output"
	"github.com/loopie/cli/pkg/scanner"
	"github.com/loopie/cli/pkg/taxonomy"
)

const maxInitDescriptionRunes = 2000

func truncateUTF8Runes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return strings.TrimSpace(string(runes[:maxRunes]))
}

var (
	initName      string
	initDesc      string
	initFramework string
	initIndustry  string
	initGenre     string
	initSubgenre  string
	initTags      string
	initForce     bool
	initNoInstall bool
	initEmail     string
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize Loopie analytics in current project",
	RunE: func(cmd *cobra.Command, args []string) error {
		start := time.Now()
		wd, err := os.Getwd()
		if err != nil {
			wd = "."
		}
		existingCfg, _ := config.GetLocalConfig(wd)
		reuseApp := existingCfg != nil && existingCfg.AppID != "" && !initForce

		// Step 1: Detect project metadata, framework and package manager
		detected := scanner.DetectProject(wd)
		appName := initName
		if appName == "" {
			appName = detected.AppName
		}
		if reuseApp && initName == "" {
			appName = existingCfg.AppName
		}
		if appName == "" {
			appName = "My App"
		}

		description := initDesc
		if description == "" {
			description = truncateUTF8Runes(detected.Description, maxInitDescriptionRunes)
		} else {
			description = truncateUTF8Runes(description, maxInitDescriptionRunes)
		}

		framework := initFramework
		if framework == "" {
			framework = detected.Framework
		}

		// Atomic preflight: verify a supported frontend entrypoint exists before cloud registration or file writes.
		if !reuseApp && !injector.HasInjectableEntry(wd, framework) {
			appErr := exitcode.NewInstallFailed("No supported frontend entrypoint was found in this directory. No cloud app or local config was created.")
			appErr.Remedy = "Run 'loopie init' in a frontend project root containing index.html, src/main.*, src/index.*, or app/layout.*."
			return appErr
		}

		// Taxonomy resolution
		tax := detected.Taxonomy
		if initGenre != "" || initSubgenre != "" || initTags != "" {
			var rawTags []string
			if initTags != "" {
				parts := strings.Split(initTags, ",")
				for _, p := range parts {
					if t := strings.TrimSpace(p); t != "" {
						rawTags = append(rawTags, t)
					}
				}
			} else if tax != nil {
				rawTags = tax.FeatureTagIDs
			}
			resolved := taxonomy.ResolveTaxonomyFromIDs(initGenre, initSubgenre, rawTags)
			tax = &resolved
		}

		// Strict anti-hallucination validation
		hasValidTaxonomy := false
		var genreId *string
		var subgenreId *string
		var featureTagIds []string

		if tax != nil && tax.IsValid && tax.Genre != nil && tax.Subgenre != nil {
			check := taxonomy.ValidateTaxonomy(tax.Genre.ID, tax.Subgenre.ID, tax.FeatureTagIDs)
			if check.Valid {
				hasValidTaxonomy = true
				genreId = &tax.Genre.ID
				subgenreId = &tax.Subgenre.ID
				featureTagIds = check.ValidTagIDs
			} else {
				// Pass 2 re-inference
				retryTax := taxonomy.ResolveTaxonomyFromIDs(tax.Genre.ID, tax.Subgenre.ID, tax.FeatureTagIDs)
				var retryG, retryS string
				if retryTax.Genre != nil {
					retryG = retryTax.Genre.ID
				}
				if retryTax.Subgenre != nil {
					retryS = retryTax.Subgenre.ID
				}
				retryCheck := taxonomy.ValidateTaxonomy(retryG, retryS, retryTax.FeatureTagIDs)
				if retryCheck.Valid && retryTax.Genre != nil && retryTax.Subgenre != nil {
					hasValidTaxonomy = true
					genreId = &retryTax.Genre.ID
					subgenreId = &retryTax.Subgenre.ID
					featureTagIds = retryCheck.ValidTagIDs
					tax = &retryTax
				} else {
					hasValidTaxonomy = false
					genreId = nil
					subgenreId = nil
					featureTagIds = nil
					tax = nil
				}
			}
		}

		if len(featureTagIds) > 10 {
			featureTagIds = featureTagIds[:10]
		}

		industry := initIndustry
		if industry == "" {
			if subgenreId != nil && *subgenreId != "" {
				industry = *subgenreId
			} else {
				industry = "saas"
			}
		}

		// Step 2: Establish upstream connection & register project on cloud (Fail Fast)
		client, err := GetAPIClient()
		if err != nil {
			return err
		}

		resolvedAuth := auth.ResolveAuth()

		connectPayload := map[string]interface{}{
			"app_name":    appName,
			"description": description,
			"industry":    industry,
			"platform":    framework,
		}
		if hasValidTaxonomy && genreId != nil && subgenreId != nil {
			connectPayload["genre_id"] = *genreId
			connectPayload["subgenre_id"] = *subgenreId
			if len(featureTagIds) > 0 {
				connectPayload["feature_tags"] = strings.Join(featureTagIds, ",")
			}
		}

		connResp := map[string]interface{}{}
		if reuseApp {
			connResp["app_id"] = existingCfg.AppID
			if existingCfg.AppToken != "" {
				connResp["app_token"] = existingCfg.AppToken
			}
		} else {
			var netErr error
			connResp, netErr = client.Connect(connectPayload, 8*time.Second)
			if netErr != nil {
				isTaxonomyError := false
				if appErr, ok := netErr.(*exitcode.AppError); ok {
					errMsg := strings.ToLower(appErr.Message)
					if appErr.Code != "APP_NOT_FOUND" && appErr.Code != "NETWORK_ERROR" && (strings.Contains(errMsg, "taxonomy") || strings.Contains(errMsg, "genre") || strings.Contains(errMsg, "subgenre") || strings.Contains(errMsg, "422")) {
						isTaxonomyError = true
					}
				} else {
					errMsg := strings.ToLower(netErr.Error())
					if strings.Contains(errMsg, "taxonomy") || strings.Contains(errMsg, "genre") || strings.Contains(errMsg, "subgenre") || strings.Contains(errMsg, "422") {
						isTaxonomyError = true
					}
				}

				if hasValidTaxonomy && isTaxonomyError {
					// Graceful fallback: retry once without taxonomy fields
					cleanPayload := map[string]interface{}{
						"app_name":    appName,
						"description": description,
						"industry":    industry,
						"platform":    framework,
					}
					retryResp, retryErr := client.Connect(cleanPayload, 8*time.Second)
					if retryErr != nil {
						if retryAppErr, ok := retryErr.(*exitcode.AppError); ok && retryAppErr.Code != "NETWORK_ERROR" {
							return retryAppErr
						}
						appErr := exitcode.New("upstream", "NETWORK_UNREACHABLE", fmt.Sprintf("Failed to connect to Loopie cloud service (%s). Network timeout or server offline.", client.BaseURL), exitcode.ExitNetworkError)
						appErr.Remedy = "Check your network connection or server status, or set the LOOPIE_API_URL environment variable."
						appErr.NextAction = "INFORM_USER"
						return appErr
					}
					connResp = retryResp
					genreId = nil
					subgenreId = nil
					featureTagIds = nil
					hasValidTaxonomy = false
					tax = nil
				} else {
					if appErr, ok := netErr.(*exitcode.AppError); ok && appErr.Code != "NETWORK_ERROR" {
						return appErr
					}
					appErr := exitcode.New("upstream", "NETWORK_UNREACHABLE", fmt.Sprintf("Failed to connect to Loopie cloud service (%s). Connection failed or server offline.", client.BaseURL), exitcode.ExitNetworkError)
					appErr.Remedy = "Check your network connection or server status, or set the LOOPIE_API_URL environment variable."
					appErr.NextAction = "INFORM_USER"
					return appErr
				}
			}

		}

		appId := ""
		dashboardUrl := ""
		accountStatus := "not_logged_in_unlinked"
		accountStatusText := "Not Logged In (Default state after first installation or no valid local credentials)"

		if aId, ok := connResp["app_id"].(string); ok {
			appId = strings.TrimSpace(aId)
		}
		if appId == "" {
			appErr := exitcode.New("upstream", "APP_REGISTRATION_FAILED", fmt.Sprintf("Failed to register project on Loopie cloud (%s). Server did not return a valid app_id.", client.BaseURL), exitcode.ExitUpstreamError)
			appErr.Remedy = "Check Loopie server status or API availability and retry."
			appErr.NextAction = "INFORM_USER"
			return appErr
		}
		appToken := extractCollectorToken(connResp, appId)
		if dUrl, ok := connResp["dashboard_url"].(string); ok && dUrl != "" {
			dashboardUrl = dUrl
		} else {
			dashboardUrl = fmt.Sprintf("%s/dashboard/%s", client.BaseURL, appId)
		}

		if resolvedAuth.IsPresent {
			unlinked, _ := connResp["unlinked"].(bool)
			if reuseApp {
				accountStatus = "logged_in_link_unknown"
				accountStatusText = "Logged In (Existing app reused; account linkage must be verified)"
			} else if !unlinked {
				accountStatus = "logged_in_linked"
				accountStatusText = "Logged In (Project linked to account)"
			} else {
				accountStatus = "logged_in_unlinked"
				accountStatusText = "Logged In (Project not linked to account)"
			}
		}

		// Step 3: Dual-track injection decision & Sentry Wizard manifest pattern (install SDK dependency)
		hostEnv := scanner.DetectHostEnvironment()
		hasPackageJson := false
		if _, err := os.Stat(filepath.Join(wd, "package.json")); err == nil {
			hasPackageJson = true
		}

		injectionMode := "modern_installed"
		var installResult *injector.InstallResult

		if hasPackageJson {
			// Track 1: Modern project with package.json (Sentry Wizard Manifest pattern)
			sdkVersionSpec := strings.TrimSpace(os.Getenv("LOOPIE_SDK_PACKAGE_SPEC"))
			if sdkVersionSpec == "" {
				sdkVersionSpec = injector.DefaultSDKVersionSpec
			}
			if !injector.WriteSDKToManifest(wd, sdkVersionSpec) {
				return exitcode.NewInstallFailed("Failed to declare @loopie-sh/sdk in package.json. Check the manifest and directory permissions.")
			}

			if hostEnv.HasNode && detected.PackageManager != "" && !initNoInstall {
				installResult = injector.InstallSDKDependency(wd, detected.PackageManager)
				if installResult.Success && installResult.Method == "package_manager" {
					injectionMode = "modern_installed"
				} else {
					// Fallback to manifest-only without crashing
					injectionMode = "modern_manifest_only"
				}
			} else {
				// No local Node or install skipped
				installResult = &injector.InstallResult{
					Success: true,
					Manager: detected.PackageManager,
					Method:  "manifest_only",
					Message: "Configured @loopie-sh/sdk directly in package.json manifest without blocking install.",
				}
				injectionMode = "modern_manifest_only"
			}
		} else {
			// Track 2: Pure static HTML / Landing page (CDN pattern)
			injectionMode = "static_cdn"
			installResult = &injector.InstallResult{
				Success: true,
				Manager: "cdn",
				Method:  "cdn_tag",
				Message: "Static project detected. Using standalone CDN tag injection.",
			}
		}

		// Step 5: Persist local state machine .loopie.json
		var gId, sId string
		if genreId != nil {
			gId = *genreId
		}
		if subgenreId != nil {
			sId = *subgenreId
		}
		localCfg := &config.LocalConfig{
			AppID:        appId,
			AppToken:     appToken,
			AppName:      appName,
			Description:  description,
			Industry:     industry,
			GenreID:      gId,
			SubgenreID:   sId,
			FeatureTags:  featureTagIds,
			ApiURL:       client.BaseURL,
			Framework:    framework,
			LastSyncedAt: time.Now().UTC().Format(time.RFC3339),
			Assets: &config.AssetManifest{
				CreatedFiles:   []string{".loopie.json"},
				PackageManager: detected.PackageManager,
			},
		}
		if reuseApp {
			// Keep semantic progress, ownership metadata and rollback assets when resuming,
			// while honoring explicit metadata overrides passed via CLI flags.
			localCfg = existingCfg
			if appToken != "" {
				localCfg.AppToken = appToken
			}
			localCfg.AppName = appName
			localCfg.Framework = framework
			if initDesc != "" {
				localCfg.Description = description
			}
			if initIndustry != "" {
				localCfg.Industry = industry
			}
			if (initGenre != "" || initSubgenre != "" || initTags != "") && hasValidTaxonomy {
				localCfg.GenreID = gId
				localCfg.SubgenreID = sId
				localCfg.FeatureTags = featureTagIds
			}
			localCfg.ApiURL = client.BaseURL
			localCfg.LastSyncedAt = time.Now().UTC().Format(time.RFC3339)
		}
		if err := config.SaveLocalConfig(localCfg, wd); err != nil {
			// A retry must never remove an existing project's tracked assets.
			if !reuseApp {
				executeCleanAll(wd)
			}
			appErr := exitcode.NewInstallFailed(fmt.Sprintf("Failed to save project configuration (.loopie.json): %s.", err.Error()))
			appErr.Remedy = "Please check directory write permissions and try again."
			appErr.NextAction = "INFORM_USER"
			return appErr
		}

		elapsed := time.Since(start).Milliseconds()

		// Optional: if user passed --email explicitly, handle it
		targetEmail := initEmail
		if targetEmail == "auto" {
			targetEmail = injector.GetGitEmail()
		}
		authStatus := "pending"
		loopieEnvWritten := false
		if targetEmail != "" {
			hostname, _ := os.Hostname()
			emailResp, err := client.StartEmail(map[string]interface{}{
				"email":        targetEmail,
				"app_id":       appId,
				"project_id":   appId,
				"app_name":     appName,
				"project_name": appName,
				"client_name":  "Loopie CLI",
				"device_os":    runtime.GOOS,
				"device_name":  hostname,
			})
			if err == nil {
				if loopieEnv, ok := emailResp["loopie_env"].(string); ok && loopieEnv != "" {
					// Save to global credentials only; do not pollute the project directory with loopie.env.
					auth.ExtractAndSaveEnvSecret(loopieEnv, targetEmail)
				}
				authStatus = "magic_link_sent"
			} else {
				authStatus = "failed"
			}
		}

		_ = loopieEnvWritten

		// Step 6: Automatically inject tracking code and local AI skill as part of "Install Analytics SDK"
		injectDetail, err := executeInjectOnly(wd)
		if err != nil {
			// Roll back partial config, manifest edits, and tracking files atomically for fresh init attempts.
			if !reuseApp {
				executeCleanAll(wd)
				_ = os.Remove(filepath.Join(wd, "loopie.init.js"))
				_ = os.Remove(filepath.Join(wd, "loopie.init.ts"))
			}
			return err
		}
		skillFile := injector.InjectSkill(wd)
		if skillFile == "" {
			if !reuseApp {
				executeCleanAll(wd)
				_ = os.Remove(filepath.Join(wd, "loopie.init.js"))
				_ = os.Remove(filepath.Join(wd, "loopie.init.ts"))
			}
			return exitcode.NewInstallFailed("Tracking code is ready, but the project AI Skill could not be installed. Check directory permissions and retry.")
		}
		if skillFile != "" {
			if cfg, err := config.GetLocalConfig(wd); err == nil && cfg != nil && cfg.Assets != nil {
				found := false
				for _, cf := range cfg.Assets.CreatedFiles {
					if cf == ".agents/skills/loopie/SKILL.md" {
						found = true
						break
					}
				}
				if !found {
					cfg.Assets.CreatedFiles = append(cfg.Assets.CreatedFiles,
						".agents/skills/loopie/SKILL.md",
						".cursor/rules/loopie.mdc",
					)
					_ = config.SaveLocalConfig(cfg, wd)
				}
			}
		}

		sdkInstalled := injectionMode != "modern_manifest_only"
		warning := installResult.Warning
		if !sdkInstalled && warning == "" {
			warning = "SDK dependency declared and tracking code configured; package installation is still pending."
		}
		installSummary := "Analytics SDK and tracking code installed, AI skill ready."
		if !sdkInstalled {
			installSummary = warning
		}

		// Persist only the installation status actually achieved.
		if cfg, err := config.GetLocalConfig(wd); err == nil && cfg != nil {
			if cfg.Onboarding == nil {
				cfg.Onboarding = &config.OnboardingStatus{}
			}
			cfg.Onboarding.SDKInstalled = sdkInstalled
			if cfg.Onboarding.CompletedAt == "" {
				cfg.Onboarding.CompletedAt = time.Now().UTC().Format(time.RFC3339)
			}
			if err := config.SaveLocalConfig(cfg, wd); err != nil {
				return exitcode.NewInstallFailed(fmt.Sprintf("Failed to save SDK installation status: %s", err))
			}
		}

		// Asynchronously notify the background User Manual server to refresh project state.
		notifyManualServer(wd)

		// Interactive terminal branch: only when stdout is a TTY and --json is not set.
		if output.IsTTY(os.Stdout) && !isJSONOutput && !jsonFlag {
			output.PrintTextLine("\n==================================================")
			output.PrintTextLine("%s", installSummary)
			output.PrintTextLine("📦 App Name:     %s", appName)
			output.PrintTextLine("🔑 App ID:       %s", appId)
			output.PrintTextLine("🛠️  Framework:    %s", framework)
			if injectDetail != nil && injectDetail.InjectedFile != "" {
				output.PrintTextLine("💉 Tracking:     %s", injectDetail.InjectedFile)
			}
			if skillFile != "" {
				output.PrintTextLine("🤖 AI Skill:     %s", skillFile)
			}
			output.PrintTextLine("==================================================")

			output.PrintTextLine("\n👉 Please visit the User Manual to continue: http://127.0.0.1:14188")
			if promptYesNo("\nWould you like to open the User Manual now? [Y/n]: ", true) {
				return manualCmd.RunE(cmd, args)
			}
			return nil
		}

		// Non-TTY / --json branch.
		result := map[string]interface{}{
			"ok":                  true,
			"action":              "init_register_sdk",
			"injection_mode":      injectionMode,
			"host_environment":    hostEnv,
			"agent_summary":       installSummary,
			"app_id":              appId,
			"app_name":            appName,
			"dashboard_url":       dashboardUrl,
			"framework_detected":  framework,
			"user_account_status": accountStatus,
			"user_account_text":   accountStatusText,
			"user_facing_summary": installSummary,
			"sdk_installed":       sdkInstalled,
			"setup_complete":      false, // Semantic generation and account activation are separate steps.
			"app_reused":          reuseApp,
			"next_action":         "GENERATE_CONTEXT",
			"sdk_manager":         installResult.Manager,
			"sdk_install_method":  installResult.Method,
			"package_manager":     detected.PackageManager,
			"auth_status":         authStatus,
			"elapsed_ms":          elapsed,
			"message":             installSummary,
		}
		if warning != "" {
			result["warning"] = warning
			result["next_action"] = "INSTALL_SDK_DEPENDENCY"
			result["agent_summary"] = warning
			result["user_facing_summary"] = warning
			result["message"] = warning
		}
		if injectDetail != nil && injectDetail.InjectedFile != "" {
			result["injected_file"] = injectDetail.InjectedFile
		}
		if skillFile != "" {
			result["skill_file"] = skillFile
		}
		if description != "" {
			result["description"] = description
		}
		if tax != nil {
			result["taxonomy"] = tax
		}
		if targetEmail != "" {
			result["bound_email"] = targetEmail
		}

		if isJSONOutput || output.IsJSONMode() {
			return output.PrintJSON(result)
		}

		// Non-TTY and non-JSON (e.g. piped script output).
		output.PrintTextLine("\n==================================================")
		output.PrintTextLine("%s (%d ms)", installSummary, elapsed)
		output.PrintTextLine("📦 App Name:     %s", appName)
		output.PrintTextLine("🔑 App ID:       %s", appId)
		output.PrintTextLine("🛠️  Framework:    %s", framework)
		output.PrintTextLine("📦 SDK Manager:  %s (%s)", installResult.Manager, installResult.Method)
		if injectDetail != nil && injectDetail.InjectedFile != "" {
			output.PrintTextLine("💉 Tracking:     %s", injectDetail.InjectedFile)
		}
		output.PrintTextLine("💡 Tip: Visit http://127.0.0.1:14188 to open the User Manual.")
		output.PrintTextLine("==================================================")
		return nil
	},
}

func promptYesNo(question string, defaultYes bool) bool {
	fmt.Print(question)
	scanner := bufio.NewScanner(os.Stdin)
	if scanner.Scan() {
		text := strings.TrimSpace(strings.ToLower(scanner.Text()))
		if text == "" {
			return defaultYes
		}
		return text == "y" || text == "yes"
	}
	return defaultYes
}

func executeInjectOnly(wd string) (*injector.InjectDetail, error) {
	localCfg, err := config.GetLocalConfig(wd)
	if err != nil || localCfg == nil || localCfg.AppID == "" {
		appErr := exitcode.NewInvalidArgs("No valid Loopie project configuration (.loopie.json) found in current directory. Please run 'loopie init' first.")
		appErr.Remedy = "Run 'loopie init' in the project root directory first."
		appErr.NextAction = "RUN_INIT"
		return nil, appErr
	}

	framework := localCfg.Framework
	if framework == "" {
		detected := scanner.DetectProject(wd)
		framework = detected.Framework
	}

	collectorToken := strings.TrimSpace(localCfg.AppToken)
	if collectorToken == "" {
		collectorToken = localCfg.AppID
	}

	collectorHost := strings.TrimSpace(os.Getenv("LOOPIE_COLLECTOR_HOST"))
	if collectorHost == "" {
		collectorHost = strings.TrimSpace(os.Getenv("LOOPIE_DATA_HOST"))
	}
	if collectorHost == "" {
		collectorHost = localCfg.ApiURL
	}
	if collectorHost == "" {
		collectorHost = resolveBaseURL()
	}

	// 1. Inject tracking code into the project entrypoint.
	injectDetail := injector.InjectSDKWithOptions(wd, injector.InjectOptions{
		Framework:     framework,
		AppID:         localCfg.AppID,
		Token:         collectorToken,
		CollectorHost: collectorHost,
	})
	if injectDetail == nil || injectDetail.InjectedFile == "" || injectDetail.InjectedLine == "" {
		return nil, exitcode.NewInstallFailed("No supported product entrypoint was injected. Check the frontend project directory and retry.")
	}
	entry, err := os.ReadFile(filepath.Join(wd, injectDetail.InjectedFile))
	if err != nil || !strings.Contains(string(entry), injectDetail.InjectedLine) {
		return nil, exitcode.NewInstallFailed("Tracking code could not be verified in the product entrypoint. Check file permissions and retry.")
	}
	for _, file := range injectDetail.CreatedFiles {
		if info, err := os.Stat(filepath.Join(wd, file)); err != nil || info.IsDir() {
			return nil, exitcode.NewInstallFailed(fmt.Sprintf("Tracking file could not be verified: %s", file))
		}
	}

	// 2. Update .gitignore to prevent credential leaks.
	injector.EnsureGitignore(wd)

	// 3. Update the .loopie.json asset manifest.
	if localCfg.Assets == nil {
		localCfg.Assets = &config.AssetManifest{}
	}

	fileMap := make(map[string]bool)
	for _, f := range localCfg.Assets.CreatedFiles {
		fileMap[f] = true
	}
	for _, f := range injectDetail.CreatedFiles {
		if !fileMap[f] {
			localCfg.Assets.CreatedFiles = append(localCfg.Assets.CreatedFiles, f)
			fileMap[f] = true
		}
	}

	if injectDetail.InjectedFile != "" && injectDetail.InjectedLine != "" {
		alreadyRecorded := false
		for _, inj := range localCfg.Assets.EntryInjections {
			if inj.File == injectDetail.InjectedFile {
				alreadyRecorded = true
				break
			}
		}
		if !alreadyRecorded {
			localCfg.Assets.EntryInjections = append(localCfg.Assets.EntryInjections, config.EntryInjection{
				File: injectDetail.InjectedFile,
				Line: injectDetail.InjectedLine,
			})
		}
	}
	localCfg.Assets.GitignoreBlock = true
	if localCfg.Onboarding == nil {
		localCfg.Onboarding = &config.OnboardingStatus{}
	}
	// Entrypoint repair alone must not turn a pending dependency into a completed SDK step.
	if _, err := os.Stat(filepath.Join(wd, "package.json")); os.IsNotExist(err) {
		localCfg.Onboarding.SDKInstalled = true // Verified static CDN entrypoint.
	} else {
		localCfg.Onboarding.SDKInstalled = injector.IsSDKDependencyInstalled(wd)
	}
	if localCfg.Onboarding.CompletedAt == "" {
		localCfg.Onboarding.CompletedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if err := config.SaveLocalConfig(localCfg, wd); err != nil {
		return nil, exitcode.NewInstallFailed(fmt.Sprintf("Failed to save verified tracking configuration: %s", err))
	}

	return injectDetail, nil
}

var initInjectCmd = &cobra.Command{
	Use:   "inject",
	Short: "Inject tracking code into project entry files and update .gitignore",
	RunE: func(cmd *cobra.Command, args []string) error {
		wd, err := os.Getwd()
		if err != nil {
			wd = "."
		}

		injectDetail, err := executeInjectOnly(wd)
		if err != nil {
			return err
		}

		// Asynchronously notify the background User Manual server to refresh project state.
		notifyManualServer(wd)

		if isJSONOutput || output.IsJSONMode() {
			return output.PrintJSON(map[string]interface{}{
				"ok":                true,
				"action":            "init_inject_code",
				"injected_file":     injectDetail.InjectedFile,
				"injected_line":     injectDetail.InjectedLine,
				"created_files":     injectDetail.CreatedFiles,
				"gitignore_updated": true,
				"message":           "Tracking code successfully injected into project entry file and .gitignore updated.",
			})
		}

		output.PrintTextLine("\n==================================================")
		output.PrintTextLine("✔ Tracking code integrated successfully!")
		if injectDetail.InjectedFile != "" {
			output.PrintTextLine("  Injected File: %s", injectDetail.InjectedFile)
		}
		for _, f := range injectDetail.CreatedFiles {
			output.PrintTextLine("  Created File:  %s", f)
		}
		output.PrintTextLine("  Gitignore:     .gitignore updated to secure credentials")
		output.PrintTextLine("==================================================")
		output.PrintTextLine("💡 Tip: Visit http://127.0.0.1:14188 to open the User Manual.")
		return nil
	},
}

func extractCollectorToken(connResp map[string]interface{}, fallbackAppID string) string {
	for _, key := range []string{"app_token", "sdk_token", "token"} {
		if v, ok := connResp[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if sdkCode, ok := connResp["sdk_code"].(string); ok && sdkCode != "" {
		re := regexp.MustCompile(`data-token\s*=\s*['"]([^'"]+)['"]`)
		if m := re.FindStringSubmatch(sdkCode); len(m) > 1 && strings.TrimSpace(m[1]) != "" {
			return strings.TrimSpace(m[1])
		}
	}
	return strings.TrimSpace(fallbackAppID)
}

func init() {
	initCmd.Flags().StringVar(&initName, "name", "", "Project name")
	initCmd.Flags().StringVar(&initDesc, "description", "", "Project description")
	initCmd.Flags().StringVar(&initFramework, "framework", "", "Framework override")
	initCmd.Flags().StringVar(&initIndustry, "industry", "", "Industry override")
	initCmd.Flags().StringVar(&initGenre, "genre", "", "Genre ID")
	initCmd.Flags().StringVar(&initSubgenre, "subgenre", "", "Subgenre ID")
	initCmd.Flags().StringVar(&initTags, "tags", "", "Feature tag IDs (comma-separated)")
	initCmd.Flags().BoolVar(&initForce, "force", false, "Force overwrite existing project")
	initCmd.Flags().BoolVar(&initNoInstall, "no-install", false, "Skip SDK dependency installation")
	initCmd.Flags().StringVar(&initEmail, "email", "", "Bind user email (pass 'auto' to use git config)")
	initCmd.AddCommand(initInjectCmd)
	RootCmd.AddCommand(initCmd)
}
