package cmd

import (
	"encoding/json"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/loopie/cli/pkg/dashboard"
	"github.com/loopie/cli/pkg/output"
	"github.com/spf13/cobra"
)

type dashboardPage struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Entry string `json:"entry,omitempty"`
	URL   string `json:"url,omitempty"`
}

var dashboardPageID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

func loadDashboardView(dir string, cfg dashboard.Config) (dashboard.View, error) {
	var view dashboard.View
	err := readDashboardJSON(dashboardPath(dir, "dashboard-view.json"), &view)
	if isDashboardNotFoundErr(err) {
		return dashboard.DefaultView(cfg), nil
	}
	if err != nil {
		return view, err
	}
	if view.Version != 1 {
		return view, fmt.Errorf("unsupported dashboard view version")
	}
	view = dashboard.ReconcileView(view, cfg)
	return view, dashboard.ValidateView(view, cfg)
}

func saveDashboardView(dir string, view dashboard.View) error {
	dashboardMu.Lock()
	defer dashboardMu.Unlock()
	cfg, err := loadLocalDashboard(dir)
	if err != nil {
		return err
	}
	if err = dashboard.ValidateView(view, cfg); err != nil {
		return err
	}
	old, err := loadDashboardView(dir, cfg)
	if err != nil {
		return err
	}
	// Layout changes preserve cached data; changes to a card period invalidate it.
	if err = writeDashboardJSON(dashboardPath(dir, "dashboard-view.json"), view); err != nil {
		return err
	}
	if !dashboard.SamePeriods(old, view) {
		removeDashboardResultCaches(dir, false)
	}
	return nil
}

func loadDashboardPages(dir string) ([]dashboardPage, error) {
	pages := []dashboardPage{}
	err := readDashboardJSON(dashboardPath(dir, "dashboard-pages.json"), &pages)
	if isDashboardNotFoundErr(err) {
		err = nil
	}
	return pages, err
}

func validateDashboardPage(page dashboardPage) error {
	if !dashboardPageID.MatchString(page.ID) || strings.TrimSpace(page.Title) == "" {
		return fmt.Errorf("page requires a safe ID and title")
	}
	if page.URL != "" {
		upstream, err := url.Parse(page.URL)
		if err != nil || upstream.Scheme != "http" || upstream.User != nil || upstream.RawQuery != "" || upstream.Fragment != "" {
			return fmt.Errorf("runtime URL must be a local HTTP URL without credentials, query or fragment")
		}
		host := upstream.Hostname()
		ip := net.ParseIP(host)
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return fmt.Errorf("runtime service must listen on loopback")
		}
		return nil
	}
	if page.Entry == "" || filepath.IsAbs(page.Entry) {
		return fmt.Errorf("static page requires a relative entry file")
	}
	return nil
}

// Resolve symlinks/junctions before opening a file, never serve project/config roots.
func dashboardPageFile(dir string, page dashboardPage, relative string) (string, error) {
	if !dashboardPageID.MatchString(page.ID) {
		return "", fmt.Errorf("invalid page ID")
	}
	root := dashboardPath(dir, "dashboard-pages")
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	projectRoot, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	relProject, err := filepath.Rel(projectRoot, root)
	if err != nil || relProject != filepath.Join(".loopie", "dashboard-pages") {
		return "", fmt.Errorf("dashboard-pages must be a real directory inside the project")
	}
	pageRoot, err := filepath.EvalSymlinks(filepath.Join(root, page.ID))
	if err != nil {
		return "", err
	}
	relRoot, err := filepath.Rel(root, pageRoot)
	if err != nil || relRoot != page.ID {
		return "", fmt.Errorf("page directory must remain inside dashboard-pages")
	}
	for _, part := range strings.FieldsFunc(relative, func(r rune) bool { return r == '/' || r == '\\' }) {
		if strings.HasPrefix(part, ".") {
			return "", fmt.Errorf("hidden files and parent paths are not served")
		}
	}
	if filepath.IsAbs(relative) || strings.Contains(relative, ":") {
		return "", fmt.Errorf("relative asset path required")
	}
	path, err := filepath.EvalSymlinks(filepath.Join(pageRoot, filepath.FromSlash(relative)))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(pageRoot, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("asset outside registered page")
	}
	return path, nil
}

func dashboardPageCSP(r *http.Request) string {
	origin := "http://" + r.Host
	return fmt.Sprintf(
		"default-src 'self' 'unsafe-inline' 'unsafe-eval' data: blob:; connect-src %s/api/local-dashboard %s/api/local-dashboard/refresh %s/dashboard-pages/; frame-ancestors 'none'; base-uri 'none'; form-action 'none'",
		origin, origin, origin,
	)
}

func serveDashboardPageProxy(w http.ResponseWriter, r *http.Request, page dashboardPage, parts []string) {
	isolatedCSP := dashboardPageCSP(r)
	upstream, _ := url.Parse(page.URL)
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	proxy.Transport = &http.Transport{Proxy: nil}
	proxy.ModifyResponse = func(resp *http.Response) error {
		resp.Header.Del("Service-Worker-Allowed")
		resp.Header.Set("Content-Security-Policy", isolatedCSP)
		resp.Header.Set("X-Frame-Options", "DENY")
		resp.Header.Set("X-Content-Type-Options", "nosniff")
		return nil
	}
	r.URL.Path = "/" + parts[2]
	r.URL.RawPath = ""
	r.Host = upstream.Host
	proxy.ServeHTTP(w, r)
}

