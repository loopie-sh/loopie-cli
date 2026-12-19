package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/dashboard"
)

func dashboardFixture(t *testing.T) (string,dashboard.Config){
	t.Helper();dir:=t.TempDir();cfg:=dashboard.DefaultConfig("app_test","Test shop",dashboard.Product{Type:"ecommerce",Carrier:"web"})
	if err:=config.SaveLocalConfig(&config.LocalConfig{AppID:cfg.AppID,AppName:cfg.AppName},dir);err!=nil{t.Fatal(err)}
	if err:=writeDashboardJSON(dashboardPath(dir,dashboardConfigName),cfg);err!=nil{t.Fatal(err)}
	return dir,cfg
}

func TestLocalDashboardRoutesIsolationAndNoNetwork(t *testing.T){
	dir,cfg:=dashboardFixture(t);mux:=http.NewServeMux();registerLocalDashboardRoutes(mux,func()string{return dir})
	for _,tc:=range []struct{path,status string}{{"/api/local-dashboard?app_id="+cfg.AppID,"needs_instrumentation"},{"/api/local-dashboard?app_id=app_unrelated","unlinked"}}{
		req:=httptest.NewRequest("GET",tc.path,nil);req.Host="127.0.0.1:14188";rec:=httptest.NewRecorder();mux.ServeHTTP(rec,req)
		var view localDashboardResponse;if err:=json.Unmarshal(rec.Body.Bytes(),&view);err!=nil{t.Fatal(err)}
		if view.Status!=tc.status||view.DataState!="not_loaded"||view.RealCount!=0{t.Fatalf("unexpected response: %+v",view)}
		if tc.status=="unlinked"&&view.Config!=nil{t.Fatal("unrelated App read current project's configuration")}
		if view.Prompts["adjust"]==""||view.Prompts["backend"]==""{t.Fatal("persistent prompts missing")}
	}
	req:=httptest.NewRequest("GET","/dashboard",nil);req.Host="127.0.0.1:14188";rec:=httptest.NewRecorder();mux.ServeHTTP(rec,req)
	if rec.Code!=200||!strings.Contains(rec.Body.String(),"adjustPrompt"){t.Fatal("production dashboard asset not served")}
	if _,err:=os.Stat(dashboardPath(dir,"dashboard-results.json"));!os.IsNotExist(err){t.Fatal("read-only view wrote query results")}
}

func TestDashboardApplyHistoryAndStaleRevision(t *testing.T){
	dir,cfg:=dashboardFixture(t)
	if err:=writeDashboardJSON(dashboardPath(dir,"dashboard-results.json"),dashboardSnapshot{Revision:cfg.Revision,DataState:"ready",RealCount:9});err!=nil{t.Fatal(err)}
	cfg.Product.Audience="Updated audience"
	pending,err:=proposeLocalDashboard(dir,cfg);if err!=nil||pending!=nil{t.Fatalf("metadata update unexpectedly blocked: %v",err)}
	current,err:=loadLocalDashboard(dir);if err!=nil||current.Revision!=2||current.Product.Audience!="Updated audience"{t.Fatalf("update not saved: %v",err)}
	if _,err=os.Stat(dashboardPath(dir,"dashboard-results.json"));!os.IsNotExist(err){t.Fatal("old computed values were not invalidated")}
	if _,err=os.Stat(dashboardPath(dir,"dashboard-history/1.json"));err!=nil{t.Fatal("previous definition lost")}
	if _,err=proposeLocalDashboard(dir,cfg);err==nil{t.Fatal("stale revision accepted")}
	current.AppID="another_app";if _,err=proposeLocalDashboard(dir,current);err==nil{t.Fatal("cross-App update accepted")}
}

