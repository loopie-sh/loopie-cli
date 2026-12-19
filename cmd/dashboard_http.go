package cmd

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/loopie/cli/pkg/api"
	"github.com/loopie/cli/pkg/auth"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/dashboard"
	"github.com/loopie/cli/pkg/dashboarddata"
)

type dashboardSnapshot struct {
	Version       int                      `json:"version,omitempty"`
	Revision      int                      `json:"revision"`
	Environment   string                   `json:"environment,omitempty"`
	Results       []dashboard.MetricResult `json:"results"`
	DataState     string                   `json:"data_state"`
	DataError     string                   `json:"data_error,omitempty"`
	LastError     string                   `json:"last_error,omitempty"`
	LastAttemptAt time.Time                `json:"last_attempt_at,omitempty"`
	RealCount     int                      `json:"real_count"`
	RefreshedAt   time.Time                `json:"refreshed_at"`
	RangeStart    time.Time                `json:"range_start"`
	RangeEnd      time.Time                `json:"range_end"`
}

type localDashboardResponse struct {
	Status          string                      `json:"status"`
	AppID           string                      `json:"app_id"`
	AppName         string                      `json:"app_name"`
	Environment     string                      `json:"environment"`
	ProjectPath     string                      `json:"project_path"`
	Workflow        *dashboard.Workflow         `json:"workflow,omitempty"`
	Config          *dashboard.Config           `json:"config,omitempty"`
	Prompts         map[string]string           `json:"prompts"`
	PendingChange   *pendingDashboardChange     `json:"pending_change,omitempty"`
	SDKCapabilities dashboard.CapabilityCatalog `json:"sdk_capabilities"`
	View            dashboard.View              `json:"view"`
	Pages           []dashboardPage             `json:"pages"`
	SemanticSummary *dashboardSemanticSummary   `json:"semantic_summary,omitempty"`
	dashboardSnapshot
}

func validateDashboardEnv(env string) (string, error) {
	if env == "" {
		return "production", nil
	}
	if env == "production" || env == "staging" {
		return env, nil
	}
	return "", fmt.Errorf("invalid env %q: only production and staging are allowed", env)
}

func localDashboardView(appID, activeDir string) localDashboardResponse {
	return localDashboardViewEnv(appID, activeDir, "production")
}

func localDashboardViewEnv(appID, activeDir, environment string) localDashboardResponse {
	validEnv, envErr := validateDashboardEnv(environment)
	if envErr != nil {
		return localDashboardResponse{Status: "invalid", AppID: appID, AppName: appID, Environment: environment, SDKCapabilities: dashboard.Capabilities(), dashboardSnapshot: dashboardSnapshot{Environment: environment, DataState: "error", DataError: envErr.Error(), Results: []dashboard.MetricResult{}}}
	}
	environment = validEnv
	dashboardMu.Lock()
	defer dashboardMu.Unlock()
	view := localDashboardResponse{Status: "unlinked", AppID: appID, AppName: appID, Environment: environment, SDKCapabilities: dashboard.Capabilities(), dashboardSnapshot: dashboardSnapshot{Environment: environment, DataState: "not_loaded", Results: []dashboard.MetricResult{}}}
	dir, err := resolveLocalDashboard(appID, activeDir)
	if err != nil {
		view.DataError = err.Error()
		view.Prompts = dashboardPrompts("Please run `loopie init` in the project directory first", appID, nil, 0)
		return view
	}
	view.ProjectPath = dir
	local, _ := config.GetLocalConfig(dir)
	if local != nil && local.AppName != "" {
		view.AppName = local.AppName
	}
	cfg, err := loadLocalDashboard(dir)
	if err != nil {
		if isDashboardNotFoundErr(err) {
			view.Status = "unconfigured"
		} else {
			view.Status = "invalid"
			view.DataError = err.Error()
		}
		view.Prompts = dashboardPrompts(dir, appID, nil, 0)
		return view
	}
	wf, werr := loadDashboardWorkflow(dir)
	if werr == nil {
		view.Workflow = &wf
		view.Status = string(wf.State)
	} else {
		derivedWf := dashboard.DetermineInitialWorkflow(cfg)
		view.Workflow = &derivedWf
		view.Status = string(derivedWf.State)
	}
	view.Config = &cfg
	view.View, err = loadDashboardView(dir, cfg)
	if err != nil {
		view.DataError = err.Error()
		view.View = dashboard.DefaultView(cfg)
	}
	view.Pages, _ = loadDashboardPages(dir)
	var snapshot dashboardSnapshot
	snapshotFile := "dashboard-results-" + environment + ".json"
	readErr := readDashboardJSON(dashboardPath(dir, snapshotFile), &snapshot)
	if readErr != nil && environment == "production" {
		readErr = readDashboardJSON(dashboardPath(dir, "dashboard-results.json"), &snapshot)
	}
	if readErr == nil && snapshot.Revision == cfg.Revision && snapshot.Version == 2 {
		view.dashboardSnapshot = snapshot
	}
	var pending pendingDashboardChange
	if readDashboardJSON(dashboardPath(dir, "dashboard-pending.json"), &pending) == nil {
		view.PendingChange = &pending
	}
	view.Prompts = dashboardPrompts(dir, appID, &cfg, view.RealCount)
	view.SemanticSummary = buildDashboardSemanticSummary(dir, appID)
	return view
}

