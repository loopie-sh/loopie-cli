package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/query"
)

func TestNewClientDefaultTimeout(t *testing.T) {
	client := NewClient("", "")
	if client.HTTPClient.Timeout != 10*time.Second {
		t.Fatalf("Expected default timeout 10s, got %v", client.HTTPClient.Timeout)
	}
}

func TestNetworkErrorConstruction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// simulate timeout or close immediately
		hj, ok := w.(http.Hijacker)
		if ok {
			conn, _, _ := hj.Hijack()
			_ = conn.Close()
		}
	}))
	server.Close() // immediately closed to force dial error

	client := NewClient(server.URL, "")
	_, err := client.Request("GET", "/api/test", nil)
	if err == nil {
		t.Fatal("Expected error connecting to closed server, got nil")
	}

	appErr, ok := err.(*exitcode.AppError)
	if !ok {
		t.Fatalf("Expected *exitcode.AppError, got %T (%v)", err, err)
	}

	if appErr.Source != "cli" {
		t.Errorf("Expected Source 'cli', got '%s'", appErr.Source)
	}
	if appErr.Code != "NETWORK_ERROR" {
		t.Errorf("Expected Code 'NETWORK_ERROR', got '%s'", appErr.Code)
	}
	if appErr.ExitCode != exitcode.ExitNetworkError {
		t.Errorf("Expected ExitCode %d, got %d", exitcode.ExitNetworkError, appErr.ExitCode)
	}
	if appErr.Remedy == "" {
		t.Error("Expected non-empty Remedy")
	}
}

func TestStartEmailWithRetryFastNetworkFailure(t *testing.T) {
	// Point to unrouteable port to trigger network error
	client := NewClient("http://127.0.0.1:59999", "")
	client.HTTPClient.Timeout = 100 * time.Millisecond

	start := time.Now()
	_, err := client.StartEmailWithRetry(map[string]interface{}{"email": "test@example.com"}, 3, 200)
	duration := time.Since(start)

	if err == nil {
		t.Fatal("Expected error, got nil")
	}

	appErr, ok := err.(*exitcode.AppError)
	if !ok {
		t.Fatalf("Expected *exitcode.AppError, got %T", err)
	}
	if appErr.ExitCode != exitcode.ExitNetworkError {
		t.Fatalf("Expected ExitNetworkError, got %d", appErr.ExitCode)
	}

	// If it retried 3 times with exponential backoff (200 + 400 + 800 ms), it would take > 1.4s
	// Fast exit must return immediately on first failure (< 500ms)
	if duration > 1000*time.Millisecond {
		t.Errorf("Expected fast exit without retries, but took %v", duration)
	}
}

func TestTestConnectivityTimeoutOverride(t *testing.T) {
	// Handler that hangs for 2 seconds
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewClient(server.URL, "")
	client.HTTPClient.Timeout = 50 * time.Millisecond

	_, err := client.TestConnectivity()
	if err == nil {
		t.Fatal("Expected connectivity timeout error, got nil")
	}

	var appErr *exitcode.AppError
	if errors.As(err, &appErr) {
		if appErr.ExitCode != exitcode.ExitNetworkError {
			t.Errorf("Expected ExitNetworkError, got %d", appErr.ExitCode)
		}
	}
}

func TestGetAppMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/mcp/apps/test_app_id/metadata" {
			t.Errorf("Unexpected path: %s", r.URL.Path)
		}
		if r.Method != "GET" {
			t.Errorf("Unexpected method: %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"metrics": [{"key": "pageviews"}], "dimensions": [{"key": "country"}]}`))
	}))
	defer server.Close()

	client := NewClient(server.URL, "test_secret")
	res, err := client.GetAppMetadata("test_app_id")
	if err != nil {
		t.Fatalf("GetAppMetadata failed: %v", err)
	}
	if metrics, ok := res["metrics"].([]interface{}); !ok || len(metrics) != 1 {
		t.Errorf("Expected 1 metric in response, got %v", res)
	}
}

