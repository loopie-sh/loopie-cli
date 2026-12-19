package evidence

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/extractor"
	"github.com/loopie/cli/pkg/scanner"
)

func TestComputeEvidenceIDAndHashIdempotency(t *testing.T) {
	id1 := ComputeEvidenceID("control", "/cart", "src/components/Cart.tsx", 42, "btn_checkout")
	id2 := ComputeEvidenceID("control", "/cart", "src/components/Cart.tsx", 42, "btn_checkout")
	if id1 != id2 {
		t.Fatalf("expected idempotent EvidenceID, got %q vs %q", id1, id2)
	}

	expectedPrefix := "evi:control:cart:src/components/cart.tsx:42:btn_checkout"
	if id1 != expectedPrefix {
		t.Errorf("unexpected EvidenceID format: %q, want: %q", id1, expectedPrefix)
	}

	// ContentHash
	h1 := ComputeContentHash("button", "Checkout", "onClick={handleCheckout}")
	h2 := ComputeContentHash("button", "Checkout", "onClick={handleCheckout}")
	if h1 != h2 {
		t.Fatalf("expected idempotent ContentHash, got %q vs %q", h1, h2)
	}
	if len(h1) != 64 {
		t.Fatalf("expected 64-char SHA-256 hex digest, got len=%d (%q)", len(h1), h1)
	}

	// Changing content changes hash
	h3 := ComputeContentHash("button", "Checkout Modified", "onClick={handleCheckout}")
	if h1 == h3 {
		t.Fatalf("expected different hash when content changes, both got %q", h1)
	}

	// Fingerprint
	fp := ComputeFingerprint("src/components/Cart.tsx:42", "<Button>")
	if len(fp) != 16 {
		t.Fatalf("expected 16-char fingerprint, got %q (len=%d)", fp, len(fp))
	}
}

func TestBuildAndSaveEvidenceIndexFromScan(t *testing.T) {
	tmpDir := t.TempDir()
	outDir := filepath.Join(tmpDir, ".loopie", "contexts")

	// Create package.json
	pkgJSON := `{
		"name": "test-sample-app",
		"dependencies": {
			"react": "^18.2.0",
			"next": "^13.4.0"
		}
	}`
	_ = os.WriteFile(filepath.Join(tmpDir, "package.json"), []byte(pkgJSON), 0644)

	// Create README.md
	readmeMD := `# Sample App
## Features
- User Authentication: Secure login with OAuth
- Checkout Workflow: Fast single-step checkout
`
	_ = os.WriteFile(filepath.Join(tmpDir, "README.md"), []byte(readmeMD), 0644)

	// Create a page with interactive buttons
	pageDir := filepath.Join(tmpDir, "src", "app", "checkout")
	_ = os.MkdirAll(pageDir, 0755)
	pageCode := `import React from 'react';
export default function CheckoutPage() {
	const handlePay = () => {};
	return (
		<div className="checkout-container">
			<h1>Checkout</h1>
			<button id="btn-pay" onClick={handlePay}>Pay Now</button>
			<button aria-label="Cancel Order"></button>
			<a href="/cart">Back to Cart</a>
		</div>
	);
}`
	_ = os.WriteFile(filepath.Join(pageDir, "page.tsx"), []byte(pageCode), 0644)

	// Create a canvas page with no static buttons (should declare Canvas FactGap)
	canvasDir := filepath.Join(tmpDir, "src", "app", "editor")
	_ = os.MkdirAll(canvasDir, 0755)
	canvasCode := `import React from 'react';
export default function CanvasEditor() {
	return (
		<div className="editor-container">
			<canvas id="main-flow-canvas" width={800} height={600} />
		</div>
	);
}`
	_ = os.WriteFile(filepath.Join(canvasDir, "page.tsx"), []byte(canvasCode), 0644)

	// Build Evidence Index
	appID := "app_test_demo"
	appName := "Test Demo Application"
	detected := scanner.DetectProject(tmpDir)
	pages := scanner.DetectProjectPages(tmpDir)
	catalog := extractor.NewI18nCatalog()
	catalog.LoadI18n(tmpDir)
	catalog.LoadToolDefinitions(tmpDir)
	index, savedPath, err := BuildAndSaveEvidenceIndexFromScan(tmpDir, outDir, appID, appName, "nextjs", detected, pages, catalog)
	if err != nil {
		t.Fatalf("BuildAndSaveEvidenceIndexFromScan failed: %v", err)
	}

	if index.AppID != appID || index.AppName != appName {
		t.Fatalf("unexpected app_id or app_name: %q / %q", index.AppID, index.AppName)
	}
	if index.SchemaVersion != SchemaVersion {
		t.Fatalf("unexpected schema_version: %q, want: %q", index.SchemaVersion, SchemaVersion)
	}

	// Check summary
	if index.Summary.TotalPages < 2 {
		t.Errorf("expected at least 2 pages, got %d", index.Summary.TotalPages)
	}
	if index.Summary.TotalControls < 3 {
		t.Errorf("expected at least 3 controls, got %d", index.Summary.TotalControls)
	}
	if index.Summary.TotalGaps < 1 {
		t.Errorf("expected at least 1 gap (canvas workspace), got %d", index.Summary.TotalGaps)
	}
	foundCanvasGap := false
	for _, gap := range index.Gaps {
		if gap.GapType == GapTypeCanvasWorkspace {
			foundCanvasGap = true
			if gap.Reason != "CANVAS_NO_STATIC_DOM" {
				t.Errorf("unexpected canvas gap reason: %s", gap.Reason)
			}
		}
	}
	if !foundCanvasGap {
		t.Errorf("expected canvas workspace gap, got gaps: %#v", index.Gaps)
	}

	// Verify author claims from README
	foundAuthClaim := false
	for _, claim := range index.AuthorClaims {
		if strings.Contains(claim.Name, "User Authentication") {
			foundAuthClaim = true
			if claim.ContentHash == "" {
				t.Errorf("author claim missing ContentHash: %#v", claim)
			}
		}
	}
	if !foundAuthClaim {
		t.Errorf("expected User Authentication author claim, got: %#v", index.AuthorClaims)
	}

	// Verify file was written to expected path
	expectedFile := filepath.Join(outDir, appID+".evidence.json")
	if savedPath != expectedFile {
		t.Fatalf("expected saved path %q, got %q", expectedFile, savedPath)
	}
	if fi, err := os.Stat(savedPath); err != nil || fi.Size() == 0 {
		t.Fatalf("evidence index file not found or empty: %v", err)
	}

	// Test LoadEvidenceIndex
	loaded, err := LoadEvidenceIndex(savedPath)
	if err != nil {
		t.Fatalf("LoadEvidenceIndex failed: %v", err)
	}
	if loaded.AppID != index.AppID || len(loaded.Controls) != len(index.Controls) {
		t.Fatalf("loaded index mismatch: %#v vs %#v", loaded.Summary, index.Summary)
	}
}