var dashboardRefreshes sync.Map

func refreshLocalDashboard(dir string, days int) error {
	return refreshLocalDashboardEnv(dir, days, "production")
}

func refreshLocalDashboardEnv(dir string, days int, env string) error {
	if days != 7 && days != 30 && days != 90 {
		return fmt.Errorf("days must be 7, 30 or 90")
	}
	validEnv, envErr := validateDashboardEnv(env)
	if envErr != nil {
		return envErr
	}
	env = validEnv
	busyKey := fmt.Sprintf("%s:%s", dir, env)
	if _, busy := dashboardRefreshes.LoadOrStore(busyKey, true); busy {
		return fmt.Errorf("dashboard refresh is already in progress for this project; please try again shortly")
	}
	defer dashboardRefreshes.Delete(busyKey)
	cfg, err := loadLocalDashboard(dir)
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		return err
	}
	view, err := loadDashboardView(dir, cfg)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	today := now.In(loc)
	end := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	start := end.AddDate(0, 0, -days)
	snapshot := dashboardSnapshot{Version: 2, Revision: cfg.Revision, Environment: env, Results: []dashboard.MetricResult{}, DataState: "error", RefreshedAt: now, RangeStart: start, RangeEnd: end}
	local, err := config.GetLocalConfig(dir)
	if err != nil || local == nil {
		if err == nil {
			err = fmt.Errorf("missing or invalid .loopie.json in %s", dir)
		}
		return err
	}
	resolution := auth.ResolveSecret("", dir)
	if !resolution.IsPresent || resolution.Secret == "" {
		err = fmt.Errorf("sign in to Loopie to load real data; your existing dashboard configuration has been preserved")
	} else {
		client := api.NewClient(local.ApiURL, resolution.Secret)
		client.AllowInsecureHTTP = allowInsecureHTTPFlag
		var dataset dashboard.Dataset
		// Lookback improves cohort attribution; the UI explicitly calls these first-observed cohorts.
		dataset, err = dashboarddata.FetchEnvironment(client, cfg.AppID, env, dashboard.RequiredStart(cfg, view, start, end), now)
		if err == nil {
			snapshot.Results, err = dashboard.EvaluateTimeline(cfg, view, dataset, start, end, now)
			if err == nil {
				snapshot.DataState = "ready"
				snapshot.RealCount = len(dataset.Events)
				snapshot.DataError = ""
				snapshot.LastError = ""
			}
		}
	}
	dashboardMu.Lock()
	defer dashboardMu.Unlock()
	current, readErr := loadLocalDashboard(dir)
	if readErr != nil {
		return readErr
	}
	if current.Revision != cfg.Revision {
		return fmt.Errorf("metric definitions changed during refresh; please refresh again")
	}
	currentView, viewErr := loadDashboardView(dir, current)
	if viewErr != nil {
		return viewErr
	}
	if !dashboard.SamePeriods(view, currentView) {
		return fmt.Errorf("metric card period changed during refresh; please refresh again")
	}
	if err != nil {
		var prev dashboardSnapshot
		prevErr := readDashboardJSON(dashboardPath(dir, fmt.Sprintf("dashboard-results-%s.json", env)), &prev)
		if prevErr != nil && env == "production" {
			prevErr = readDashboardJSON(dashboardPath(dir, "dashboard-results.json"), &prev)
		}
		if prevErr == nil && prev.Version == 2 && prev.Revision == cfg.Revision && prev.DataState == "ready" && len(prev.Results) > 0 {
			snapshot = prev
			snapshot.LastAttemptAt = now
			snapshot.LastError = err.Error()
			snapshot.DataError = err.Error()
		} else {
			snapshot.DataError = err.Error()
			snapshot.LastError = err.Error()
			snapshot.LastAttemptAt = now
			snapshot.RealCount = 0
			snapshot.Results = []dashboard.MetricResult{}
		}
	}
	if env == "production" {
		_ = writeDashboardJSON(dashboardPath(dir, "dashboard-results.json"), snapshot)
	}
	return writeDashboardJSON(dashboardPath(dir, fmt.Sprintf("dashboard-results-%s.json", env)), snapshot)
}

// Mutating local endpoints require JSON and same-origin requests. They accept an
// App ID, never an arbitrary path supplied by a web page.
func allowDashboardRequest(w http.ResponseWriter, r *http.Request) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		http.Error(w, "loopback only", http.StatusForbidden)
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Host != r.Host || parsed.Scheme != "http" {
			http.Error(w, "same origin required", http.StatusForbidden)
			return false
		}
	}
	if r.Method == http.MethodPost && !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		http.Error(w, "JSON required", http.StatusUnsupportedMediaType)
		return false
	}
	return true
}

