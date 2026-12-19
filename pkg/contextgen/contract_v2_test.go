package contextgen

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func sampleV2Bundle(appID string) *SemanticBundle {
	return &SemanticBundle{
		Schema:         SemanticBundleSchema,
		AppID:          appID,
		SchemaVersion:  "4.0.0",
		DictVersion:    "4.0.0",
		ContextVersion: "ctx-4.0.0-dup000000001",
		Routes: []BundleRoute{
			{RouteTemplate: "/store/:category", PageKey: "store", Name: "Products"},
			{RouteTemplate: "/checkout", PageKey: "checkout", Name: "Checkout"},
		},
		Bindings: []BundleBinding{
			{
				SemanticEventID: "store_buy",
				Kind:            "control_action",
				RouteTemplate:   "/store/:category",
				Label:           "Buy now",
				Anchors: BundleAnchors{
					DataLoopieID:  "buy",
					Text:          "Buy now",
					Role:          "button",
					Scope:         "checkout",
					DOMCandidates: []string{"button"},
				},
				Status: "active",
			},
			{
				SemanticEventID: "store_buy_second",
				Kind:            "control_action",
				RouteTemplate:   "/store/:category",
				Label:           "Buy now (second item)",
				Anchors: BundleAnchors{
					Text:          "Buy now",
					Role:          "button",
					ObjectID:      "sku-2",
					State:         "available",
					DOMCandidates: []string{"button"},
				},
				Status: "active",
			},
			{
				SemanticEventID: "checkout_pay",
				Kind:            "control_action",
				RouteTemplate:   "/checkout",
				Label:           "Pay",
				Anchors: BundleAnchors{
					AriaLabel:     "pay-now",
					Text:          "Pay",
					Role:          "button",
					DOMCandidates: []string{"button"},
				},
				Status: "active",
			},
			{
				SemanticEventID: "checkout_back",
				Kind:            "navigation",
				RouteTemplate:   "/checkout",
				Label:           "Return to cart",
				Anchors: BundleAnchors{
					DataLoopieID:  "back-to-cart",
					Text:          "Return to cart",
					Role:          "link",
					DOMCandidates: []string{"a"},
				},
				Status: "active",
			},
		},
		Aliases: map[string]string{"legacy_buy": "store_buy"},
	}
}

func TestContractV2ExportProducesStrictSdkShape(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "dist", "loopie.event-contract.json")
	res, err := ExportAndArchiveBundleAs(dir, sampleV2Bundle("app_demo_a33"), outPath, true, true)
	if err != nil {
		t.Fatalf("export v2 contract: %v", err)
	}
	raw, err := os.ReadFile(res.OutputPath)
	if err != nil {
		t.Fatalf("read v2 contract: %v", err)
	}

	var contract ContractV2
	if err := json.Unmarshal(raw, &contract); err != nil {
		t.Fatalf("unmarshal v2 contract: %v", err)
	}
	if contract.Schema != "loopie-event-contract-v2" || contract.SchemaVersion != "2" {
		t.Fatalf("unexpected schema header: %+v", contract)
	}
	if contract.AppID == "" || contract.ContextVersion == "" || contract.ContentHash == "" || contract.GeneratedAt == "" {
		t.Fatalf("missing required v2 header fields: %+v", contract)
	}
	if len(contract.Pages) != 2 {
		t.Fatalf("expected 2 pages, got %d", len(contract.Pages))
	}
	for _, page := range contract.Pages {
		if !strings.HasPrefix(page.PathTemplate, "/") {
			t.Fatalf("path_template must start with '/': %q", page.PathTemplate)
		}
		if page.PageKey == "" || page.Name == "" {
			t.Fatalf("page_key/name must be populated: %+v", page)
		}
	}

	// Anchor whitelist must be strictly enforced and derived link roles must be dropped.
	var decoded map[string]interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"test_id": true, "aria_label": true, "text": true, "tag": true, "role": true, "ordinal": true, "object_id": true, "state": true, "scope": true}
	seenBack := false
	for _, p := range decoded["pages"].([]interface{}) {
		page := p.(map[string]interface{})
		for _, b := range page["bindings"].([]interface{}) {
			binding := b.(map[string]interface{})
			anchor := binding["anchor"].(map[string]interface{})
			for key := range anchor {
				if !allowed[key] {
					t.Fatalf("illegal anchor key %q emitted for %v", key, binding["semantic_event_id"])
				}
			}
			if binding["semantic_event_id"] == "checkout_back" {
				seenBack = true
				if _, hasRole := anchor["role"]; hasRole {
					t.Fatalf("derived role for <a> must not be emitted: %+v", anchor)
				}
				if anchor["test_id"] != "back-to-cart" || anchor["tag"] != "a" {
					t.Fatalf("unexpected checkout_back anchor: %+v", anchor)
				}
			}
		}
	}
	if !seenBack {
		t.Fatalf("checkout_back binding missing from export")
	}

	if vErrs := ValidateContractV2(&contract); len(vErrs) > 0 {
		t.Fatalf("exported contract failed strict validation: %+v", vErrs)
	}

	// v2 -> internal -> v2 must survive a round-trip (used by --input revalidation).
	restored, _ := BuildContractV2WithReport(BundleFromContractV2(&contract))
	if len(restored.Pages) != len(contract.Pages) {
		t.Fatalf("round-trip lost pages: %d vs %d", len(restored.Pages), len(contract.Pages))
	}
}

