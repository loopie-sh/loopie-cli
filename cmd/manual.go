package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/loopie/cli/pkg/account"
	"github.com/loopie/cli/pkg/auth"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/injector"
	"github.com/loopie/cli/pkg/output"
	"github.com/spf13/cobra"
)

var (
	manualPort   int
	manualNoOpen bool
	manualDetach bool

	activeProjectDir string
	activeProjectMu  sync.RWMutex
)

func getActiveProjectDir(defaultWd string) string {
	activeProjectMu.RLock()
	dir := activeProjectDir
	activeProjectMu.RUnlock()
	if dir == "" {
		dir = defaultWd
	}
	return resolveProjectDirectory(dir)
}

func setActiveProjectDir(dir string) {
	if dir == "" {
		return
	}
	activeProjectMu.Lock()
	defer activeProjectMu.Unlock()
	activeProjectDir = dir
}

type UIStatusResponse struct {
	Scenario     string              `json:"scenario"`
	Account      UIAccountStatus     `json:"account"`
	Project      UIProjectStatus     `json:"project"`
	Projects     []UIProjectStatus   `json:"projects"`
	UpdatedAt    string              `json:"updated_at"`
	InitSteps    []InitStepStatus    `json:"init_steps"`
	ManagedFiles []ManagedFileStatus `json:"managed_files"`
}

type InitStepStatus struct {
	ID    string `json:"id"`
	State string `json:"state"` // completed | active | muted
}

type ManagedFileStatus struct {
	Path        string           `json:"path"`
	RealPath    string           `json:"real_path"`
	Exists      bool             `json:"exists"`
	HideExpand  bool             `json:"hide_expand,omitempty"`
	DescKey     string           `json:"desc_key"`
	DescDefault string           `json:"desc_default"`
	Files       []ManagedSubFile `json:"files,omitempty"`
}

type ManagedSubFile struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	RealPath string `json:"real_path"`
	Exists   bool   `json:"exists"`
}

type UIAccountStatus struct {
	Email       string `json:"email"`
	Status      string `json:"status"`
	StatusClass string `json:"statusClass"`
}

type UIProjectStatus struct {
	ID               string `json:"id"`
	AppID            string `json:"app_id"`
	Path             string `json:"path"`
	SDKInstalled     bool   `json:"sdkInstalled"`
	ContextCompleted bool   `json:"contextCompleted"`
	DashboardURL     string `json:"dashboard_url,omitempty"`
	StatusMode       string `json:"status_mode,omitempty"` // active_local | remote_unlinked
}

func isUNCPath(p string) bool {
	return strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//")
}

func validateLocalProjectDir(rawDir string) (string, error) {
	trimmed := strings.TrimSpace(rawDir)
	if trimmed == "" {
		return "", fmt.Errorf("project directory cannot be empty")
	}
	if isUNCPath(trimmed) {
		return "", fmt.Errorf("UNC network paths are not permitted")
	}
	cleaned := filepath.Clean(trimmed)
	if isUNCPath(cleaned) {
		return "", fmt.Errorf("UNC network paths are not permitted")
	}
	absDir, err := filepath.Abs(cleaned)
	if err != nil {
		return "", fmt.Errorf("invalid project directory: %w", err)
	}
	if isUNCPath(absDir) {
		return "", fmt.Errorf("UNC network paths are not permitted")
	}
	info, err := os.Stat(absDir)
	if err != nil {
		return "", fmt.Errorf("project directory does not exist: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("project path is not a directory")
	}
	if resolved, err := filepath.EvalSymlinks(absDir); err == nil {
		if isUNCPath(resolved) {
			return "", fmt.Errorf("UNC network paths are not permitted")
		}
	}
	return absDir, nil
}

func setDashboardSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

// guardDashboardRoute enforces loopback/same-origin checks before method checks
// and request body reads, and applies the shared dashboard security headers.
func guardDashboardRoute(methods []string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !allowDashboardRequest(w, r) {
			return
		}
		setDashboardSecurityHeaders(w)
		if len(methods) > 0 {
			allowed := false
			for _, m := range methods {
				if r.Method == m {
					allowed = true
					break
				}
			}
			if !allowed {
				http.Error(w, methods[0]+" required", http.StatusMethodNotAllowed)
				return
			}
		}
		next(w, r)
	}
}