func TestReadByEvidenceID(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "src", "Cart.tsx")
	_ = os.MkdirAll(filepath.Dir(filePath), 0755)
	sourceCode := `line 1: import React from 'react';
line 2: export function Cart() {
line 3:   const checkout = () => {};
line 4:   return (
line 5:     <button id="checkout-btn" onClick={checkout}>Checkout</button>
line 6:   );
line 7: }`
	_ = os.WriteFile(filePath, []byte(sourceCode), 0644)

	relFile := "src/Cart.tsx"
	ctrlID := ComputeEvidenceID("control", "/cart", relFile, 5, "btn_cart_checkout")
	index := &EvidenceIndex{
		SchemaVersion: SchemaVersion,
		AppID:         "app_read_test",
		Controls: []ControlEvidence{
			{
				EvidenceID:  ctrlID,
				RoutePath:   "/cart",
				Tag:         "button",
				SourceLoc:   fmt.Sprintf("%s:5", relFile),
				LineRange:   [2]int{5, 5},
				StaticText:  "Checkout",
				ContentHash: ComputeContentHash("checkout"),
				Handlers: []HandlerEvidence{
					{Event: "click", HandlerExpr: "checkout"},
				},
			},
		},
	}

	// Query existing ID
	detail, err := ReadByEvidenceID(index, tmpDir, ctrlID)
	if err != nil {
		t.Fatalf("ReadByEvidenceID failed: %v", err)
	}
	if !detail.OK || detail.EvidenceID != ctrlID {
		t.Fatalf("detail mismatch: %#v", detail)
	}
	if !strings.Contains(detail.ContextCode, "Checkout") {
		t.Fatalf("context code missing snippet: %s", detail.ContextCode)
	}

	// Query non-existing ID
	_, err = ReadByEvidenceID(index, tmpDir, "evi:nonexistent:id")
	if err == nil {
		t.Fatalf("expected error for non-existent evidence_id, got nil")
	}
}

