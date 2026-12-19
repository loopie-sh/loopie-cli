package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/output"
)

func TestAppsDeleteCommandHandles204NoContentJSONAndText(t *testing.T) {
	var deleteCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && r.URL.Path == "/api/apps/app_del_204" {
			deleteCalls++
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	origAPIURL := apiURLFlag
	origSecret := secretFlag
	origAppID := appIDFlag
	origForce := appForce
	origJSON := output.IsJSONMode()
	origFmt := output.GetOutputFormat()
	defer func() {
		apiURLFlag = origAPIURL
		secretFlag = origSecret
		appIDFlag = origAppID
		appForce = origForce
		output.SetJSONMode(origJSON)
		output.SetOutputFormat(string(origFmt))
	}()

	apiURLFlag = srv.URL
	secretFlag = "sk_test_secret"
	appIDFlag = "app_del_204"
	appForce = true

	// 1. JSON mode: must succeed (nil error) and print valid JSON with ok=true, app_id, deleted=true.
	output.SetJSONMode(true)
	stdoutJSON := captureStdout(t, func() {
		if err := appsDeleteCmd.RunE(appsDeleteCmd, nil); err != nil {
			t.Fatalf("appsDeleteCmd(JSON, 204) returned error: %v", err)
		}
	})
	var parsed map[string]interface{}
	if err := json.Unmarshal([]byte(stdoutJSON), &parsed); err != nil {
		t.Fatalf("expected valid JSON output, got %q (err=%v)", stdoutJSON, err)
	}
	if parsed["ok"] != true || parsed["app_id"] != "app_del_204" || parsed["deleted"] != true {
		t.Fatalf("unexpected JSON delete output: %+v", parsed)
	}

	// 2. Text mode: must succeed (nil error) and print confirmation line.
	output.SetJSONMode(false)
	output.SetOutputFormat("table")
	stdoutText := captureStdout(t, func() {
		if err := appsDeleteCmd.RunE(appsDeleteCmd, nil); err != nil {
			t.Fatalf("appsDeleteCmd(Text, 204) returned error: %v", err)
		}
	})
	if !strings.Contains(stdoutText, "Application app_del_204 deleted successfully") {
		t.Fatalf("unexpected text delete output: %q", stdoutText)
	}
	if deleteCalls != 2 {
		t.Fatalf("expected 2 DELETE requests, got %d", deleteCalls)
	}
}

func TestQueryCmdShorthandZeroFillAndTimezoneFlags(t *testing.T) {
	flag := queryCmd.Flags().Lookup("zero-fill")
	if flag == nil {
		t.Fatal("expected --zero-fill flag to be registered on queryCmd")
	}
	if flag.Shorthand != "z" {
		t.Fatalf("expected --zero-fill shorthand to be 'z', got %q", flag.Shorthand)
	}

	var capturedBody map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &capturedBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"panels":[{"panel_id":"p1","title":"PV","metric":"pageviews","time_grain":"hour","rows":[]}]}`))
	}))
	defer srv.Close()

	origAPIURL := apiURLFlag
	origSecret := secretFlag
	origAppID := appIDFlag
	origMetrics := queryMetrics
	origRange := queryRange
	origFrom := queryFrom
	origTo := queryTo
	origGrain := queryGrain
	origGroupBy := queryGroupBy
	origFilter := queryFilter
	origFile := queryFile
	origTimezone := queryTimezone
	origZeroFill := queryZeroFill
	origOutput := queryOutputFlag
	origJSON := output.IsJSONMode()
	origFmt := output.GetOutputFormat()
	defer func() {
		apiURLFlag = origAPIURL
		secretFlag = origSecret
		appIDFlag = origAppID
		queryMetrics = origMetrics
		queryRange = origRange
		queryFrom = origFrom
		queryTo = origTo
		queryGrain = origGrain
		queryGroupBy = origGroupBy
		queryFilter = origFilter
		queryFile = origFile
		queryTimezone = origTimezone
		queryZeroFill = origZeroFill
		queryOutputFlag = origOutput
		output.SetJSONMode(origJSON)
		output.SetOutputFormat(string(origFmt))
	}()

	apiURLFlag = srv.URL
	secretFlag = "sk_test_secret"
	appIDFlag = "app_q_flags"
	output.SetJSONMode(true)

	if err := queryCmd.Flags().Parse([]string{
		"--metrics", "pv",
		"--range", "2026-12-01..2026-12-07",
		"--grain", "hour",
		"-z=false",
		"--timezone", "Asia/Shanghai",
	}); err != nil {
		t.Fatalf("failed to parse queryCmd flags: %v", err)
	}

	_ = captureStdout(t, func() {
		if err := queryCmd.RunE(queryCmd, nil); err != nil {
			t.Fatalf("queryCmd.RunE failed: %v", err)
		}
	})

	if capturedBody["zero_fill"] != false {
		t.Fatalf("expected zero_fill=false from -z=false, got %#v", capturedBody["zero_fill"])
	}
	if capturedBody["timezone"] != "Asia/Shanghai" || capturedBody["tz"] != "Asia/Shanghai" {
		t.Fatalf("expected timezone/tz=Asia/Shanghai, got timezone=%v tz=%v", capturedBody["timezone"], capturedBody["tz"])
	}
	if capturedBody["range"] != "2026-12-01..2026-12-07" {
		t.Fatalf("expected explicit range passthrough, got %v", capturedBody["range"])
	}
	panels, _ := capturedBody["panels"].([]interface{})
	if len(panels) != 1 {
		t.Fatalf("expected 1 panel, got %d", len(panels))
	}
	p0 := panels[0].(map[string]interface{})
	if p0["time_grain"] != "hour" || p0["zero_fill"] != false {
		t.Fatalf("unexpected panel payload: %+v", p0)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	output.SetWriters(&buf, &buf)
	defer output.SetWriters(os.Stdout, os.Stderr)
	fn()
	return buf.String()
}
