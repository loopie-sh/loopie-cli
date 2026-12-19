package contextgen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/extractor"
)

func TestNormalizeControlIDStableAndUnique(t *testing.T) {
	inputs := []extractor.InteractiveElement{
		{Tag: "button", Label: "Café"},
		{Tag: "button", Label: "Café"},
		{Tag: "a", ClickHandler: "handleSignup"},
	}
	makeIDs := func() []string {
		seen := map[string]bool{}
		ids := make([]string, 0, len(inputs))
		for _, input := range inputs {
			ids = append(ids, NormalizeControlId(input, GenerateRoutePrefix("/users/[id]"), seen))
		}
		return ids
	}
	first, second := makeIDs(), makeIDs()
	if len(first) != 3 || first[0] != "btn_users_café" || first[1] != "btn_users_café_2" || first[2] != "btn_users_signup" {
		t.Fatalf("unexpected IDs: %#v", first)
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("IDs are not stable: %#v vs %#v", first, second)
		}
	}
	for _, id := range first {
		if id == "" || id == "[id]" || id == "@dashboard" {
			t.Fatalf("runtime value leaked into ID: %q", id)
		}
	}
}

func TestGenerateRoutePrefixStripsDynamicRouteSyntax(t *testing.T) {
	tests := map[string]string{
		"/users/[id]":                 "users",
		"/catalog/[countryCode]/item": "cata_item",
		"/@dashboard":                 "dashboard",
		"/orders/:orderId":            "orders",
	}
	for route, want := range tests {
		if got := GenerateRoutePrefix(route); got != want {
			t.Errorf("GenerateRoutePrefix(%q) = %q, want %q", route, got, want)
		}
		for _, runtimeToken := range []string{"[id]", "[countryCode]", ":orderId", "@dashboard"} {
			if strings.Contains(GenerateRoutePrefix(route), runtimeToken) {
				t.Errorf("runtime token %q leaked into prefix for %q", runtimeToken, route)
			}
		}
	}
}

func TestNormalizeControlIDPrefersExplicitStableID(t *testing.T) {
	id := NormalizeControlId(extractor.InteractiveElement{
		ID: "signupCta", Label: "Sign up with a changing caption",
	}, GenerateRoutePrefix("/pricing"), map[string]bool{})
	if id != "btn_pricing_signup_cta" {
		t.Fatalf("explicit stable ID was not preferred: %q", id)
	}
}

