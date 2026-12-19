package evidence

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/assets"
)

func buildValidEvidenceIndexV3(t *testing.T) *EvidenceIndexV3 {
	t.Helper()
	shortID, err := assets.CreateShortID("src/pages/Cart.tsx:42:checkout", nil)
	if err != nil {
		t.Fatalf("CreateShortID failed: %v", err)
	}
	return &EvidenceIndexV3{
		VersionContentLock: NewVersionContentLock(SchemaVersionV3, "sha256:tree-abc123"),
		AppID:              "app_demo_v3",
		AppName:            "Demo Store",
		GeneratedAt:        "2026-12-06T12:00:00Z",
		ConservationLedger: ConservationLedger{
			Participating:    5,
			Expected:         2,
			Processed:        2,
			SilentSkipped:    0,
			DisplayOnly:      1,
			UnreferencedFile: 1,
			Gated:            1,
		},
		ProjectIdentity: ProjectIdentity{
			EvidenceID:  "proj_1",
			ContentHash: "hash_proj_1",
			Framework:   "nextjs",
		},
		Routes: []RouteEvidence{
			{
				EvidenceID:  "route_cart",
				RoutePath:   "/cart",
				RouteName:   "Cart",
				RouterType:  "nextjs-app",
				FilePath:    "src/pages/Cart.tsx",
				LineRange:   [2]int{1, 120},
				ContentHash: "hash_route_cart",
			},
		},
		Controls: []ControlEvidenceV3{
			{
				ControlEvidence: ControlEvidence{
					EvidenceID:  "ctrl_checkout",
					RoutePath:   "/cart",
					Tag:         "button",
					SourceLoc:   "src/pages/Cart.tsx:42",
					LineRange:   [2]int{42, 45},
					StaticText:  "Checkout",
					Status:      "verified_positive",
					ContentHash: "hash_ctrl_checkout",
				},
				ThreeEvidence: StaticThreeEvidence{
					ClickBinding:       EvidenceStateConfirmed,
					InteractiveRole:    EvidenceStateConfirmed,
					KeyboardFocusable:  EvidenceStateConfirmed,
					BubblingContainer:  false,
					StaticStatus:       StaticStatusConfirmedInteractive,
					NeedsRuntimeVerify: false,
				},
				Locator: PenetrationLocator{
					LoopieID: shortID,
					LegacyID:   "manual_checkout_btn",
					CallSite: &SourceLocation{
						FilePath: "src/pages/Cart.tsx",
						Line:     42,
						Column:   7,
					},
					RenderSite: &SourceLocation{
						FilePath: "src/components/PrimaryButton.tsx",
						Line:     18,
						EndLine:  24,
					},
					Approximate: false,
					LocatorType: LocatorTypeLoopieID,
				},
			},
			{
				ControlEvidence: ControlEvidence{
					EvidenceID:  "ctrl_mystery_card",
					RoutePath:   "/cart",
					Tag:         "div",
					SourceLoc:   "src/pages/Cart.tsx:88",
					LineRange:   [2]int{88, 95},
					Status:      "gap_present",
					ContentHash: "hash_ctrl_mystery",
				},
				ThreeEvidence: StaticThreeEvidence{
					ClickBinding:       EvidenceStateUnknown,
					InteractiveRole:    EvidenceStateAbsent,
					KeyboardFocusable:  EvidenceStateUnknown,
					BubblingContainer:  true,
					StaticStatus:       StaticStatusUnknown,
					NeedsRuntimeVerify: true,
				},
				Locator: PenetrationLocator{
					CallSite: &SourceLocation{
						FilePath: "src/pages/Cart.tsx",
						Line:     88,
					},
					Approximate: true,
					LocatorType: "route+text",
				},
			},
		},
		RuntimeVerifyQueue: []string{"ctrl_mystery_card"},
	}
}