type confirmTokenStore struct {
	mu     sync.Mutex
	order  []string
	tokens map[string]struct{}
}

func newConfirmTokenStore() *confirmTokenStore {
	return &confirmTokenStore{
		tokens: make(map[string]struct{}),
	}
}

func (s *confirmTokenStore) issue() string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	tok := hex.EncodeToString(buf)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.order) >= 32 {
		evict := s.order[0]
		s.order = s.order[1:]
		delete(s.tokens, evict)
	}
	s.order = append(s.order, tok)
	s.tokens[tok] = struct{}{}
	return tok
}

func (s *confirmTokenStore) valid(tok string) bool {
	if tok == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for existing := range s.tokens {
		if subtle.ConstantTimeCompare([]byte(existing), []byte(tok)) == 1 {
			return true
		}
	}
	return false
}

func (s *confirmTokenStore) consume(tok string) bool {
	if tok == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for existing := range s.tokens {
		if subtle.ConstantTimeCompare([]byte(existing), []byte(tok)) == 1 {
			delete(s.tokens, existing)
			return true
		}
	}
	return false
}

func injectConfirmTokenMeta(html []byte, token string) []byte {
	if token == "" {
		return html
	}
	meta := []byte(fmt.Sprintf(`<meta name="loopie-confirm-token" content="%s">`, token))
	if idx := bytes.Index(bytes.ToLower(html), []byte("</head>")); idx >= 0 {
		out := make([]byte, 0, len(html)+len(meta)+1)
		out = append(out, html[:idx]...)
		out = append(out, meta...)
		out = append(out, '\n')
		out = append(out, html[idx:]...)
		return out
	}
	return append(meta, html...)
}

func registerLocalDashboardRoutes(mux *http.ServeMux, activeDir func() string) {
	registerDashboardPresentationRoutes(mux, activeDir)
	confirmTokens := newConfirmTokenStore()
	mux.HandleFunc("/dashboard", func(w http.ResponseWriter, r *http.Request) {
		if !allowDashboardRequest(w, r) {
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "GET required", 405)
			return
		}
		if secDest := r.Header.Get("Sec-Fetch-Dest"); secDest != "" && secDest != "document" {
			http.Error(w, "document navigation required", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		data, err := getDashboardAsset(activeDir(), "dashboard.html")
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		data = injectConfirmTokenMeta(data, confirmTokens.issue())
		_, _ = w.Write(data)
	})
	mux.HandleFunc("/api/local-dashboard", func(w http.ResponseWriter, r *http.Request) {
		if !allowDashboardRequest(w, r) {
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "GET required", 405)
			return
		}
		env, err := validateDashboardEnv(r.URL.Query().Get("env"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(localDashboardViewEnv(r.URL.Query().Get("app_id"), activeDir(), env))
	})
	for _, action := range []string{"refresh", "confirm"} {
		action := action
		mux.HandleFunc("/api/local-dashboard/"+action, func(w http.ResponseWriter, r *http.Request) {
			if !allowDashboardRequest(w, r) {
				return
			}
			if r.Method != http.MethodPost {
				http.Error(w, "POST required", 405)
				return
			}
			var req struct {
				AppID        string `json:"app_id"`
				Days         int    `json:"days"`
				Env          string `json:"env"`
				Digest       string `json:"digest"`
				Confirmation string `json:"confirmation"`
				ConfirmToken string `json:"confirm_token,omitempty"`
			}
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&req); err != nil {
				http.Error(w, "invalid request", 400)
				return
			}
			if action == "confirm" {
				tok := r.Header.Get("X-Loopie-Confirm-Token")
				if tok == "" {
					tok = req.ConfirmToken
				}
				if !confirmTokens.valid(tok) {
					http.Error(w, "missing or invalid confirmation token", http.StatusForbidden)
					return
				}
				dir, err := resolveLocalDashboard(req.AppID, activeDir())
				if err != nil {
					http.Error(w, err.Error(), 404)
					return
				}
				if err := confirmLocalDashboard(dir, req.Digest, req.Confirmation); err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
				confirmTokens.consume(tok)
				if nextTok := confirmTokens.issue(); nextTok != "" {
					w.Header().Set("X-Loopie-Confirm-Token", nextTok)
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				_ = json.NewEncoder(w).Encode(localDashboardViewEnv(req.AppID, activeDir(), "production"))
				return
			}
			validEnv, envErr := validateDashboardEnv(req.Env)
			if envErr != nil {
				http.Error(w, envErr.Error(), http.StatusBadRequest)
				return
			}
			req.Env = validEnv
			dir, err := resolveLocalDashboard(req.AppID, activeDir())
			if err != nil {
				http.Error(w, err.Error(), 404)
				return
			}
			if err = refreshLocalDashboardEnv(dir, req.Days, req.Env); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(localDashboardViewEnv(req.AppID, activeDir(), req.Env))
		})
	}
}