func TestValidateBaseURL(t *testing.T) {
	t.Setenv("LOOPIE_ALLOW_INSECURE_HTTP", "")

	// Allowed by default: https and loopback http
	allowed := []string{
		"https://api.loopie.one",
		"http://127.0.0.1:8080",
		"http://localhost:3000",
		"http://[::1]:9000",
		"http://127.0.0.2:8000",
	}
	for _, u := range allowed {
		if err := ValidateBaseURL(u, false); err != nil {
			t.Errorf("Expected %q to be allowed, got: %v", u, err)
		}
	}

	// Rejected by default: remote plaintext http, invalid scheme, empty/malformed
	rejected := []string{
		"http://api.example.com",
		"http://192.0.2.10:8080",
		"ftp://example.com",
		"file:///etc/passwd",
		"",
		"not-a-url",
		"https:///missing-host",
	}
	for _, u := range rejected {
		err := ValidateBaseURL(u, false)
		if err == nil {
			t.Errorf("Expected %q to be rejected, got nil", u)
			continue
		}
		var appErr *exitcode.AppError
		if !errors.As(err, &appErr) || appErr.ExitCode != exitcode.ExitInvalidArgs {
			t.Errorf("Expected ExitInvalidArgs for %q, got %v", u, err)
		}
	}

	// Allowed when explicit opt-in flag or env var is set
	if err := ValidateBaseURL("http://api.example.com", true); err != nil {
		t.Errorf("Expected allowInsecureHTTP=true to permit remote http, got: %v", err)
	}
	t.Setenv("LOOPIE_ALLOW_INSECURE_HTTP", "1")
	if err := ValidateBaseURL("http://api.example.com", false); err != nil {
		t.Errorf("Expected LOOPIE_ALLOW_INSECURE_HTTP=1 to permit remote http, got: %v", err)
	}
	// Non-http schemes must still be rejected even with opt-in
	if err := ValidateBaseURL("ftp://example.com", true); err == nil {
		t.Errorf("Expected non-http scheme ftp:// to remain rejected even with allowInsecureHTTP=true")
	}

	// APIClient.Request must fail fast before network dial for plaintext remote HTTP
	t.Setenv("LOOPIE_ALLOW_INSECURE_HTTP", "")
	client := NewClient("http://api.example.com", "secret_token")
	_, err := client.Request("GET", "/api/me", nil)
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) || appErr.ExitCode != exitcode.ExitInvalidArgs {
		t.Fatalf("Expected Request to reject plaintext HTTP with ExitInvalidArgs, got: %v", err)
	}
}

func TestParseJSONRejectsNonJSONAndEmpty(t *testing.T) {
	client := NewClient("https://api.loopie.one", "")

	badBodies := [][]byte{
		[]byte(""),
		[]byte("   \n\t "),
		[]byte("<html><body>502 Bad Gateway</body></html>"),
		[]byte("OK"),
		[]byte("null"),
		[]byte("12345"),
		[]byte(`{"truncated": `),
	}
	for _, body := range badBodies {
		res, err := client.parseJSON(body)
		if err == nil {
			t.Errorf("Expected parseJSON(%q) to return error, got result: %+v", string(body), res)
		}
	}

	obj, err := client.parseJSON([]byte(`{"app_id":"app_1"}`))
	if err != nil || obj["ok"] != true || obj["app_id"] != "app_1" {
		t.Fatalf("Unexpected object parse result: %+v, err=%v", obj, err)
	}

	arr, err := client.parseJSON([]byte(`[{"id":1}]`))
	if err != nil || arr["ok"] != true {
		t.Fatalf("Unexpected array parse result: %+v, err=%v", arr, err)
	}
	if list, ok := arr["data"].([]interface{}); !ok || len(list) != 1 {
		t.Fatalf("Expected data array of length 1, got %+v", arr)
	}

	falseOK, err := client.parseJSON([]byte(`{"ok":false,"message":"denied"}`))
	if err != nil || falseOK["ok"] != false {
		t.Fatalf("Expected explicit ok:false to be preserved, got %+v, err=%v", falseOK, err)
	}
}

