package cmd

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/exitcode"
)

func writeLocalContextFile(t *testing.T, dir, appID, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, ".loopie", "contexts", name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestContextDeleteRemoteSuccessPreservesLocalFiles(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	appID := "app_delete_ok"
	mdPath := writeLocalContextFile(t, dir, appID, appID+".md", "# local context\n")
	evPath := writeLocalContextFile(t, dir, appID, appID+".events.json", `{"schema":"loopie-event-contract-v1"}`)

	var gotMethod, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"updated_at":"2026-12-10T12:00:00Z"}`))
	}))
	defer srv.Close()

	origURL, origSecret, origApp := apiURLFlag, secretFlag, appIDFlag
	defer func() { apiURLFlag, secretFlag, appIDFlag = origURL, origSecret, origApp }()
	apiURLFlag = srv.URL
	secretFlag = "test-secret"
	appIDFlag = appID

	out, err := captureJSON(t, func() error { return runContextDelete(contextDeleteCmd, nil) })
	if err != nil {
		t.Fatalf("context delete failed: %v", err)
	}
	if gotMethod != http.MethodDelete || gotPath != "/api/apps/"+appID+"/context" {
		t.Fatalf("unexpected request %s %s", gotMethod, gotPath)
	}
	if out["ok"] != true || out["remote_deleted"] != true || out["local_files_preserved"] != true {
		t.Fatalf("unexpected delete response: %+v", out)
	}
	if out["local_files_checked"] != float64(2) {
		t.Fatalf("expected 2 checked local files, got %v", out["local_files_checked"])
	}

	for path, want := range map[string]string{
		mdPath: "# local context\n",
		evPath: `{"schema":"loopie-event-contract-v1"}`,
	} {
		raw, rErr := os.ReadFile(path)
		if rErr != nil {
			t.Fatalf("local file %s was removed by context delete: %v", path, rErr)
		}
		if string(raw) != want {
			t.Fatalf("local file %s content changed: %q", path, string(raw))
		}
	}
}

func TestContextDeleteRemote204NoContentPreservesLocalFiles(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	appID := "app_delete_204"
	mdPath := writeLocalContextFile(t, dir, appID, appID+".md", "# local context 204\n")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	origURL, origSecret, origApp := apiURLFlag, secretFlag, appIDFlag
	defer func() { apiURLFlag, secretFlag, appIDFlag = origURL, origSecret, origApp }()
	apiURLFlag = srv.URL
	secretFlag = "test-secret"
	appIDFlag = appID

	out, err := captureJSON(t, func() error { return runContextDelete(contextDeleteCmd, nil) })
	if err != nil {
		t.Fatalf("context delete 204 failed: %v", err)
	}
	if out["ok"] != true || out["remote_deleted"] != true || out["local_files_preserved"] != true {
		t.Fatalf("unexpected 204 delete response: %+v", out)
	}
	if raw, rErr := os.ReadFile(mdPath); rErr != nil || string(raw) != "# local context 204\n" {
		t.Fatalf("local file altered on 204 delete: %v (%q)", rErr, string(raw))
	}
}

func TestContextDeleteRemoteMissingIsNotSilentSuccess(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	appID := "app_delete_missing"
	mdPath := writeLocalContextFile(t, dir, appID, appID+".md", "# keep me\n")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"context not found"}`))
	}))
	defer srv.Close()

	origURL, origSecret, origApp := apiURLFlag, secretFlag, appIDFlag
	defer func() { apiURLFlag, secretFlag, appIDFlag = origURL, origSecret, origApp }()
	apiURLFlag = srv.URL
	secretFlag = "test-secret"
	appIDFlag = appID

	_, err := captureJSON(t, func() error { return runContextDelete(contextDeleteCmd, nil) })
	if err == nil {
		t.Fatalf("expected remote-missing delete to fail instead of reporting an empty success")
	}
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) || appErr.Code != "CONTEXT_NOT_FOUND" {
		t.Fatalf("expected CONTEXT_NOT_FOUND, got %T: %v", err, err)
	}
	if !strings.Contains(appErr.Message, "does not exist") || !strings.Contains(appErr.Message, "404") {
		t.Fatalf("missing-state message is not clear: %q", appErr.Message)
	}
	if raw, rErr := os.ReadFile(mdPath); rErr != nil || string(raw) != "# keep me\n" {
		t.Fatalf("local file changed on 404: %v (%q)", rErr, string(raw))
	}
}