func TestContractV2ActiveFileRemainsHistoricallyDecodable(t *testing.T) {
	dir := t.TempDir()
	appID := "app_demo_trace"
	res, err := ExportAndArchiveBundleAs(dir, sampleV2Bundle(appID), DefaultBundlePath(dir, appID), true, true)
	if err != nil {
		t.Fatalf("export v2 contract: %v", err)
	}
	// Simulate a deployment where only the v2 single file survived (archive removed).
	if err := os.RemoveAll(SemanticArchiveDir(dir, appID)); err != nil {
		t.Fatal(err)
	}
	bundles, idx, err := LoadArchivedBundles(dir, appID)
	if err != nil {
		t.Fatalf("LoadArchivedBundles: %v", err)
	}
	if idx != nil {
		t.Fatalf("expected archive index to be absent, got %+v", idx)
	}
	if len(bundles) != 1 {
		t.Fatalf("expected the v2 deployment file to decode into 1 bundle, got %d", len(bundles))
	}
	if bundles[0].ContextVersion != res.Bundle.ContextVersion || len(bundles[0].Bindings) != len(res.Bundle.Bindings) {
		t.Fatalf("v2 file decoded with wrong semantics: %+v", bundles[0])
	}
}

func TestContractV2ValidateRejectsWeakAnchorsAndBadOrdinals(t *testing.T) {
	c := &ContractV2{
		Schema:         EventContractV2Schema,
		SchemaVersion:  EventContractV2SchemaVersion,
		AppID:          "app_demo",
		ContextVersion: "ctx-4.0.0-abcdef123456",
		Pages: []ContractV2Page{{
			PathTemplate: "/x",
			Bindings: []ContractV2Binding{
				{SemanticEventID: "tag_only", Anchor: ContractV2Anchor{Tag: "button"}},
				{SemanticEventID: "bad_ordinal", Anchor: ContractV2Anchor{Text: "Go", Ordinal: intPtr(-1)}},
				{SemanticEventID: strings.Repeat("a", 129), Anchor: ContractV2Anchor{Text: "Long"}},
			},
		}},
	}
	errs := ValidateContractV2(c)
	codes := make(map[string]bool, len(errs))
	for _, e := range errs {
		codes[e.Code] = true
	}
	for _, want := range []string{"WEAK_ANCHOR", "INVALID_ORDINAL", "INVALID_EVENT_ID"} {
		if !codes[want] {
			t.Fatalf("expected validation code %q, got %+v", want, errs)
		}
	}
}

func intPtr(v int) *int { return &v }

