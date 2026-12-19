package cmd

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/loopie/cli/pkg/api"
	"github.com/loopie/cli/pkg/auth"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/spf13/cobra"
)

var (
	jsonFlag              bool
	verbose               bool
	apiURLFlag            string
	allowInsecureHTTPFlag bool
	secretFlag            string
	appIDFlag             string
	timeoutFlag           time.Duration
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print the Loopie CLI version and platform",
	RunE: func(cmd *cobra.Command, args []string) error {
		if output.IsJSONMode() {
			return output.PrintJSON(map[string]interface{}{
				"ok":       true,
				"version":  config.Version,
				"platform": fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH),
			})
		}
		output.PrintTextLine("Loopie CLI v%s (%s/%s)", config.Version, runtime.GOOS, runtime.GOARCH)
		return nil
	},
}

var RootCmd = &cobra.Command{
	Use:           "loopie",
	Version:       config.Version,
	Short:         "Loopie User Analytics & Telemetry CLI",
	Long:          "Loopie command-line tool for user analytics, traffic overview, conversion funnels, path analysis, and click heatmaps.",
	SilenceUsage:  true,
	SilenceErrors: true,
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		// Prefer JSON mode when --json is passed explicitly.
		if jsonFlag {
			output.SetJSONMode(true)
		} else if !output.IsTTY(os.Stdout) {
			// Auto-switch to machine-readable JSON mode on non-TTY stdout (agent pipes / redirected scripts).
			output.SetJSONMode(true)
		}
		isJSONOutput = output.IsJSONMode()
	},
}

var isJSONOutput bool

type silentExitError struct {
	code int
}

func (e *silentExitError) Error() string {
	return fmt.Sprintf("exit status %d", e.code)
}

func Execute() {
	if err := RootCmd.Execute(); err != nil {
		handleError(err)
	}
}

func hasJSONFlagInArgs(args []string) bool {
	for _, a := range args {
		if a == "--json" || a == "--json=true" {
			return true
		}
	}
	return false
}

func handleError(err error) {
	var silent *silentExitError
	if errors.As(err, &silent) {
		os.Exit(silent.code)
	}
	if jsonFlag || hasJSONFlagInArgs(os.Args[1:]) || !output.IsTTY(os.Stdout) {
		output.SetJSONMode(true)
	}
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) {
		appErr = exitcode.NewInvalidArgs(err.Error())
		err = appErr
	}
	output.PrintError(err)
	os.Exit(appErr.ExitCode)
}

func init() {
	RootCmd.PersistentFlags().BoolVar(&jsonFlag, "json", false, "Output standard JSON format")
	RootCmd.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "Enable verbose debug logging")
	RootCmd.PersistentFlags().StringVar(&apiURLFlag, "api-url", "", "Custom backend API URL")
	RootCmd.PersistentFlags().BoolVar(&allowInsecureHTTPFlag, "allow-insecure-http", false, "Allow plaintext HTTP connections to non-loopback hosts (or set LOOPIE_ALLOW_INSECURE_HTTP=1)")
	RootCmd.PersistentFlags().StringVar(&secretFlag, "secret", "", "Specify access secret (overrides config and environment variables)")
	RootCmd.PersistentFlags().StringVar(&appIDFlag, "app-id", "", "Specify application ID (defaults to reading .loopie.json in current directory)")
	RootCmd.PersistentFlags().DurationVar(&timeoutFlag, "timeout", 0, "Custom request timeout (e.g. 5s, 10s)")
	RootCmd.AddCommand(versionCmd)
	registerLabCommands(RootCmd)
}

func ResolveAppID() (string, error) {
	if appIDFlag != "" {
		return appIDFlag, nil
	}
	if wd, err := os.Getwd(); err == nil {
		projDir := resolveProjectDirectory(wd)
		if cfg, _ := config.GetLocalConfig(projDir); cfg != nil && cfg.AppID != "" {
			return cfg.AppID, nil
		}
	}
	cfg, err := config.GetLocalConfig()
	if err == nil && cfg != nil && cfg.AppID != "" {
		return cfg.AppID, nil
	}
	return "", exitcode.NewInvalidArgs("Missing required argument: --app-id (or run in directory with .loopie.json)")
}

func resolveBaseURL() string {
	if apiURLFlag != "" {
		return apiURLFlag
	}
	if envURL := os.Getenv("LOOPIE_API_URL"); envURL != "" {
		return envURL
	}
	if wd, err := os.Getwd(); err == nil {
		projDir := resolveProjectDirectory(wd)
		if lCfg, _ := config.GetLocalConfig(projDir); lCfg != nil && lCfg.ApiURL != "" {
			return lCfg.ApiURL
		}
	}
	if gCfg, _ := config.GetGlobalConfig(); gCfg != nil && gCfg.APIURL != "" {
		return gCfg.APIURL
	}
	return config.DEFAULT_API_URL
}

func GetAPIClient() (*api.APIClient, error) {
	resolution := auth.ResolveSecret(secretFlag)
	baseURL := resolveBaseURL()
	if err := api.ValidateBaseURL(baseURL, allowInsecureHTTPFlag); err != nil {
		return nil, err
	}
	client := api.NewClient(baseURL, resolution.Secret)
	client.CredentialSource = resolution.Source
	client.AccountEmail = resolution.Email
	client.DeviceStatus = resolution.DeviceStatus
	client.AllowInsecureHTTP = allowInsecureHTTPFlag
	if timeoutFlag > 0 {
		client.HTTPClient.Timeout = timeoutFlag
	}
	return client, nil
}

func RequireAuthenticatedClient() (*api.APIClient, error) {
	resolution := auth.ResolveSecret(secretFlag)
	if !resolution.IsPresent || resolution.Secret == "" {
		return nil, exitcode.NewAuthRequired("Authentication required. Set LOOPIE_ACCESS_SECRET or configure via ~/.loopie/credentials")
	}
	baseURL := resolveBaseURL()
	if err := api.ValidateBaseURL(baseURL, allowInsecureHTTPFlag); err != nil {
		return nil, err
	}
	client := api.NewClient(baseURL, resolution.Secret)
	client.CredentialSource = resolution.Source
	client.AccountEmail = resolution.Email
	client.DeviceStatus = resolution.DeviceStatus
	client.AllowInsecureHTTP = allowInsecureHTTPFlag
	if timeoutFlag > 0 {
		client.HTTPClient.Timeout = timeoutFlag
	}
	return client, nil
}
