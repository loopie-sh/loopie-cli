package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/dashboard"
)

func TestViewPersistsWithoutDeletingMetrics(t *testing.T) {
	dir, cfg := dashboardFixture(t)
	v := dashboard.DefaultView(cfg)
	v.Cards[0].Hidden = true
	v.Cards[0].Pinned = false
	if err := writeDashboardJSON(dashboardPath(dir, "dashboard-results.json"), dashboardSnapshot{Version: 2, Revision: cfg.Revision, DataState: "ready"}); err != nil {
		t.Fatal(err)
	}
	if err := saveDashboardView(dir, v); err != nil {
		t.Fatal(err)
	}
	got := localDashboardView(cfg.AppID, dir)
	if !got.View.Cards[0].Hidden || got.View.Cards[0].Pinned || len(got.Config.Metrics) != len(cfg.Metrics) || got.DataState != "ready" {
		t.Fatal("layout mutation changed definitions or discarded data")
	}
	v.Cards[0].DisplayDays = 7
	if err := saveDashboardView(dir, v); err != nil {
		t.Fatal(err)
	}
	if localDashboardView(cfg.AppID, dir).DataState != "not_loaded" {
		t.Fatal("changed period reused cached numbers")
	}
	mux := http.NewServeMux()
	registerLocalDashboardRoutes(mux, func() string { return dir })
	body, _ := json.Marshal(map[string]any{"app_id": "app_unrelated", "view": v})
	req := httptest.NewRequest("POST", "/api/local-dashboard/view", strings.NewReader(string(body)))
	req.Host = "127.0.0.1:14188"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 404 {
		t.Fatal("unrelated App changed layout")
	}
}

func TestCustomPageStaticIsolationAndRuntimeProxy(t *testing.T) {
	dir, cfg := dashboardFixture(t)
	root := dashboardPath(dir, "dashboard-pages/test")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("custom-page"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	runtime := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/asset.js" {
			t.Errorf("proxy path: %s", r.URL.Path)
		}
		w.Write([]byte("runtime-asset"))
	}))
	defer runtime.Close()
	pages := []dashboardPage{{ID: "test", Title: "Test", Entry: "index.html"}, {ID: "runtime", Title: "Runtime", URL: runtime.URL}}
	if err := writeDashboardJSON(dashboardPath(dir, "dashboard-pages.json"), pages); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerLocalDashboardRoutes(mux, func() string { return dir })
	for _, tc := range []struct {
		path, text string
		code       int
	}{{"/dashboard-pages/" + cfg.AppID + "/test/", "custom-page", 200}, {"/dashboard-pages/" + cfg.AppID + "/test/.env", "", 404}, {"/dashboard-pages/other/test/", "", 404}, {"/dashboard-pages/" + cfg.AppID + "/runtime/asset.js", "runtime-asset", 200}} {
		req := httptest.NewRequest("GET", tc.path, nil)
		req.Host = "127.0.0.1:14188"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.code || tc.text != "" && !strings.Contains(rec.Body.String(), tc.text) {
			t.Fatalf("%s: %d %s", tc.path, rec.Code, rec.Body.String())
		}
	}
	if validateDashboardPage(dashboardPage{ID: "x", Title: "X", URL: "http://example.com"}) == nil {
		t.Fatal("nonlocal runtime accepted")
	}
	if _, err := dashboardPageFile(dir, pages[0], "../dashboard.json"); err == nil {
		t.Fatal("parent traversal accepted")
	}
	// Windows may not grant symlink creation; always test it where supported.
	if err := os.Symlink(dashboardPath(dir, dashboardConfigName), filepath.Join(root, "escape.json")); err == nil {
		if _, err = dashboardPageFile(dir, pages[0], "escape.json"); err == nil {
			t.Fatal("symlink escaped page root")
		}
	}

	// Verify strict isolation CSP on static and proxied custom pages, and POST rejection on proxy
	for _, p := range []string{"/dashboard-pages/" + cfg.AppID + "/test/", "/dashboard-pages/" + cfg.AppID + "/runtime/asset.js"} {
		req := httptest.NewRequest("GET", p, nil)
		req.Host = "127.0.0.1:14188"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		csp := rec.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "frame-ancestors 'none'") || strings.Contains(csp, "/confirm") || !strings.Contains(csp, "/api/local-dashboard ") {
			t.Fatalf("%s returned unexpected CSP: %q", p, csp)
		}
	}
	reqPost := httptest.NewRequest("POST", "/dashboard-pages/"+cfg.AppID+"/runtime/asset.js", strings.NewReader("{}"))
	reqPost.Host = "127.0.0.1:14188"
	reqPost.Header.Set("Content-Type", "application/json")
	recPost := httptest.NewRecorder()
	mux.ServeHTTP(recPost, reqPost)
	if recPost.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST on runtime proxy, got %d", recPost.Code)
	}
}
