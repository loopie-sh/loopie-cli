package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/output"
	"github.com/loopie/cli/pkg/sqlguard"
)

func splitShellArgs(cmdLine string) []string {
	var args []string
	var cur strings.Builder
	inQuote := rune(0)
	escaped := false
	for _, r := range cmdLine {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && inQuote != '\'' {
			escaped = true
			continue
		}
		if inQuote != 0 {
			if r == inQuote {
				inQuote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		if r == '"' || r == '\'' {
			inQuote = r
			continue
		}
		if r == ' ' || r == '\t' {
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteRune(r)
	}
	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args
}

func TestActionsJSONAllCommandsAndSQLValid(t *testing.T) {
	var af ActionsFile
	if err := json.Unmarshal(assets.ActionsJSON, &af); err != nil {
		t.Fatalf("failed to unmarshal actions.json: %v", err)
	}
	if len(af.Actions) != 43 {
		t.Fatalf("expected 43 actions in actions.json, got %d", len(af.Actions))
	}

	rawStr := string(assets.ActionsJSON)
	for _, forbidden := range []string{
		"--metric ",
		"revenue_events",
		"is_retained_d30",
		"error_rate",
		"npx.cmd",
		"loopie.cmd",
		"npm.cmd",
		"IN (...)",
	} {
		if strings.Contains(rawStr, forbidden) {
			t.Errorf("actions.json still contains forbidden legacy pattern %q", forbidden)
		}
	}

	sqlCount := 0
	for _, a := range af.Actions {
		if a.ID == "" || a.Title == "" || a.Category == "" || a.Prompt == "" {
			t.Errorf("action %q missing required metadata fields", a.ID)
		}
		if len(a.Steps) == 0 {
			t.Errorf("action %q has empty steps", a.ID)
		}
		for _, cmdLine := range a.Commands {
			tokens := splitShellArgs(cmdLine)
			if len(tokens) < 2 || tokens[0] != "loopie" {
				t.Errorf("action %q has invalid command %q", a.ID, cmdLine)
				continue
			}
			subArgs := tokens[1:]
			foundCmd, flagArgs, err := RootCmd.Find(subArgs)
			if err != nil || foundCmd == nil || foundCmd == RootCmd {
				t.Errorf("action %q command %q did not resolve to a Cobra subcommand: err=%v", a.ID, cmdLine, err)
				continue
			}

			// Validate flags without mutating global flag variables
			for i := 0; i < len(flagArgs); i++ {
				tk := flagArgs[i]
				if !strings.HasPrefix(tk, "--") {
					continue
				}
				fName := strings.TrimPrefix(tk, "--")
				if eqIdx := strings.Index(fName, "="); eqIdx >= 0 {
					fName = fName[:eqIdx]
				}
				f := foundCmd.Flags().Lookup(fName)
				if f == nil {
					f = RootCmd.PersistentFlags().Lookup(fName)
				}
				if f == nil {
					t.Errorf("action %q command %q uses unknown flag --%s", a.ID, cmdLine, fName)
				} else if f.Value.Type() != "bool" && !strings.Contains(tk, "=") {
					i++ // skip flag argument value
				}
			}

			if foundCmd.Name() == "sql" {
				sqlCount++
				qIdx := -1
				for i, tk := range flagArgs {
					if tk == "--query" || tk == "-q" {
						qIdx = i + 1
						break
					}
				}
				if qIdx < 0 || qIdx >= len(flagArgs) {
					t.Errorf("action %q sql command missing --query value: %q", a.ID, cmdLine)
					continue
				}
				sqlText := flagArgs[qIdx]
				for _, badSQL := range []string{"timestamp", "event_name", "properties.", "session_duration"} {
					if strings.Contains(sqlText, badSQL) {
						t.Errorf("action %q SQL uses fictional/invalid identifier %q in %q", a.ID, badSQL, sqlText)
					}
				}
				if err := sqlguard.ValidateSQL(sqlText); err != nil {
					t.Errorf("action %q SQL failed sqlguard.ValidateSQL: %v\nSQL: %s", a.ID, err, sqlText)
				}
			}
		}
	}

	if sqlCount != 22 {
		t.Fatalf("expected 22 SQL templates validated across actions.json, got %d", sqlCount)
	}
}

func TestActionDefJSONPreservesPrompt(t *testing.T) {
	actions := LoadActions()
	if len(actions) != 43 {
		t.Fatalf("LoadActions returned %d, want 43", len(actions))
	}
	b, err := json.Marshal(actions[0])
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if _, ok := m["prompt"]; !ok {
		t.Fatalf("ActionDef JSON output dropped prompt field: %s", string(b))
	}
}

func TestCapabilitiesDynamicReflection(t *testing.T) {
	cmds := collectCommandsFromCobra(RootCmd)
	seen := make(map[string]bool, len(cmds))
	for _, c := range cmds {
		seen[c.Name] = true
	}
	required := []string{
		"summary", "schema", "query", "pages", "paths", "heatmap", "sql",
		"action", "capabilities", "files", "doctor", "init", "clean", "uninstall",
		"skill install", "skill status", "skill uninstall",
		"auth status", "auth login", "auth bind", "auth import",
		"context generate", "context export", "context read", "context apply", "context status",
		"dashboard init", "dashboard apply", "dashboard status", "dashboard show", "dashboard view", "dashboard page", "dashboard context",
	}
	for _, name := range required {
		if !seen[name] {
			t.Errorf("dynamic capabilities missing active command %q", name)
		}
	}
}

func TestSQLTimeoutDoesNotShadowRootDurationFlag(t *testing.T) {
	if f := sqlCmd.Flags().Lookup("timeout"); f != nil && f.Value.Type() != "duration" {
		t.Fatalf("sqlCmd local --timeout (%s) shadows RootCmd duration flag", f.Value.Type())
	}
	if f := sqlCmd.Flags().Lookup("query-timeout"); f == nil {
		t.Fatal("sqlCmd missing --query-timeout flag")
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOOPIE_ACCESS_SECRET", "sk_sql_test_123")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"columns":["c"],"rows":[[1]],"total_rows":1}`))
	}))
	defer srv.Close()

	var buf bytes.Buffer
	output.SetWriters(&buf, &buf)
	origJSON := output.IsJSONMode()
	output.SetJSONMode(true)
	oldAPI := apiURLFlag
	oldApp := appIDFlag
	oldTimeout := timeoutFlag
	oldSQLQuery := sqlQueryFlag
	oldSQLTimeout := sqlTimeoutFlag
	t.Cleanup(func() {
		apiURLFlag = oldAPI
		appIDFlag = oldApp
		timeoutFlag = oldTimeout
		sqlQueryFlag = oldSQLQuery
		sqlTimeoutFlag = oldSQLTimeout
		output.SetJSONMode(origJSON)
		output.SetWriters(os.Stdout, os.Stderr)
	})

	apiURLFlag = srv.URL
	appIDFlag = "app_sql"
	sqlQueryFlag = "SELECT count() FROM events"
	// Verify RootCmd duration flag --timeout 5s and --timeout 0 parse cleanly on sqlCmd
	if err := RootCmd.PersistentFlags().Set("timeout", "5s"); err != nil {
		t.Fatalf("failed to set --timeout 5s: %v", err)
	}
	if timeoutFlag != 5*time.Second {
		t.Fatalf("expected timeoutFlag 5s, got %v", timeoutFlag)
	}
	if err := sqlCmd.Flags().Set("query-timeout", "0"); err != nil {
		t.Fatalf("failed to set --query-timeout 0: %v", err)
	}
	if err := sqlCmd.RunE(sqlCmd, nil); err != nil {
		t.Fatalf("sqlCmd.RunE failed: %v", err)
	}
}

func TestQueryGroupByCSVExportIncludesDimension(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOOPIE_ACCESS_SECRET", "sk_query_test_123")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"panels": [{
				"panel_id": "panel_pageviews_1",
				"title": "Pageviews (PV)",
				"metric": "pageviews",
				"time_grain": "none",
				"rows": [
					{"dimension": "US", "value": 500},
					{"dimension": "CN", "value": 300}
				]
			}]
		}`))
	}))
	defer srv.Close()

	var buf bytes.Buffer
	output.SetWriters(&buf, &buf)
	origFmt := output.GetOutputFormat()
	oldAPI := apiURLFlag
	oldApp := appIDFlag
	oldGroup := queryGroupBy
	oldCSV := queryCSVFlag
	oldMetrics := queryMetrics
	t.Cleanup(func() {
		apiURLFlag = oldAPI
		appIDFlag = oldApp
		queryGroupBy = oldGroup
		queryCSVFlag = oldCSV
		queryMetrics = oldMetrics
		output.SetOutputFormat(string(origFmt))
		output.SetWriters(os.Stdout, os.Stderr)
	})

	apiURLFlag = srv.URL
	appIDFlag = "app_q"
	queryMetrics = "pv"
	queryGroupBy = "country"
	queryCSVFlag = true

	if err := queryCmd.RunE(queryCmd, nil); err != nil {
		t.Fatalf("queryCmd failed: %v", err)
	}
	csvOut := buf.String()
	if !strings.Contains(csvOut, "country") || !strings.Contains(csvOut, "US") || !strings.Contains(csvOut, "CN") {
		t.Fatalf("expected CSV output to include country dimension and values, got:\n%s", csvOut)
	}
}
