package contextgen

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sampleValidBundle(appID string) *SemanticBundle {
	return &SemanticBundle{
		Schema:        SemanticBundleSchema,
		AppID:         appID,
		SchemaVersion: "4.0.0",
		DictVersion:   "2026.12.07",
		Routes: []BundleRoute{
			{RouteTemplate: "/", PageKey: "home", Name: "Home"},
			{RouteTemplate: "/orders/:id", PageKey: "order_detail", Name: "Order Detail"},
		},
		Bindings: []BundleBinding{
			{
				SemanticEventID: "home_btn_checkout",
				EvidenceID:      "evi:control:home:btn_checkout",
				Kind:            "control_action",
				RouteTemplate:   "/",
				Label:           "Checkout now",
				Purpose:         "Submit the cart and proceed to checkout",
				Anchors: BundleAnchors{
					DataLoopieID:  "checkout-primary",
					Role:          "button",
					Name:          "Checkout now",
					Text:          "Checkout now",
					DOMCandidates: []string{"button"},
				},
				StateGuards: []BundleStateGuard{
					{AuthState: "authenticated", ExcludeDisabled: true},
				},
				Replaces: []string{"legacy_checkout_click"},
				Status:   "active",
			},
			{
				SemanticEventID: "order_btn_cancel",
				EvidenceID:      "evi:control:order_detail:btn_cancel",
				Kind:            "control_action",
				RouteTemplate:   "/orders/:id",
				Label:           "Cancel order",
				Purpose:         "Cancel the unpaid order",
				Anchors: BundleAnchors{
					Role:          "button",
					Text:          "Cancel order",
					Selector:      "[data-action='cancel-order']",
					DOMCandidates: []string{"button"},
				},
				Status: "active",
			},
		},
		Aliases: map[string]string{
			"legacy_checkout_click": "home_btn_checkout",
		},
	}
}

func TestSemanticBundleExportArchiveAndIdempotency(t *testing.T) {
	dir := t.TempDir()
	appID := "app_bundle_test"
	outPath := filepath.Join(dir, "dist", "loopie.bundle.json")

	// 1. First export
	res1, err := ExportAndArchiveBundleAs(dir, sampleValidBundle(appID), outPath, true, false)
	if err != nil {
		t.Fatalf("first ExportAndArchiveBundle failed: %v", err)
	}
	if res1.Idempotent {
		t.Fatalf("expected first export Idempotent=false")
	}
	if !strings.HasPrefix(res1.Bundle.ContentHash, "sha256:") {
		t.Fatalf("expected sha256 content_hash, got %q", res1.Bundle.ContentHash)
	}
	if res1.Bundle.ContextVersion == "" {
		t.Fatalf("expected non-empty context_version")
	}
	if res1.GzipBytes <= 0 || !res1.WithinGzipBudget {
		t.Fatalf("expected positive gzip bytes within 12KB budget, got %d (within=%v)", res1.GzipBytes, res1.WithinGzipBudget)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("expected output bundle file at %s: %v", outPath, err)
	}
	if _, err := os.Stat(res1.ArchiveIndexPath); err != nil {
		t.Fatalf("expected archive index at %s: %v", res1.ArchiveIndexPath, err)
	}

	// 2. Re-run with identical content -> must be idempotent, no duplicate archive index entries
	res2, err := ExportAndArchiveBundleAs(dir, sampleValidBundle(appID), outPath, true, false)
	if err != nil {
		t.Fatalf("second ExportAndArchiveBundle failed: %v", err)
	}
	if !res2.Idempotent {
		t.Fatalf("expected second identical export to be idempotent")
	}
	if res2.Bundle.ContentHash != res1.Bundle.ContentHash {
		t.Fatalf("expected identical content_hash, got %q vs %q", res2.Bundle.ContentHash, res1.Bundle.ContentHash)
	}
	if res2.Bundle.ContextVersion != res1.Bundle.ContextVersion {
		t.Fatalf("expected identical context_version, got %q vs %q", res2.Bundle.ContextVersion, res1.Bundle.ContextVersion)
	}

	bundles, idx, err := LoadArchivedBundles(dir, appID)
	if err != nil {
		t.Fatalf("LoadArchivedBundles failed: %v", err)
	}
	if idx == nil || len(idx.Versions) != 1 || len(bundles) != 1 {
		t.Fatalf("expected exactly 1 archived version after idempotent rerun, got idx=%+v bundles=%d", idx, len(bundles))
	}

	// 3. Export a new semantic revision -> archive keeps both versions
	v2 := sampleValidBundle(appID)
	v2.Bindings[0].Label = "Checkout now (updated)"
	res3, err := ExportAndArchiveBundleAs(dir, v2, outPath, true, false)
	if err != nil {
		t.Fatalf("v2 ExportAndArchiveBundle failed: %v", err)
	}
	if res3.Idempotent {
		t.Fatalf("expected v2 export Idempotent=false")
	}
	if res3.Bundle.ContentHash == res1.Bundle.ContentHash {
		t.Fatalf("expected v2 content_hash to differ from v1")
	}
	bundles2, idx2, err := LoadArchivedBundles(dir, appID)
	if err != nil {
		t.Fatalf("LoadArchivedBundles v2 failed: %v", err)
	}
	if idx2 == nil || len(idx2.Versions) != 2 || len(bundles2) != 2 {
		t.Fatalf("expected 2 archived versions after v2 export, got idx=%+v bundles=%d", idx2, len(bundles2))
	}
}