func TestEvidenceIndexV3_JSONRoundTrip_AndOmitEmptyRuntimeReconcile(t *testing.T) {
	idx := buildValidEvidenceIndexV3(t)
	if err := idx.ValidateContract(); err != nil {
		t.Fatalf("expected valid contract, got error: %v", err)
	}

	raw, err := json.Marshal(idx)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if strings.Contains(string(raw), `"runtime_reconcile"`) {
		t.Fatalf("expected runtime_reconcile to be omitted when nil, got: %s", string(raw))
	}

	var decoded EvidenceIndexV3
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if decoded.SchemaVersion != SchemaVersionV3 {
		t.Fatalf("schema_version = %q, want %q", decoded.SchemaVersion, SchemaVersionV3)
	}
	if decoded.DictVersion != assets.DictVersion() {
		t.Fatalf("dict_version = %q, want %q", decoded.DictVersion, assets.DictVersion())
	}
	if decoded.RulesVersion != RulesVersionV4 {
		t.Fatalf("rules_version = %q, want %q", decoded.RulesVersion, RulesVersionV4)
	}
	if len(decoded.Controls) != 2 {
		t.Fatalf("controls len = %d, want 2", len(decoded.Controls))
	}
	if decoded.Controls[0].Locator.RenderSite == nil || decoded.Controls[0].Locator.RenderSite.FilePath != "src/components/PrimaryButton.tsx" {
		t.Fatalf("render_site lost during round-trip: %+v", decoded.Controls[0].Locator.RenderSite)
	}
	if !decoded.Controls[1].ThreeEvidence.BubblingContainer {
		t.Fatalf("bubbling_container lost during round-trip")
	}
	if err := decoded.ValidateContract(); err != nil {
		t.Fatalf("decoded contract failed validation: %v", err)
	}

	// Now attach RuntimeReconcile and verify round-trip.
	idx.RuntimeReconcile = &RuntimeReconcile{
		GreenConfirmedCount: 1,
		OrangeInferredCount: 1,
		GatedRoutes:         []string{"/admin"},
		WriteGate: WriteGateReceipt{
			Blocked:           4,
			MistakenlyAllowed: 0,
			DestructiveClicks: 0,
		},
		DenoisedStates:     6,
		LieDetectorReceipt: "artifacts/lie_detector.json",
		Screenshots:        []string{"shots/cart.png"},
		HTMLGalleryIndex:   "gallery/index.html",
	}
	if idx.RuntimeReconcile.WriteGate.MistakenlyAllowed != 0 || idx.RuntimeReconcile.WriteGate.DestructiveClicks != 0 {
		t.Fatalf("expected clean write gate")
	}
	rawWithRuntime, err := json.Marshal(idx)
	if err != nil {
		t.Fatalf("json.Marshal with runtime_reconcile failed: %v", err)
	}
	if !strings.Contains(string(rawWithRuntime), `"runtime_reconcile"`) {
		t.Fatalf("expected runtime_reconcile in JSON output")
	}
	var decodedWithRuntime EvidenceIndexV3
	if err := json.Unmarshal(rawWithRuntime, &decodedWithRuntime); err != nil {
		t.Fatalf("json.Unmarshal with runtime_reconcile failed: %v", err)
	}
	if decodedWithRuntime.RuntimeReconcile == nil || decodedWithRuntime.RuntimeReconcile.WriteGate.Blocked != 4 {
		t.Fatalf("runtime_reconcile round-trip mismatch: %+v", decodedWithRuntime.RuntimeReconcile)
	}
	if err := decodedWithRuntime.ValidateContract(); err != nil {
		t.Fatalf("decoded contract with runtime_reconcile failed: %v", err)
	}
}