func registerManualRoutes(mux *http.ServeMux, defaultWd string) {
	registerLocalDashboardRoutes(mux, func() string { return getActiveProjectDir(defaultWd) })

	// 1. Static home page (embedded in production, hot-reloaded in dev mode).
	mux.HandleFunc("/", guardDashboardRoute(nil, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")

		targetWd := getActiveProjectDir(defaultWd)
		htmlData, err := getManualHTML(targetWd)
		if err != nil {
			http.Error(w, "Manual UI asset not found", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(htmlData)
	}))

	// 2. Read-only status endpoint (never mutate active project dir via GET query params).
	mux.HandleFunc("/api/status", guardDashboardRoute([]string{http.MethodGet}, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache")
		targetWd := getActiveProjectDir(defaultWd)
		status := probeCurrentStatus(targetWd)
		_ = json.NewEncoder(w).Encode(status)
	}))

	// 2b. Active project directory switcher protected by same-origin and JSON checks.
	mux.HandleFunc("/api/active-project", guardDashboardRoute([]string{http.MethodPost}, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Dir string `json:"dir"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			http.Error(w, "invalid JSON payload", http.StatusBadRequest)
			return
		}
		validDir, err := validateLocalProjectDir(req.Dir)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		setActiveProjectDir(validDir)
		backfillLocalOnboarding(validDir)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":  true,
			"dir": validDir,
		})
	}))

	// 3. Locale bundle endpoint (embedded in production, hot-reloaded in dev mode).
	mux.HandleFunc("/locales/", guardDashboardRoute(nil, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")

		filename := filepath.Base(r.URL.Path)
		if !strings.HasSuffix(filename, ".json") || strings.Contains(r.URL.Path, "..") {
			http.NotFound(w, r)
			return
		}

		targetWd := getActiveProjectDir(defaultWd)
		data, err := getManualLocale(targetWd, filename)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
}

func loopbackHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: nil, // Bypass system proxy for loopback requests.
		},
	}
}

func appDashboardURL(baseURL, appID string) string {
	return fmt.Sprintf("%s/app/%s", strings.TrimRight(baseURL, "/"), appID)
}

func postActiveProjectDir(port int, dir string) {
	if port <= 0 || dir == "" {
		return
	}
	payload, err := json.Marshal(map[string]string{"dir": dir})
	if err != nil {
		return
	}
	target := fmt.Sprintf("http://127.0.0.1:%d/api/active-project", port)
	req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", fmt.Sprintf("http://127.0.0.1:%d", port))
	client := loopbackHTTPClient(1000 * time.Millisecond)
	resp, err := client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
}

type manualState struct {
	PID        int    `json:"pid"`
	Port       int    `json:"port"`
	StartedAt  string `json:"started_at"`
	Executable string `json:"executable,omitempty"`
}

func getManualStatePath() string {
	return filepath.Join(config.GetGlobalConfigDir(), "manual.state.json")
}

func readManualState() (*manualState, error) {
	raw, err := os.ReadFile(getManualStatePath())
	if err != nil {
		return nil, err
	}
	var st manualState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func writeManualState(st manualState) error {
	dir := config.GetGlobalConfigDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(getManualStatePath(), raw, 0600)
}

func removeManualStateIfPID(pid int) {
	st, err := readManualState()
	if err != nil {
		return
	}
	if pid <= 0 || st.PID == pid {
		_ = os.Remove(getManualStatePath())
	}
}

const manualPurposeText = "Visual dashboard for onboarding progress, prompt library, and application assets"

func manualRunningPayload(port int, urlStr string) map[string]interface{} {
	return map[string]interface{}{
		"ok":      true,
		"event":   "manual_running",
		"port":    port,
		"url":     urlStr,
		"name":    "Loopie User Manual",
		"purpose": manualPurposeText,
		"message": "Loopie manual is already running in background",
	}
}

func printManualRunning(urlStr string) {
	output.PrintTextLine("")
	output.PrintTextLine("============================================================")
	output.PrintTextLine("📖 Loopie User Manual is already running in background")
	output.PrintTextLine("  • URL: %s", urlStr)
	output.PrintTextLine("  • Purpose: " + manualPurposeText)
	output.PrintTextLine("============================================================")
	output.PrintTextLine("")
}

func printManualStarted(urlStr string, port, pid int, detached, noOpen bool) {
	if output.IsJSONMode() {
		_ = output.PrintJSON(map[string]interface{}{
			"ok":      true,
			"event":   "manual_started",
			"port":    port,
			"url":     urlStr,
			"pid":     pid,
			"name":    "Loopie User Manual",
			"purpose": manualPurposeText,
		})
		return
	}
	if detached {
		output.PrintTextLine("")
		output.PrintTextLine("============================================================")
		output.PrintTextLine("📖 Loopie User Manual started in background")
		output.PrintTextLine("  • URL: %s", urlStr)
		output.PrintTextLine("  • Purpose: " + manualPurposeText)
		output.PrintTextLine("============================================================")
		output.PrintTextLine("")
		return
	}
	output.PrintTextLine("")
	output.PrintTextLine("┌────────────────────────────────────────────────────────┐")
	output.PrintTextLine("│                                                        │")
	output.PrintTextLine("│   📖 Loopie User Manual is ready                     │")
	output.PrintTextLine("│                                                        │")
	output.PrintTextLine("│   ➜ Dashboard URL: %-35s │", urlStr)
	output.PrintTextLine("│   ➜ Purpose: Visual dashboard for onboarding progress  │")
	if !noOpen {
		output.PrintTextLine("│   ➜ Browser: Opening default system browser...         │")
	} else {
		output.PrintTextLine("│   ➜ Browser: Auto-open suppressed (--no-open)          │")
	}
	if isManualDevMode {
		output.PrintTextLine("│   ➜ Mode: [DEV] Hot-reload from local disk (-tags dev) │")
	}
	output.PrintTextLine("│                                                        │")
	output.PrintTextLine("│   Note: Keep this window running, press Ctrl+C to stop │")
	output.PrintTextLine("│                                                        │")
	output.PrintTextLine("└────────────────────────────────────────────────────────┘")
	output.PrintTextLine("")
}

func printManualNotRunning(pid, port int, stale bool) error {
	if output.IsJSONMode() {
		payload := map[string]interface{}{
			"ok":      true,
			"stopped": false,
			"status":  "not_running",
		}
		if stale {
			payload["pid"] = pid
			payload["port"] = port
			payload["message"] = "Loopie manual server is not running (stale state cleaned up)."
		} else {
			payload["message"] = "Loopie manual server is not running (no state file found)."
		}
		return output.PrintJSON(payload)
	}
	if stale {
		output.PrintTextLine("Loopie manual server is not running (cleaned up stale state).")
	} else {
		output.PrintTextLine("Loopie manual server is not running.")
	}
	return nil
}

func serveManual(listener net.Listener, mux *http.ServeMux, actualPort int) error {
	execPath, _ := os.Executable()
	_ = writeManualState(manualState{
		PID:        os.Getpid(),
		Port:       actualPort,
		StartedAt:  time.Now().UTC().Format(time.RFC3339),
		Executable: execPath,
	})
	defer removeManualStateIfPID(os.Getpid())

	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	// Dual-stack listener: on Windows and modern OSes localhost often resolves to [::1] first.
	// Also listen on [::1]:actualPort so browser requests to localhost do not stall on IPv6.
	if ipv6Listener, err6 := net.Listen("tcp", fmt.Sprintf("[::1]:%d", actualPort)); err6 == nil {
		defer ipv6Listener.Close()
		go func() {
			_ = server.Serve(ipv6Listener)
		}()
	}

	sigCtx, stopSig := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSig()
	go func() {
		<-sigCtx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = server.Shutdown(shutCtx)
	}()

	err := server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

var manualCmd = &cobra.Command{
	Use:     "manual",
	Aliases: []string{"ui", "guide", "handbook"},
	Short:   "Start the local Loopie user manual web dashboard",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		wd, err := os.Getwd()
		if err != nil {
			wd = "."
		}

		setActiveProjectDir(wd)
		backfillLocalOnboarding(wd)

		// Asynchronously warm up the cloud app list cache (non-blocking).
		maybeWarmupAppsCache()

		// 0. Single-instance health check and reuse (avoid duplicate servers and port conflicts).
		checkPort := manualPort
		if st, stErr := readManualState(); stErr == nil && st.Port > 0 && !cmd.Flags().Changed("port") && isManualRunning(st.Port) {
			checkPort = st.Port
		}
		if isManualRunning(checkPort) {
			urlStr := fmt.Sprintf("http://127.0.0.1:%d", checkPort)
			// Synchronously notify the running background server (1s timeout to avoid exit race).
			postActiveProjectDir(checkPort, wd)

			if output.IsJSONMode() {
				return output.PrintJSON(manualRunningPayload(checkPort, urlStr))
			}
			printManualRunning(urlStr)
			if !manualNoOpen {
				_ = openBrowser(urlStr)
			}
			return nil
		}

		// 1. If --detach / -d is specified, launch as a background daemon and exit promptly.
		if manualDetach {
			return startDetachedManual(manualPort, manualNoOpen)
		}

		mux := http.NewServeMux()
		registerManualRoutes(mux, wd)

		// 3. Auto-probe and bind an available port.
		listener, actualPort, err := listenOnAvailablePort(manualPort)
		if err != nil {
			return fmt.Errorf("failed to bind UI listener: %w", err)
		}
		defer listener.Close()

		urlStr := fmt.Sprintf("http://127.0.0.1:%d", actualPort)
		printManualStarted(urlStr, actualPort, os.Getpid(), false, manualNoOpen)

		// 4. Open default system browser cross-platform.
		if !manualNoOpen {
			go func() {
				time.Sleep(150 * time.Millisecond)
				_ = openBrowser(urlStr)
			}()
		}

		return serveManual(listener, mux, actualPort)
	},
}

func listenOnAvailablePort(preferredPort int) (net.Listener, int, error) {
	port := preferredPort
	for attempts := 0; attempts < 10; attempts++ {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			return l, port, nil
		}
		port++
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, 0, err
	}
	return l, l.Addr().(*net.TCPAddr).Port, nil
}

func defaultInstallDir() (dir, exeName string) {
	exeName = "loopie"
	if runtime.GOOS == "windows" {
		exeName = "loopie.exe"
		localAppData := os.Getenv("LOCALAPPDATA")
		if localAppData == "" {
			if home, err := os.UserHomeDir(); err == nil {
				localAppData = filepath.Join(home, "AppData", "Local")
			}
		}
		return filepath.Join(localAppData, "Loopie", "bin"), exeName
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "bin"), exeName
}

func probeExistingFile(path string) (realPath, realDir string, ok bool) {
	clean := filepath.Clean(path)
	realDir = filepath.Dir(clean)
	if _, err := os.Stat(clean); err == nil {
		return clean, realDir, true
	}
	return clean, realDir, false
}

func detectCLIBinaryStatus() ManagedFileStatus {
	defDir, exeName := defaultInstallDir()

	realExePath := ""
	realDir := ""
	exists := false

	// 1. LookPath ("loopie")
	if lp, err := exec.LookPath("loopie"); err == nil {
		if abs, errAbs := filepath.Abs(lp); errAbs == nil {
			realExePath, realDir, exists = probeExistingFile(abs)
		}
	}

	// 2. Check standard install directories (%LOCALAPPDATA%\Loopie\bin or ~/.local/bin).
	if !exists {
		candExe := filepath.Join(defDir, exeName)
		if p, d, ok := probeExistingFile(candExe); ok {
			realExePath, realDir, exists = p, d, true
		}
	}

	// 3. Check the running executable itself.
	if !exists {
		if selfPath, err := os.Executable(); err == nil {
			realExePath, realDir, exists = probeExistingFile(selfPath)
		}
	}

	// 4. Fallback default path.
	if realDir == "" {
		realDir = defDir
		realExePath = filepath.Join(realDir, exeName)
	}

	displayPath := "%LOCALAPPDATA%\\Loopie\\bin\\"
	if runtime.GOOS != "windows" {
		displayPath = "~/.local/bin/"
	} else if strings.Contains(strings.ToLower(realDir), "npm") {
		displayPath = "%APPDATA%\\npm\\"
	}

	subFiles := []ManagedSubFile{
		{
			Name:     exeName,
			Path:     filepath.ToSlash(filepath.Join(displayPath, exeName)),
			RealPath: realExePath,
			Exists:   exists,
		},
	}

	return ManagedFileStatus{
		Path:        displayPath,
		RealPath:    realDir,
		Exists:      exists,
		HideExpand:  true,
		DescKey:     "files.item0_desc",
		DescDefault: "Directory containing the Loopie CLI executable",
		Files:       subFiles,
	}
}

func resolveUIAccountStatus(wd string) (UIAccountStatus, string) {
	res := auth.ResolveSecret("", wd)
	entry, _ := account.GetCurrentEntry()
	gCfg, _ := config.GetGlobalConfig()

	authState := "not_logged_in"
	acc := UIAccountStatus{
		Email:       "",
		Status:      "not_logged_in",
		StatusClass: "muted",
	}

	if entry != nil && entry.Email != "" {
		acc.Email = entry.Email
	} else if gCfg != nil && gCfg.Email != "" {
		acc.Email = gCfg.Email
	}

	// Determine local credential status deterministically with zero network requests.
	hasCred := res.IsPresent || (entry != nil && (entry.DeviceToken != "" || entry.AccessSecret != ""))
	isExpired := (entry != nil && entry.DeviceTokenStatus == account.DeviceStatusExpired) || res.DeviceStatus == account.DeviceStatusExpired
	isPendingActivation := res.Source == "account_device_token" && (res.DeviceStatus == account.DeviceStatusPendingActivation || res.DeviceStatus == "pending")

	if isExpired {
		authState = "expired"
		acc.Status = "expired"
		acc.StatusClass = "danger"
	} else if isPendingActivation && acc.Email != "" {
		authState = account.DeviceStatusPendingActivation
		acc.Status = account.DeviceStatusPendingActivation
		acc.StatusClass = "warning"
	} else if hasCred && acc.Email != "" {
		authState = "logged_in"
		acc.Status = "logged_in"
		acc.StatusClass = "success"
	} else {
		authState = "not_logged_in"
		acc.Status = "not_logged_in"
		acc.StatusClass = "muted"
	}
	return acc, authState
}

// probeProjectOnboarding fills SDKInstalled and ContextCompleted from explicit
// onboarding flags and filesystem artifacts without writing to disk.
func probeProjectOnboarding(wd string, localCfg *config.LocalConfig, proj *UIProjectStatus) {
	// Dual-track probe: Track 1 (explicit onboarding flags written by CLI commands).
	if localCfg != nil && localCfg.Onboarding != nil {
		if localCfg.Onboarding.SDKInstalled {
			proj.SDKInstalled = true
		}
		if localCfg.Onboarding.ContextCompleted {
			proj.ContextCompleted = true
		}
	}

	// Dual-track probe: Track 2 (filesystem artifact fallback for existing/cloned projects).
	if !proj.SDKInstalled {
		if pkgData, err := os.ReadFile(filepath.Join(wd, "package.json")); err == nil {
			// A manifest declaration or injected entry alone does not install a dependency.
			declared := strings.Contains(string(pkgData), "@loopie-sh/sdk") || strings.Contains(string(pkgData), "@loopie-sh/tracker")
			proj.SDKInstalled = declared && injector.IsSDKDependencyInstalled(wd)
		} else if os.IsNotExist(err) && localCfg != nil && localCfg.Assets != nil && len(localCfg.Assets.EntryInjections) > 0 {
			proj.SDKInstalled = true
		}
	}
	if !proj.SDKInstalled {
		for _, htmlName := range []string{"index.html", "public/index.html"} {
			if content, err := os.ReadFile(filepath.Join(wd, htmlName)); err == nil {
				str := string(content)
				if strings.Contains(str, "tracker.global.js") || strings.Contains(str, "cdn.loopie.one/sdk.js") {
					proj.SDKInstalled = true
					break
				}
			}
		}
	}

	if !proj.ContextCompleted {
		if localCfg != nil {
			if ts, ok := localCfg.Extra["schema_last_modified_at"].(float64); ok && ts > 0 {
				proj.ContextCompleted = true
			}
		}
		if !proj.ContextCompleted && proj.AppID != "" {
			jsonContext := filepath.Join(wd, ".loopie", "contexts", fmt.Sprintf("%s.json", proj.AppID))
			if _, err := os.Stat(jsonContext); err == nil {
				proj.ContextCompleted = true
			}
		}
		if !proj.ContextCompleted {
			if _, err := os.Stat(filepath.Join(wd, "loopie-context.json")); err == nil {
				proj.ContextCompleted = true
			}
		}
	}
}

func resolveUIProjectBase(wd string, localCfg *config.LocalConfig) UIProjectStatus {
	proj := UIProjectStatus{
		ID:               filepath.Base(wd),
		SDKInstalled:     false,
		ContextCompleted: false,
	}
	if localCfg != nil && localCfg.AppID != "" {
		proj.AppID = localCfg.AppID
		if localCfg.AppName != "" {
			proj.ID = localCfg.AppName
		}
	}
	baseURL := resolveBaseURL()
	if proj.AppID != "" {
		proj.DashboardURL = appDashboardURL(baseURL, proj.AppID)
	}
	probeProjectOnboarding(wd, localCfg, &proj)
	absPath, err := filepath.Abs(wd)
	if err == nil {
		proj.Path = absPath
	} else {
		proj.Path = wd
	}
	return proj
}

// backfillLocalOnboarding persists onboarding flags on explicit write paths
// (manual startup and active-project switch). Status polling stays read-only.
func backfillLocalOnboarding(wd string) {
	wd = resolveProjectDirectory(wd)
	localCfg, _ := config.GetLocalConfig(wd)
	if localCfg == nil || localCfg.AppID == "" {
		return
	}
	proj := UIProjectStatus{AppID: localCfg.AppID}
	probeProjectOnboarding(wd, localCfg, &proj)
	if !proj.SDKInstalled && !proj.ContextCompleted {
		return
	}
	needSave := false
	if localCfg.Onboarding == nil {
		localCfg.Onboarding = &config.OnboardingStatus{}
		needSave = true
	}
	if proj.SDKInstalled && !localCfg.Onboarding.SDKInstalled {
		localCfg.Onboarding.SDKInstalled = true
		needSave = true
	}
	if proj.ContextCompleted && !localCfg.Onboarding.ContextCompleted {
		localCfg.Onboarding.ContextCompleted = true
		needSave = true
	}
	if needSave {
		if localCfg.Onboarding.CompletedAt == "" {
			localCfg.Onboarding.CompletedAt = time.Now().UTC().Format(time.RFC3339)
		}
		_ = config.SaveLocalConfig(localCfg, wd)
	}
}

func buildInitSteps(wd string, localCfg *config.LocalConfig, proj UIProjectStatus, authState string, acc UIAccountStatus) []InitStepStatus {
	// 1. Install analytics SDK (covers SDK install, entrypoint injection, and business context).
	hasInjection := false
	if localCfg != nil && localCfg.Onboarding != nil && localCfg.Onboarding.SDKInstalled {
		hasInjection = true
	}
	if !hasInjection && localCfg != nil && localCfg.Assets != nil && len(localCfg.Assets.EntryInjections) > 0 {
		hasInjection = true
	}
	if !hasInjection {
		for _, f := range []string{
			filepath.Join(wd, "src", "loopie.init.ts"),
			filepath.Join(wd, "src", "loopie.init.js"),
			filepath.Join(wd, "loopie.init.ts"),
			filepath.Join(wd, "loopie.init.js"),
		} {
			if _, err := os.Stat(f); err == nil {
				hasInjection = true
				break
			}
		}
	}
	sdkCompleted := localCfg != nil && localCfg.AppID != "" && proj.SDKInstalled && hasInjection && proj.ContextCompleted
	sdkState := "active"
	if sdkCompleted {
		sdkState = "completed"
	}
	authCompleted := authState == "logged_in" && acc.Email != ""
	authStepState := "active"
	if authCompleted {
		authStepState = "completed"
	}
	return []InitStepStatus{
		{ID: "init_cli_install", State: "completed"},
		{ID: "init_register_sdk", State: sdkState},
		{ID: "init_bind_account", State: authStepState},
	}
}

func managedSubFile(name, displayPath, realPath string, exists bool) ManagedSubFile {
	return ManagedSubFile{
		Name:     name,
		Path:     displayPath,
		RealPath: filepath.Clean(realPath),
		Exists:   exists,
	}
}

func readManagedDir(dir, realDir, displayPrefix string, include func(string) bool) ([]ManagedSubFile, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}
	var files []ManagedSubFile
	exists := false
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if include != nil && !include(entry.Name()) {
			continue
		}
		exists = true
		files = append(files, managedSubFile(entry.Name(), displayPrefix+"/"+entry.Name(), filepath.Join(realDir, entry.Name()), true))
	}
	return files, exists
}

type managedFileDescriptor struct {
	path        string
	realPath    string
	exists      bool
	descKey     string
	descDefault string
	files       []ManagedSubFile
}

func buildManagedFiles(wd, wdReal string, localCfg *config.LocalConfig, proj UIProjectStatus) []ManagedFileStatus {
	// 1. Global config and credentials store (~/.loopie/)
	globalDir := config.GetGlobalConfigDir()
	globalRealDir := filepath.Clean(globalDir)
	var globalSubFiles []ManagedSubFile
	globalExist := false
	for _, fname := range []string{"credentials"} {
		fpath := filepath.Join(globalDir, fname)
		ex := false
		if _, err := os.Stat(fpath); err == nil {
			ex = true
			globalExist = true
		} else if fname == "credentials" {
			// Backward-compatible probe for legacy accounts.json.
			if _, lErr := os.Stat(filepath.Join(globalDir, "accounts.json")); lErr == nil {
				ex = true
				globalExist = true
			}
		}
		globalSubFiles = append(globalSubFiles, managedSubFile(fname, "~/.loopie/"+fname, fpath, ex))
	}

	// 2. Project root config (./)
	var rootSubFiles []ManagedSubFile
	rootExist := false
	for _, fname := range []string{".loopie.json"} {
		fpath := filepath.Join(wd, fname)
		ex := false
		if _, err := os.Stat(fpath); err == nil {
			ex = true
			rootExist = true
		}
		rootSubFiles = append(rootSubFiles, managedSubFile(fname, "./"+fname, filepath.Join(wdReal, fname), ex))
	}

	// 3. Project business context and event contracts (.loopie/contexts/)
	contextsDir := filepath.Join(wd, ".loopie", "contexts")
	contextsRealDir := filepath.Clean(filepath.Join(wdReal, ".loopie", "contexts"))
	contextSubFiles, contextsExist := readManagedDir(contextsDir, contextsRealDir, ".loopie/contexts", nil)
	aliasPath := filepath.Join(wd, ".loopie", "event-aliases.json")
	if _, err := os.Stat(aliasPath); err == nil {
		contextSubFiles = append(contextSubFiles, managedSubFile("event-aliases.json", ".loopie/event-aliases.json", filepath.Join(wdReal, ".loopie", "event-aliases.json"), true))
		contextsExist = true
	}
	if len(contextSubFiles) == 0 {
		appTarget := proj.AppID
		if appTarget == "" {
			appTarget = "<app_id>"
		}
		for _, ext := range []string{".md", ".json", ".events.json"} {
			name := appTarget + ext
			contextSubFiles = append(contextSubFiles, managedSubFile(name, ".loopie/contexts/"+name, filepath.Join(contextsRealDir, name), false))
		}
	}

	// 4. Local AI Agent skill package (.agents/skills/loopie/)
	skillDir := filepath.Join(wd, ".agents", "skills", "loopie")
	skillRealDir := filepath.Clean(filepath.Join(wdReal, ".agents", "skills", "loopie"))
	skillSubFiles, skillExist := readManagedDir(skillDir, skillRealDir, ".agents/skills/loopie", nil)
	if len(skillSubFiles) == 0 {
		skillSubFiles = append(skillSubFiles, managedSubFile("SKILL.md", ".agents/skills/loopie/SKILL.md", filepath.Join(skillRealDir, "SKILL.md"), false))
	}

	// 5. Cursor IDE rules (.cursor/rules/)
	cursorDir := filepath.Join(wd, ".cursor", "rules")
	cursorRealDir := filepath.Clean(filepath.Join(wdReal, ".cursor", "rules"))
	cursorSubFiles, cursorExist := readManagedDir(cursorDir, cursorRealDir, ".cursor/rules", func(name string) bool {
		return strings.Contains(name, "loopie")
	})
	if len(cursorSubFiles) == 0 {
		cursorSubFiles = append(cursorSubFiles, managedSubFile("loopie.mdc", ".cursor/rules/loopie.mdc", filepath.Join(cursorRealDir, "loopie.mdc"), false))
	}

	// 6. Frontend tracking entrypoint (e.g. src/components/ or src/)
	var assetSubFiles []ManagedSubFile
	assetPathDisplay := "src/components/"
	assetsExist := false
	if localCfg != nil && localCfg.Assets != nil && len(localCfg.Assets.CreatedFiles) > 0 {
		for _, cf := range localCfg.Assets.CreatedFiles {
			clean := filepath.ToSlash(filepath.Clean(cf))
			if strings.HasPrefix(clean, ".agents/") || strings.HasPrefix(clean, ".cursor/") ||
				strings.HasPrefix(clean, ".loopie/") || clean == ".loopie.json" || clean == "loopie.env" {
				continue
			}
			dir := filepath.ToSlash(filepath.Dir(clean))
			if dir != "." && dir != "" {
				assetPathDisplay = dir + "/"
			}
			ex := false
			if _, err := os.Stat(filepath.Join(wd, filepath.FromSlash(clean))); err == nil {
				ex = true
				assetsExist = true
			}
			assetSubFiles = append(assetSubFiles, managedSubFile(filepath.Base(clean), clean, filepath.Join(wdReal, filepath.FromSlash(clean)), ex))
		}
	}
	if len(assetSubFiles) == 0 {
		for _, cand := range []string{
			"src/components/LoopieTracker.tsx",
			"src/loopie.init.ts",
			"src/loopie.init.js",
			"loopie.init.ts",
			"loopie.init.js",
		} {
			if _, err := os.Stat(filepath.Join(wd, filepath.FromSlash(cand))); err == nil {
				dir := filepath.ToSlash(filepath.Dir(cand))
				if dir != "." && dir != "" {
					assetPathDisplay = dir + "/"
				}
				assetSubFiles = append(assetSubFiles, managedSubFile(filepath.Base(cand), cand, filepath.Join(wdReal, filepath.FromSlash(cand)), true))
				assetsExist = true
				break
			}
		}
	}
	if len(assetSubFiles) == 0 {
		assetSubFiles = append(assetSubFiles, managedSubFile("LoopieTracker.tsx", "src/components/LoopieTracker.tsx", filepath.Join(wdReal, "src", "components", "LoopieTracker.tsx"), false))
	}
	assetRealDir := filepath.Clean(filepath.Join(wdReal, filepath.FromSlash(assetPathDisplay)))

	// 7. Global IDE skill extensions
	var ideSubFiles []ManagedSubFile
	ideExist := false
	ideDefs := getIdeDefinitions()
	for _, target := range []string{"antigravity", "cursor", "windsurf", "claude"} {
		def := ideDefs[target]
		globalSkillMd := filepath.Join(def.SkillDir, "SKILL.md")
		if _, err := os.Stat(globalSkillMd); err == nil {
			ideExist = true
			ideSubFiles = append(ideSubFiles, managedSubFile(fmt.Sprintf("%s / SKILL.md", def.Name), globalSkillMd, globalSkillMd, true))
		}
	}

	descriptors := []managedFileDescriptor{
		{
			path:        "~/.loopie/",
			realPath:    globalRealDir,
			exists:      globalExist,
			descKey:     "files.item1_desc",
			descDefault: "Global CLI configuration and account credentials (shared across projects)",
			files:       globalSubFiles,
		},
		{
			path:        "./",
			realPath:    wdReal,
			exists:      rootExist,
			descKey:     "files.item2_desc",
			descDefault: "Project configuration storing the App ID without secrets (safe to commit to version control)",
			files:       rootSubFiles,
		},
		{
			path:        ".loopie/contexts/",
			realPath:    contextsRealDir,
			exists:      contextsExist,
			descKey:     "files.item3_desc",
			descDefault: "AI-curated page and control descriptions helping agents understand every feature",
			files:       contextSubFiles,
		},
		{
			path:        ".agents/skills/loopie/",
			realPath:    skillRealDir,
			exists:      skillExist,
			descKey:     "files.item4_desc",
			descDefault: "Project skill package teaching AI assistants how to analyze user behavior data",
			files:       skillSubFiles,
		},
		{
			path:        ".cursor/rules/",
			realPath:    cursorRealDir,
			exists:      cursorExist,
			descKey:     "files.item5_desc",
			descDefault: "Cursor IDE rules enabling proactive analytics assistance",
			files:       cursorSubFiles,
		},
		{
			path:        assetPathDisplay,
			realPath:    assetRealDir,
			exists:      assetsExist,
			descKey:     "files.item6_desc",
			descDefault: "Frontend tracking component that automatically captures visits and clicks",
			files:       assetSubFiles,
		},
	}

	managedFiles := []ManagedFileStatus{detectCLIBinaryStatus()}
	for _, d := range descriptors {
		managedFiles = append(managedFiles, ManagedFileStatus{
			Path:        d.path,
			RealPath:    d.realPath,
			Exists:      d.exists,
			DescKey:     d.descKey,
			DescDefault: d.descDefault,
			Files:       d.files,
		})
	}
	if ideExist && len(ideSubFiles) > 0 {
		managedFiles = append(managedFiles, ManagedFileStatus{
			Path:        "Global IDE Skills",
			RealPath:    "",
			Exists:      true,
			DescKey:     "files.item7_desc",
			DescDefault: "Global skill extensions installed across AI coding IDEs so you can invoke Loopie anywhere",
			Files:       ideSubFiles,
		})
	}
	return managedFiles
}

func probeCurrentStatus(wd string) UIStatusResponse {
	wd = resolveProjectDirectory(wd)

	acc, authState := resolveUIAccountStatus(wd)
	localCfg, _ := config.GetLocalConfig(wd)
	proj := resolveUIProjectBase(wd, localCfg)

	// Derive the 6-state onboarding scenario from auth, SDK, and context state.
	scenario := "cli_ready"
	switch authState {
	case "not_logged_in", "expired":
		if !proj.SDKInstalled {
			scenario = "cli_ready"
		} else if !proj.ContextCompleted {
			scenario = "context_pending"
		} else {
			scenario = "code_ready_auth_pending"
		}
	case account.DeviceStatusPendingActivation:
		if proj.SDKInstalled {
			scenario = "code_ready_auth_pending"
		} else {
			scenario = "auth_pending"
		}
	case "logged_in":
		if !proj.SDKInstalled {
			scenario = "sdk_pending"
		} else if !proj.ContextCompleted {
			scenario = "context_pending"
		} else {
			scenario = "all_completed"
		}
	}

	initSteps := buildInitSteps(wd, localCfg, proj, authState, acc)

	wdReal, err := filepath.Abs(wd)
	if err != nil {
		wdReal = wd
	}
	wdReal = filepath.Clean(wdReal)
	managedFiles := buildManagedFiles(wd, wdReal, localCfg, proj)

	proj.StatusMode = "active_local"

	var projectsList []UIProjectStatus
	projectsList = append(projectsList, proj)

	// Read cached cloud apps locally (zero network requests during status polling).
	baseURL := resolveBaseURL()
	cachedApps := account.GetCachedApps()
	if len(cachedApps) == 0 && authState == "logged_in" {
		maybeWarmupAppsCache()
	}

	for _, app := range cachedApps {
		if app.AppID != "" && app.AppID != proj.AppID {
			dashURL := app.DashboardURL
			if dashURL == "" {
				dashURL = appDashboardURL(baseURL, app.AppID)
			}
			projectsList = append(projectsList, UIProjectStatus{
				ID:               app.AppName,
				AppID:            app.AppID,
				Path:             "",
				SDKInstalled:     false,
				ContextCompleted: false,
				DashboardURL:     dashURL,
				StatusMode:       "remote_unlinked",
			})
		}
	}

	projectsList = mergeLocalDashboardProjects(projectsList)
	updatedAt := time.Now().Format("2006-01-02 15:04:05")

	return UIStatusResponse{
		Scenario:     scenario,
		Account:      acc,
		Project:      proj,
		Projects:     projectsList,
		UpdatedAt:    updatedAt,
		InitSteps:    initSteps,
		ManagedFiles: managedFiles,
	}
}

var appsCacheWarmer account.AppsCacheWarmer

func maybeWarmupAppsCache() {
	appsCacheWarmer.Trigger(30*time.Second, resolveBaseURL(), func() (map[string]interface{}, error) {
		client, err := RequireAuthenticatedClient()
		if err != nil {
			return nil, err
		}
		return client.ListApps()
	})
}

func isManualRunning(port int) bool {
	client := loopbackHTTPClient(500 * time.Millisecond)
	// Prefer 127.0.0.1 and fall back to [::1] for dual-stack resilience.
	urls := []string{
		fmt.Sprintf("http://127.0.0.1:%d/api/status", port),
		fmt.Sprintf("http://[::1]:%d/api/status", port),
	}
	for _, target := range urls {
		resp, err := client.Get(target)
		if err != nil {
			continue
		}
		if resp.StatusCode == http.StatusOK {
			var data map[string]interface{}
			if err := json.NewDecoder(resp.Body).Decode(&data); err == nil {
				_ = resp.Body.Close()
				if _, ok := data["scenario"]; ok {
					return true
				}
				if _, ok := data["init_steps"]; ok {
					return true
				}
			} else {
				_ = resp.Body.Close()
			}
		} else {
			_ = resp.Body.Close()
		}
	}
	return false
}

func startDetachedManual(port int, noOpen bool) error {
	execPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to get executable path: %w", err)
	}

	wd, _ := os.Getwd()
	targetDir := getActiveProjectDir(wd)

	logDir := config.GetGlobalConfigDir()
	_ = os.MkdirAll(logDir, 0755)
	logPath := filepath.Join(logDir, "manual.log")

	// The child binds its own listener and writes the actual port + PID to
	// manual.state.json, avoiding any parent-side port pre-allocation TOCTOU race.
	childPid, err := spawnDetachedServer(execPath, port, targetDir, logPath)
	if err != nil {
		return fmt.Errorf("failed to start background manual process: %w", err)
	}

	actualPort := 0
	running := false
	for i := 0; i < 20; i++ {
		time.Sleep(200 * time.Millisecond)
		st, stErr := readManualState()
		if stErr != nil || st.PID != childPid || st.Port <= 0 {
			continue
		}
		actualPort = st.Port
		if isManualRunning(actualPort) {
			running = true
			break
		}
	}

	if !running {
		_ = stopProcessByPID(childPid)
		removeManualStateIfPID(childPid)
		failedPort := actualPort
		if failedPort <= 0 {
			failedPort = port
		}
		return fmt.Errorf("manual server started with PID %d but failed health check on http://127.0.0.1:%d", childPid, failedPort)
	}

	urlStr := fmt.Sprintf("http://127.0.0.1:%d", actualPort)
	printManualStarted(urlStr, actualPort, childPid, true, noOpen)
	if !noOpen {
		_ = openBrowser(urlStr)
	}
	return nil
}

var manualStopCmd = &cobra.Command{
	Use:   "stop",
	Short: "Stop the running background Loopie user manual server",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		st, err := readManualState()
		if err != nil {
			if os.IsNotExist(err) {
				return printManualNotRunning(0, 0, false)
			}
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to read manual state file: %v", err))
		}

		if st.PID <= 0 || !isLoopieManualProcess(st.PID, st.Port) {
			_ = os.Remove(getManualStatePath())
			return printManualNotRunning(st.PID, st.Port, true)
		}

		if err := stopProcessByPID(st.PID); err != nil {
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to stop manual server (PID %d): %v", st.PID, err))
		}

		for i := 0; i < 15; i++ {
			if st.Port <= 0 || !isManualRunning(st.Port) {
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
		_ = os.Remove(getManualStatePath())

		if output.IsJSONMode() {
			return output.PrintJSON(map[string]interface{}{
				"ok":      true,
				"stopped": true,
				"status":  "stopped",
				"pid":     st.PID,
				"port":    st.Port,
				"message": fmt.Sprintf("Stopped Loopie manual server (PID %d, port %d).", st.PID, st.Port),
			})
		}
		output.PrintTextLine("Stopped Loopie manual server (PID %d, port %d).", st.PID, st.Port)
		return nil
	},
}

func init() {
	manualCmd.Flags().IntVarP(&manualPort, "port", "p", 14188, "Port for the local manual server")
	manualCmd.Flags().BoolVar(&manualNoOpen, "no-open", false, "Do not automatically open the browser")
	manualCmd.Flags().BoolVarP(&manualDetach, "detach", "d", false, "Run manual server in background daemon mode")
	manualCmd.AddCommand(manualStopCmd)
	RootCmd.AddCommand(manualCmd)
}