func TestReadRoutePaginated(t *testing.T) {
	index := &EvidenceIndex{
		SchemaVersion: SchemaVersion,
		AppID:         "app_paged_test",
		Controls: []ControlEvidence{
			{EvidenceID: "ctrl_1", RoutePath: "/products", StaticText: "Item 1"},
			{EvidenceID: "ctrl_2", RoutePath: "/products", StaticText: "Item 2"},
			{EvidenceID: "ctrl_3", RoutePath: "/products", StaticText: "Item 3"},
			{EvidenceID: "ctrl_4", RoutePath: "/products", StaticText: "Item 4"},
			{EvidenceID: "ctrl_5", RoutePath: "/products", StaticText: "Item 5"},
			{EvidenceID: "ctrl_other", RoutePath: "/about", StaticText: "Contact Us"},
		},
	}

	// Page 1, limit 2
	res, err := ReadRoutePaginated(index, "/products", 1, 2)
	if err != nil {
		t.Fatalf("ReadRoutePaginated page 1 failed: %v", err)
	}
	if len(res.Items) != 2 || res.Pagination.TotalItems != 5 || res.Pagination.TotalPages != 3 {
		t.Fatalf("unexpected page 1 result: %#v", res.Pagination)
	}
	if !res.Pagination.HasMore || res.Pagination.NextPage != 2 {
		t.Fatalf("expected has_more=true, next_page=2: %#v", res.Pagination)
	}

	// Page 3 (last page with 1 item)
	res3, err := ReadRoutePaginated(index, "/products", 3, 2)
	if err != nil {
		t.Fatalf("ReadRoutePaginated page 3 failed: %v", err)
	}
	if len(res3.Items) != 1 || res3.Pagination.HasMore {
		t.Fatalf("unexpected page 3 result: %#v", res3.Pagination)
	}
	if res3.Items[0].EvidenceID != "ctrl_5" {
		t.Errorf("expected ctrl_5 on page 3, got: %s", res3.Items[0].EvidenceID)
	}

	// Page out of bounds
	res4, err := ReadRoutePaginated(index, "/products", 4, 2)
	if err != nil {
		t.Fatalf("ReadRoutePaginated page 4 failed: %v", err)
	}
	if len(res4.Items) != 0 || res4.Pagination.HasMore {
		t.Fatalf("expected empty page 4, got: %#v", res4)
	}
}

func TestReadFileSliceSecurityTraversalProtection(t *testing.T) {
	tmpDir := t.TempDir()
	secretFile := filepath.Join(tmpDir, "secret.txt")
	_ = os.WriteFile(secretFile, []byte("super secret data"), 0644)

	subDir := filepath.Join(tmpDir, "project")
	_ = os.MkdirAll(subDir, 0755)
	codeFile := filepath.Join(subDir, "main.js")
	_ = os.WriteFile(codeFile, []byte("line1\nline2\nline3\nline4\nline5\n"), 0644)

	// Valid slice read
	slice, err := ReadFileSlice(subDir, "main.js", 2, 4)
	if err != nil {
		t.Fatalf("ReadFileSlice failed: %v", err)
	}
	if slice.TotalLines != 5 || slice.StartLine != 2 || slice.EndLine != 4 {
		t.Fatalf("unexpected slice range: %#v", slice)
	}
	if !strings.Contains(slice.Content, "line2") || !strings.Contains(slice.Content, "line4") {
		t.Fatalf("unexpected slice content: %s", slice.Content)
	}

	// Directory traversal attack attempt (../secret.txt)
	_, err = ReadFileSlice(subDir, "../secret.txt", 1, 1)
	if err == nil {
		t.Fatalf("expected security violation for directory traversal ../, but read succeeded")
	}
	if !strings.Contains(err.Error(), "security violation") {
		t.Fatalf("expected error mentioning security violation, got: %v", err)
	}

	// Absolute path attack attempt
	_, err = ReadFileSlice(subDir, secretFile, 1, 1)
	if err == nil {
		t.Fatalf("expected security violation for absolute path, but read succeeded")
	}
}