func TestConservationLedger_Validate(t *testing.T) {
	tests := []struct {
		name    string
		ledger  ConservationLedger
		wantErr string
	}{
		{
			name: "valid balanced ledger",
			ledger: ConservationLedger{
				Participating:    10,
				Expected:         7,
				Processed:        7,
				SilentSkipped:    0,
				DisplayOnly:      2,
				UnreferencedFile: 1,
				Gated:            0,
			},
		},
		{
			name: "negative field rejected",
			ledger: ConservationLedger{
				Expected:  1,
				Processed: 1,
				Gated:     -1,
			},
			wantErr: "cannot be negative",
		},
		{
			name: "denominator mismatch rejected",
			ledger: ConservationLedger{
				Expected:      5,
				Processed:     4,
				SilentSkipped: 0,
			},
			wantErr: "expected (5) != processed (4) + silent_skipped (0)",
		},
		{
			name: "non-zero silent_skipped rejected even when equation holds",
			ledger: ConservationLedger{
				Expected:      5,
				Processed:     4,
				SilentSkipped: 1,
			},
			wantErr: "silent_skipped must be 0",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.ledger.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestEvidenceIndexV3_ValidateContract_Errors(t *testing.T) {
	t.Run("dict version drift rejected", func(t *testing.T) {
		idx := buildValidEvidenceIndexV3(t)
		idx.DictVersion = "r5-dict-old-v0"
		err := idx.ValidateContract()
		if err == nil || !strings.Contains(err.Error(), "drifted") {
			t.Fatalf("expected dict_version drift error, got: %v", err)
		}
	})

	t.Run("schema version mismatch rejected", func(t *testing.T) {
		idx := buildValidEvidenceIndexV3(t)
		idx.SchemaVersion = SchemaVersion // legacy 2.0.0
		err := idx.ValidateContract()
		if err == nil || !strings.Contains(err.Error(), "schema_version") {
			t.Fatalf("expected schema_version error, got: %v", err)
		}
	})

	t.Run("missing source tree hash rejected", func(t *testing.T) {
		idx := buildValidEvidenceIndexV3(t)
		idx.SourceTreeHash = ""
		err := idx.ValidateContract()
		if err == nil || !strings.Contains(err.Error(), "source_tree_hash") {
			t.Fatalf("expected source_tree_hash error, got: %v", err)
		}
	})

	t.Run("unknown control omitted from runtime_verify_queue rejected", func(t *testing.T) {
		idx := buildValidEvidenceIndexV3(t)
		idx.RuntimeVerifyQueue = nil
		err := idx.ValidateContract()
		if err == nil || !strings.Contains(err.Error(), "runtime_verify_queue") {
			t.Fatalf("expected runtime_verify_queue error, got: %v", err)
		}
	})

	t.Run("invalid loopie_id format rejected", func(t *testing.T) {
		idx := buildValidEvidenceIndexV3(t)
		idx.Controls[0].Locator.LoopieID = "bad_id"
		err := idx.ValidateContract()
		if err == nil || !strings.Contains(err.Error(), "invalid loopie_id") {
			t.Fatalf("expected invalid loopie_id error, got: %v", err)
		}
	})

	t.Run("unknown static_status without needs_runtime_verify rejected", func(t *testing.T) {
		idx := buildValidEvidenceIndexV3(t)
		idx.Controls[1].ThreeEvidence.NeedsRuntimeVerify = false
		err := idx.ValidateContract()
		if err == nil || !strings.Contains(err.Error(), "needs_runtime_verify") {
			t.Fatalf("expected needs_runtime_verify error, got: %v", err)
		}
	})

	t.Run("negative runtime_reconcile count rejected", func(t *testing.T) {
		idx := buildValidEvidenceIndexV3(t)
		idx.RuntimeReconcile = &RuntimeReconcile{
			WriteGate: WriteGateReceipt{Blocked: -1},
		}
		err := idx.ValidateContract()
		if err == nil || !strings.Contains(err.Error(), "write_gate") {
			t.Fatalf("expected write_gate error, got: %v", err)
		}
	})

	t.Run("dangling runtime_verify_queue id rejected", func(t *testing.T) {
		idx := buildValidEvidenceIndexV3(t)
		idx.RuntimeVerifyQueue = append(idx.RuntimeVerifyQueue, "ctrl_does_not_exist")
		err := idx.ValidateContract()
		if err == nil || !strings.Contains(err.Error(), "dangling") {
			t.Fatalf("expected dangling runtime_verify_queue error, got: %v", err)
		}
	})

	t.Run("bubbling_container with confirmed_interactive rejected", func(t *testing.T) {
		idx := buildValidEvidenceIndexV3(t)
		idx.Controls[0].ThreeEvidence.BubblingContainer = true
		idx.Controls[0].ThreeEvidence.StaticStatus = StaticStatusConfirmedInteractive
		err := idx.ValidateContract()
		if err == nil || !strings.Contains(err.Error(), "bubbling_container") {
			t.Fatalf("expected bubbling_container mutex error, got: %v", err)
		}
	})

	t.Run("invalid CallSite file_path or line rejected", func(t *testing.T) {
		idx := buildValidEvidenceIndexV3(t)
		idx.Controls[0].Locator.CallSite = &SourceLocation{FilePath: "", Line: 10}
		if err := idx.ValidateContract(); err == nil || !strings.Contains(err.Error(), "call_site") {
			t.Fatalf("expected call_site empty file_path error, got: %v", err)
		}

		idx2 := buildValidEvidenceIndexV3(t)
		idx2.Controls[0].Locator.CallSite = &SourceLocation{FilePath: "src/App.tsx", Line: 0}
		if err := idx2.ValidateContract(); err == nil || !strings.Contains(err.Error(), "call_site") {
			t.Fatalf("expected call_site line<=0 error, got: %v", err)
		}
	})

	t.Run("invalid RenderSite file_path or line rejected", func(t *testing.T) {
		idx := buildValidEvidenceIndexV3(t)
		idx.Controls[0].Locator.RenderSite = &SourceLocation{FilePath: "   ", Line: 5}
		if err := idx.ValidateContract(); err == nil || !strings.Contains(err.Error(), "render_site") {
			t.Fatalf("expected render_site empty file_path error, got: %v", err)
		}

		idx2 := buildValidEvidenceIndexV3(t)
		idx2.Controls[0].Locator.RenderSite = &SourceLocation{FilePath: "src/Btn.tsx", Line: -1}
		if err := idx2.ValidateContract(); err == nil || !strings.Contains(err.Error(), "render_site") {
			t.Fatalf("expected render_site line<=0 error, got: %v", err)
		}
	})
}
