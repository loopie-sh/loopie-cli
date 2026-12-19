package contextgen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/extractor"
)

func TestInferLegacyHintProvenanceAndFingerprint(t *testing.T) {
	btn := extractor.InteractiveElement{
		Tag:          "button",
		Text:         "Add to Cart",
		ClickHandler: "handleAddToCart",
	}

	hint := InferLegacyHint(btn, "Add item to cart")
	if hint == nil {
		t.Fatalf("expected non-nil LegacyHint")
	}
	if hint.Provenance != "heuristic_v1_legacy" {
		t.Errorf("expected provenance = 'heuristic_v1_legacy', got %q", hint.Provenance)
	}
	if hint.Role != "Core Conversion" {
		t.Errorf("expected role = 'Core Conversion', got %q", hint.Role)
	}
	if hint.Confidence != 0.50 {
		t.Errorf("expected conservative confidence 0.50, got %f", hint.Confidence)
	}
}

func TestControlItemAndMarkdownIncludesLegacyHintBanner(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a minimal project in tmpDir
	srcDir := filepath.Join(tmpDir, "src", "pages")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatal(err)
	}
	pageCode := `
import React from 'react';
export default function Home() {
  return (
    <div>
      <h1>Home Page</h1>
      <button onClick={() => {}} className="cart-btn">Add to Cart</button>
      <a href="/about">About Us</a>
    </div>
  );
}
`
	if err := os.WriteFile(filepath.Join(srcDir, "index.tsx"), []byte(pageCode), 0644); err != nil {
		t.Fatal(err)
	}

	appID := "app_test_legacy_hint"
	appName := "Test Legacy App"
	framework := "nextjs"

	res, err := GenerateProjectContextChecked(tmpDir, appID, appName, framework)
	if err != nil {
		t.Fatalf("GenerateProjectContextChecked failed: %v", err)
	}

	// 1. Verify Markdown file contains explicit legacy_hint declaration
	mdBytes, err := os.ReadFile(res.FilePath)
	if err != nil {
		t.Fatalf("failed to read markdown at %s: %v", res.FilePath, err)
	}
	mdContent := string(mdBytes)

	if !strings.Contains(mdContent, "heuristic_v1_legacy") {
		t.Errorf("expected markdown report to explicitly declare provenance 'heuristic_v1_legacy'")
	}
	if !strings.Contains(mdContent, "legacy_hint") {
		t.Errorf("expected markdown report to mention 'legacy_hint'")
	}
	if !strings.Contains(mdContent, "external agent") {
		t.Errorf("expected markdown report to declare need for external Agent / user confirmation")
	}

	// 2. Verify JSON UI dictionary contains legacy_hint on controls
	jsonBytes, err := os.ReadFile(res.JsonPath)
	if err != nil {
		t.Fatalf("failed to read json at %s: %v", res.JsonPath, err)
	}
	var dict UIDictionary
	if err := json.Unmarshal(jsonBytes, &dict); err != nil {
		t.Fatalf("failed to parse UIDictionary: %v", err)
	}

	foundControlWithLegacyHint := false
	for _, route := range dict.Routes {
		for _, ctrl := range route.ControlsByID {
			if ctrl.LegacyHint != nil {
				foundControlWithLegacyHint = true
				if ctrl.LegacyHint.Provenance != "heuristic_v1_legacy" {
					t.Errorf("expected ctrl.LegacyHint.Provenance = 'heuristic_v1_legacy', got %q", ctrl.LegacyHint.Provenance)
				}
			}
		}
	}
	if !foundControlWithLegacyHint {
		t.Errorf("expected at least one control with non-nil LegacyHint in UI dictionary")
	}

	// 3. Verify event contract carries legacy_hint with provenance
	eventBytes, err := os.ReadFile(res.EventPath)
	if err != nil {
		t.Fatalf("failed to read events at %s: %v", res.EventPath, err)
	}
	var eventContract EventContract
	if err := json.Unmarshal(eventBytes, &eventContract); err != nil {
		t.Fatalf("failed to parse EventContract: %v", err)
	}

	foundEventLegacyHint := false
	for _, ev := range eventContract.Events {
		if ev.LegacyHint != nil {
			foundEventLegacyHint = true
			if ev.LegacyHint.Provenance != "heuristic_v1_legacy" {
				t.Errorf("expected ev.LegacyHint.Provenance = 'heuristic_v1_legacy', got %q", ev.LegacyHint.Provenance)
			}
		}
	}
	if !foundEventLegacyHint {
		t.Errorf("expected at least one event with LegacyHint in event contract")
	}
}