func TestApplyOverrides(t *testing.T) {
	index := &EvidenceIndex{
		SchemaVersion: SchemaVersion,
		AppID:         "app_override_demo",
		Controls: []ControlEvidence{
			{
				EvidenceID: "evi:ctrl:cart:88:icon_cart",
				RoutePath:  "/cart",
				SourceLoc:  "src/components/Cart.tsx:88",
				Tag:        "button",
				Status:     "gap_present",
				StaticText: "Action Button",
			},
		},
		Gaps: []FactGapEvidence{
			{
				GapID:             "gap_canvas_editor_view",
				EvidenceID:        "evi:gap:editor:view:1:canvas",
				GapType:           GapTypeCanvasWorkspace,
				RoutePath:         "/editor",
				SourceLoc:         "src/views/Editor.vue:15",
				ObjectFingerprint: "fingerprint_1234",
				Reason:            "CANVAS_NO_STATIC_DOM",
				Status:            "unresolved",
			},
			{
				GapID:             "gap_icon_cart",
				EvidenceID:        "evi:gap:cart:btn:1:icon",
				GapType:           GapTypeIconWithoutLabel,
				RoutePath:         "/cart",
				SourceLoc:         "src/components/Cart.tsx:88",
				ObjectFingerprint: "fingerprint_5678",
				Reason:            "ICON_WITHOUT_TEXT",
				Status:            "unresolved",
			},
		},
	}

	tmpDir := t.TempDir()
	overridesPath := filepath.Join(tmpDir, "overrides.json")

	cfg := OverrideConfig{
		Version: "1.0.0",
		AppID:   "app_override_demo",
		Overrides: []OverrideItem{
			{
				TargetGapID:       "gap_canvas_editor_view",
				TargetFingerprint: "fingerprint_1234",
				ResolvedSemantics: OverrideResolvedSemantics{
					Role:   "canvas_workspace",
					Label:  "Export diagram data",
					Action: "export_diagram",
				},
			},
			{
				TargetGapID: "gap_icon_cart",
				ResolvedSemantics: OverrideResolvedSemantics{
					Role:  "Core Conversion",
					Label: "Add to cart",
				},
			},
		},
	}

	data, _ := json.MarshalIndent(cfg, "", "  ")
	_ = os.WriteFile(overridesPath, data, 0644)

	resolved, err := ApplyOverrides(index, overridesPath)
	if err != nil {
		t.Fatalf("ApplyOverrides failed: %v", err)
	}
	if len(resolved) != 2 {
		t.Fatalf("expected 2 resolved gaps, got %d", len(resolved))
	}

	// Verify first gap resolved
	g1 := index.Gaps[0]
	if g1.Status != "resolved_by_override" {
		t.Errorf("expected gap status resolved_by_override, got: %s", g1.Status)
	}
	if g1.OverrideBinding == nil || g1.OverrideBinding.ResolvedAction != "export_diagram" {
		t.Errorf("override binding mismatch: %#v", g1.OverrideBinding)
	}

	// Verify second gap resolved
	g2 := index.Gaps[1]
	if g2.Status != "resolved_by_override" || g2.OverrideBinding.ResolvedLabel != "Add to cart" {
		t.Errorf("override binding for icon gap mismatch: %#v", g2.OverrideBinding)
	}

	// Verify associated control status and text updated
	if len(index.Controls) > 0 {
		c := index.Controls[0]
		if c.Status != "verified_positive" {
			t.Errorf("expected control status verified_positive, got %s", c.Status)
		}
		if c.StaticText != "Add to cart" {
			t.Errorf("expected control text 'Add to cart', got %s", c.StaticText)
		}
	}
}

func TestApplyOverridesDriftDetection(t *testing.T) {
	index := &EvidenceIndex{
		SchemaVersion: SchemaVersion,
		AppID:         "app_drift_demo",
		Gaps: []FactGapEvidence{
			{
				GapID:             "gap_drifted_editor",
				EvidenceID:        "evi:gap:editor:1:canvas",
				GapType:           GapTypeCanvasWorkspace,
				SourceLoc:         "src/views/Editor.vue:15",
				ObjectFingerprint: "NEW_CODE_FINGERPRINT_9999",
				Status:            "unresolved",
			},
		},
	}

	tmpDir := t.TempDir()
	overridesPath := filepath.Join(tmpDir, "overrides.json")

	cfg := OverrideConfig{
		Version: "1.0.0",
		AppID:   "app_drift_demo",
		Overrides: []OverrideItem{
			{
				TargetGapID:       "gap_drifted_editor",
				TargetFingerprint: "OLD_CODE_FINGERPRINT_1111", // Mismatched fingerprint!
				ResolvedSemantics: OverrideResolvedSemantics{
					Label: "Diagram canvas",
				},
			},
		},
	}
	data, _ := json.MarshalIndent(cfg, "", "  ")
	_ = os.WriteFile(overridesPath, data, 0644)

	resolved, err := ApplyOverrides(index, overridesPath)
	if err != nil {
		t.Fatalf("ApplyOverrides failed: %v", err)
	}
	if len(resolved) != 0 {
		t.Fatalf("expected 0 resolved due to drift, got %d", len(resolved))
	}
	if index.Gaps[0].Status != "override_drifted" {
		t.Fatalf("expected status 'override_drifted', got: %s", index.Gaps[0].Status)
	}
}