func TestControlItemExposesEventIDInSemanticJSON(t *testing.T) {
	control := ControlItem{ID: "btn_pricing_start", EventID: "btn_pricing_start"}
	data, err := json.Marshal(control)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"event_id":"btn_pricing_start"`) {
		t.Fatalf("semantic control JSON omitted event_id: %s", data)
	}
}

func TestEventContractPrefersExplicitControlEventID(t *testing.T) {
	contract := BuildEventContract("app_test", map[string]RouteDict{
		"/pricing": {ControlsByID: map[string]ControlItem{
			"legacy_control_key": {ID: "legacy_control_key", EventID: "btn_pricing_signup"},
		}},
	})
	if len(contract.Events) != 1 || contract.Events[0].EventID != "btn_pricing_signup" {
		t.Fatalf("explicit event ID was not used: %#v", contract.Events)
	}
}

func TestEventContractPreservesStaticSourceReference(t *testing.T) {
	contract := BuildEventContract("app_test", map[string]RouteDict{
		"/pricing": {ControlsByID: map[string]ControlItem{
			"btn_signup": {ID: "btn_signup", SourceLoc: "src/pages/pricing.tsx:42"},
		}},
	})
	if got := contract.Events[0].SourceRef; got != "src/pages/pricing.tsx:42" {
		t.Fatalf("source reference was not preserved: %q", got)
	}
}

func TestRuntimeRequiredEventGetsRuntimeSourceReference(t *testing.T) {
	contract := BuildEventContract("app_test", map[string]RouteDict{
		"/canvas": {ViewType: "canvas_workspace", ControlsByID: map[string]ControlItem{
			"btn_export": {ID: "btn_export", Tag: "canvas"},
		}},
	})
	if contract.Events[0].Status != "runtime_required" || contract.Events[0].Source != "runtime" || contract.Events[0].SourceRef != "runtime:///canvas/btn_export" {
		t.Fatalf("runtime source reference was not emitted: %#v", contract.Events[0])
	}
}

func TestNormalizeSourceLocRemovesProjectAbsolutePrefix(t *testing.T) {
	got := normalizeSourceLoc(`D:\workspace\demo\src\pages\pricing.tsx:42`, `D:\workspace\demo`)
	if got != "src/pages/pricing.tsx:42" {
		t.Fatalf("source location was not normalized: %q", got)
	}
}

func TestEventContractMatchesControls(t *testing.T) {
	routes := map[string]RouteDict{
		"/pricing": {ControlsByID: map[string]ControlItem{
			"btn_pricing_start": {ID: "btn_pricing_start", Tag: "button", Text: "Start trial", ConversionRole: "Core Conversion"},
			"btn_pricing_reset": {ID: "btn_pricing_reset", Tag: "button", Text: "Reset", ConversionRole: "Reset"},
		}},
	}
	contract := BuildEventContract("app_test", routes)
	if contract.Schema != EventContractSchema || contract.ContractVersion == "" || !strings.HasPrefix(contract.ContractVersion, "v1-") {
		t.Fatalf("invalid contract metadata: %#v", contract)
	}
	if stable := BuildEventContract("app_test", routes); stable.ContractVersion != contract.ContractVersion {
		t.Fatalf("contract version is not stable for identical input: %q != %q", stable.ContractVersion, contract.ContractVersion)
	}
	routes["/pricing"].ControlsByID["btn_pricing_start"] = ControlItem{ID: "btn_pricing_start", Tag: "button", Text: "Start now", ConversionRole: "Core Conversion"}
	if changed := BuildEventContract("app_test", routes); changed.ContractVersion == contract.ContractVersion {
		t.Fatalf("contract version did not change after event definition changed: %q", changed.ContractVersion)
	}
	routes["/pricing"].ControlsByID["btn_pricing_start"] = ControlItem{ID: "btn_pricing_start", Tag: "button", Text: "Start trial", ConversionRole: "Core Conversion"}
	if len(contract.Events) != 2 || contract.Events[0].EventID != "btn_pricing_reset" || contract.Events[1].EventID != "btn_pricing_start" {
		t.Fatalf("events are not deterministic: %#v", contract.Events)
	}
	if contract.Events[1].Status != "candidate" || len(contract.Events[1].SuccessEvents) != 0 {
		t.Fatalf("missing candidate semantics: %#v", contract.Events[1])
	}
	routes["/canvas"] = RouteDict{ViewType: "canvas_workspace", ControlsByID: map[string]ControlItem{
		"btn_canvas_export": {ID: "btn_canvas_export", Tag: "button", Text: "Export", ConversionRole: "Core Conversion"},
	}}
	canvasContract := BuildEventContract("app_test", routes)
	var canvasEvent EventDefinition
	for _, event := range canvasContract.Events {
		if event.EventID == "btn_canvas_export" {
			canvasEvent = event
			break
		}
	}
	if canvasEvent.Status != "runtime_required" {
		t.Fatalf("canvas events must require runtime binding: %#v", canvasEvent)
	}

	dir := t.TempDir()
	path, err := WriteEventContractTo(filepath.Join(dir, ".loopie", "contexts"), dir, "app_test", routes)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var decoded EventContract
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if filepath.Base(path) != "app_test.events.json" || len(decoded.Events) != 3 {
		t.Fatalf("unexpected output: %s %#v", path, decoded)
	}
}

func TestEventContractAppliesLegacyAliases(t *testing.T) {
	routes := map[string]RouteDict{"/pricing": {ControlsByID: map[string]ControlItem{
		"btn_pricing_signup": {ID: "btn_pricing_signup"},
	}}}
	contract := BuildEventContractWithAliases("app_test", routes, map[string]string{
		"btn_signup_start": "btn_pricing_signup",
		"btn_ignored":      "missing_event",
	})
	if len(contract.Events) != 1 || len(contract.Events[0].Replaces) != 1 || contract.Events[0].Replaces[0] != "btn_signup_start" || contract.Events[0].Compatibility != "alias" {
		t.Fatalf("legacy aliases were not applied safely: %#v", contract.Events)
	}
}

func TestWriteEventContractRejectsUnknownAliasTarget(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(EventAliasPath(dir)), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(EventAliasPath(dir), []byte(`{"btn_old":"missing_event"}`), 0644); err != nil {
		t.Fatal(err)
	}
	_, err := WriteEventContractTo(filepath.Join(dir, ".loopie", "contexts"), dir, "app_test", map[string]RouteDict{"/": {ControlsByID: map[string]ControlItem{
		"btn_current": {ID: "btn_current"},
	}}})
	if err == nil || !strings.Contains(err.Error(), "unknown event") {
		t.Fatalf("expected unknown alias target error, got %v", err)
	}
}

func TestWriteEventContractRejectsDuplicateExplicitEventIDs(t *testing.T) {
	dir := t.TempDir()
	_, err := WriteEventContractTo(filepath.Join(dir, ".loopie", "contexts"), dir, "app_test", map[string]RouteDict{
		"/pricing": {ControlsByID: map[string]ControlItem{
			"first":  {ID: "first", EventID: "btn_same"},
			"second": {ID: "second", EventID: "btn_same"},
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "duplicate or missing event id") {
		t.Fatalf("expected duplicate event ID error, got %v", err)
	}
}

func TestWriteEventContractReadsVersionedAliasManifest(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(EventAliasPath(dir)), 0755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"schema":"loopie-event-aliases-v1","aliases":{"btn_old":"btn_current"}}`
	if err := os.WriteFile(EventAliasPath(dir), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	path, err := WriteEventContractTo(filepath.Join(dir, ".loopie", "contexts"), dir, "app_test", map[string]RouteDict{"/": {ControlsByID: map[string]ControlItem{
		"btn_current": {ID: "btn_current"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"replaces": [
        "btn_old"`) {
		t.Fatalf("versioned alias was not emitted: %s", data)
	}
}

func TestWriteEventContractPreservesPreviousSourceIDAsAlias(t *testing.T) {
	dir := t.TempDir()
	routes := map[string]RouteDict{"/account": {ControlsByID: map[string]ControlItem{
		"current": {ID: "current", Text: "Orders", SourceLoc: "src/account-nav.tsx:80"},
	}}}
	path := EventContractPath(dir, "app_test")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	previous := EventContract{
		Schema: EventContractSchema, AppID: "app_test", ContractVersion: "v1-old",
		Events: []EventDefinition{{EventID: "btn_old_orders", Replaces: []string{"btn_older_orders"}, Page: "/account", Source: "static", SourceRef: "src/account-nav.tsx:80", Status: "candidate", Binding: EventBinding{}}},
	}
	data, err := json.Marshal(previous)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteEventContractTo(filepath.Join(dir, ".loopie", "contexts"), dir, "app_test", routes); err != nil {
		t.Fatal(err)
	}
	updated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var contract EventContract
	if err := json.Unmarshal(updated, &contract); err != nil {
		t.Fatal(err)
	}
	if len(contract.Events) != 1 || contract.Events[0].Compatibility != "alias" || len(contract.Events[0].Replaces) != 2 || contract.Events[0].Replaces[0] != "btn_old_orders" || contract.Events[0].Replaces[1] != "btn_older_orders" {
		t.Fatalf("previous source ID was not preserved as alias: %#v", contract.Events)
	}
}

func TestEventDefinitionConfidenceAndSuccessEvents(t *testing.T) {
	// Tier 1: data-loopie-label -> 0.95
	cLabel := ControlItem{ID: "btn_save", Text: "Save", Label: "save_button"}
	eLabel := BuildEventDefinition(cLabel, "/test")
	if eLabel.Confidence != 0.95 {
		t.Errorf("expected confidence 0.95 for labeled control, got %f", eLabel.Confidence)
	}

	// Tier 2: handler + text -> 0.85
	cHandler := ControlItem{ID: "btn_copy", Text: "Copy", Handler: "onCopy()"}
	eHandler := BuildEventDefinition(cHandler, "/test")
	if eHandler.Confidence != 0.85 {
		t.Errorf("expected confidence 0.85 for handler+text control, got %f", eHandler.Confidence)
	}

	// Tier 3: tag inference only -> 0.65
	cTag := ControlItem{ID: "input_1", Tag: "input"}
	eTag := BuildEventDefinition(cTag, "/test")
	if eTag.Confidence != 0.65 {
		t.Errorf("expected confidence 0.65 for tag inference control, got %f", eTag.Confidence)
	}

	// Tier 4: virtual/runtime -> 0.55
	cRuntime := ControlItem{ID: "btn_canvas_zoom", Tag: "virtual:canvas-control", Text: "Zoom"}
	eRuntime := BuildEventDefinition(cRuntime, "/test")
	if eRuntime.Confidence != 0.55 {
		t.Errorf("expected confidence 0.55 for runtime control, got %f", eRuntime.Confidence)
	}

	// success_events: must be empty array []
	cOec := ControlItem{ID: "btn_download", Text: "Download", ConversionRole: "Core Conversion"}
	eOec := BuildEventDefinition(cOec, "/test")
	if len(eOec.SuccessEvents) != 0 {
		t.Errorf("expected empty success_events array, got %#v", eOec.SuccessEvents)
	}
}