func TestQueryAnalyticsTyped_OperatorsGrainAndCategorical(t *testing.T) {
	var reqCount atomic.Int32
	var capturedBody map[string]interface{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &capturedBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"panels": [{
				"panel_id": "panel_pageviews_1",
				"title": "Pageviews (PV)",
				"metric": "pageviews",
				"time_grain": "none",
				"rows": [
					{"dimension": "US", "value": 500},
					{"dimension": "CN", "value": 300},
					{"dimension": "JP", "value": 100}
				]
			}]
		}`))
	}))
	defer server.Close()

	client := NewClient(server.URL, "secret")

	// 1. Unsupported grain must fail before any HTTP request
	_, err := client.QueryAnalyticsTyped("app_1", &query.QueryDefinition{
		Measures:  []string{"pv"},
		TimeGrain: query.Grain1Week,
	})
	if err == nil || reqCount.Load() != 0 {
		t.Fatalf("Expected 1w grain to fail before HTTP request; err=%v, reqCount=%d", err, reqCount.Load())
	}

	// 2. Unsupported filter operator (OpIsNull) must fail before any HTTP request
	_, err = client.QueryAnalyticsTyped("app_1", &query.QueryDefinition{
		Measures:  []string{"pv"},
		TimeGrain: query.Grain1Day,
		Filters: []query.FilterRule{
			{Field: "country", Operator: query.OpIsNull, Value: ""},
		},
	})
	if err == nil || reqCount.Load() != 0 {
		t.Fatalf("Expected OpIsNull to fail before HTTP request; err=%v, reqCount=%d", err, reqCount.Load())
	}

	// 3. All supported operators must pass through faithfully, and group-by disables time-series shift
	resp, err := client.QueryAnalyticsTyped("app_1", &query.QueryDefinition{
		Env:        "production",
		Measures:   []string{"pv"},
		Dimensions: []string{"country"},
		TimeGrain:  query.GrainNone,
		Filters: []query.FilterRule{
			{Field: "a", Operator: query.OpEquals, Value: "x"},
			{Field: "b", Operator: query.OpEquals, Value: "x,y"},
			{Field: "c", Operator: query.OpNotEquals, Value: "z"},
			{Field: "d", Operator: query.OpGreaterThan, Value: 10},
			{Field: "e", Operator: query.OpGreaterThanOrEq, Value: 20},
			{Field: "f", Operator: query.OpLessThan, Value: 30},
			{Field: "g", Operator: query.OpLessThanOrEq, Value: 40},
			{Field: "h", Operator: query.OpIn, Value: []string{"1", "2"}},
			{Field: "i", Operator: query.OpNotIn, Value: []string{"3", "4"}},
			{Field: "j", Operator: query.OpContains, Value: "foo,bar"},
		},
	})
	if err != nil {
		t.Fatalf("Expected valid query to succeed, got: %v", err)
	}
	if reqCount.Load() != 1 {
		t.Fatalf("Expected 1 HTTP request, got %d", reqCount.Load())
	}

	panels, _ := capturedBody["panels"].([]interface{})
	panel0 := panels[0].(map[string]interface{})
	filters := panel0["filters"].([]interface{})
	expectedOps := []string{"eq", "in", "neq", "gt", "gte", "lt", "lte", "in", "not_in", "contains"}
	if len(filters) != len(expectedOps) {
		t.Fatalf("Expected %d filters, got %d", len(expectedOps), len(filters))
	}
	for idx, expOp := range expectedOps {
		f := filters[idx].(map[string]interface{})
		if f["op"] != expOp {
			t.Errorf("Filter %d (%v): expected op %q, got %v", idx, f["field"], expOp, f["op"])
		}
	}
	// OpContains with comma must keep string value, not split into slice
	if filters[9].(map[string]interface{})["value"] != "foo,bar" {
		t.Errorf("Expected OpContains value 'foo,bar' intact, got %v", filters[9].(map[string]interface{})["value"])
	}

	if len(resp.Panels) != 1 || resp.Panels[0].Insights == nil {
		t.Fatalf("Expected 1 panel with insights")
	}
	ins := resp.Panels[0].Insights
	if ins.TrendDirection != "categorical" || ins.DeltaPct != 0 {
		t.Errorf("Expected categorical insights with DeltaPct=0, got trend=%s delta=%v", ins.TrendDirection, ins.DeltaPct)
	}
}

func TestTestConnectivityDoesNotLeakBearerToken(t *testing.T) {
	var authHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "sk_super_secret_should_not_leak")
	if _, err := client.TestConnectivity(); err != nil {
		t.Fatalf("TestConnectivity failed: %v", err)
	}
	if authHeader != "" {
		t.Fatalf("TestConnectivity leaked Authorization header: %q", authHeader)
	}
}

func TestSummaryTypedBounceRatePctNoDoubleMultiply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/ai/apps/app_pct/summary" {
			_, _ = w.Write([]byte(`{"summary":{"pv":100,"uv":50,"bounce_rate_pct":0.5}}`))
			return
		}
		_, _ = w.Write([]byte(`{"summary":{"pv":100,"uv":50,"bounce_rate":0.42}}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "secret")
	resPct, err := client.SummaryTypedWithRange("app_pct", "7d", "production", "UTC", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resPct.BounceRatePct != 0.5 {
		t.Fatalf("expected bounce_rate_pct=0.5 to remain 0.5, got %v", resPct.BounceRatePct)
	}

	resRatio, err := client.SummaryTypedWithRange("app_ratio", "7d", "production", "UTC", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resRatio.BounceRatePct != 42.0 {
		t.Fatalf("expected bounce_rate=0.42 to convert to 42.0, got %v", resRatio.BounceRatePct)
	}
}

func TestQueryAnalyticsTypedSendsIANATimezoneAndRangeBounds(t *testing.T) {
	var body map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"panels":[]}`))
	}))
	defer srv.Close()

	dr, _ := query.ParseDateRange("7d", time.UTC)
	client := NewClient(srv.URL, "secret")
	_, err := client.QueryAnalyticsTyped("app_tz", &query.QueryDefinition{
		Env:       "production",
		Measures:  []string{"pv"},
		TimeGrain: query.Grain1Day,
		DateRange: dr,
		Timezone:  "UTC+08:00",
	})
	if err != nil {
		t.Fatal(err)
	}
	tz, _ := body["timezone"].(string)
	if tz == "" || strings.HasPrefix(tz, "UTC+") {
		t.Fatalf("expected valid IANA timezone sent to backend, got %q", tz)
	}
	if body["start_time"] == nil || body["end_time"] == nil {
		t.Fatalf("expected start_time and end_time sent to backend, got %+v", body)
	}
}

func TestHTTPSRedirectDowngradeBlocked(t *testing.T) {
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://evil-non-loopback.example.com/steal", http.StatusFound)
	}))
	defer tlsSrv.Close()

	client := NewClient(tlsSrv.URL, "secret_abc")
	client.AllowInsecureHTTP = true // Even with AllowInsecureHTTP, HTTPS -> non-loopback HTTP redirect must be blocked
	client.HTTPClient.Transport = tlsSrv.Client().Transport

	_, err := client.Request("GET", "/api/me", nil)
	if err == nil {
		t.Fatal("expected HTTPS -> non-loopback HTTP redirect downgrade to be blocked")
	}
	if !strings.Contains(err.Error(), "plaintext HTTP") && !strings.Contains(err.Error(), "Refusing") {
		t.Fatalf("expected plaintext HTTP refusal error, got: %v", err)
	}
}

func TestHeatmapQueryEncodingAndParams(t *testing.T) {
	cases := []struct {
		name            string
		appID           string
		templateID      string
		env             string
		domHash         string
		wantEnv         string
		wantRawTemplate string
		wantDomHash     string
	}{
		{
			name:            "slash_path_default_env",
			appID:           "app_medusa_01.sig123",
			templateID:      "/us/store",
			env:             "",
			domHash:         "",
			wantEnv:         "production",
			wantRawTemplate: "template_id=%2Fus%2Fstore",
		},
		{
			name:            "nested_slash_path_with_env_and_dom_hash",
			appID:           "app_medusa_01.sig123",
			templateID:      "/us/products/sweatshirt",
			env:             "staging",
			domHash:         "dh_1mqwsrl",
			wantEnv:         "staging",
			wantRawTemplate: "template_id=%2Fus%2Fproducts%2Fsweatshirt",
			wantDomHash:     "dh_1mqwsrl",
		},
		{
			name:            "hash_route_encoding",
			appID:           "app_spa_01.sig456",
			templateID:      "/us/store#/home",
			env:             "production",
			domHash:         "latest",
			wantEnv:         "production",
			wantRawTemplate: "template_id=%2Fus%2Fstore%23%2Fhome",
			wantDomHash:     "latest",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotPath, gotRawQuery string
			var gotTemplate, gotEnv, gotDomHash string

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				gotRawQuery = r.URL.RawQuery
				q := r.URL.Query()
				gotTemplate = q.Get("template_id")
				gotEnv = q.Get("env")
				gotDomHash = q.Get("dom_hash")

				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]interface{}{
					"app_id":       tc.appID,
					"env":          gotEnv,
					"dom_hash":     gotDomHash,
					"total_clicks": 5,
				})
			}))
			defer srv.Close()

			client := NewClient(srv.URL, "secret_test")
			res, err := client.Heatmap(tc.appID, tc.templateID, tc.env, tc.domHash)
			if err != nil {
				t.Fatalf("Heatmap failed: %v", err)
			}

			wantPath := "/api/mcp/apps/" + tc.appID + "/heatmap"
			if gotPath != wantPath {
				t.Fatalf("unexpected path: got %q, want %q", gotPath, wantPath)
			}
			if !strings.Contains(gotRawQuery, tc.wantRawTemplate) {
				t.Fatalf("expected raw query %q to contain %q", gotRawQuery, tc.wantRawTemplate)
			}
			if gotTemplate != tc.templateID {
				t.Fatalf("decoded template_id mismatch: got %q, want %q", gotTemplate, tc.templateID)
			}
			if gotEnv != tc.wantEnv {
				t.Fatalf("env mismatch: got %q, want %q", gotEnv, tc.wantEnv)
			}
			if gotDomHash != tc.wantDomHash {
				t.Fatalf("dom_hash mismatch: got %q, want %q", gotDomHash, tc.wantDomHash)
			}
			if res["template_id"] != tc.templateID {
				t.Fatalf("expected response template_id fallback %q, got %v", tc.templateID, res["template_id"])
			}
		})
	}
}

func TestSummaryVisitorFieldPriority(t *testing.T) {
	for _, tt := range []struct {
		name   string
		body   string
		uv     int64
		source string
	}{
		{"explicit zero beats aliases", `{"summary":{"anonymous_visitor_count":22,"uv":9},"audience":{"unique_visitors":0}}`, 0, "unique_visitors"},
		{"uv beats anonymous", `{"summary":{"anonymous_visitor_count":22},"uv":9}`, 9, "uv"},
		{"legacy endpoint shape", `{"summary":{"anonymous_visitor_count":310},"audience":{"total_users":310}}`, 310, "anonymous_visitor_count"},
		{"null canonical falls back", `{"data":{"summary":{"unique_visitors":null,"uv":8}}}`, 8, "uv"},
		{"no numeric field", `{"summary":{"anonymous_visitor_count":"unknown"}}`, 0, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(tt.body))
			}))
			defer server.Close()

			res, err := NewClient(server.URL, "").SummaryTypedWithRange("app_test", "30d", "production", "UTC", nil)
			if err != nil {
				t.Fatal(err)
			}
			if res.UV != tt.uv || res.UVSource != tt.source {
				t.Fatalf("got UV %d from %q, want %d from %q", res.UV, res.UVSource, tt.uv, tt.source)
			}
		})
	}
}

func TestQueryAnalyticsTyped_RevenueCompositionMultiCurrency(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"panels": [{
				"panel_id": "panel_revenue_composition_1",
				"title": "Revenue Composition",
				"metric": "revenue_composition",
				"time_grain": "day",
				"rows": [
					{
						"bucket": "2026-12-06",
						"currency": "EUR",
						"revenue": 80,
						"gross_revenue": 80,
						"refund_amount": 0,
						"orders": 1,
						"refund_count": 0
					},
					{
						"bucket": "2026-12-06",
						"currency": "USD",
						"revenue": -49,
						"gross_revenue": 101,
						"refund_amount": 150,
						"orders": 2,
						"refund_count": 1
					}
				]
			}]
		}`))
	}))
	defer srv.Close()

	dr, _ := query.ParseDateRange("7d", time.UTC)
	client := NewClient(srv.URL, "secret")
	resp, err := client.QueryAnalyticsTyped("app_rev", &query.QueryDefinition{
		Env:       "staging",
		Measures:  []string{"revenue_composition"},
		TimeGrain: query.Grain1Day,
		DateRange: dr,
		Timezone:  "UTC",
		ZeroFill:  true,
	})
	if err != nil {
		t.Fatalf("QueryAnalyticsTyped failed: %v", err)
	}
	if len(resp.Panels) != 1 {
		t.Fatalf("Expected 1 panel, got %d", len(resp.Panels))
	}
	panel := resp.Panels[0]
	if len(panel.Data) != 2 {
		t.Fatalf("Expected both EUR and USD rows preserved with ZeroFill=true, got %d rows: %+v", len(panel.Data), panel.Data)
	}
	if panel.Data[0].Dimensions["currency"] != "EUR" || panel.Data[0].Value != 80 {
		t.Errorf("Expected row 0 EUR value=80, got currency=%v value=%v", panel.Data[0].Dimensions["currency"], panel.Data[0].Value)
	}
	if panel.Data[1].Dimensions["currency"] != "USD" || panel.Data[1].Value != -49 {
		t.Errorf("Expected row 1 USD value=-49, got currency=%v value=%v", panel.Data[1].Dimensions["currency"], panel.Data[1].Value)
	}
	if panel.Total != 0 {
		t.Errorf("Expected multi-currency panel Total=0 (never sum across currencies), got %v", panel.Total)
	}
	if panel.Insights == nil {
		t.Fatal("Expected non-nil Insights")
	}
	if panel.Insights.Total != 0 {
		t.Errorf("Expected multi-currency Insights.Total=0, got %v", panel.Insights.Total)
	}
	if len(panel.Insights.CurrencySummary) != 2 {
		t.Fatalf("Expected 2 CurrencySummary entries, got %+v", panel.Insights.CurrencySummary)
	}
	eur := panel.Insights.CurrencySummary[0]
	usd := panel.Insights.CurrencySummary[1]
	if eur.Currency != "EUR" || eur.NetRevenue != 80 || eur.Orders != 1 || eur.RefundCount != 0 || eur.RefundAmount != 0 {
		t.Errorf("Unexpected EUR summary: %+v", eur)
	}
	if usd.Currency != "USD" || usd.NetRevenue != -49 || usd.Orders != 2 || usd.RefundCount != 1 || usd.RefundAmount != 150 {
		t.Errorf("Unexpected USD summary: %+v", usd)
	}
	if !strings.Contains(panel.Insights.AgentBrief, "EUR: net=80.00, orders=1, refunds=0, refund_amount=0.00") {
		t.Errorf("Expected EUR breakdown in AgentBrief, got: %s", panel.Insights.AgentBrief)
	}
	if !strings.Contains(panel.Insights.AgentBrief, "USD: net=-49.00, orders=2, refunds=1, refund_amount=150.00") {
		t.Errorf("Expected USD breakdown in AgentBrief, got: %s", panel.Insights.AgentBrief)
	}
}

func TestAnalyticsResultMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Loopie-Sample-Rate", "0.05")
		if r.Method == http.MethodGet {
			w.Write([]byte(`{"summary":{"anonymous_visitor_count":310,"window":{"start":"2026-11-07T00:00:00Z","end":"2026-12-06T00:00:00Z"}}}`))
			return
		}
		w.Write([]byte(`{
			"range":"30d","env":"production",
			"window":{"start":"2026-11-07T00:00:00Z","end":"2026-12-06T16:00:00Z"},
			"panels":[
				{"panel_id":"pv","title":"PV","metric":"pageviews","rows":[{"value":240}],"metadata":{"estimated":true,"sampling":{"rate":0.2},"applied_filters":[{"field":"browser","op":"eq","value":"Chrome"}]}},
				{"panel_id":"uv","title":"UV","metric":"unique_visitors","rows":[{"value":0}],"estimated":false},
				{"panel_id":"clicks","title":"Clicks","metric":"clicks","rows":[{"value":1}],"sampling":{"rate":1}}
			]
		}`))
	}))
	defer server.Close()
	client := NewClient(server.URL, "")
	res, err := client.QueryAnalyticsTyped("app_test", &query.QueryDefinition{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Window == nil || res.Window.End != "2026-12-06T16:00:00Z" || res.Range != "30d" || res.ValueState != query.ValueUnknown {
		t.Fatalf("query envelope: %+v", res.ResultMetadata)
	}
	wantStates := []string{query.ValueEstimated, query.ValueObserved, query.ValueUnknown}
	wantHints := []string{"Estimated value", "Observed value", "Metadata unknown"}
	if len(res.Panels) != len(wantStates) {
		t.Fatalf("got %d panels", len(res.Panels))
	}
	for i, panel := range res.Panels {
		if panel.ValueState != wantStates[i] || !strings.Contains(panel.ValueHint, wantHints[i]) || !strings.Contains(res.AgentBrief, wantHints[i]) {
			t.Errorf("panel %d metadata or brief: %+v", i, panel.ResultMetadata)
		}
	}
	estimated := res.Panels[0]
	if estimated.Data[0].Value != 240 || estimated.Estimated == nil || !*estimated.Estimated || estimated.Sampling == nil || estimated.AppliedFilters == nil {
		t.Fatalf("estimated panel should keep the backend value and metadata: %+v", estimated)
	}
	observed := res.Panels[1]
	if observed.Estimated == nil || *observed.Estimated || observed.Data[0].Value != 0 {
		t.Fatalf("explicit false and numeric zero must survive: %+v", observed)
	}
	summary, err := client.SummaryTypedWithRange("app_test", "30d", "production", "UTC", nil)
	if err != nil {
		t.Fatal(err)
	}
	if summary.ValueState != query.ValueUnknown || summary.Window == nil || summary.Window.End != "2026-12-06T00:00:00Z" || !strings.Contains(summary.AgentBrief, "Metadata unknown") || !strings.Contains(summary.AgentBrief, "anonymous_visitor_count") {
		t.Fatalf("collection response header cannot describe summary values: %+v", summary)
	}
}

func TestDeleteEndpointsHandle204NoContentAndEmpty2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodDelete && r.URL.Path == "/api/apps/app_204":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/apps/app_empty_200":
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/apps/app_json_200":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"app_id":"app_json_200","deleted":true,"purged":42}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/auth/api-keys/key_204":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/apps/app_ctx_204/context":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && r.URL.Path == "/api/apps/app_tax_204/taxonomy":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && r.URL.Path == "/api/apps/app_ctx_put_204/context":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/apps/app_tax_empty_200/context":
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "secret_test")

	res, err := client.DeleteApp("app_204")
	if err != nil {
		t.Fatalf("DeleteApp(204) failed: %v", err)
	}
	if res["ok"] != true || res["app_id"] != "app_204" || res["deleted"] != true {
		t.Fatalf("unexpected DeleteApp(204) response: %+v", res)
	}

	resEmpty, err := client.DeleteApp("app_empty_200")
	if err != nil {
		t.Fatalf("DeleteApp(200 empty) failed: %v", err)
	}
	if resEmpty["ok"] != true || resEmpty["app_id"] != "app_empty_200" || resEmpty["deleted"] != true {
		t.Fatalf("unexpected DeleteApp(200 empty) response: %+v", resEmpty)
	}

	resJSON, err := client.DeleteApp("app_json_200")
	if err != nil {
		t.Fatalf("DeleteApp(200 json) failed: %v", err)
	}
	if resJSON["purged"] != float64(42) {
		t.Fatalf("expected server JSON fields preserved, got: %+v", resJSON)
	}

	keyRes, err := client.RevokeAccessSecret("key_204")
	if err != nil {
		t.Fatalf("RevokeAccessSecret(204) failed: %v", err)
	}
	if keyRes["ok"] != true || keyRes["key_id"] != "key_204" || keyRes["revoked"] != true {
		t.Fatalf("unexpected RevokeAccessSecret(204) response: %+v", keyRes)
	}

	ctxRes, err := client.DeleteProjectContext("app_ctx_204")
	if err != nil {
		t.Fatalf("DeleteProjectContext(204) failed: %v", err)
	}
	if ctxRes["ok"] != true {
		t.Fatalf("unexpected DeleteProjectContext(204) response: %+v", ctxRes)
	}

	taxPutRes, err := client.UpdateTaxonomy("app_tax_204", map[string]string{"app_name": "Demo"})
	if err != nil {
		t.Fatalf("UpdateTaxonomy(204) failed: %v", err)
	}
	if taxPutRes["ok"] != true {
		t.Fatalf("unexpected UpdateTaxonomy(204) response: %+v", taxPutRes)
	}

	ctxPutRes, err := client.UploadProjectContext("app_ctx_put_204", map[string]string{"markdown": "# hi"})
	if err != nil {
		t.Fatalf("UploadProjectContext(204) failed: %v", err)
	}
	if ctxPutRes["ok"] != true {
		t.Fatalf("unexpected UploadProjectContext(204) response: %+v", ctxPutRes)
	}

	// Non-204 GET with empty body must still fail with UPSTREAM_ERROR.
	_, err = client.GetProjectContext("app_tax_empty_200")
	if err == nil {
		t.Fatal("expected GET 200 empty body to fail with UPSTREAM_ERROR")
	}
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) || appErr.Code != "UPSTREAM_ERROR" {
		t.Fatalf("expected UPSTREAM_ERROR for GET 200 empty body, got: %v", err)
	}
}