func TestContextDeleteAuthFailuresSurfaceClearly(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		body       string
		wantCode   string
		wantExit   int
		wantPhrase string
	}{
		{"unauthorized", http.StatusUnauthorized, `{"message":"invalid access token"}`, "AUTH_REQUIRED", exitcode.ExitAuthRequired, "invalid access token"},
		{"forbidden", http.StatusForbidden, `{"message":"app not permitted for this secret"}`, "PERMISSION_DENIED", exitcode.ExitAuthRequired, "app not permitted"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			origURL, origSecret, origApp := apiURLFlag, secretFlag, appIDFlag
			defer func() { apiURLFlag, secretFlag, appIDFlag = origURL, origSecret, origApp }()
			apiURLFlag = srv.URL
			secretFlag = "bad-secret"
			appIDFlag = "app_delete_auth"

			_, err := captureJSON(t, func() error { return runContextDelete(contextDeleteCmd, nil) })
			if err == nil {
				t.Fatalf("expected %s delete to fail", tc.name)
			}
			var appErr *exitcode.AppError
			if !errors.As(err, &appErr) || appErr.ExitCode != tc.wantExit || appErr.Code != tc.wantCode {
				t.Fatalf("expected %s/%d, got %T: %v", tc.wantCode, tc.wantExit, err, err)
			}
			if !strings.Contains(appErr.Message, tc.wantPhrase) {
				t.Fatalf("auth error message lost upstream detail: %q", appErr.Message)
			}
		})
	}
}

func pullV4SemanticContract() map[string]interface{} {
	return map[string]interface{}{
		"schema_version":       "4.0.0",
		"dict_version":         "4.0.0",
		"rules_version":        "rules-v4",
		"source_tree_hash":     "sha256:feedface",
		"app_id":               "app_pull_v4",
		"generated_by":         "agent:cloud",
		"generated_at":         "2026-12-10T10:00:00Z",
		"conservation_ledger":  map[string]interface{}{"expected": 2, "processed": 2, "silent_skipped": 0},
		"product_profile":      map[string]interface{}{"app_type": "saas", "core_value_prop": "Read back all structured fields after pulling the document"},
		"core_tasks":           []interface{}{map[string]interface{}{"task_id": "task_pay", "name": "Complete payment"}},
		"pages":                []interface{}{map[string]interface{}{"key": "checkout", "name": "Checkout", "paths": []interface{}{"/checkout"}}},
		"controls":             []interface{}{map[string]interface{}{"evidence_id": "evi:control:checkout:pay", "page_key": "checkout", "title": "Pay", "kind": "button"}},
		"runtime_reconcile":    map[string]interface{}{"clicks_observed": 42},
		"custom_extension_key": "must-not-be-dropped",
	}
}

func TestContextPullRefusesOverwriteWithoutForce(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	appID := "app_pull_guard"
	mdPath := writeLocalContextFile(t, dir, appID, appID+".md", "LOCAL-ORIGINAL")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, _ := json.Marshal(map[string]interface{}{
			"ok":               true,
			"context_markdown": "# CLOUD-REPLACEMENT\n",
		})
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	origURL, origSecret, origApp := apiURLFlag, secretFlag, appIDFlag
	origForce := contextForce
	defer func() {
		apiURLFlag, secretFlag, appIDFlag, contextForce = origURL, origSecret, origApp, origForce
	}()
	apiURLFlag = srv.URL
	secretFlag = "test-secret"
	appIDFlag = appID
	contextForce = false

	_, err := captureJSON(t, func() error { return runContextPull(contextPullCmd, nil) })
	if err == nil {
		t.Fatalf("expected pull without --force to refuse overwrite")
	}
	var appErr *exitcode.AppError
	if !errors.As(err, &appErr) || appErr.Code != "FILE_EXISTS" || appErr.ExitCode != exitcode.ExitInvalidArgs {
		t.Fatalf("expected FILE_EXISTS exit 2, got %T: %v", err, err)
	}
	if raw, rErr := os.ReadFile(mdPath); rErr != nil || string(raw) != "LOCAL-ORIGINAL" {
		t.Fatalf("local file was modified despite refusal: %v (%q)", rErr, string(raw))
	}
}