func TestAssetProtectionPreventsSilentOverwrite(t *testing.T) {
	tmpDir := t.TempDir()
	contextsDir := filepath.Join(tmpDir, ".loopie", "contexts")
	if err := os.MkdirAll(contextsDir, 0755); err != nil {
		t.Fatal(err)
	}

	appID := "app_protect_test"

	// 1. Pre-populate existing verified event
	confirmedEvent := EventDefinition{
		EventID:      "btn_checkout_submit",
		Kind:         "control_action",
		Page:         "/checkout",
		Label:        "Submit Order",
		SemanticTags: []string{"confirmed_purchase"},
		Status:       "verified",
		Source:       "static",
		SourceRef:    "src/pages/checkout.tsx:45",
		Binding: EventBinding{
			DOMCandidates: []string{"button"},
		},
	}
	existingContract := EventContract{
		Schema:          EventContractSchema,
		AppID:           appID,
		ContractVersion: "v1-existing",
		Events:          []EventDefinition{confirmedEvent},
	}
	existingData, _ := json.MarshalIndent(existingContract, "", "  ")
	existingPath := filepath.Join(contextsDir, appID+".events.json")
	if err := os.WriteFile(existingPath, existingData, 0644); err != nil {
		t.Fatal(err)
	}

	// 2. Test Case A: New scan candidate has conflicting route / role
	conflictingRoutes := map[string]RouteDict{
		"/cart": {
			RoutePath: "/cart",
			Name:      "Cart",
			ControlsByID: map[string]ControlItem{
				"btn_checkout_submit": {
					ID:             "btn_checkout_submit",
					EventID:        "btn_checkout_submit",
					Tag:            "a", // Conflicts with previous button
					Text:           "Go to Checkout",
					Role:           "link",
					ConversionRole: "Navigation", // Conflicts with confirmed_purchase
					SourceLoc:      "src/pages/cart.tsx:10",
				},
			},
		},
	}

	// Write new event contract via WriteEventContractTo
	newPath, err := WriteEventContractTo(contextsDir, tmpDir, appID, conflictingRoutes)
	if err != nil {
		t.Fatalf("WriteEventContractTo failed: %v", err)
	}

	// Verify contract was written
	dataAfter, err := os.ReadFile(newPath)
	if err != nil {
		t.Fatalf("failed to read updated events file: %v", err)
	}
	var contractAfter EventContract
	if err := json.Unmarshal(dataAfter, &contractAfter); err != nil {
		t.Fatalf("failed to unmarshal updated contract: %v", err)
	}

	// The verified event must NOT have been silently overwritten!
	// It should be marked as pending_confirmation!
	var protectedEv *EventDefinition
	for i := range contractAfter.Events {
		if contractAfter.Events[i].EventID == "btn_checkout_submit" {
			protectedEv = &contractAfter.Events[i]
			break
		}
	}
	if protectedEv == nil {
		t.Fatalf("expected btn_checkout_submit to be preserved in contract")
	}
	if protectedEv.Status != "pending_confirmation" {
		t.Errorf("expected status 'pending_confirmation' on conflict, got %q", protectedEv.Status)
	}

	// 3. Verify .loopie/pending-conflicts.json was created with conflict record
	report, err := LoadPendingConflicts(tmpDir)
	if err != nil {
		t.Fatalf("expected conflict report to exist: %v", err)
	}
	if !report.HasUnresolvedConflicts {
		t.Errorf("expected HasUnresolvedConflicts = true")
	}
	if len(report.Conflicts) == 0 {
		t.Fatalf("expected at least 1 recorded conflict")
	}
	if report.Conflicts[0].AssetID != "btn_checkout_submit" {
		t.Errorf("expected conflict asset_id = 'btn_checkout_submit', got %q", report.Conflicts[0].AssetID)
	}
	if report.Conflicts[0].Status != "pending_confirmation" {
		t.Errorf("expected conflict status = 'pending_confirmation', got %q", report.Conflicts[0].Status)
	}
}

func TestAssetProtectionPreservesMissingConfirmedEvent(t *testing.T) {
	tmpDir := t.TempDir()
	contextsDir := filepath.Join(tmpDir, ".loopie", "contexts")
	if err := os.MkdirAll(contextsDir, 0755); err != nil {
		t.Fatal(err)
	}

	appID := "app_missing_test"

	// Existing verified event
	confirmedEvent := EventDefinition{
		EventID:   "btn_important_action",
		Kind:      "control_action",
		Page:      "/settings",
		Label:     "Delete Account",
		Status:    "verified",
		SourceRef: "src/pages/settings.tsx:88",
	}
	existingContract := EventContract{
		Schema:          EventContractSchema,
		AppID:           appID,
		ContractVersion: "v1-existing",
		Events:          []EventDefinition{confirmedEvent},
	}
	existingData, _ := json.MarshalIndent(existingContract, "", "  ")
	existingPath := filepath.Join(contextsDir, appID+".events.json")
	if err := os.WriteFile(existingPath, existingData, 0644); err != nil {
		t.Fatal(err)
	}

	// New scan does NOT detect btn_important_action at all (only has unrelated btn_save)
	newRoutes := map[string]RouteDict{
		"/settings": {
			RoutePath: "/settings",
			Name:      "Settings",
			ControlsByID: map[string]ControlItem{
				"btn_save": {
					ID:        "btn_save",
					EventID:   "btn_save",
					Tag:       "button",
					Text:      "Save",
					SourceLoc: "src/pages/settings.tsx:20",
				},
			},
		},
	}

	newPath, err := WriteEventContractTo(contextsDir, tmpDir, appID, newRoutes)
	if err != nil {
		t.Fatalf("WriteEventContractTo failed: %v", err)
	}

	dataAfter, _ := os.ReadFile(newPath)
	var contractAfter EventContract
	_ = json.Unmarshal(dataAfter, &contractAfter)

	// Must retain btn_important_action as pending_confirmation rather than silently deleting it
	found := false
	for _, ev := range contractAfter.Events {
		if ev.EventID == "btn_important_action" {
			found = true
			if ev.Status != "pending_confirmation" {
				t.Errorf("expected missing confirmed event status = 'pending_confirmation', got %q", ev.Status)
			}
		}
	}
	if !found {
		t.Errorf("confirmed event was silently deleted from contract!")
	}
}

