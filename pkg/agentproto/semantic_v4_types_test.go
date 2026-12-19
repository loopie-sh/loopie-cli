package agentproto

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/evidence"
)

func buildValidSemanticV4Document(t *testing.T) *SemanticV4Document {
	t.Helper()
	shortID, err := assets.CreateShortID("src/pages/Cart.tsx:42:checkout", nil)
	if err != nil {
		t.Fatalf("CreateShortID failed: %v", err)
	}
	return &SemanticV4Document{
		VersionContentLock: evidence.NewVersionContentLock(SchemaVersionV4, "sha256:tree-v4-001"),
		AppID:              "app_demo_v4",
		GeneratedBy:        "loopie-go-v4",
		GeneratedAt:        "2026-12-06T12:00:00Z",
		ConservationLedger: evidence.ConservationLedger{
			Participating:    4,
			Expected:         2,
			Processed:        2,
			SilentSkipped:    0,
			DisplayOnly:      1,
			UnreferencedFile: 1,
			Gated:            0,
		},
		ProductProfile: ProductProfile{
			AppType:        "ecommerce_web",
			TargetAudience: "online retail shoppers",
			CoreValueProp:  "browse catalog and complete checkout",
			AhaMoment:      "order confirmation after submitting cart",
		},
		CoreTasks: []CoreTaskItem{
			{
				TaskID:      "task_checkout",
				Name:        "Complete Checkout",
				Description: "Review cart items and submit payment order",
				Steps:       []string{"open cart", "click Checkout"},
			},
		},
		Pages: []SemanticPage{
			{
				Key:         "cart",
				Name:        "Shopping Cart",
				Paths:       []string{"/cart"},
				UserNeed:    "Review selected items and proceed to order checkout",
				Description: "Lists cart line items with quantity controls and a primary checkout trigger",
			},
		},
		Controls: []SemanticV4Control{
			{
				SemanticControl: SemanticControl{
					EvidenceID: "ctrl_checkout",
					PageKey:    "cart",
					Title:      "\"Checkout\" checkout button",
					Purpose:    "Create a pending order and open checkout",
					Kind:       "button",
				},
				ThreeEvidence: evidence.StaticThreeEvidence{
					ClickBinding:       evidence.EvidenceStateConfirmed,
					InteractiveRole:    evidence.EvidenceStateConfirmed,
					KeyboardFocusable:  evidence.EvidenceStateConfirmed,
					BubblingContainer:  false,
					StaticStatus:       evidence.StaticStatusConfirmedInteractive,
					NeedsRuntimeVerify: false,
				},
				Locator: evidence.PenetrationLocator{
					LoopieID: shortID,
					LegacyID: "legacy_checkout",
					CallSite: &evidence.SourceLocation{
						FilePath: "src/pages/Cart.tsx",
						Line:     42,
					},
					RenderSite: &evidence.SourceLocation{
						FilePath: "src/components/Button.tsx",
						Line:     12,
					},
					Approximate: false,
					LocatorType: evidence.LocatorTypeLoopieID,
				},
			},
		},
	}
}

func hasErrorCode(errs []ValidationError, code HardGateCode) bool {
	for _, e := range errs {
		if e.Code == string(code) {
			return true
		}
	}
	return false
}

func TestSemanticV4Document_JSONRoundTrip_AndValidateBasic(t *testing.T) {
	doc := buildValidSemanticV4Document(t)
	if errs := doc.ValidateBasic(); len(errs) != 0 {
		t.Fatalf("expected 0 validation errors, got: %+v", errs)
	}

	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if strings.Contains(string(raw), `"runtime_reconcile"`) {
		t.Fatalf("expected runtime_reconcile omitted when nil")
	}

	var decoded SemanticV4Document
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if decoded.SchemaVersion != SchemaVersionV4 {
		t.Fatalf("schema_version = %q, want %q", decoded.SchemaVersion, SchemaVersionV4)
	}
	if decoded.DictVersion != assets.DictVersion() {
		t.Fatalf("dict_version = %q, want %q", decoded.DictVersion, assets.DictVersion())
	}
	if len(decoded.Controls) != 1 || decoded.Controls[0].Locator.LocatorType != evidence.LocatorTypeLoopieID {
		t.Fatalf("control locator lost during round-trip: %+v", decoded.Controls)
	}
	if errs := decoded.ValidateBasic(); len(errs) != 0 {
		t.Fatalf("decoded doc failed ValidateBasic: %+v", errs)
	}

	// With optional RuntimeReconcile populated.
	doc.RuntimeReconcile = &evidence.RuntimeReconcile{
		GreenConfirmedCount: 1,
		OrangeInferredCount: 0,
		WriteGate: evidence.WriteGateReceipt{
			Blocked:           3,
			MistakenlyAllowed: 0,
			DestructiveClicks: 0,
		},
		DenoisedStates: 4,
	}
	rawWithRT, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("json.Marshal with runtime_reconcile failed: %v", err)
	}
	if !strings.Contains(string(rawWithRT), `"runtime_reconcile"`) {
		t.Fatalf("expected runtime_reconcile in JSON output")
	}
}

