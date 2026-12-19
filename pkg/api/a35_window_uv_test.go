package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/loopie/cli/pkg/query"
)

func TestQueryAndSummaryPagesPathsForwardExplicitWindowAndTZ(t *testing.T) {
	var capturedQueryBody map[string]interface{}
	capturedQS := map[string]map[string]string{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/ai/apps/app_test/analytics/query":
			_ = json.NewDecoder(r.Body).Decode(&capturedQueryBody)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"panels": []map[string]interface{}{
					{
						"panel_id": "p1",
						"metric":   "unique_visitors",
						"data": []map[string]interface{}{
							{"bucket": "2026-03-08", "value": 5},
							{"bucket": "2026-03-09", "value": 7},
						},
					},
				},
			})
		case "/api/ai/apps/app_test/summary":
			capturedQS["summary"] = map[string]string{
				"from": r.URL.Query().Get("from"),
				"to":   r.URL.Query().Get("to"),
				"tz":   r.URL.Query().Get("tz"),
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"pv": 0, "uv": 0})
		case "/api/ai/apps/app_test/pages":
			capturedQS["pages"] = map[string]string{
				"from": r.URL.Query().Get("from"),
				"to":   r.URL.Query().Get("to"),
				"tz":   r.URL.Query().Get("tz"),
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"pages": []interface{}{}})
		case "/api/ai/apps/app_test/paths":
			capturedQS["paths"] = map[string]string{
				"from": r.URL.Query().Get("from"),
				"to":   r.URL.Query().Get("to"),
				"tz":   r.URL.Query().Get("tz"),
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"paths": []interface{}{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "lp_test_secret")
	dr, err := query.ParseDateRangeBounds("2026-03-08..2026-03-09", "", "", time.UTC)
	if err != nil {
		t.Fatal(err)
	}

	// 1. QueryAnalyticsTyped
	qResp, err := client.QueryAnalyticsTyped("app_test", &query.QueryDefinition{
		AppID:     "app_test",
		Env:       "production",
		Measures:  []string{"unique_visitors"},
		TimeGrain: query.TimeGrain("day"),
		DateRange: dr,
		Timezone:  "UTC",
	})
	if err != nil {
		t.Fatalf("QueryAnalyticsTyped failed: %v", err)
	}
	if capturedQueryBody["from"] != "2026-03-08T00:00:00Z" || capturedQueryBody["to"] != "2026-03-09T23:59:59Z" {
		t.Fatalf("expected explicit from/to in query payload, got %+v", capturedQueryBody)
	}
	if capturedQueryBody["tz"] != "UTC" || capturedQueryBody["timezone"] != "UTC" {
		t.Fatalf("expected tz and timezone in query payload, got %+v", capturedQueryBody)
	}
	if len(qResp.Panels) != 1 || !qResp.Panels[0].TotalNonAdditive || qResp.Panels[0].Total != 0 {
		t.Fatalf("expected non-additive UV panel with Total=0 (never 12), got %+v", qResp.Panels)
	}

	// 2. SummaryTypedWithRange, PagesWithWindow, PathsWithWindow
	if _, err := client.SummaryTypedWithRange("app_test", dr.Raw, "production", "UTC", dr); err != nil {
		t.Fatalf("SummaryTypedWithRange failed: %v", err)
	}
	if _, err := client.PagesWithWindow("app_test", dr.Raw, "production", "UTC", 10, dr); err != nil {
		t.Fatalf("PagesWithWindow failed: %v", err)
	}
	if _, err := client.PathsWithWindow("app_test", dr.Raw, "production", "UTC", dr); err != nil {
		t.Fatalf("PathsWithWindow failed: %v", err)
	}
	for _, ep := range []string{"summary", "pages", "paths"} {
		qs := capturedQS[ep]
		if qs["from"] != "2026-03-08T00:00:00Z" || qs["to"] != "2026-03-09T23:59:59Z" || qs["tz"] != "UTC" {
			t.Fatalf("%s did not forward explicit from/to/tz: %+v", ep, qs)
		}
	}
}

func TestQueryAnalyticsTypedUsesServerDeduplicatedTotal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"panels": []map[string]interface{}{
				{
					"panel_id":           "p1",
					"metric":             "unique_visitors",
					"deduplicated_total": 9,
					"data": []map[string]interface{}{
						{"bucket": "2026-03-08", "value": 5},
						{"bucket": "2026-03-09", "value": 7},
					},
				},
			},
		})
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "lp_test_secret")
	dr, _ := query.ParseDateRangeBounds("2026-03-08..2026-03-09", "", "", time.UTC)
	qResp, err := client.QueryAnalyticsTyped("app_test", &query.QueryDefinition{
		AppID:     "app_test",
		Env:       "production",
		Measures:  []string{"unique_visitors"},
		TimeGrain: query.TimeGrain("day"),
		DateRange: dr,
		Timezone:  "UTC",
	})
	if err != nil {
		t.Fatalf("QueryAnalyticsTyped failed: %v", err)
	}
	if len(qResp.Panels) != 1 || qResp.Panels[0].Total != 9 || qResp.Panels[0].TotalNonAdditive {
		t.Fatalf("expected server deduplicated_total=9 with TotalNonAdditive=false, got %+v", qResp.Panels)
	}
}