func serveDashboardPageStatic(w http.ResponseWriter, r *http.Request, dir string, page dashboardPage, parts []string) {
	asset := parts[2]
	if asset == "" {
		asset = page.Entry
	}
	path, err := dashboardPageFile(dir, page, asset)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Security-Policy", dashboardPageCSP(r))
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func registerDashboardPresentationRoutes(mux *http.ServeMux, activeDir func() string) {
	mux.HandleFunc("/dashboard-assets/", guardDashboardRoute([]string{http.MethodGet}, func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/dashboard-assets/")
		switch name {
		case "dashboard.js", "dashboard.css", "vendor/echarts.min.js":
		default:
			http.NotFound(w, r)
			return
		}
		data, err := getDashboardAsset(activeDir(), name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime.TypeByExtension(filepath.Ext(name)))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(data)
	}))
	mux.HandleFunc("/api/local-dashboard/view", guardDashboardRoute([]string{http.MethodPost}, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			AppID string         `json:"app_id"`
			View  dashboard.View `json:"view"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			http.Error(w, "invalid view", 400)
			return
		}
		dir, err := resolveLocalDashboard(req.AppID, activeDir())
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		if err = saveDashboardView(dir, req.View); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(localDashboardView(req.AppID, activeDir()))
	}))
	mux.HandleFunc("/dashboard-pages/", guardDashboardRoute(nil, func(w http.ResponseWriter, r *http.Request) {
		parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/dashboard-pages/"), "/", 3)
		if len(parts) != 3 {
			http.NotFound(w, r)
			return
		}
		dir, err := resolveLocalDashboard(parts[0], activeDir())
		if err != nil {
			http.NotFound(w, r)
			return
		}
		pages, err := loadDashboardPages(dir)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		for _, page := range pages {
			if page.ID != parts[1] {
				continue
			}
			if err = validateDashboardPage(page); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "GET required", 405)
				return
			}
			if page.URL != "" {
				serveDashboardPageProxy(w, r, page, parts)
				return
			}
			serveDashboardPageStatic(w, r, dir, page, parts)
			return
		}
		http.NotFound(w, r)
	}))
}

func addDashboardPresentationCommands(localCmd *cobra.Command, resolve func() (string, error)) {
	localCmd.AddCommand(&cobra.Command{Use: "context", Short: "Read product, metric, cached data and page context for an Agent", RunE: func(cmd *cobra.Command, args []string) error {
		dir, cfg, err := loadDashboardCommandTarget(resolve)
		if err != nil {
			return err
		}
		return output.PrintJSON(localDashboardView(cfg.AppID, dir))
	}})
	var viewFile string
	viewCmd := &cobra.Command{Use: "view", Short: "Apply card layout and chart selection without modifying metric definitions", RunE: func(cmd *cobra.Command, args []string) error {
		dir, cfg, err := loadDashboardCommandTarget(resolve)
		if err != nil {
			return err
		}
		if viewFile != "" {
			var view dashboard.View
			if err = readDashboardJSON(viewFile, &view); err != nil {
				return err
			}
			if err = saveDashboardView(dir, view); err != nil {
				return err
			}
		}
		view, err := loadDashboardView(dir, cfg)
		if err != nil {
			return err
		}
		return output.PrintJSON(view)
	}}
	viewCmd.Flags().StringVar(&viewFile, "file", "", "Optional view JSON to validate and apply")
	localCmd.AddCommand(viewCmd)
	var page dashboardPage
	pageCmd := &cobra.Command{Use: "page", Short: "List or register an Agent-generated local page", RunE: func(cmd *cobra.Command, args []string) error {
		dir, cfg, err := loadDashboardCommandTarget(resolve)
		if err != nil {
			return err
		}
		dashboardMu.Lock()
		defer dashboardMu.Unlock()
		pages, err := loadDashboardPages(dir)
		if err != nil {
			return err
		}
		if page.ID != "" {
			if page.Entry == "" && page.URL == "" {
				page.Entry = "index.html"
			}
			if err = validateDashboardPage(page); err != nil {
				return err
			}
			if page.URL == "" {
				if _, err = dashboardPageFile(dir, page, page.Entry); err != nil {
					return err
				}
			}
			found := false
			for i := range pages {
				if pages[i].ID == page.ID {
					pages[i] = page
					found = true
				}
			}
			if !found {
				pages = append(pages, page)
			}
			if err = writeDashboardJSON(dashboardPath(dir, "dashboard-pages.json"), pages); err != nil {
				return err
			}
		}
		base := localManualBaseURL()
		return output.PrintJSON(map[string]any{"pages": pages, "page_root": dashboardPath(dir, "dashboard-pages"), "base_url": base + "/dashboard-pages/" + url.PathEscape(cfg.AppID) + "/", "template_url": base + "/dashboard?app_id=" + url.QueryEscape(cfg.AppID)})
	}}
	pageCmd.Flags().StringVar(&page.ID, "id", "", "Page ID (letters, numbers, hyphens or underscores)")
	pageCmd.Flags().StringVar(&page.Title, "title", "", "Page title")
	pageCmd.Flags().StringVar(&page.Entry, "entry", "", "Relative entry under .loopie/dashboard-pages/<id>/")
	pageCmd.Flags().StringVar(&page.URL, "url", "", "Optional local HTTP runtime URL, proxied on the same origin")
	localCmd.AddCommand(pageCmd)
}