func TestSemanticV4Document_ValidateBasic_GateInterceptions(t *testing.T) {
	t.Run("nil document", func(t *testing.T) {
		var doc *SemanticV4Document
		errs := doc.ValidateBasic()
		if !hasErrorCode(errs, GateH7SchemaContract) {
			t.Fatalf("expected %s, got %+v", GateH7SchemaContract, errs)
		}
	})

	t.Run("schema version mismatch", func(t *testing.T) {
		doc := buildValidSemanticV4Document(t)
		doc.SchemaVersion = SchemaVersionV3
		errs := doc.ValidateBasic()
		if !hasErrorCode(errs, GateH7SchemaContract) {
			t.Fatalf("expected %s, got %+v", GateH7SchemaContract, errs)
		}
	})

	t.Run("dict version drift", func(t *testing.T) {
		doc := buildValidSemanticV4Document(t)
		doc.DictVersion = "r5-dict-drifted"
		errs := doc.ValidateBasic()
		if !hasErrorCode(errs, GateDictVersionDrift) {
			t.Fatalf("expected %s, got %+v", GateDictVersionDrift, errs)
		}
	})

	t.Run("conservation imbalance and silent_skipped > 0", func(t *testing.T) {
		doc := buildValidSemanticV4Document(t)
		doc.ConservationLedger.SilentSkipped = 1
		doc.ConservationLedger.Processed = 1
		errs := doc.ValidateBasic()
		if !hasErrorCode(errs, GateConservationImbalance) {
			t.Fatalf("expected %s, got %+v", GateConservationImbalance, errs)
		}
	})

	t.Run("D1 generic fluff blocked on control purpose and page description", func(t *testing.T) {
		doc := buildValidSemanticV4Document(t)
		doc.Controls[0].Purpose = "perform action"
		doc.Pages[0].Description = "provide convenient service"
		errs := doc.ValidateBasic()
		d1Count := 0
		for _, e := range errs {
			if e.Code == string(GateD1GenericFluff) {
				d1Count++
			}
		}
		if d1Count != 2 {
			t.Fatalf("expected 2 %s errors, got %d (%+v)", GateD1GenericFluff, d1Count, errs)
		}
	})

	t.Run("missing required fields and unknown page reference", func(t *testing.T) {
		doc := buildValidSemanticV4Document(t)
		doc.AppID = ""
		doc.ProductProfile.AhaMoment = ""
		doc.Controls[0].PageKey = "nonexistent_page"
		doc.Controls[0].Title = ""
		errs := doc.ValidateBasic()
		if !hasErrorCode(errs, GateH7RequiredField) {
			t.Fatalf("expected %s, got %+v", GateH7RequiredField, errs)
		}
		if !hasErrorCode(errs, GateH3PageCoverage) {
			t.Fatalf("expected %s, got %+v", GateH3PageCoverage, errs)
		}
		if !hasErrorCode(errs, GateH5TitleVerbatim) {
			t.Fatalf("expected %s, got %+v", GateH5TitleVerbatim, errs)
		}
	})
}

func TestHardGateCodes_UniqueAndComplete(t *testing.T) {
	codes := []HardGateCode{
		GateH1EvidenceTruth,
		GateH1FakeRoute,
		GateH1FakeFilePath,
		GateH2ReadQueueIncomplete,
		GateH3PageCoverage,
		GateH4PurposeQuality,
		GateH4AntiParaphrase,
		GateH5TitleVerbatim,
		GateH6HighSuspicionUndisposed,
		GateH6ContainerMerge,
		GateH7SchemaContract,
		GateH7RequiredField,
		GateD1GenericFluff,
		GateD3VagueOutcome,
		GateConservationImbalance,
		GateDictVersionDrift,
	}
	if len(codes) < 15 {
		t.Fatalf("expected full H1-H7 + D1/D3 + conservation/dict gate set, got %d", len(codes))
	}
	seen := make(map[HardGateCode]bool, len(codes))
	for _, c := range codes {
		if strings.TrimSpace(string(c)) == "" {
			t.Fatalf("empty HardGateCode found")
		}
		if seen[c] {
			t.Fatalf("duplicate HardGateCode: %s", c)
		}
		seen[c] = true
	}
	required := []HardGateCode{
		GateH1FakeRoute,
		GateH1FakeFilePath,
		GateH4AntiParaphrase,
		GateH6ContainerMerge,
		GateD1GenericFluff,
		GateD3VagueOutcome,
		GateConservationImbalance,
		GateDictVersionDrift,
	}
	for _, req := range required {
		if !seen[req] {
			t.Fatalf("missing required HardGateCode: %s", req)
		}
	}
}

