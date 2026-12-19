package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/exitcode"
)

func TestOutputFormatManagement(t *testing.T) {
	SetOutputFormat("jsonl")
	if GetOutputFormat() != FormatJSONL {
		t.Errorf("Expected FormatJSONL, got %s", GetOutputFormat())
	}
	if !IsMachineReadable() {
		t.Errorf("FormatJSONL should be machine readable")
	}

	SetOutputFormat("csv")
	if GetOutputFormat() != FormatCSV {
		t.Errorf("Expected FormatCSV, got %s", GetOutputFormat())
	}

	SetOutputFormat("table")
	if GetOutputFormat() != FormatTable {
		t.Errorf("Expected FormatTable, got %s", GetOutputFormat())
	}
	if IsMachineReadable() {
		t.Errorf("FormatTable should not be machine readable")
	}
}

func TestRenderDatasetCSV(t *testing.T) {
	var buf bytes.Buffer
	SetWriters(&buf, &buf)
	defer SetWriters(nil, nil)

	headers := []string{"Path", "PV", "Active"}
	rows := [][]interface{}{
		{"/home", 100, true},
		{"/pricing,plans", 50, false},
	}

	err := RenderDataset(headers, rows, 0, FormatCSV)
	if err != nil {
		t.Fatalf("Failed to render CSV: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "Path,PV,Active") {
		t.Errorf("Missing CSV header: %s", out)
	}
	if !strings.Contains(out, `"/pricing,plans"`) {
		t.Errorf("CSV should quote commas in cell: %s", out)
	}
}

func TestRenderDatasetJSONL(t *testing.T) {
	var buf bytes.Buffer
	SetWriters(&buf, &buf)
	defer SetWriters(nil, nil)

	headers := []string{"name", "score"}
	rows := [][]interface{}{
		{"alpha", 95},
		{"beta", 88},
	}

	err := RenderDataset(headers, rows, 0, FormatJSONL)
	if err != nil {
		t.Fatalf("Failed to render JSONL: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("Expected 2 JSONL lines, got %d", len(lines))
	}
	if !strings.Contains(lines[0], `"name":"alpha"`) || !strings.Contains(lines[0], `"score":95`) {
		t.Errorf("Unexpected JSONL line 1: %s", lines[0])
	}
}

func TestRenderDatasetTableTruncation(t *testing.T) {
	var buf bytes.Buffer
	SetWriters(&buf, &buf)
	defer SetWriters(nil, nil)

	headers := []string{"id"}
	var rows [][]interface{}
	for i := 1; i <= 5; i++ {
		rows = append(rows, []interface{}{i})
	}

	// Limit to 2 rows
	err := RenderDataset(headers, rows, 2, FormatTable)
	if err != nil {
		t.Fatalf("Failed to render table: %v", err)
	}

	out := buf.String()
	if !strings.Contains(out, "Showing first 2 of 5 rows") {
		t.Errorf("Expected truncation notice, got: %s", out)
	}
}

func TestErrorEnvelopeSerialization(t *testing.T) {
	var buf bytes.Buffer
	SetWriters(&buf, &buf)
	defer SetWriters(nil, nil)

	SetJSONMode(true)
	defer SetJSONMode(false)

	appErr := exitcode.NewAuthRequired("No token provided")
	PrintError(appErr)

	var env ErrorEnvelope
	if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
		t.Fatalf("Failed to parse JSON error envelope: %v (raw: %s)", err, buf.String())
	}

	if env.OK {
		t.Error("Expected OK to be false")
	}
	if env.Code != "AUTH_REQUIRED" {
		t.Errorf("Expected Code 'AUTH_REQUIRED', got '%s'", env.Code)
	}
	if env.NextAction != "PROMPT_USER_FOR_SECRET" {
		t.Errorf("Expected NextAction 'PROMPT_USER_FOR_SECRET', got '%s'", env.NextAction)
	}
	if env.SuggestedCommand != "loopie auth set --secret-stdin" {
		t.Errorf("Expected SuggestedCommand 'loopie auth set --secret-stdin', got '%s'", env.SuggestedCommand)
	}
	if env.Remedy == "" {
		t.Error("Expected Remedy to be non-empty")
	}
}