func TestDashboardDestructiveChangeRequiresExactConfirmation(t *testing.T){
	dir,cfg:=dashboardFixture(t);before:=cfg.Instrumentation[0].EventName
	cfg.Instrumentation[0].EventName="another_success"
	for i:=range cfg.Metrics{if cfg.Metrics[i].EventName==before{cfg.Metrics[i].EventName="another_success"}}
	pending,err:=proposeLocalDashboard(dir,cfg);if err!=nil||pending==nil{t.Fatalf("missing confirmation request: %v",err)}
	current,_:=loadLocalDashboard(dir);if current.Instrumentation[0].EventName!=before{t.Fatal("destructive update applied before confirmation")}
	if err=confirmLocalDashboard(dir,pending.Digest,"yes");err==nil{t.Fatal("generic confirmation bypassed exact scope")}
	if err=confirmLocalDashboard(dir,"stale-digest",pending.ConfirmationText);err==nil{t.Fatal("stale digest accepted")}
	// A test client supplies a simulated human input; production agents must never perform this step.
	if err=confirmLocalDashboard(dir,pending.Digest,pending.ConfirmationText);err!=nil{t.Fatal(err)}
	if err=confirmLocalDashboard(dir,pending.Digest,pending.ConfirmationText);err==nil{t.Fatal("confirmation was replayable")}
	if _,err=os.Stat(dashboardPath(dir,"dashboard-deletion-approval.json"));err!=nil{t.Fatal("approval receipt missing")}
}

func TestDashboardOriginAndMutationMethods(t *testing.T){
	dir,cfg:=dashboardFixture(t);mux:=http.NewServeMux();registerLocalDashboardRoutes(mux,func()string{return dir})
	for _,tc:=range []struct{method,host,origin,content string;want int}{
		{"POST","127.0.0.1:14188","http://evil.invalid","application/json",403},
		{"POST","evil.invalid","","application/json",403},
		{"POST","127.0.0.1:14188","","text/plain",415},
		{"GET","127.0.0.1:14188","","",405},
	}{req:=httptest.NewRequest(tc.method,"/api/local-dashboard/confirm",strings.NewReader(`{"app_id":"`+cfg.AppID+`"}`));req.Host=tc.host;req.Header.Set("Origin",tc.origin);req.Header.Set("Content-Type",tc.content);rec:=httptest.NewRecorder();mux.ServeHTTP(rec,req);if rec.Code!=tc.want{t.Fatalf("%+v: got %d",tc,rec.Code)}}
}

func TestDashboardDoesNotRelabelOldCachedValues(t *testing.T){
	dir,cfg:=dashboardFixture(t)
	if err:=writeDashboardJSON(dashboardPath(dir,"dashboard-results.json"),dashboardSnapshot{Revision:cfg.Revision+1,DataState:"ready",RealCount:100,RefreshedAt:time.Now()});err!=nil{t.Fatal(err)}
	view:=localDashboardView(cfg.AppID,dir);if view.DataState!="not_loaded"||view.RealCount!=0{t.Fatal("cache from a different definition revision leaked")}
	if err:=os.WriteFile(filepath.Join(dir,".loopie","invalid.json"),[]byte(`{"version":1} {}`),0600);err!=nil{t.Fatal(err)}
	var value map[string]any;if readDashboardJSON(filepath.Join(dir,".loopie","invalid.json"),&value)==nil{t.Fatal("trailing JSON accepted")}
}