func TestProtectExistingAssetsSecondRunPreservesPendingAndAvoidsEmptyReport(t *testing.T) {
	tmpDir := t.TempDir()
	contextsDir := filepath.Join(tmpDir, ".loopie", "contexts")
	_ = os.MkdirAll(contextsDir, 0755)
	appID := "app_protect_2nd"

	// Case 1: Clean run with 0 conflicts must NOT create empty .loopie/pending-conflicts.json
	cleanRoutes := map[string]RouteDict{
		"/": {RoutePath: "/", Name: "Home", ControlsByID: map[string]ControlItem{
			"btn_go": {ID: "btn_go", EventID: "btn_go", Tag: "button", Text: "Go", SourceLoc: "src/App.tsx:5"},
		}},
	}
	if _, err := WriteEventContractTo(contextsDir, tmpDir, appID, cleanRoutes); err != nil {
		t.Fatalf("WriteEventContractTo clean failed: %v", err)
	}
	if _, err := os.Stat(PendingConflictsPath(tmpDir)); !os.IsNotExist(err) {
		t.Fatalf("expected no pending-conflicts.json when there are 0 conflicts, err=%v", err)
	}

	// Case 2: Mark btn_legacy as verified, drop it on run 1 (becomes pending_confirmation), then rescan on run 2 -> must NOT be deleted!
	existingContract := EventContract{
		Schema: EventContractSchema, AppID: appID, ContractVersion: "v1-init",
		Events: []EventDefinition{{
			EventID: "btn_legacy_confirmed", Kind: "control_action", Page: "/", Label: "Legacy",
			SourceRef: "src/App.tsx:99", Status: "verified",
		}},
	}
	raw, _ := json.MarshalIndent(existingContract, "", "  ")
	_ = os.WriteFile(filepath.Join(contextsDir, appID+".events.json"), raw, 0644)

	if _, err := WriteEventContractTo(contextsDir, tmpDir, appID, cleanRoutes); err != nil {
		t.Fatalf("run 1 failed: %v", err)
	}
	if _, err := WriteEventContractTo(contextsDir, tmpDir, appID, cleanRoutes); err != nil {
		t.Fatalf("run 2 failed: %v", err)
	}
	afterRaw, err := os.ReadFile(filepath.Join(contextsDir, appID+".events.json"))
	if err != nil {
		t.Fatal(err)
	}
	var after EventContract
	_ = json.Unmarshal(afterRaw, &after)
	retained := false
	for _, ev := range after.Events {
		if ev.EventID == "btn_legacy_confirmed" && ev.Status == "pending_confirmation" {
			retained = true
		}
	}
	if !retained {
		t.Fatalf("expected pending_confirmation event to survive second rescan, got %+v", after.Events)
	}
}

func TestGenerateProjectContextProtectsUserEditedMarkdown(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(tmpDir, "src", "pages"), 0755)
	_ = os.WriteFile(filepath.Join(tmpDir, "src", "pages", "index.tsx"), []byte(`export default function Home() { return <button>Launch</button>; }`), 0644)
	appID := "app_md_protect"

	res1, err := GenerateProjectContextChecked(tmpDir, appID, "MyApp", "nextjs")
	if err != nil {
		t.Fatalf("first generate failed: %v", err)
	}
	customContent := "# My Custom Verified Context\nUser edits must survive rescans.\n"
	if err := os.WriteFile(res1.FilePath, []byte(customContent), 0644); err != nil {
		t.Fatal(err)
	}

	if _, err := GenerateProjectContextChecked(tmpDir, appID, "MyApp", "nextjs"); err != nil {
		t.Fatalf("second generate failed: %v", err)
	}
	gotMD, err := os.ReadFile(res1.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotMD) != customContent {
		t.Fatalf("user-edited markdown was overwritten! got:\n%s", string(gotMD))
	}
	generatedCandidate := filepath.Join(filepath.Dir(res1.FilePath), appID+".generated.md")
	if _, err := os.Stat(generatedCandidate); err != nil {
		t.Fatalf("expected fallback %s to be written when .md is protected: %v", generatedCandidate, err)
	}
}