func TestBuildEvidenceIndexSkipsIgnoredDirsDeepTreesAndOversizedFiles(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmpDir, "package.json"), []byte(`{"name":"guard-app","dependencies":{"next":"14.0.0"}}`), 0644)

	appDir := filepath.Join(tmpDir, "src", "app")
	if err := os.MkdirAll(appDir, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(appDir, "page.tsx"), []byte(`export default function Page() { return <button>HomeBtn</button>; }`), 0644)
	_ = os.WriteFile(filepath.Join(appDir, "GoodComp.tsx"), []byte(`export function GoodComp() { return <button>GoodBtn</button>; }`), 0644)

	// Ignored directories (including mixed-case node_modules)
	for _, dirName := range []string{
		"node_modules", "Node_Modules", ".git", "dist", "build", ".next",
		".nuxt", "vendor", ".loopie", "coverage", "out", ".cache", "__pycache__",
	} {
		ignoredDir := filepath.Join(appDir, dirName, "nested")
		if err := os.MkdirAll(ignoredDir, 0755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(ignoredDir, "Ignored.tsx"), []byte(`export function Ignored() { return <button>ShouldNotScan</button>; }`), 0644)
	}

	// Deep directory > 12 levels
	deepDir := appDir
	for i := 1; i <= 14; i++ {
		deepDir = filepath.Join(deepDir, fmt.Sprintf("d%d", i))
	}
	if err := os.MkdirAll(deepDir, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(deepDir, "TooDeep.tsx"), []byte(`export function TooDeep() { return <button>DeepBtn</button>; }`), 0644)

	// Oversized file > 1MB
	hugeContent := "export const big = \"" + strings.Repeat("x", maxComponentFileSize+128) + "\";\nexport function Huge() { return <button>HugeBtn</button>; }\n"
	_ = os.WriteFile(filepath.Join(appDir, "Huge.tsx"), []byte(hugeContent), 0644)

	detected := scanner.DetectProject(tmpDir)
	pages := scanner.DetectProjectPages(tmpDir)
	catalog := extractor.NewI18nCatalog()
	catalog.LoadI18n(tmpDir)
	catalog.LoadToolDefinitions(tmpDir)
	index, err := BuildEvidenceIndexFromScan(tmpDir, "app_guard_test", "GuardApp", "nextjs", detected, pages, catalog)
	if err != nil {
		t.Fatalf("BuildEvidenceIndexFromScan failed: %v", err)
	}

	foundGood := false
	for _, comp := range index.Components {
		lowerPath := strings.ToLower(comp.FilePath)
		if strings.Contains(lowerPath, "goodcomp.tsx") {
			foundGood = true
		}
		for _, forbidden := range []string{"ignored.tsx", "toodeep.tsx", "huge.tsx", "node_modules", ".git", "dist"} {
			if strings.Contains(lowerPath, forbidden) {
				t.Fatalf("unexpected component scanned: %s", comp.FilePath)
			}
		}
	}
	if !foundGood {
		t.Fatalf("expected GoodComp.tsx to be discovered, got components: %#v", index.Components)
	}
	for _, ctrl := range index.Controls {
		if ctrl.StaticText == "ShouldNotScan" || ctrl.StaticText == "DeepBtn" || ctrl.StaticText == "HugeBtn" {
			t.Fatalf("unexpected control extracted from skipped file: %#v", ctrl)
		}
	}
}

func TestDiscoverRelatedComponentsMaxFileLimit(t *testing.T) {
	tmpDir := t.TempDir()
	compDir := filepath.Join(tmpDir, "src", "app", "many")
	if err := os.MkdirAll(compDir, 0755); err != nil {
		t.Fatal(err)
	}
	pageFile := filepath.Join(compDir, "page.tsx")
	_ = os.WriteFile(pageFile, []byte(`export default function Page() { return <div />; }`), 0644)

	for i := 0; i < 550; i++ {
		p := filepath.Join(compDir, fmt.Sprintf("Comp%03d.tsx", i))
		_ = os.WriteFile(p, []byte(`export function C() { return <button>ok</button>; }`), 0644)
	}

	files := discoverRelatedComponents(tmpDir, scanner.PageDefinition{
		Path:     "/many",
		FilePath: pageFile,
	}, 2)
	if len(files) != maxComponentFiles {
		t.Fatalf("expected discovered components capped at %d, got %d", maxComponentFiles, len(files))
	}
}