// TestContractV2RealSdkParseContract feeds the real Go export into the real SDK
// parseContract()/matchClick() implementation shipped in ref/sc_probe.ts.
func TestContractV2RealSdkParseContract(t *testing.T) {
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node executable not available; real SDK parseContract proof requires node")
	}
	refDir, err := filepath.Abs(filepath.Join("..", "..", "..", "ref"))
	if err != nil {
		t.Fatal(err)
	}
	probe := filepath.Join(refDir, "probe_go.mjs")
	if _, err := os.Stat(probe); err != nil {
		t.Skipf("real SDK probe not available at %s: %v", probe, err)
	}

	dir := t.TempDir()
	outPath := filepath.Join(dir, "contract_v2_from_go.json")
	if _, err := ExportAndArchiveBundleAs(dir, sampleV2Bundle("app_demo_a33"), outPath, false, true); err != nil {
		t.Fatalf("export v2 contract: %v", err)
	}
	// Optional artifact hand-off so release verification can replay the exact bytes
	// through ref/probe_go.mjs outside the test process.
	if dst := os.Getenv("A33_CONTRACT_OUT"); dst != "" {
		data, rErr := os.ReadFile(outPath)
		if rErr != nil {
			t.Fatalf("read exported contract for artifact: %v", rErr)
		}
		if mkErr := os.MkdirAll(filepath.Dir(dst), 0755); mkErr != nil {
			t.Fatalf("create artifact dir: %v", mkErr)
		}
		if wErr := os.WriteFile(dst, data, 0644); wErr != nil {
			t.Fatalf("write artifact: %v", wErr)
		}
	}

	cmd := exec.Command(nodePath, probe, outPath)
	cmd.Dir = refDir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node probe failed: %v\n%s", err, output)
	}

	var parsed struct {
		ParseOK bool       `json:"parse_ok"`
		Version string     `json:"version"`
		Matches [][]string `json:"matches"`
	}
	if err := json.Unmarshal(output, &parsed); err != nil {
		t.Fatalf("parse node probe output: %v\n%s", err, output)
	}
	if !parsed.ParseOK {
		t.Fatalf("real SDK parseContract rejected the Go export:\n%s", output)
	}
	if parsed.Version == "" {
		t.Fatalf("real SDK parsed an empty context_version:\n%s", output)
	}
	want := map[string]string{
		"/store/shirts#1 scoped test_id": "store_buy",
		"/store/shirts#2 ordinal+object": "store_buy_second",
		"/checkout#py aria_label":        "checkout_pay",
		"/checkout#bk navigation":        "checkout_back",
		"/checkout#neg unknown control":  "no_candidate",
	}
	for _, m := range parsed.Matches {
		if len(m) != 2 {
			continue
		}
		expected, ok := want[m[0]]
		if !ok {
			continue
		}
		if m[1] != expected {
			t.Fatalf("matchClick %q expected %q, got %q\n%s", m[0], expected, m[1], output)
		}
		delete(want, m[0])
	}
	if len(want) > 0 {
		t.Fatalf("probe did not report all expected cases, missing: %v\n%s", want, output)
	}
}

func TestContractV2DuplicateIdenticalAnchorsNoFallbackOrdinalAndReportedSkipped(t *testing.T) {
	b := &SemanticBundle{
		Schema:         SemanticBundleSchema,
		AppID:          "app_dup_ordinal",
		SchemaVersion:  "4.0.0",
		DictVersion:    "4.0.0",
		ContextVersion: "ctx-4.0.0-dup000000001",
		Routes:         []BundleRoute{{RouteTemplate: "/cart", PageKey: "cart", Name: "Cart"}},
		Bindings: []BundleBinding{
			{
				SemanticEventID: "buy_b",
				Kind:            "control_action",
				RouteTemplate:   "/cart",
				Label:           "Buy",
				Anchors:         BundleAnchors{Text: "Buy", DOMCandidates: []string{"button"}, Role: "button"},
			},
			{
				SemanticEventID: "buy_a",
				Kind:            "control_action",
				RouteTemplate:   "/cart",
				Label:           "Buy",
				Anchors:         BundleAnchors{Text: "Buy", DOMCandidates: []string{"button"}, Role: "button"},
			},
			{
				SemanticEventID: "checkout_ok",
				Kind:            "control_action",
				RouteTemplate:   "/cart",
				Label:           "Checkout",
				Anchors:         BundleAnchors{DataLoopieID: "checkout-btn", Text: "Checkout", DOMCandidates: []string{"button"}, Role: "button"},
			},
		},
	}
	contract, skipped := BuildContractV2WithReport(b)
	if len(skipped) != 2 {
		t.Fatalf("expected 2 skipped duplicate bindings, got %v", skipped)
	}
	for _, p := range contract.Pages {
		for _, bd := range p.Bindings {
			if bd.Anchor.Ordinal != nil {
				t.Fatalf("binding %q unexpectedly received fabricated fallback ordinal %d", bd.SemanticEventID, *bd.Anchor.Ordinal)
			}
			if bd.SemanticEventID == "buy_a" || bd.SemanticEventID == "buy_b" {
				t.Fatalf("ambiguous binding %q should not have been emitted with fabricated ordinal", bd.SemanticEventID)
			}
		}
	}
	if errs := ValidateContractV2(contract); len(errs) != 0 {
		t.Fatalf("expected valid contract after omitting ambiguous bindings, got %v", errs)
	}
}