func TestContextPullForceOverwritesAndReadsBackV4StructuredFields(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	appID := "app_pull_v4"
	mdPath := writeLocalContextFile(t, dir, appID, appID+".md", "LOCAL-ORIGINAL")
	semPath := filepath.Join(dir, ".loopie", "contexts", appID+".semantic.json")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, _ := json.Marshal(map[string]interface{}{
			"ok":                true,
			"context_markdown":  "# CLOUD-V4\n",
			"semantic_contract": pullV4SemanticContract(),
		})
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	origURL, origSecret, origApp := apiURLFlag, secretFlag, appIDFlag
	origForce := contextForce
	defer func() {
		apiURLFlag, secretFlag, appIDFlag, contextForce = origURL, origSecret, origApp, origForce
	}()
	apiURLFlag = srv.URL
	secretFlag = "test-secret"
	appIDFlag = appID
	contextForce = true

	out, err := captureJSON(t, func() error { return runContextPull(contextPullCmd, nil) })
	if err != nil {
		t.Fatalf("context pull --force failed: %v", err)
	}
	if out["ok"] != true || out["semantic_saved"] != true || out["semantic_verified"] != true {
		t.Fatalf("unexpected pull response: %+v", out)
	}
	if out["dict_version"] != "4.0.0" || out["pages_count"] != float64(1) || out["controls_count"] != float64(1) {
		t.Fatalf("structured field report mismatch: %+v", out)
	}
	if out["structured_fields_preserved"] != true {
		t.Fatalf("expected structured_fields_preserved=true: %+v", out)
	}

	if raw, _ := os.ReadFile(mdPath); string(raw) != "# CLOUD-V4\n" {
		t.Fatalf("markdown was not overwritten under --force: %q", string(raw))
	}
	raw, err := os.ReadFile(semPath)
	if err != nil {
		t.Fatalf("expected pulled semantic file at %s: %v", semPath, err)
	}
	var stored map[string]interface{}
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatalf("pulled semantic file is not JSON: %v", err)
	}
	// Every V3/V4 structured field (including unmodelled extensions) must survive.
	for _, key := range []string{"dict_version", "conservation_ledger", "product_profile", "core_tasks", "pages", "controls", "runtime_reconcile", "custom_extension_key"} {
		if _, ok := stored[key]; !ok {
			t.Fatalf("structured field %q was dropped during pull write-back: %s", key, string(raw))
		}
	}
	if stored["schema_version"] != "4.0.0" || stored["custom_extension_key"] != "must-not-be-dropped" {
		t.Fatalf("pulled semantic fields changed: %+v", stored)
	}
}

func TestContextPullWritesV3StructuredFields(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	appID := "app_pull_v3"
	semPath := filepath.Join(dir, ".loopie", "contexts", appID+".semantic.json")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, _ := json.Marshal(map[string]interface{}{
			"ok":               true,
			"context_markdown": "# CLOUD-V3\n",
			"semantic_contract": map[string]interface{}{
				"schema_version": "3.3.0",
				"app_id":         appID,
				"generated_by":   "agent:cloud",
				"product_profile": map[string]interface{}{
					"app_type": "marketplace",
				},
				"pages": []interface{}{
					map[string]interface{}{"key": "home", "name": "Home", "paths": []interface{}{"/"}},
				},
				"controls": []interface{}{
					map[string]interface{}{"evidence_id": "evi:control:home:btn_buy", "page_key": "home", "title": "Buy", "kind": "button"},
				},
			},
		})
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	origURL, origSecret, origApp := apiURLFlag, secretFlag, appIDFlag
	origForce := contextForce
	defer func() {
		apiURLFlag, secretFlag, appIDFlag, contextForce = origURL, origSecret, origApp, origForce
	}()
	apiURLFlag = srv.URL
	secretFlag = "test-secret"
	appIDFlag = appID
	contextForce = true

	out, err := captureJSON(t, func() error { return runContextPull(contextPullCmd, nil) })
	if err != nil {
		t.Fatalf("context pull v3 failed: %v", err)
	}
	if out["semantic_schema"] != "v3" || out["schema_version"] != "3.3.0" || out["pages_count"] != float64(1) {
		t.Fatalf("unexpected v3 pull report: %+v", out)
	}
	raw, err := os.ReadFile(semPath)
	if err != nil {
		t.Fatalf("expected v3 semantic file: %v", err)
	}
	var stored map[string]interface{}
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored["product_profile"] == nil || stored["controls"] == nil {
		t.Fatalf("v3 structured fields missing after pull: %s", string(raw))
	}
}
