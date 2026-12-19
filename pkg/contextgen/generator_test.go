package contextgen

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/extractor"
	"github.com/loopie/cli/pkg/scanner"
)

func TestRouteModuleSegmentsSkipsDynamicAndGroupedSegments(t *testing.T) {
	got := routeModuleSegments("/[countryCode]/(main)/account/profile/[id]")
	want := []string{"account", "profile"}
	if len(got) != len(want) {
		t.Fatalf("unexpected module segments: %#v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("route module segment %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestGenerateRoutePrefixOmitsParallelRouteSlots(t *testing.T) {
	if got := GenerateRoutePrefix("/[countryCode]/account/@dashboard"); got != "account" {
		t.Fatalf("parallel route slot leaked into event prefix: %q", got)
	}
	if got := GenerateRoutePrefix("/@dashboard"); got != "dashboard" {
		t.Fatalf("standalone parallel route prefix changed unexpectedly: %q", got)
	}
}

func TestIsNonRenderableInteractiveSource(t *testing.T) {
	for _, path := range []string{
		"app/i18n/en-US/gen.php",
		"src/locales/zh-CN.json",
		"docs/assets/search.js",
	} {
		if !isNonRenderableInteractiveSource(path) {
			t.Fatalf("expected resource path to be excluded: %s", path)
		}
	}
	if isNonRenderableInteractiveSource("src/pages/settings.vue") {
		t.Fatal("renderable page was incorrectly excluded")
	}
}

func TestGeneratePageSummaryNoCliche(t *testing.T) {
	page := scanner.PageDefinition{
		Path:     "/base64-file-converter",
		Name:     "Base64 file converter",
		ViewType: "functional_page",
	}
	skel := extractor.PageSkeleton{
		ToolMeta: map[string]string{
			"title":       "Base64 file converter",
			"description": "Convert a string, file, or image into its base64 representation.",
			"category":    "Converter",
			"network":     "offline_only",
		},
		Headings:     []string{"Base64 file converter"},
		CardTitles:   []string{"Base64 to file", "File to base64"},
		FormLabels:   []string{"File Name", "Extension"},
		Placeholders: []string{"Download filename", "Extension"},
		RawButtons: []extractor.InteractiveElement{
			{Text: "Download file", RoleType: "button"},
			{Text: "Copy", RoleType: "button"},
			{Text: "File Name", RoleType: "input"},
		},
	}

	summary := GeneratePageSummary(page, skel, nil, true)

	// Verify absence of all known cliché templates
	bannedPhrases := []string{
		"provide efficient solutions to meet user needs",
		"address pain points in data conversion and processing",
		"the page design follows minimalist input",
		"focus on core conversions such as downloading restored files, copying Base64 strings, or starting checkout",
	}
	for _, phrase := range bannedPhrases {
		if strings.Contains(summary, phrase) {
			t.Errorf("cliché detected in summary: %q", phrase)
		}
	}

	// Verify 4-part structure presence
	requiredHeaders := []string{
		"**1. Page Positioning & Hierarchy**",
		"**2. Core Functionality & Data Flow**",
		"**3. Page Layout & Sections**",
		"**4. Runtime Characteristics**",
	}
	for _, header := range requiredHeaders {
		if !strings.Contains(summary, header) {
			t.Errorf("missing required 4-part structure header: %q", header)
		}
	}

	// Verify layout card titles
	if !strings.Contains(summary, "Base64 to file") || !strings.Contains(summary, "File to base64") {
		t.Errorf("summary missing card titles: %s", summary)
	}

	// Verify offline feature
	if !strings.Contains(summary, "Runs purely client-side offline") {
		t.Errorf("expected offline feature note, got: %s", summary)
	}
}

func TestGenerateControlDescriptionContextAware(t *testing.T) {
	// Generic context awareness: same button on different pages gets differentiated by page context without benchmark hardcoding
	pageA := scanner.PageDefinition{Path: "/orders/invoice", Name: "Invoice Export"}
	pageB := scanner.PageDefinition{Path: "/settings/api-keys", Name: "API Keys"}

	copyBtn := extractor.InteractiveElement{Text: "Copy", ClickHandler: "copy()"}
	descA := generateControlDescriptionWithCatalog(copyBtn, pageA, "Core Conversion", nil)
	descB := generateControlDescriptionWithCatalog(copyBtn, pageB, "Core Conversion", nil)
	if !strings.Contains(descA, "Invoice Export") || !strings.Contains(descB, "API Keys") {
		t.Errorf("expected generic page context in copy descriptions, got descA=%q descB=%q", descA, descB)
	}
	if descA == descB {
		t.Errorf("expected distinct descriptions across pages, got identical %q", descA)
	}

	startBtn := extractor.InteractiveElement{Text: "Start", ClickHandler: "start()"}
	startDesc := generateControlDescriptionWithCatalog(startBtn, pageA, "Core Conversion", nil)
	if !strings.Contains(startDesc, "Invoice Export") || strings.Contains(startDesc, "trial") {
		t.Errorf("unexpected start description: %s", startDesc)
	}

	dlBtn := extractor.InteractiveElement{Text: "Download", ClickHandler: "download()"}
	dlDesc := generateControlDescriptionWithCatalog(dlBtn, pageB, "Core Conversion", nil)
	if !strings.Contains(dlDesc, "API Keys") || !strings.Contains(dlDesc, "download") {
		t.Errorf("unexpected download description: %s", dlDesc)
	}

	// Empty text returns empty string
	emptyBtn := extractor.InteractiveElement{Text: ""}
	if got := generateControlDescriptionWithCatalog(emptyBtn, pageA, "Core Conversion", nil); got != "" {
		t.Errorf("expected empty string for empty text, got: %q", got)
	}
}

func TestGenerateProjectContextWithOutputDirIsolatesWrites(t *testing.T) {
	sourceDir := t.TempDir()
	outDir := t.TempDir()

	// 1. Set up a minimal project in sourceDir
	packageJSON := `{"name": "isolated-test-project"}`
	if err := os.WriteFile(filepath.Join(sourceDir, "package.json"), []byte(packageJSON), 0644); err != nil {
		t.Fatal(err)
	}
	srcDir := filepath.Join(sourceDir, "src")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatal(err)
	}
	indexHTML := `<!DOCTYPE html><html><head><title>Isolated Test</title></head><body><button id="cta-btn">Click Me</button></body></html>`
	if err := os.WriteFile(filepath.Join(srcDir, "index.html"), []byte(indexHTML), 0644); err != nil {
		t.Fatal(err)
	}

	// Record directory entries and file count in sourceDir before generation
	initialFiles := make(map[string]int64)
	err := filepath.Walk(sourceDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(sourceDir, path)
		initialFiles[rel] = info.Size()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	appID := "app_iso_test"
	appName := "Isolated Test App"
	framework := "vanilla"

	// 2. Call GenerateProjectContextWithOutputDir with outDir
	res, err := GenerateProjectContextWithOutputDir(sourceDir, outDir, appID, appName, framework)
	if err != nil {
		t.Fatalf("GenerateProjectContextWithOutputDir failed: %v", err)
	}

	// 3. Verify target artifacts exist in outDir
	expectedMD := filepath.Join(outDir, appID+".md")
	expectedJSON := filepath.Join(outDir, appID+".json")
	expectedEvents := filepath.Join(outDir, appID+".events.json")
	expectedEvidence := filepath.Join(outDir, appID+".evidence.json")

	if res.FilePath != expectedMD {
		t.Errorf("expected FilePath %q, got %q", expectedMD, res.FilePath)
	}
	if res.JsonPath != expectedJSON {
		t.Errorf("expected JsonPath %q, got %q", expectedJSON, res.JsonPath)
	}
	if res.EventPath != expectedEvents {
		t.Errorf("expected EventPath %q, got %q", expectedEvents, res.EventPath)
	}
	if res.EvidencePath != expectedEvidence {
		t.Errorf("expected EvidencePath %q, got %q", expectedEvidence, res.EvidencePath)
	}

	for _, p := range []string{expectedMD, expectedJSON, expectedEvents, expectedEvidence} {
		if fi, err := os.Stat(p); err != nil || fi.Size() == 0 {
			t.Errorf("expected artifact file to exist with non-zero size: %s (err: %v)", p, err)
		}
	}

	// 4. Verify ZERO new or modified files in sourceDir
	// Specifically ensure .loopie does NOT exist
	loopieDir := filepath.Join(sourceDir, ".loopie")
	if _, err := os.Stat(loopieDir); !os.IsNotExist(err) {
		t.Fatalf("expected .loopie to NOT exist in sourceDir, but it exists: %s", loopieDir)
	}

	// Verify exact file set in sourceDir after generation matches initialFiles
	currentFiles := make(map[string]int64)
	err = filepath.Walk(sourceDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(sourceDir, path)
		currentFiles[rel] = info.Size()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(currentFiles) != len(initialFiles) {
		t.Fatalf("sourceDir file count changed: before=%d, after=%d. Extra: %#v", len(initialFiles), len(currentFiles), currentFiles)
	}
	for rel, sz := range initialFiles {
		curSz, exists := currentFiles[rel]
		if !exists {
			t.Errorf("initial file missing after generation: %s", rel)
		} else if curSz != sz {
			t.Errorf("file size modified in sourceDir: %s (%d != %d)", rel, curSz, sz)
		}
	}
}

func TestSafeRelPathFallback(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "contexts", "app.md")
	rel := safeRelPath(dir, target)
	expected := "contexts/app.md"
	if rel != expected {
		t.Errorf("expected same-volume rel %q, got %q", expected, rel)
	}

	if runtime.GOOS == "windows" {
		crossDriveBase := `D:\project\source`
		crossDriveTarget := `C:\Users\temp\out\app.md`
		crossRel := safeRelPath(crossDriveBase, crossDriveTarget)
		expectedCross := "C:/Users/temp/out/app.md"
		if crossRel != expectedCross {
			t.Errorf("expected cross-volume fallback %q, got %q", expectedCross, crossRel)
		}
	}
}

func TestProTryWordBoundary(t *testing.T) {
	dummyPage := scanner.PageDefinition{Path: "/test", Name: "Test Page"}

	// 1. Profile / Progress / Products / Province must NOT be Core Conversion (OEC)
	negatives := []struct {
		text string
		tag  string
		desc string
	}{
		{text: "User Profile", tag: "a", desc: "User Profile"},
		{text: "Profile", tag: "button", desc: "Profile navigation"},
		{text: "Task Progress", tag: "div", desc: "Progress bar"},
		{text: "Explore Products", tag: "a", desc: "Products catalog"},
		{text: "Province", tag: "input", desc: "Province text input"},
		{text: "country-select", tag: "select", desc: "Country selector"},
		{text: "Select Country", tag: "select", desc: "Select country dropdown"},
		{text: "Time Entry", tag: "input", desc: "Time entry input"},
	}

	for _, tc := range negatives {
		el := extractor.InteractiveElement{Text: tc.text, Tag: tc.tag}
		role := InferConversionRole(el)
		if role == "Core Conversion" {
			t.Errorf("false positive OEC for %q: got %q", tc.text, role)
		}

		desc := generateControlDescriptionWithCatalog(el, dummyPage, role, nil)
		if strings.Contains(desc, "paid plan subscription") || strings.Contains(desc, "subscription") {
			t.Errorf("false commercial description for %q: %s", tc.text, desc)
		}
		if strings.Contains(desc, "trial") || strings.Contains(desc, "free") {
			t.Errorf("false trial description for %q: %s", tc.text, desc)
		}
	}

	// 2. Legitimate Pro subscription & Try Free vs non-OEC Try Again
	positives := []struct {
		text        string
		tag         string
		handler     string
		expectOEC   bool
		prohibitSub bool
	}{
		{text: "Upgrade to Pro", tag: "button", expectOEC: true, prohibitSub: false},
		{text: "Pro", tag: "button", expectOEC: true, prohibitSub: false},
		{text: "Try Free", tag: "button", expectOEC: true, prohibitSub: false},
		{text: "Try Again", tag: "button", expectOEC: false, prohibitSub: true},
		{text: "New Game", tag: "button", expectOEC: true, prohibitSub: true},
	}

	for _, tc := range positives {
		el := extractor.InteractiveElement{Text: tc.text, Tag: tc.tag, ClickHandler: tc.handler}
		role := InferConversionRole(el)
		if tc.expectOEC && role != "Core Conversion" {
			t.Errorf("expected Core Conversion for %q, got %q", tc.text, role)
		}
		if !tc.expectOEC && role == "Core Conversion" {
			t.Errorf("expected %q NOT to be Core Conversion, got %q", tc.text, role)
		}
		desc := generateControlDescriptionWithCatalog(el, dummyPage, role, nil)
		if tc.prohibitSub {
			if strings.Contains(desc, "trial") {
				t.Errorf("game restart %q must not describe as trial: %s", tc.text, desc)
			}
		}
	}
}

func TestAddToCartOEC(t *testing.T) {
	dummyPage := scanner.PageDefinition{Path: "/products/t-shirt", Name: "Product Detail"}

	cartCases := []struct {
		text    string
		tag     string
		handler string
	}{
		{text: "Add to Cart", tag: "button"},
		{text: "Add to bag", tag: "button"},
		{text: "Add to Basket", tag: "button"},
		{text: "Cart", tag: "button"},
		{text: "", tag: "button", handler: "handleAddToCart()"},
	}

	for _, tc := range cartCases {
		el := extractor.InteractiveElement{Text: tc.text, Tag: tc.tag, ClickHandler: tc.handler}
		role := InferConversionRole(el)
		if role != "Core Conversion" {
			t.Errorf("expected Core Conversion for cart action %q (handler=%q), got %q", tc.text, tc.handler, role)
		}

		if tc.text != "" {
			desc := generateControlDescriptionWithCatalog(el, dummyPage, role, nil)
			if !strings.Contains(desc, "shopping cart") {
				t.Errorf("expected shopping cart in description for %q, got: %s", tc.text, desc)
			}
		}
	}
}

func TestNetworkUnknownWhenNoNetworkCalls(t *testing.T) {
	page := scanner.PageDefinition{
		Path:     "/home",
		Name:     "Home",
		ViewType: "route_page",
	}

	// 1. Unknown network mode
	skelUnknown := extractor.PageSkeleton{
		ToolMeta: map[string]string{
			"title":   "Home",
			"network": "unknown",
		},
	}
	summaryUnknown := GeneratePageSummary(page, skelUnknown, nil, true)
	if strings.Contains(summaryUnknown, "Runs purely client-side offline") || strings.Contains(summaryUnknown, "without backend API") {
		t.Errorf("unknown network falsely claimed offline_only: %s", summaryUnknown)
	}
	if !strings.Contains(summaryUnknown, "Supports immediate client-side computation") {
		t.Errorf("expected neutral compute description for unknown network: %s", summaryUnknown)
	}

	// 2. Explicit offline mode
	skelOffline := extractor.PageSkeleton{
		ToolMeta: map[string]string{
			"title":   "Offline Tool",
			"network": "offline_only",
		},
	}
	summaryOffline := GeneratePageSummary(page, skelOffline, nil, true)
	if !strings.Contains(summaryOffline, "Runs purely client-side offline") {
		t.Errorf("expected offline notice when explicitly offline_only: %s", summaryOffline)
	}
}

func TestFrameworkIndustrySeparation(t *testing.T) {
	sourceDir := t.TempDir()
	outDir := t.TempDir()

	// Create minimal Next.js-like project
	pkgJSON := `{"name": "test-medusa-storefront", "dependencies": {"next": "14.0.0", "react": "18.2.0"}}`
	if err := os.WriteFile(filepath.Join(sourceDir, "package.json"), []byte(pkgJSON), 0644); err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(sourceDir, "src", "app")
	if err := os.MkdirAll(appDir, 0755); err != nil {
		t.Fatal(err)
	}
	pageTSX := `export default function Page() { return <button>Add to Cart</button>; }`
	if err := os.WriteFile(filepath.Join(appDir, "page.tsx"), []byte(pageTSX), 0644); err != nil {
		t.Fatal(err)
	}

	// Intentionally pass industry as the framework argument
	res, err := GenerateProjectContextWithOutputDir(sourceDir, outDir, "app_fw_test", "Storefront", "shopping_ecommerce")
	if err != nil {
		t.Fatalf("generation failed: %v", err)
	}

	// Verify JSON file does not contain shopping_ecommerce as framework
	jsonData, err := os.ReadFile(res.JsonPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(jsonData), `"framework": "shopping_ecommerce"`) {
		t.Errorf("industry shopping_ecommerce polluted framework in JSON: %s", string(jsonData))
	}

	// Verify Markdown does not record industry as framework
	mdData, err := os.ReadFile(res.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(mdData), "- **Framework**: shopping_ecommerce") {
		t.Errorf("industry shopping_ecommerce polluted framework in Markdown: %s", string(mdData))
	}
}

func TestScanBoundaryExclusions(t *testing.T) {
	excludedPaths := []string{
		"backend/controllers/user.go",
		"src/backend/api.ts",
		"prisma/schema.prisma",
		"src/prisma/client.ts",
		"vendor/bundle.js",
		"dist/bundle.js",
		".next/static/chunks/main.js",
		"build/output.js",
	}

	for _, p := range excludedPaths {
		if !isNonRenderableInteractiveSource(p) {
			t.Errorf("expected %q to be excluded by isNonRenderableInteractiveSource", p)
		}
	}

	validPaths := []string{
		"src/components/Button.tsx",
		"src/modules/products/components/product-actions/index.tsx",
		"src/pages/checkout.vue",
	}

	for _, p := range validPaths {
		if isNonRenderableInteractiveSource(p) {
			t.Errorf("valid UI component %q was incorrectly excluded", p)
		}
	}
}

func TestChildComponentScanNotBlockedByElementCountThreshold(t *testing.T) {
	// E2 verification: Ensure child component scanning is NOT blocked by len(elements) < 10 threshold.
	tmpDir := t.TempDir()
	outDir := filepath.Join(tmpDir, ".loopie", "contexts")

	// 1. Create a page with 15 buttons
	pageDir := filepath.Join(tmpDir, "src", "app", "dashboard")
	if err := os.MkdirAll(pageDir, 0755); err != nil {
		t.Fatal(err)
	}

	var pageBtns []string
	for i := 1; i <= 15; i++ {
		pageBtns = append(pageBtns, fmt.Sprintf(`<button id="btn-page-%d" onClick={handleClick%d}>Page Action %d</button>`, i, i, i))
	}
	pageCode := fmt.Sprintf(`import React from 'react';
export default function DashboardPage() {
	return (
		<div>
			%s
		</div>
	);
}`, strings.Join(pageBtns, "\n\t\t\t"))
	_ = os.WriteFile(filepath.Join(pageDir, "page.tsx"), []byte(pageCode), 0644)

	// 2. Create child component in src/modules/dashboard/components/SubAction.tsx with 2 buttons
	modDir := filepath.Join(tmpDir, "src", "modules", "dashboard", "components")
	if err := os.MkdirAll(modDir, 0755); err != nil {
		t.Fatal(err)
	}
	subCode := `import React from 'react';
export function SubAction() {
	return (
		<div>
			<button id="btn-sub-child-1" onClick={handleSub1}>Sub Action 1</button>
			<button id="btn-sub-child-2" onClick={handleSub2}>Sub Action 2</button>
		</div>
	);
}`
	_ = os.WriteFile(filepath.Join(modDir, "SubAction.tsx"), []byte(subCode), 0644)

	res, err := GenerateProjectContextWithOutputDir(tmpDir, outDir, "app_e2_test", "E2 App", "nextjs")
	if err != nil {
		t.Fatalf("GenerateProjectContextWithOutputDir failed: %v", err)
	}

	// 15 from page + 2 from child component = 17 total controls
	if res.TotalButtons < 17 {
		t.Fatalf("expected at least 17 buttons (child component must be scanned even when page has >= 10 elements), got %d", res.TotalButtons)
	}
}

func TestCanvasWorkspaceFactGapAndNoSyntheticControls(t *testing.T) {
	// E6 verification: Completely remove DeconstructCanvasToolbar fake control injection, replaced by FactGap.
	tmpDir := t.TempDir()
	outDir := filepath.Join(tmpDir, ".loopie", "contexts")

	canvasDir := filepath.Join(tmpDir, "src", "app", "whiteboard")
	if err := os.MkdirAll(canvasDir, 0755); err != nil {
		t.Fatal(err)
	}
	canvasCode := `import React from 'react';
export default function WhiteboardPage() {
	return (
		<div className="canvas-wrapper">
			<canvas id="flowchart-canvas" width={1024} height={768} />
		</div>
	);
}`
	_ = os.WriteFile(filepath.Join(canvasDir, "page.tsx"), []byte(canvasCode), 0644)

	res, err := GenerateProjectContextWithOutputDir(tmpDir, outDir, "app_canvas_test", "Canvas App", "nextjs")
	if err != nil {
		t.Fatalf("GenerateProjectContextWithOutputDir failed: %v", err)
	}

	// Ensure no synthetic controls like btn_canvas_select_tool were injected
	if res.TotalButtons != 0 {
		t.Errorf("expected 0 buttons for canvas workspace (no fake buttons), got %d", res.TotalButtons)
	}

	// Load generated .evidence.json
	idx, err := evidence.LoadEvidenceIndex(res.EvidencePath)
	if err != nil {
		t.Fatalf("failed to load evidence index from %s: %v", res.EvidencePath, err)
	}

	if idx.Summary.TotalGaps < 1 {
		t.Fatalf("expected at least 1 FactGap in evidence index, got %d", idx.Summary.TotalGaps)
	}

	foundCanvasGap := false
	for _, gap := range idx.Gaps {
		if gap.GapType == evidence.GapTypeCanvasWorkspace {
			foundCanvasGap = true
			if gap.Reason != "CANVAS_NO_STATIC_DOM" {
				t.Errorf("unexpected gap reason: %s", gap.Reason)
			}
		}
	}
	if !foundCanvasGap {
		t.Errorf("expected FactGap with GapTypeCanvasWorkspace, got: %#v", idx.Gaps)
	}
}

func TestLocalizedControlLabelSurvivesInference(t *testing.T) {
	for label, want := range map[string]string{
		"Add to cart": "Core Conversion",
		"Upload":      "Core Input",
		"Reset":       "Reset",
		"Download":    "Core Conversion",
	} {
		btn := extractor.InteractiveElement{Text: label, Tag: "button"}
		role := InferConversionRole(btn)
		if role != want {
			t.Errorf("label %q: got %s, want %s", label, role, want)
		}
		desc := generateControlDescriptionWithCatalog(btn, scanner.PageDefinition{}, role, nil)
		if !strings.Contains(desc, label) {
			t.Errorf("description %q lost the original label %q", desc, label)
		}
	}
}
