package dashboarddata

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/loopie/cli/pkg/api"
)

var testStart = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
var resultColumns = []string{"event_id", "event_type", "event_name", "anonymous_id", "created_at_utc", "path", "properties", "user_id"}
var noEventNameColumns = []string{"event_id", "event_type", "anonymous_id", "created_at_utc", "path", "properties", "user_id"}

func eventRow(index int) []any {
	return []any{fmt.Sprintf("evt_%05d", index), "pageview", nil, "visitor", "2026-10-01 00:00:01.123", "/", `{"source":"direct"}`, nil}
}

// Only localhost is contacted; the fixture validates every outgoing SQL request.
func testClient(t *testing.T, handler func(string) any) *api.APIClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/sql") {
			t.Errorf("unexpected endpoint %s %s", r.Method, r.URL.Path)
		}
		var request struct {
			SQL      string            `json:"sql"`
			Settings map[string]string `json:"settings"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(request.SQL)), "DESCRIBE") {
			t.Errorf("unexpected DESCRIBE query: %s", request.SQL)
		}
		if request.Settings["result_overflow_mode"] != "throw" || request.Settings["readonly"] != "1" || request.Settings["max_result_rows"] != "1000" {
			t.Errorf("unsafe settings: %v", request.Settings)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(handler(request.SQL)); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	return api.NewClient(server.URL, "")
}

func result(columns []string, rows [][]any) any {
	return map[string]any{"columns": columns, "rows": rows}
}

func TestFetchPagesCompleteProductionExport(t *testing.T) {
	pages, counts := 0, 0
	client := testClient(t, func(sql string) any {
		if !strings.Contains(sql, "environment = 'production'") || !strings.Contains(sql, "app_id = 'app_test'") {
			t.Errorf("missing isolation: %s", sql)
		}
		if strings.Contains(sql, "count()") {
			counts++
			return result([]string{"event_count"}, [][]any{{"1001"}})
		}
		if !strings.Contains(sql, "JSONExtractString(properties, 'event_name') AS event_name") {
			t.Errorf("expected JSONExtractString projection, got: %s", sql)
		}
		if !strings.Contains(sql, "toString(created_at, 'UTC') AS created_at_utc") {
			t.Errorf("expected created_at_utc alias to prevent ClickHouse WHERE shadowing, got: %s", sql)
		}
		pages++
		if !strings.Contains(sql, "LIMIT 1000") {
			t.Error("missing page limit")
		}
		if pages == 1 {
			rows := make([][]any, pageSize)
			for i := range rows {
				rows[i] = eventRow(i)
			}
			return result(resultColumns, rows)
		}
		if !strings.Contains(sql, "(created_at, event_id) >") || !strings.Contains(sql, "evt_00999") || !strings.Contains(sql, "2026-10-01T00:00:01.123Z") {
			t.Errorf("invalid keyset: %s", sql)
		}
		return result(resultColumns, [][]any{eventRow(1000)})
	})
	dataset, err := Fetch(client, "app_test", testStart, testStart.AddDate(0, 0, 2))
	if err != nil {
		t.Fatal(err)
	}
	if !dataset.Complete || len(dataset.Events) != 1001 || pages != 2 || counts != 2 {
		t.Fatalf("wrong complete export: %d events, %d pages, %d counts", len(dataset.Events), pages, counts)
	}
	if !dataset.CoverageStart.Equal(testStart) || dataset.Events[0].CreatedAt.Nanosecond() != 123000000 {
		t.Fatal("lost timestamp precision or coverage")
	}
}

func TestFetchStagingEnvironmentIsolation(t *testing.T) {
	client := testClient(t, func(sql string) any {
		if !strings.Contains(sql, "environment = 'staging'") {
			t.Errorf("expected staging environment condition, got: %s", sql)
		}
		if strings.Contains(sql, "count()") {
			return result([]string{"event_count"}, [][]any{{"1"}})
		}
		return result(resultColumns, [][]any{eventRow(1)})
	})
	dataset, err := FetchEnvironment(client, "app_test", "staging", testStart, testStart.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(dataset.Events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(dataset.Events))
	}
}

func TestFetchRealClickHouseWithoutEventNameColumn(t *testing.T) {
	client := testClient(t, func(sql string) any {
		if strings.Contains(sql, "count()") {
			return result([]string{"event_count"}, [][]any{{"2"}})
		}
		if strings.Contains(sql, ", event_name,") {
			t.Errorf("must not select bare event_name column: %s", sql)
		}
		return result(noEventNameColumns, [][]any{
			{"evt_1", "pageview", "anon_1", "2026-10-01 00:00:01.123", nil, `{"source":"direct"}`, nil},
			{"evt_2", "custom", "anon_2", "2026-10-01 00:00:02.456", "/checkout", `{"event_name":"checkout_paid","amount":99}`, "user_42"},
		})
	})
	dataset, err := Fetch(client, "app_test", testStart, testStart.AddDate(0, 0, 2))
	if err != nil {
		t.Fatal(err)
	}
	if len(dataset.Events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(dataset.Events))
	}
	if dataset.Events[0].EventName != "pageview" || dataset.Events[0].Path != "" {
		t.Fatalf("expected fallback to event_type and nullable path, got %+v", dataset.Events[0])
	}
	if dataset.Events[1].EventName != "checkout_paid" || dataset.Events[1].UserID != "user_42" || dataset.Events[1].Properties["amount"] != float64(99) {
		t.Fatalf("expected properties.event_name fallback and user_id, got %+v", dataset.Events[1])
	}
}

func TestFetchRejectsIncompleteOrMalformedExports(t *testing.T) {
	for _, scenario := range []string{"missing_type", "bad_time_type", "null_time", "bad_json", "row_shape", "duplicate", "truncated", "silent_truncation", "over_limit", "changed_count", "out_of_range", "numeric_identity", "schema_drift", "oversized_page", "custom_missing_event_name"} {
		t.Run(scenario, func(t *testing.T) {
			countCalls := 0
			client := testClient(t, func(sql string) any {
				if strings.Contains(sql, "count()") {
					countCalls++
					count := "1"
					if scenario == "silent_truncation" || scenario == "duplicate" {
						count = "2"
					}
					if scenario == "over_limit" {
						count = "20001"
					}
					if scenario == "changed_count" && countCalls > 1 {
						count = "2"
					}
					return result([]string{"event_count"}, [][]any{{count}})
				}
				row := eventRow(0)
				switch scenario {
				case "missing_type":
					row[1] = ""
				case "bad_time_type":
					row[4] = 123456
				case "null_time":
					row[4] = nil
				case "bad_json":
					row[6] = "not JSON"
				case "row_shape":
					row = row[:3]
				case "duplicate":
					return result(resultColumns, [][]any{row, row})
				case "truncated":
					return map[string]any{"columns": resultColumns, "rows": [][]any{row}, "truncated": true}
				case "out_of_range":
					row[4] = "2026-09-30T23:00:00Z"
				case "numeric_identity":
					row[3] = 42
				case "schema_drift":
					return result([]string{"unexpected"}, [][]any{{"x"}})
				case "oversized_page":
					rows := make([][]any, pageSize+1)
					for i := range rows {
						rows[i] = eventRow(i)
					}
					return result(resultColumns, rows)
				case "custom_missing_event_name":
					row[1] = "custom"
					row[2] = ""
					row[6] = `{"foo":"bar"}`
				}
				return result(resultColumns, [][]any{row})
			})
			dataset, err := Fetch(client, "app_test", testStart, testStart.AddDate(0, 0, 2))
			if err == nil || dataset.Complete || len(dataset.Events) > 0 {
				t.Fatalf("must fail closed: dataset=%+v err=%v", dataset, err)
			}
		})
	}
}

func TestFetchEmptyAndSQLStringEscaping(t *testing.T) {
	client := testClient(t, func(sql string) any {
		if !strings.Contains(sql, "app_id = 'app''quoted\\\\value'") {
			t.Errorf("unescaped app ID: %s", sql)
		}
		if strings.Contains(sql, "count()") {
			return result([]string{"event_count"}, [][]any{{"0"}})
		}
		return result(resultColumns, [][]any{})
	})
	dataset, err := Fetch(client, "app'quoted\\value", testStart, testStart.AddDate(0, 0, 2))
	if err != nil || !dataset.Complete || len(dataset.Events) != 0 {
		t.Fatalf("empty complete export: %v %+v", err, dataset)
	}
	for _, id := range []string{"1e3", "123", "true"} {
		if sqlString(id) != "'"+id+"'" {
			t.Errorf("ID was coerced: %s", id)
		}
	}
}