func TestReadFileSliceLongLine(t *testing.T) {
	tmpDir := t.TempDir()
	longLine := strings.Repeat("a", 200*1024)
	content := longLine + "\nsecond_line_marker\n"
	if err := os.WriteFile(filepath.Join(tmpDir, "long.js"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	slice, err := ReadFileSlice(tmpDir, "long.js", 1, 2)
	if err != nil {
		t.Fatalf("ReadFileSlice failed on >128KB single line: %v", err)
	}
	if slice.TotalLines != 2 || slice.StartLine != 1 || slice.EndLine != 2 {
		t.Fatalf("unexpected slice metadata: %#v", slice)
	}
	if !strings.Contains(slice.Content, longLine) {
		t.Fatalf("expected full 200KB line in slice content, got len=%d", len(slice.Content))
	}
	if !strings.Contains(slice.Content, "second_line_marker") {
		t.Fatalf("expected second line marker in slice content")
	}
}

func TestReadRoutePaginatedNoRootCollision(t *testing.T) {
	index := &EvidenceIndex{
		SchemaVersion: SchemaVersion,
		AppID:         "app_root_test",
		Controls: []ControlEvidence{
			{EvidenceID: "ctrl_home", RoutePath: "/", StaticText: "Home Action"},
			{EvidenceID: "ctrl_root_dir", RoutePath: "/root", StaticText: "Root Admin"},
		},
	}
	resHome, err := ReadRoutePaginated(index, "/", 1, 20)
	if err != nil {
		t.Fatalf("ReadRoutePaginated / failed: %v", err)
	}
	if len(resHome.Items) != 1 || resHome.Items[0].EvidenceID != "ctrl_home" {
		t.Fatalf("expected only ctrl_home for '/', got %+v", resHome.Items)
	}

	resRoot, err := ReadRoutePaginated(index, "/root", 1, 20)
	if err != nil {
		t.Fatalf("ReadRoutePaginated /root failed: %v", err)
	}
	if len(resRoot.Items) != 1 || resRoot.Items[0].EvidenceID != "ctrl_root_dir" {
		t.Fatalf("expected only ctrl_root_dir for '/root', got %+v", resRoot.Items)
	}
}

func TestApplyOverridesRecomputesControlContentHash(t *testing.T) {
	tmpDir := t.TempDir()
	overridesPath := filepath.Join(tmpDir, "overrides.json")
	if err := os.WriteFile(overridesPath, []byte(`{
  "overrides": [{
    "target_gap_id": "gap_icon_1",
    "resolved_semantics": {
      "label": "Save Settings",
      "role": "core_conversion"
    }
  }]
}`), 0644); err != nil {
		t.Fatal(err)
	}

	idx := &EvidenceIndex{
		SchemaVersion: SchemaVersion,
		AppID:         "app_ovr",
		Controls: []ControlEvidence{{
			EvidenceID:  "evi:control:home:src/App.tsx:10:btn",
			RoutePath:   "/",
			Tag:         "button",
			SourceLoc:   "src/App.tsx:10",
			StaticText:  "",
			Handlers:    []HandlerEvidence{{Event: "click", HandlerExpr: "save()"}},
			Status:      "gap_present",
			ContentHash: ComputeContentHash("evi:control:home:src/App.tsx:10:btn", "src/App.tsx:10", "button", "", "save()"),
		}},
		Gaps: []FactGapEvidence{{
			GapID:     "gap_icon_1",
			GapType:   GapTypeIconWithoutLabel,
			SourceLoc: "src/App.tsx:10",
			Status:    "unresolved",
		}},
	}

	resolved, err := ApplyOverrides(idx, overridesPath)
	if err != nil {
		t.Fatalf("ApplyOverrides failed: %v", err)
	}
	if len(resolved) != 1 {
		t.Fatalf("expected 1 resolved gap, got %d", len(resolved))
	}
	expected := ComputeContentHash("evi:control:home:src/App.tsx:10:btn", "src/App.tsx:10", "button", "Save Settings", "save()")
	if idx.Controls[0].ContentHash != expected {
		t.Fatalf("expected ContentHash recomputed to %s, got %s", expected, idx.Controls[0].ContentHash)
	}
}
