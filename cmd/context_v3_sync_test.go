package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/evidence"
)

func TestContextApplyV3SyncsMarkdownAndEventsAndPushPrioritizesV3(t *testing.T) {
	tmpDir := t.TempDir()
	origWD, _ := os.Getwd()
	_ = os.Chdir(tmpDir)
	defer func() { _ = os.Chdir(origWD) }()

	appID := "app_v3_sync"
	_ = config.SaveLocalConfig(&config.LocalConfig{
		AppID:     appID,
		AppName:   "SyncApp",
		Framework: "react",
	}, tmpDir)

	_ = os.MkdirAll(filepath.Join(tmpDir, "src", "pages"), 0755)
	pageSrc := "import React from 'react';\nexport default function Home() {\n  return <button onClick={deploy}>Deploy Now</button>;\n}\n"
	_ = os.WriteFile(filepath.Join(tmpDir, "src", "pages", "home.tsx"), []byte(pageSrc), 0644)

	ctrlID := "evi:control:home:src/pages/home.tsx:3:btn_deploy_now"
	idx := &evidence.EvidenceIndex{
		SchemaVersion: evidence.SchemaVersion,
		AppID:         appID,
		Routes: []evidence.RouteEvidence{
			{EvidenceID: "evi:route:home", RoutePath: "/", FilePath: "src/pages/home.tsx"},
		},
		Controls: []evidence.ControlEvidence{{
			EvidenceID:  ctrlID,
			RoutePath:   "/",
			Tag:         "button",
			SourceLoc:   "src/pages/home.tsx:3",
			LineRange:   [2]int{3, 3},
			StaticText:  "Deploy Now",
			Handlers:    []evidence.HandlerEvidence{{Event: "click", HandlerExpr: "deploy"}},
			ContentHash: evidence.ComputeContentHash(ctrlID, "src/pages/home.tsx:3", "button", "Deploy Now", "deploy"),
		}},
	}
	evPath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".evidence.json")
	if err := evidence.SaveEvidenceIndex(idx, evPath); err != nil {
		t.Fatal(err)
	}

	v3Draft := agentproto.AgentSemanticInput{
		SchemaVersion: agentproto.SchemaVersionV3,
		AppID:         appID,
		GeneratedBy:   "agent:test",
		Pages: []agentproto.SemanticPage{{
			Key:         "home",
			Name:        "Deployment overview",
			Paths:       []string{"/"},
			UserNeed:    "Start a release in one step",
			Description: "Users review the selected version and start the production deployment.",
		}},
		ReadFiles: []agentproto.SemanticReadFile{{Path: "src/pages/home.tsx", Status: "read"}},
		Controls: []agentproto.SemanticControl{{
			EvidenceID: ctrlID,
			PageKey:    "home",
			Title:      "Start deployment with Deploy Now",
			Purpose:    "Build the application and publish the release to production.",
			Kind:       "button",
		}},
	}
	draftPath := filepath.Join(tmpDir, "draft.json")
	rawDraft, _ := json.MarshalIndent(v3Draft, "", "  ")
	if err := os.WriteFile(draftPath, rawDraft, 0644); err != nil {
		t.Fatal(err)
	}

	origApplyFile := contextApplyFile
	origApplyApp := contextApplyAppID
	origJSON := isJSONOutput
	defer func() {
		contextApplyFile = origApplyFile
		contextApplyAppID = origApplyApp
		isJSONOutput = origJSON
	}()
	contextApplyFile = draftPath
	contextApplyAppID = appID
	isJSONOutput = false

	if err := runContextApply(nil, nil); err != nil {
		t.Fatalf("runContextApply failed: %v", err)
	}

	// Authoritative .md must be rendered from V3
	mdData, err := os.ReadFile(contextgen.GetContextFilePath(appID, "", tmpDir))
	if err != nil {
		t.Fatalf("expected rendered markdown after apply: %v", err)
	}
	if !strings.Contains(string(mdData), "App Semantic Spec") || !strings.Contains(string(mdData), "Start deployment with Deploy Now") {
		t.Fatalf("expected V3 content in rendered .md, got:\n%s", string(mdData))
	}

	// Authoritative .events.json must be synced from V3
	evContractData, err := os.ReadFile(contextgen.EventContractPath(tmpDir, appID))
	if err != nil {
		t.Fatalf("expected synced .events.json after apply: %v", err)
	}
	var contract contextgen.EventContract
	if err := json.Unmarshal(evContractData, &contract); err != nil {
		t.Fatal(err)
	}
	if len(contract.Events) != 1 || contract.Events[0].Label != "Start deployment with Deploy Now" {
		t.Fatalf("expected synced V3 event definition, got %+v", contract.Events)
	}

	// Push must fail honestly on HTTP 500 instead of returning ok:true skipped:true
	srv500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"server error"}`))
	}))
	defer srv500.Close()

	origAPI := apiURLFlag
	origSecret := secretFlag
	defer func() {
		apiURLFlag = origAPI
		secretFlag = origSecret
	}()
	apiURLFlag = srv500.URL
	secretFlag = "test-secret"
	if err := runContextPush(nil, nil); err == nil {
		t.Fatalf("expected runContextPush to fail honestly on HTTP 500, got nil error")
	}

	// Push on 200 prioritizes V3 semantic_contract payload
	var capturedBody map[string]interface{}
	srv200 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&capturedBody)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"updated_at":"2026-11-21T12:00:00Z"}`))
	}))
	defer srv200.Close()
	apiURLFlag = srv200.URL
	if err := runContextPush(nil, nil); err != nil {
		t.Fatalf("expected runContextPush 200 to succeed: %v", err)
	}
	if capturedBody["semantic_contract"] == nil {
		t.Fatalf("expected context push to prioritize V3 semantic_contract payload, got keys: %#v", capturedBody)
	}
}