func TestQueryAndSummaryParameterPassthrough(t *testing.T) {
	var capturedQueryBody map[string]interface{}
	var capturedSummaryRawQuery string
	var capturedSummaryValues map[string]string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/analytics/query") {
			raw, _ := io.ReadAll(r.Body)
			capturedQueryBody = nil
			_ = json.Unmarshal(raw, &capturedQueryBody)
			_, _ = w.Write([]byte(`{
				"panels": [{
					"panel_id": "panel_pageviews_1",
					"title": "Pageviews (PV)",
					"metric": "pageviews",
					"time_grain": "day",
					"rows": [
						{"bucket": "2026-12-01", "value": 10},
						{"bucket": "2026-12-03", "value": 20}
					]
				}]
			}`))
			return
		}
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/summary") {
			capturedSummaryRawQuery = r.URL.RawQuery
			q := r.URL.Query()
			capturedSummaryValues = map[string]string{
				"range":    q.Get("range"),
				"env":      q.Get("env"),
				"timezone": q.Get("timezone"),
				"tz":       q.Get("tz"),
				"from":     q.Get("from"),
				"to":       q.Get("to"),
			}
			_, _ = w.Write([]byte(`{"summary":{"pv":120,"uv":45}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "secret_test")

	loc, tzName, err := query.ResolveLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("ResolveLocation(Asia/Shanghai) failed: %v", err)
	}
	if tzName != "Asia/Shanghai" {
		t.Fatalf("expected Asia/Shanghai, got %q", tzName)
	}
	dr, err := query.ParseDateRange("2026-12-01..2026-12-07", loc)
	if err != nil {
		t.Fatalf("ParseDateRange failed: %v", err)
	}

	// 1. QueryAnalyticsTyped with zero_fill=false, timezone=Asia/Shanghai, grain=day
	respNoFill, err := client.QueryAnalyticsTyped("app_q", &query.QueryDefinition{
		Env:       "production",
		Measures:  []string{"pv"},
		TimeGrain: query.Grain1Day,
		DateRange: dr,
		Timezone:  "Asia/Shanghai",
		ZeroFill:  false,
	})
	if err != nil {
		t.Fatalf("QueryAnalyticsTyped(ZeroFill=false) failed: %v", err)
	}
	if capturedQueryBody["zero_fill"] != false {
		t.Fatalf("expected backend zero_fill=false, got %#v", capturedQueryBody["zero_fill"])
	}
	if capturedQueryBody["timezone"] != "Asia/Shanghai" || capturedQueryBody["tz"] != "Asia/Shanghai" {
		t.Fatalf("expected timezone/tz=Asia/Shanghai, got timezone=%v tz=%v", capturedQueryBody["timezone"], capturedQueryBody["tz"])
	}
	if capturedQueryBody["range"] != "2026-12-01..2026-12-07" {
		t.Fatalf("expected range=2026-12-01..2026-12-07, got %v", capturedQueryBody["range"])
	}
	if capturedQueryBody["from"] != "2026-11-30T16:00:00Z" || capturedQueryBody["to"] != "2026-12-07T15:59:59Z" {
		t.Fatalf("unexpected UTC bounds for Asia/Shanghai: from=%v to=%v", capturedQueryBody["from"], capturedQueryBody["to"])
	}
	panels := capturedQueryBody["panels"].([]interface{})
	panel0 := panels[0].(map[string]interface{})
	if panel0["zero_fill"] != false || panel0["time_grain"] != "day" {
		t.Fatalf("expected panel zero_fill=false time_grain=day, got %+v", panel0)
	}
	if len(respNoFill.Panels) != 1 || len(respNoFill.Panels[0].Data) != 2 {
		t.Fatalf("expected 2 sparse points without zero-fill, got %d", len(respNoFill.Panels[0].Data))
	}

	// 2. QueryAnalyticsTyped with zero_fill=true, grain=hour
	_, err = client.QueryAnalyticsTyped("app_q", &query.QueryDefinition{
		Env:       "production",
		Measures:  []string{"pv"},
		TimeGrain: query.Grain1Hour,
		DateRange: dr,
		Timezone:  "Asia/Shanghai",
		ZeroFill:  true,
	})
	if err != nil {
		t.Fatalf("QueryAnalyticsTyped(ZeroFill=true, hour) failed: %v", err)
	}
	if capturedQueryBody["zero_fill"] != true {
		t.Fatalf("expected backend zero_fill=true, got %#v", capturedQueryBody["zero_fill"])
	}
	panels = capturedQueryBody["panels"].([]interface{})
	panel0 = panels[0].(map[string]interface{})
	if panel0["zero_fill"] != true || panel0["time_grain"] != "hour" {
		t.Fatalf("expected panel zero_fill=true time_grain=hour, got %+v", panel0)
	}

	// 3. SummaryTypedWithRange with explicit range and Asia/Shanghai
	_, err = client.SummaryTypedWithRange("app_s", dr.Raw, "production", "Asia/Shanghai", dr)
	if err != nil {
		t.Fatalf("SummaryTypedWithRange failed: %v", err)
	}
	if capturedSummaryValues["range"] != "2026-12-01..2026-12-07" ||
		capturedSummaryValues["timezone"] != "Asia/Shanghai" ||
		capturedSummaryValues["tz"] != "Asia/Shanghai" ||
		capturedSummaryValues["from"] != "2026-11-30T16:00:00Z" ||
		capturedSummaryValues["to"] != "2026-12-07T15:59:59Z" {
		t.Fatalf("unexpected summary query params (%s): %+v", capturedSummaryRawQuery, capturedSummaryValues)
	}
}
