package semanticv4

import (
	"testing"
)

func TestAccountSignalsAndConservationLedgerMixedExtensions(t *testing.T) {
	inv := &InventoryResult{
		Root: "/mock/mixed-app",
		Candidates: []SignalCandidate{
			{CandidateID: "c1", Path: "src/App.tsx", Line: 10, Kind: "native_control", Match: "<button"},
			{CandidateID: "c2", Path: "src/App.tsx", Line: 15, Kind: "event_handler", Match: "onClick="},
			{CandidateID: "c3", Path: "src/Form.vue", Line: 8, Kind: "vue_event", Match: "@click"},
			{CandidateID: "c4", Path: "src/Form.vue", Line: 12, Kind: "vue_model", Match: "v-model"},
			{CandidateID: "c5", Path: "src/Widget.svelte", Line: 5, Kind: "svelte_event", Match: "on:click"},
		},
	}
	// Only .tsx and .vue drafted; .svelte is not drafted yet -> must stay visible in by_ext & unreferenced_file
	draft := []DraftControl{
		{File: "src/App.tsx", Line: 10, EndLine: 10, Tag: "button", Kind: "button", Name: "Save", Anchor: "<button>Save</button>"},
		{File: "src/Form.vue", Line: 8, EndLine: 8, Tag: "el-button", Kind: "button", Name: "Submit", Anchor: "<el-button @click=\"go\">"},
	}

	acc := AccountSignals(inv, draft)
	if acc.Totals.Files != 3 || acc.Totals.Signals != 5 || acc.Totals.SignalsInDraftedFiles != 4 {
		t.Fatalf("unexpected totals: %+v", acc.Totals)
	}
	if acc.ByExt["tsx"].Signals != 2 || acc.ByExt["tsx"].FilesDrafted != 1 {
		t.Fatalf("unexpected tsx account: %+v", acc.ByExt["tsx"])
	}
	if acc.ByExt["vue"].Signals != 2 || acc.ByExt["vue"].FilesDrafted != 1 {
		t.Fatalf("unexpected vue account: %+v", acc.ByExt["vue"])
	}
	if acc.ByExt["svelte"].Signals != 1 || acc.ByExt["svelte"].FilesDrafted != 0 || acc.ByExt["svelte"].SignalsInDraftedFiles != 0 {
		t.Fatalf("svelte extension must not silently disappear: %+v", acc.ByExt["svelte"])
	}
	if acc.UndraftedSignalCount() != 1 {
		t.Fatalf("expected 1 undrafted signal, got %d", acc.UndraftedSignalCount())
	}

	ledger, err := BuildConservationLedger(ConservationLedgerInput{
		ConfirmedInteractive: 1,
		UnknownQueued:        1,
		DisplayOnly:          0,
		UnreferencedFile:     acc.UndraftedSignalCount(),
		Gated:                0,
	})
	if err != nil {
		t.Fatalf("BuildConservationLedger failed: %v", err)
	}
	if ledger.Expected != ledger.Processed+ledger.SilentSkipped || ledger.SilentSkipped != 0 {
		t.Fatalf("ledger conservation violated: %+v", ledger)
	}
	if ledger.UnreferencedFile != 1 || ledger.Participating != 3 {
		t.Fatalf("unexpected ledger breakdown: %+v", ledger)
	}

	// Verify explicit mismatch triggers conservation failure
	badExpected := 5
	if _, err := BuildConservationLedger(ConservationLedgerInput{
		ConfirmedInteractive: 1,
		UnknownQueued:        1,
		ExplicitExpected:     &badExpected,
	}); err == nil {
		t.Fatalf("expected BuildConservationLedger to reject non-zero silent_skipped")
	}
}