func TestSemanticBundleValidationRejectsInvalidAndPreservesExistingFile(t *testing.T) {
	dir := t.TempDir()
	appID := "app_bundle_guard"
	outPath := filepath.Join(dir, "dist", "loopie.bundle.json")

	// Seed valid bundle first
	validRes, err := ExportAndArchiveBundleAs(dir, sampleValidBundle(appID), outPath, true, false)
	if err != nil {
		t.Fatalf("seed valid bundle failed: %v", err)
	}
	origBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read seeded bundle: %v", err)
	}
	origIdxBytes, err := os.ReadFile(validRes.ArchiveIndexPath)
	if err != nil {
		t.Fatalf("read seeded index: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(b *SemanticBundle)
	}{
		{
			name: "duplicate_event_id",
			mutate: func(b *SemanticBundle) {
				b.Bindings[1].SemanticEventID = b.Bindings[0].SemanticEventID
			},
		},
		{
			name: "ambiguous_alias_two_owners",
			mutate: func(b *SemanticBundle) {
				b.Bindings[1].Aliases = []string{"legacy_checkout_click"}
			},
		},
		{
			name: "dangling_top_level_alias",
			mutate: func(b *SemanticBundle) {
				b.Aliases["orphan_old"] = "non_existent_event"
			},
		},
		{
			name: "ambiguous_data_loopie_id_same_route",
			mutate: func(b *SemanticBundle) {
				b.Bindings[1].RouteTemplate = "/"
				b.Bindings[1].Anchors.DataLoopieID = "checkout-primary"
				b.Bindings[1].StateGuards = b.Bindings[0].StateGuards
			},
		},
		{
			name: "invalid_route_template",
			mutate: func(b *SemanticBundle) {
				b.Routes[0].RouteTemplate = "no-leading-slash"
			},
		},
		{
			name: "missing_anchors",
			mutate: func(b *SemanticBundle) {
				b.Bindings[0].Anchors = BundleAnchors{}
			},
		},
		{
			name: "tampered_content_hash",
			mutate: func(b *SemanticBundle) {
				b.ContentHash = "sha256:deadbeef"
			},
		},
		{
			name: "invalid_state_guard_auth",
			mutate: func(b *SemanticBundle) {
				b.Bindings[0].StateGuards = []BundleStateGuard{{AuthState: "superadmin"}}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := sampleValidBundle(appID)
			tc.mutate(bad)
			_, err := ExportAndArchiveBundleAs(dir, bad, outPath, true, false)
			if err == nil {
				t.Fatalf("expected validation failure for %s, got nil", tc.name)
			}
			var valFail *BundleValidationFailure
			if !errors.As(err, &valFail) || len(valFail.Errors) == 0 {
				t.Fatalf("expected BundleValidationFailure for %s, got %T: %v", tc.name, err, err)
			}

			// Verify existing valid output file and archive index were NOT overwritten
			afterBytes, rErr := os.ReadFile(outPath)
			if rErr != nil {
				t.Fatalf("read output after failure: %v", rErr)
			}
			if string(afterBytes) != string(origBytes) {
				t.Fatalf("existing valid bundle file was overwritten on invalid contract (%s)", tc.name)
			}
			afterIdxBytes, iErr := os.ReadFile(validRes.ArchiveIndexPath)
			if iErr != nil {
				t.Fatalf("read index after failure: %v", iErr)
			}
			if string(afterIdxBytes) != string(origIdxBytes) {
				t.Fatalf("existing archive index was modified on invalid contract (%s)", tc.name)
			}
		})
	}

	// Sanity check seeded bundle still parses cleanly
	var check SemanticBundle
	if err := json.Unmarshal(origBytes, &check); err != nil || check.ContentHash != validRes.Bundle.ContentHash {
		t.Fatalf("seeded bundle corrupted: %v", err)
	}
}

func TestExportAndArchiveBundle_SameVersionDifferentContentConflict(t *testing.T) {
	dir := t.TempDir()
	appID := "app_conflict_test"
	outPath := filepath.Join(dir, ".loopie", "contexts", appID+".bundle.json")

	first := sampleValidBundle(appID)
	first.ContextVersion = "v-manual-1"
	firstRes, err := ExportAndArchiveBundleAs(dir, first, outPath, true, false)
	if err != nil {
		t.Fatalf("initial export failed: %v", err)
	}
	origSnapshot, err := os.ReadFile(firstRes.ArchiveFilePath)
	if err != nil {
		t.Fatalf("read initial snapshot: %v", err)
	}

	second := sampleValidBundle(appID)
	second.ContextVersion = "v-manual-1"
	second.Bindings[0].Label = "Modified Checkout CTA"
	second.ContentHash = ""
	_, err = ExportAndArchiveBundleAs(dir, second, outPath, true, false)
	if err == nil {
		t.Fatalf("expected CONTEXT_VERSION_CONFLICT error, got nil")
	}
	var valFail *BundleValidationFailure
	if !errors.As(err, &valFail) || len(valFail.Errors) == 0 || valFail.Errors[0].Code != "CONTEXT_VERSION_CONFLICT" {
		t.Fatalf("expected CONTEXT_VERSION_CONFLICT, got %v", err)
	}

	afterSnapshot, err := os.ReadFile(firstRes.ArchiveFilePath)
	if err != nil {
		t.Fatalf("read snapshot after conflict: %v", err)
	}
	if string(afterSnapshot) != string(origSnapshot) {
		t.Fatalf("archived snapshot was overwritten on context_version conflict")
	}
}