func TestDashboardEnvWhitelistAndConfirmCSRFToken(t *testing.T) {
	dir, cfg := dashboardFixture(t)
	before := cfg.Instrumentation[0].EventName
	cfg.Instrumentation[0].EventName = "another_success"
	for i := range cfg.Metrics {
		if cfg.Metrics[i].EventName == before {
			cfg.Metrics[i].EventName = "another_success"
		}
	}
	pending, err := proposeLocalDashboard(dir, cfg)
	if err != nil || pending == nil {
		t.Fatalf("expected pending confirmation, got err=%v", err)
	}

	mux := http.NewServeMux()
	registerLocalDashboardRoutes(mux, func() string { return dir })

	// 1. Env path traversal / non-whitelisted env rejected with 400
	for _, badEnv := range []string{"../evil", "development", "prod"} {
		reqGet := httptest.NewRequest("GET", "/api/local-dashboard?app_id="+cfg.AppID+"&env="+badEnv, nil)
		reqGet.Host = "127.0.0.1:14188"
		recGet := httptest.NewRecorder()
		mux.ServeHTTP(recGet, reqGet)
		if recGet.Code != 400 {
			t.Errorf("GET env=%q: expected 400, got %d", badEnv, recGet.Code)
		}

		reqPost := httptest.NewRequest("POST", "/api/local-dashboard/refresh", strings.NewReader(`{"app_id":"`+cfg.AppID+`","days":7,"env":"`+badEnv+`"}`))
		reqPost.Host = "127.0.0.1:14188"
		reqPost.Header.Set("Content-Type", "application/json")
		recPost := httptest.NewRecorder()
		mux.ServeHTTP(recPost, reqPost)
		if recPost.Code != 400 {
			t.Errorf("POST refresh env=%q: expected 400, got %d", badEnv, recPost.Code)
		}
	}

	// 2. Fetch('/dashboard') via Sec-Fetch-Dest: empty blocked (403)
	reqFetch := httptest.NewRequest("GET", "/dashboard?app_id="+cfg.AppID, nil)
	reqFetch.Host = "127.0.0.1:14188"
	reqFetch.Header.Set("Sec-Fetch-Dest", "empty")
	recFetch := httptest.NewRecorder()
	mux.ServeHTTP(recFetch, reqFetch)
	if recFetch.Code != 403 {
		t.Fatalf("expected 403 for non-document /dashboard fetch, got %d", recFetch.Code)
	}

	// 3. Normal document GET /dashboard renders one-time CSRF token
	reqDash := httptest.NewRequest("GET", "/dashboard?app_id="+cfg.AppID, nil)
	reqDash.Host = "127.0.0.1:14188"
	reqDash.Header.Set("Sec-Fetch-Dest", "document")
	recDash := httptest.NewRecorder()
	mux.ServeHTTP(recDash, reqDash)
	if recDash.Code != 200 {
		t.Fatalf("GET /dashboard expected 200, got %d", recDash.Code)
	}
	if recDash.Header().Get("Cross-Origin-Opener-Policy") != "same-origin" {
		t.Errorf("missing COOP same-origin header")
	}
	bodyStr := recDash.Body.String()
	marker := `<meta name="loopie-confirm-token" content="`
	idx := strings.Index(bodyStr, marker)
	if idx < 0 {
		t.Fatal("missing loopie-confirm-token meta tag in /dashboard HTML")
	}
	rest := bodyStr[idx+len(marker):]
	endIdx := strings.Index(rest, `"`)
	if endIdx <= 0 {
		t.Fatal("malformed loopie-confirm-token meta tag")
	}
	token := rest[:endIdx]

	confirmPayload, _ := json.Marshal(map[string]any{
		"app_id":       cfg.AppID,
		"digest":       pending.Digest,
		"confirmation": pending.ConfirmationText,
	})

	// 4. Confirm without CSRF token -> 403
	reqNoTok := httptest.NewRequest("POST", "/api/local-dashboard/confirm", strings.NewReader(string(confirmPayload)))
	reqNoTok.Host = "127.0.0.1:14188"
	reqNoTok.Header.Set("Content-Type", "application/json")
	recNoTok := httptest.NewRecorder()
	mux.ServeHTTP(recNoTok, reqNoTok)
	if recNoTok.Code != 403 {
		t.Fatalf("expected 403 without CSRF token, got %d", recNoTok.Code)
	}

	// 5. Confirm with valid CSRF token -> 200, and token is consumed (replay -> 403)
	reqConfirm := httptest.NewRequest("POST", "/api/local-dashboard/confirm", strings.NewReader(string(confirmPayload)))
	reqConfirm.Host = "127.0.0.1:14188"
	reqConfirm.Header.Set("Content-Type", "application/json")
	reqConfirm.Header.Set("X-Loopie-Confirm-Token", token)
	recConfirm := httptest.NewRecorder()
	mux.ServeHTTP(recConfirm, reqConfirm)
	if recConfirm.Code != 200 {
		t.Fatalf("expected 200 with valid CSRF token, got %d: %s", recConfirm.Code, recConfirm.Body.String())
	}

	reqReplay := httptest.NewRequest("POST", "/api/local-dashboard/confirm", strings.NewReader(string(confirmPayload)))
	reqReplay.Host = "127.0.0.1:14188"
	reqReplay.Header.Set("Content-Type", "application/json")
	reqReplay.Header.Set("X-Loopie-Confirm-Token", token)
	recReplay := httptest.NewRecorder()
	mux.ServeHTTP(recReplay, reqReplay)
	if recReplay.Code != 403 {
		t.Fatalf("expected 403 on CSRF token replay, got %d", recReplay.Code)
	}
}

