package semanticv4

import (
	"strings"
	"testing"
)

// TestIdentityStabilityAndBehaviorSensitivity covers Blueprint §4 #17.
func TestIdentityStabilityAndBehaviorSensitivity(t *testing.T) {
	// 1. Insert unrelated lines above control + edit display copy -> ElementID MUST remain identical.
	anchorV1 := `<button onClick={copyText} aria-label="Copy content">Copy</button>`
	anchorV2 := `<button onClick={copyText} aria-label="Copy everything!">Copy now</button>`

	sa1 := StructureAnchor(anchorV1)
	sa2 := StructureAnchor(anchorV2)
	if sa1 != sa2 {
		t.Fatalf("StructureAnchor drifted on display copy edit:\n  v1=%q\n  v2=%q", sa1, sa2)
	}

	ts1 := TextSignature(anchorV1, "")
	ts2 := TextSignature(anchorV2, "")
	if ts1 == ts2 {
		t.Fatalf("TextSignature should reflect copy edit, both=%q", ts1)
	}

	itemsV1 := []OrdinalItem{
		{Route: "/editor", Path: "src/Editor.tsx", Kind: "button", StructureAnchor: sa1, Line: 20},
	}
	itemsV2 := []OrdinalItem{
		// 50 lines inserted above; source line shifted from 20 to 70.
		{Route: "/editor", Path: "src/Editor.tsx", Kind: "button", StructureAnchor: sa2, Line: 70},
	}
	AssignOrdinals(itemsV1)
	AssignOrdinals(itemsV2)

	id1, err := ElementID(NaturalKey{
		ProjectID:       "proj-1",
		Route:           itemsV1[0].Route,
		Path:            itemsV1[0].Path,
		Kind:            itemsV1[0].Kind,
		StructureAnchor: itemsV1[0].StructureAnchor,
		Ordinal:         itemsV1[0].Ordinal,
	})
	if err != nil {
		t.Fatal(err)
	}
	id2, err := ElementID(NaturalKey{
		ProjectID:       "proj-1",
		Route:           itemsV2[0].Route,
		Path:            itemsV2[0].Path,
		Kind:            itemsV2[0].Kind,
		StructureAnchor: itemsV2[0].StructureAnchor,
		Ordinal:         itemsV2[0].Ordinal,
	})
	if err != nil {
		t.Fatal(err)
	}
	if id1 != id2 {
		t.Fatalf("ElementID changed despite same behavior & ordinal:\n  v1=%s\n  v2=%s", id1, id2)
	}
	if !strings.HasPrefix(id1, "el:") {
		t.Fatalf("ElementID must have el: prefix, got %q", id1)
	}

	// 2. Change handler from copyText to pasteText -> ElementID MUST change.
	anchorV3 := `<button onClick={pasteText} aria-label="Copy content">Copy</button>`
	sa3 := StructureAnchor(anchorV3)
	if sa3 == sa1 {
		t.Fatalf("StructureAnchor must preserve behavioral handler onClick; both=%q", sa3)
	}
	id3, err := ElementID(NaturalKey{
		ProjectID:       "proj-1",
		Route:           "/editor",
		Path:            "src/Editor.tsx",
		Kind:            "button",
		StructureAnchor: sa3,
		Ordinal:         1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if id3 == id1 {
		t.Fatalf("ElementID MUST change when handler changes from copyText to pasteText")
	}

	// 3. PageID, CanvasID, BuildID prefixes and separation.
	pid, err := PageID("proj-1", "/editor")
	if err != nil || !strings.HasPrefix(pid, "page:") {
		t.Fatalf("PageID unexpected: %q, err=%v", pid, err)
	}
	cid, err := CanvasID("proj-1", "src/Canvas.tsx", "deadbeef", 120, "drawNode()")
	if err != nil || !strings.HasPrefix(cid, "func:") || len(cid) != len("func:")+16 {
		t.Fatalf("CanvasID unexpected: %q, err=%v", cid, err)
	}
	bid, err := BuildID(map[string]string{"b.tsx": "222", "a.tsx": "111"})
	if err != nil || !strings.HasPrefix(bid, "source-snapshot:") {
		t.Fatalf("BuildID unexpected: %q, err=%v", bid, err)
	}

	// 4. NormalizeDisplayText (NFKC + whitespace + trailing punct) & MaskExpressions (i18n vs var).
	fullwidthInput := string([]rune{0x3000, 0xFF21, 0xFF22, 0xFF23, 0x3000}) + "Save!! "
	if got := NormalizeDisplayText(fullwidthInput); got != "ABC Save" {
		t.Fatalf("NormalizeDisplayText = %q, want %q", got, "ABC Save")
	}
	if got := MaskExpressions("{t('action.save')} ({count})"); got != "action.save ({var})" {
		t.Fatalf("MaskExpressions = %q, want %q", got, "action.save ({var})")
	}
	if got := MaskExpressions("{l`nav.home`} ${user.name}"); got != "nav.home {var}" {
		t.Fatalf("MaskExpressions backtick/tpl = %q, want %q", got, "nav.home {var}")
	}
	if got := MaskExpressions("{msg({message:'btn.ok'})}"); got != "btn.ok" {
		t.Fatalf("MaskExpressions msg = %q, want %q", got, "btn.ok")
	}
}

// TestCrossLanguageShortIDConsistency covers Blueprint §4 #19.
func TestCrossLanguageShortIDConsistency(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	// Anti-example: multi-key map MUST be rejected.
	if _, err := CreateSafeShortID(map[string]any{"role": "button", "name": "Submit"}, nil); err == nil {
		t.Fatalf("expected multi-key map[string]any to be rejected by CreateSafeShortID")
	}
	if _, err := CreateSafeShortID(map[string]string{"role": "button", "name": "Submit"}, nil); err == nil {
		t.Fatalf("expected multi-key map[string]string to be rejected by CreateSafeShortID")
	}

	// Fixed-field struct matching Node reference vector for {"name":"Submit & Pay","role":"button"}.
	type fixedObj struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}

	vectors := []struct {
		name     string
		identity any
		salt     *string
		want     string
	}{
		{"plain_nil", "checkout_submit", nil, "sl_09ce51e21ea0"},
		{"plain_salt", "checkout_submit", strPtr("btn1"), "sl_9a566502787d"},
		{"html_chars_nil", "a&b<c>d", nil, "sl_af25daf847a9"},
		{"html_chars_salt", "price < 100 & active > 0", strPtr("btn1"), "sl_2197f382e96a"},
		{"html_chars_in_salt", "submit", strPtr("a&b<c>d"), "sl_68400a5b231f"},
		{"unicode_nil", "Café button", nil, "sl_dc99b14e3d5c"},
		{"unicode_salt", "Café button", strPtr("btn1"), "sl_9380cc189526"},
		{"empty_identity_nil", "", nil, "sl_2134bc895f7f"},
		{"empty_identity_empty_salt", "", strPtr(""), "sl_3ae5d6061b91"},
		{"array_identity", []string{"button", "Submit & Pay <now>"}, strPtr("btn1"), "sl_c8420594a28d"},
		{"fixed_struct_identity", fixedObj{Name: "Submit & Pay", Role: "button"}, nil, "sl_d7683da7e6df"},
	}

	for _, tc := range vectors {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CreateSafeShortID(tc.identity, tc.salt)
			if err != nil {
				t.Fatalf("CreateSafeShortID error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("CreateSafeShortID = %q, want %q", got, tc.want)
			}
			if !IsValidShortID(got) {
				t.Fatalf("IsValidShortID(%q) = false", got)
			}
		})
	}
}
