package semanticv4

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/loopie/cli/pkg/evidence"
)

const (
	SignalAccountingSchemaVersion = 1
	SignalAccountingKind          = "signal-accounting"
)

// ExtSignalAccount records per-extension signal and drafted-file counts
// so non-primary framework extensions never silently disappear.
type ExtSignalAccount struct {
	Files                 int `json:"files"`
	Signals               int `json:"signals"`
	FilesDrafted          int `json:"files_drafted"`
	SignalsInDraftedFiles int `json:"signals_in_drafted_files"`
}

// SignalAccountingTotals summarizes signal coverage across all extensions.
type SignalAccountingTotals struct {
	Files                 int `json:"files"`
	Signals               int `json:"signals"`
	SignalsInDraftedFiles int `json:"signals_in_drafted_files"`
}

// SignalAccountingDoc is the Go port of R4 signal_accounting.py.
type SignalAccountingDoc struct {
	SchemaVersion   int                         `json:"schema_version"`
	Kind            string                      `json:"kind"`
	InventorySHA256 string                      `json:"inventory_sha256"`
	DraftRows       int                         `json:"draft_rows"`
	ByExt           map[string]ExtSignalAccount `json:"by_ext"`
	ExtOrder        []string                    `json:"ext_order,omitempty"`
	Totals          SignalAccountingTotals      `json:"totals"`
	Note            string                      `json:"note"`
}

// AccountSignals groups inventory.Candidates by lowercase file extension and records
// how many files/signals are covered by draft rows, ensuring no extension is silently dropped.
func AccountSignals(inv *InventoryResult, draftRows []DraftControl) *SignalAccountingDoc {
	draftedFiles := make(map[string]bool, len(draftRows))
	for _, r := range draftRows {
		draftedFiles[NormalizeRelPath(r.File)] = true
	}

	type acc struct {
		files                 map[string]bool
		signals               int
		filesDrafted          map[string]bool
		signalsInDraftedFiles int
	}
	perExt := make(map[string]*acc)
	allCandidateFiles := make(map[string]bool)

	var candidates []SignalCandidate
	if inv != nil {
		candidates = inv.Candidates
	}

	for _, cand := range candidates {
		p := NormalizeRelPath(cand.Path)
		allCandidateFiles[p] = true
		ext := "(none)"
		if dot := strings.LastIndexByte(p, '.'); dot >= 0 && dot+1 < len(p) {
			// Ensure dot is in the basename, not only a directory name
			if slash := strings.LastIndexByte(p, '/'); dot > slash {
				ext = strings.ToLower(p[dot+1:])
			}
		}
		slot, ok := perExt[ext]
		if !ok {
			slot = &acc{
				files:        make(map[string]bool),
				filesDrafted: make(map[string]bool),
			}
			perExt[ext] = slot
		}
		slot.files[p] = true
		slot.signals++
		if draftedFiles[p] {
			slot.filesDrafted[p] = true
			slot.signalsInDraftedFiles++
		}
	}

	extOrder := make([]string, 0, len(perExt))
	for ext := range perExt {
		extOrder = append(extOrder, ext)
	}
	sort.Slice(extOrder, func(i, j int) bool {
		si, sj := perExt[extOrder[i]].signals, perExt[extOrder[j]].signals
		if si != sj {
			return si > sj
		}
		return extOrder[i] < extOrder[j]
	})

	byExt := make(map[string]ExtSignalAccount, len(perExt))
	signalsInDrafted := 0
	for _, ext := range extOrder {
		v := perExt[ext]
		byExt[ext] = ExtSignalAccount{
			Files:                 len(v.files),
			Signals:               v.signals,
			FilesDrafted:          len(v.filesDrafted),
			SignalsInDraftedFiles: v.signalsInDraftedFiles,
		}
		signalsInDrafted += v.signalsInDraftedFiles
	}

	invSHA := ""
	if inv != nil {
		if raw, err := json.Marshal(inv); err == nil {
			sum := sha256.Sum256(raw)
			invSHA = hex.EncodeToString(sum[:])
		}
	}

	return &SignalAccountingDoc{
		SchemaVersion:   SignalAccountingSchemaVersion,
		Kind:            SignalAccountingKind,
		InventorySHA256: invSHA,
		DraftRows:       len(draftRows),
		ByExt:           byExt,
		ExtOrder:        extOrder,
		Totals: SignalAccountingTotals{
			Files:                 len(allCandidateFiles),
			Signals:               len(candidates),
			SignalsInDraftedFiles: signalsInDrafted,
		},
		Note: "signals_in_drafted_files only indicates the signal's file was drafted by the adapter, not that every signal was classified; uncovered signals remain unknown and are never silently dropped.",
	}
}

// UndraftedSignalCount returns the number of candidate signals whose files were not drafted
// by any framework adapter (to be accounted under unreferenced_file, never silently dropped).
func (d *SignalAccountingDoc) UndraftedSignalCount() int {
	if d == nil {
		return 0
	}
	diff := d.Totals.Signals - d.Totals.SignalsInDraftedFiles
	if diff < 0 {
		return 0
	}
	return diff
}

// ConservationLedgerInput supplies the exact B6 / signal_accounting counts for BuildConservationLedger.
type ConservationLedgerInput struct {
	// Participating is the total pool of candidate controls / signals entering analysis.
	// If zero, it is derived as Processed + DisplayOnly + UnreferencedFile + Gated.
	Participating int
	// ConfirmedInteractive is the count of controls statically confirmed interactive.
	ConfirmedInteractive int
	// UnknownQueued is the count of static unknown controls placed in runtime_verify_queue.
	UnknownQueued int
	// AuditedInvalidAndSlots is the count of invalid/slot/collapsed controls explicitly audited.
	AuditedInvalidAndSlots int
	// DisplayOnly is the count of display_only / noop / log / bubbling_container controls.
	DisplayOnly int
	// UnreferencedFile is the count of out_of_scope or undrafted-extension signals/files.
	UnreferencedFile int
	// Gated is the count of items blocked by extension gate, parse_error, too_large, or auth gate.
	Gated int
	// ExplicitExpected optionally overrides the expected denominator to assert conservation
	// against an external expected count (must equal Processed when SilentSkipped == 0).
	ExplicitExpected *int
}

// BuildConservationLedger constructs a Stage 1 frozen evidence.ConservationLedger per
// blueprint_2B.md §3.5 and enforces ledger.Validate() (expected == processed + silent_skipped && silent_skipped == 0).
func BuildConservationLedger(in ConservationLedgerInput) (evidence.ConservationLedger, error) {
	processed := in.ConfirmedInteractive + in.UnknownQueued + in.AuditedInvalidAndSlots
	expected := processed
	silentSkipped := 0

	if in.ExplicitExpected != nil {
		expected = *in.ExplicitExpected
		silentSkipped = expected - processed
	}

	participating := in.Participating
	if participating == 0 {
		participating = expected + in.DisplayOnly + in.UnreferencedFile + in.Gated
	}

	ledger := evidence.ConservationLedger{
		Participating:    participating,
		Expected:         expected,
		Processed:        processed,
		SilentSkipped:    silentSkipped,
		DisplayOnly:      in.DisplayOnly,
		UnreferencedFile: in.UnreferencedFile,
		Gated:            in.Gated,
	}
	if err := ledger.Validate(); err != nil {
		return ledger, fmt.Errorf("semanticv4: %w", err)
	}
	return ledger, nil
}