func TestDashboardRefreshPreservesCachedSnapshotAndNoNilPanic(t *testing.T) {
	dir, cfg := dashboardFixture(t)

	// 1. Corrupted .loopie.json must NOT cause localDashboardViewEnv to panic (local == nil)
	_ = os.WriteFile(filepath.Join(dir, ".loopie.json"), []byte(`{corrupted`), 0644)
	viewNoLocal := localDashboardViewEnv(cfg.AppID, dir, "production")
	if viewNoLocal.AppID != cfg.AppID {
		t.Fatalf("expected graceful view even with corrupted .loopie.json, got %+v", viewNoLocal)
	}

	// Restore valid .loopie.json and write a cached valid snapshot
	_ = config.SaveLocalConfig(&config.LocalConfig{AppID: cfg.AppID, AppName: cfg.AppName, ApiURL: "http://127.0.0.1:1"}, dir)
	cached := dashboardSnapshot{
		Version:     2,
		Revision:    cfg.Revision,
		Environment: "production",
		DataState:   "ready",
		RealCount:   42,
		RefreshedAt: time.Now().UTC().Add(-time.Hour),
		Results:     []dashboard.MetricResult{{ID: cfg.Metrics[0].ID, Status: "ok"}},
	}
	if err := writeDashboardJSON(dashboardPath(dir, "dashboard-results-production.json"), cached); err != nil {
		t.Fatal(err)
	}

	// Clear env/secret so refresh fails cleanly (preserve prior valid cache + attach LastError)
	t.Setenv("LOOPIE_ACCESS_SECRET", "")
	t.Setenv("LOOPIE_MCP_TOKEN", "")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())

	if err := refreshLocalDashboardEnv(dir, 7, "production"); err != nil {
		t.Fatalf("refreshLocalDashboardEnv unexpected error: %v", err)
	}
	viewAfter := localDashboardViewEnv(cfg.AppID, dir, "production")
	if viewAfter.DataState != "ready" || viewAfter.RealCount != 42 || len(viewAfter.Results) != 1 {
		t.Fatalf("expected prior valid cache preserved on refresh error, got DataState=%q RealCount=%d Results=%d", viewAfter.DataState, viewAfter.RealCount, len(viewAfter.Results))
	}
	if viewAfter.LastError == "" || viewAfter.DataError == "" {
		t.Fatalf("expected LastError and DataError populated on failed refresh, got %+v", viewAfter.dashboardSnapshot)
	}

	// 3. saveDashboardView changing card periods must invalidate all 3 env result caches
	_ = writeDashboardJSON(dashboardPath(dir, "dashboard-results.json"), cached)
	_ = writeDashboardJSON(dashboardPath(dir, "dashboard-results-staging.json"), cached)
	newView := dashboard.DefaultView(cfg)
	newView.Cards[0].DisplayDays = 7
	if err := saveDashboardView(dir, newView); err != nil {
		t.Fatalf("saveDashboardView failed: %v", err)
	}
	for _, f := range []string{"dashboard-results.json", "dashboard-results-production.json", "dashboard-results-staging.json"} {
		if _, err := os.Stat(dashboardPath(dir, f)); !os.IsNotExist(err) {
			t.Errorf("expected %s to be invalidated when card period changes", f)
		}
	}
}