func TestContractV2ExplicitOrdinalPreservedAcrossRoundTrip(t *testing.T) {
	ord := 2
	orig := &ContractV2{
		Schema:         EventContractV2Schema,
		SchemaVersion:  EventContractV2SchemaVersion,
		AppID:          "app_ord_rt",
		ContextVersion: "ctx-4.0.0-112233445566",
		DictVersion:    "4.0.0",
		Pages: []ContractV2Page{
			{
				PathTemplate: "/items",
				PageKey:      "items",
				Name:         "Items",
				Bindings: []ContractV2Binding{
					{
						SemanticEventID: "item_buy_third",
						Kind:            "control_action",
						Label:           "Buy",
						Status:          "active",
						Anchor: ContractV2Anchor{
							Tag:     "button",
							Role:    "button",
							Text:    "Buy",
							Ordinal: &ord,
						},
					},
				},
			},
		},
		Aliases: map[string]string{},
	}
	bundle := BundleFromContractV2(orig)
	roundTripped, skipped := BuildContractV2WithReport(bundle)
	if len(skipped) != 0 {
		t.Fatalf("unexpected skipped bindings: %v", skipped)
	}
	if len(roundTripped.Pages) != 1 || len(roundTripped.Pages[0].Bindings) != 1 {
		t.Fatalf("unexpected page/binding count after round trip: %+v", roundTripped.Pages)
	}
	gotOrd := roundTripped.Pages[0].Bindings[0].Anchor.Ordinal
	if gotOrd == nil || *gotOrd != 2 {
		t.Fatalf("expected explicit ordinal=2 preserved across round trip, got %v", gotOrd)
	}
}

func TestContractV2EmittedBindingsCountMatchesContract(t *testing.T) {
	tmp := t.TempDir()
	outFile := filepath.Join(tmp, "out.events.json")
	b := &SemanticBundle{
		Schema:         SemanticBundleSchema,
		AppID:          "app_count_check",
		SchemaVersion:  "4.0.0",
		DictVersion:    "4.0.0",
		ContextVersion: "ctx-4.0.0-dup000000001",
		Routes:         []BundleRoute{{RouteTemplate: "/pricing", PageKey: "pricing", Name: "Pricing"}},
		Bindings: []BundleBinding{
			{
				SemanticEventID: "dup_1",
				Kind:            "control_action",
				RouteTemplate:   "/pricing",
				Label:           "Select",
				Anchors:         BundleAnchors{Text: "Select", DOMCandidates: []string{"button"}, Role: "button"},
			},
			{
				SemanticEventID: "dup_2",
				Kind:            "control_action",
				RouteTemplate:   "/pricing",
				Label:           "Select",
				Anchors:         BundleAnchors{Text: "Select", DOMCandidates: []string{"button"}, Role: "button"},
			},
			{
				SemanticEventID: "contact_sales",
				Kind:            "control_action",
				RouteTemplate:   "/pricing",
				Label:           "Contact Sales",
				Anchors:         BundleAnchors{DataLoopieID: "contact-sales", Text: "Contact Sales", DOMCandidates: []string{"button"}, Role: "button"},
			},
		},
	}
	res, err := ExportAndArchiveBundleAs(tmp, b, outFile, false, true)
	if err != nil {
		t.Fatalf("ExportAndArchiveBundleAs failed: %v", err)
	}
	if res.EmittedBindingsCount != 1 {
		t.Fatalf("expected EmittedBindingsCount=1, got %d", res.EmittedBindingsCount)
	}
	if len(res.SkippedBindings) != 2 {
		t.Fatalf("expected 2 SkippedBindings, got %v", res.SkippedBindings)
	}
}
