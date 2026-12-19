package test

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/loopie/cli/pkg/output"
	"github.com/loopie/cli/pkg/query"
	"github.com/loopie/cli/pkg/sqlguard"
)

func TestEndToEndSQLGuardrailAndParamBinding(t *testing.T) {
	// 1. Dangerous SQL must be rejected by client guard
	dangerousSQL := "DROP TABLE events;"
	err := sqlguard.ValidateSQL(dangerousSQL)
	if err == nil {
		t.Fatalf("Expected DROP TABLE to be blocked by ValidateSQL")
	}

	// 2. Multi-statement injection must be rejected
	multiSQL := "SELECT * FROM events; DELETE FROM events WHERE 1=1"
	err = sqlguard.ValidateSQL(multiSQL)
	if err == nil {
		t.Fatalf("Expected multi-statement injection to be blocked")
	}

	// 3. Parameter binding
	rawSQL := "SELECT count() FROM events WHERE path = :path AND duration > :dur"
	params := map[string]string{
		"path": "/dashboard",
		"dur":  "15.5",
	}
	bound, err := sqlguard.BindParameters(rawSQL, params)
	if err != nil {
		t.Fatalf("Failed to bind params: %v", err)
	}
	if !strings.Contains(bound, "path = '/dashboard'") || !strings.Contains(bound, "duration > 15.5") {
		t.Fatalf("Binding failed: %s", bound)
	}

	// 4. ClickHouse safety settings
	settings := sqlguard.BuildClickHouseSettings(30, 5000000, true)
	if settings["readonly"] != "1" || settings["max_execution_time"] != "30" || settings["max_rows_to_read"] != "5000000" {
		t.Fatalf("Unexpected settings: %+v", settings)
	}
}

func TestEndToEndQueryPipeline(t *testing.T) {
	// 1. Filter parsing
	rule1, err := query.ParseFilterRule("browser = Chrome")
	if err != nil || rule1.Field != "browser" || rule1.Operator != query.OpEquals {
		t.Fatalf("Filter parse failed: %+v", rule1)
	}

	rule2, err := query.ParseFilterRule("duration > 30")
	if err != nil || rule2.Field != "duration" || rule2.Value != 30.0 {
		t.Fatalf("Filter parse failed: %+v", rule2)
	}

	// 2. Date range parsing & Timezone
	loc, tzName, err := query.ResolveLocation("UTC")
	if err != nil || tzName != "UTC" {
		t.Fatalf("Timezone resolve failed: %v", err)
	}

	dr, err := query.ParseDateRange("24h", loc)
	if err != nil || !dr.IsRelative {
		t.Fatalf("DateRange parse failed: %+v", dr)
	}

	// 3. Time-series zero fill
	now := time.Date(2026, 9, 1, 12, 0, 0, 0, loc)
	start := now.Add(-3 * time.Hour)
	pts := []query.TimeSeriesPoint{
		{Timestamp: start.Format(time.RFC3339), Value: 120},
		{Timestamp: now.Format(time.RFC3339), Value: 180},
	}
	filled := query.ZeroFillTimeSeries(pts, start, now, query.Grain1Hour, loc)
	if len(filled) < 4 {
		t.Fatalf("Expected at least 4 hourly buckets, got %d", len(filled))
	}

	// 4. Insights calculation
	insights := query.GenerateInsightsWithOptions("pv", filled, "4h", "UTC", true)
	if insights.Total != 300 {
		t.Fatalf("Expected total 300, got %v", insights.Total)
	}
	if !strings.Contains(insights.AgentBrief, "Total=300") {
		t.Fatalf("AgentBrief missing total: %s", insights.AgentBrief)
	}
}

func TestMultiFormatStreamRendering(t *testing.T) {
	headers := []string{"date", "pv"}
	rows := [][]interface{}{
		{"2026-09-01", 100},
		{"2026-09-02", 150},
	}

	var buf bytes.Buffer
	output.SetWriters(&buf, &buf)
	defer func() {
		output.SetWriters(os.Stdout, os.Stderr)
		output.SetOutputFormat("table")
	}()

	// Test CSV rendering and verify exact CSV content
	output.SetOutputFormat("csv")
	if output.GetOutputFormat() != output.FormatCSV {
		t.Fatalf("Expected CSV format")
	}
	if err := output.RenderDataset(headers, rows, 0, output.FormatCSV); err != nil {
		t.Fatalf("Render CSV error: %v", err)
	}
	csvOut := strings.TrimSpace(buf.String())
	csvLines := strings.Split(strings.ReplaceAll(csvOut, "\r\n", "\n"), "\n")
	if len(csvLines) != 3 || csvLines[0] != "date,pv" || csvLines[1] != "2026-09-01,100" || csvLines[2] != "2026-09-02,150" {
		t.Fatalf("Unexpected CSV output:\n%s", csvOut)
	}

	// Test JSONL rendering and verify exact JSON lines
	buf.Reset()
	output.SetOutputFormat("jsonl")
	if output.GetOutputFormat() != output.FormatJSONL {
		t.Fatalf("Expected JSONL format")
	}
	if err := output.RenderDataset(headers, rows, 0, output.FormatJSONL); err != nil {
		t.Fatalf("Render JSONL error: %v", err)
	}
	jsonlOut := strings.TrimSpace(buf.String())
	jsonlLines := strings.Split(strings.ReplaceAll(jsonlOut, "\r\n", "\n"), "\n")
	if len(jsonlLines) != 2 {
		t.Fatalf("Expected 2 JSONL lines, got %d:\n%s", len(jsonlLines), jsonlOut)
	}
	var row1, row2 map[string]interface{}
	if err := json.Unmarshal([]byte(jsonlLines[0]), &row1); err != nil || row1["date"] != "2026-09-01" || row1["pv"] != float64(100) {
		t.Fatalf("Unexpected JSONL row 1 (%s): %v", jsonlLines[0], err)
	}
	if err := json.Unmarshal([]byte(jsonlLines[1]), &row2); err != nil || row2["date"] != "2026-09-02" || row2["pv"] != float64(150) {
		t.Fatalf("Unexpected JSONL row 2 (%s): %v", jsonlLines[1], err)
	}
}
