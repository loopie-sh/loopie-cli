package agentproto

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/evidence"
)

const v3TestAppID = "app_semantic_v3"

func legacyV3BaseInput() *AgentSemanticInput {
	return &AgentSemanticInput{
		SchemaVersion: SchemaVersionV3,
		AppID:         v3TestAppID,
		GeneratedBy:   "agent:test",
		Pages: []SemanticPage{{
			Key:         "home",
			Name:        "Home",
			Paths:       []string{"/"},
			UserNeed:    "Start a deployment",
			Description: "Review status on the home deployment panel and click the deploy button to start a release.",
		}},
		Controls: []SemanticControl{
			{EvidenceID: "evi:control:home:btn_deploy", PageKey: "home", Title: "\"Start Deploy\" button", Purpose: "Start deployment and wait for results.", Kind: "button"},
			{EvidenceID: "evi:control:home:link_settings", PageKey: "home", Title: "\"Settings\" link", Purpose: "Open settings."},
			{EvidenceID: "evi:control:home:input_token", PageKey: "home", Title: "\"API token\" input", Purpose: "Enter a deployment credential."},
		},
		Exclusions: []SemanticExclusion{{
			EvidenceID:      "evi:gap:home:help_div",
			ReasonCode:      "non_interactive",
			ReviewedSources: []string{"src/pages/home.tsx:9"},
		}},
	}
}

func hasLegacyV3Error(report *SemanticV3Report, code string) bool {
	for _, item := range report.Errors {
		if item.Code == code {
			return true
		}
	}
	return false
}

func TestIsV3Schema(t *testing.T) {
	cases := []struct {
		version string
		want    bool
	}{
		{"3.2.0", true},
		{"3.3.0", true},
		{"3.1.0", false},
		{"2.0.0", false},
		{"1.0.0", false},
		{"", false},
		{"invalid", false},
		{"4.0.0", true},
	}
	for _, tc := range cases {
		if got := IsV3Schema(tc.version); got != tc.want {
			t.Fatalf("IsV3Schema(%q) = %v, want %v", tc.version, got, tc.want)
		}
	}
}

func TestValidateLegacyV3Basic_Valid(t *testing.T) {
	report, err := ValidateLegacyV3Basic(legacyV3BaseInput())
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if report == nil || !report.Valid || len(report.Errors) != 0 {
		t.Fatalf("expected valid report, got %+v", report)
	}
	if report.TotalPages != 1 || report.AnnotatedControls != 3 || report.ExcludedControls != 1 {
		t.Fatalf("unexpected counts: %+v", report)
	}
}

func TestValidateLegacyV3Basic_NilInput(t *testing.T) {
	report, err := ValidateLegacyV3Basic(nil)
	if err == nil || report == nil || report.Valid {
		t.Fatalf("expected nil input to fail closed, got report=%+v err=%v", report, err)
	}
	if !hasLegacyV3Error(report, "H7_INPUT_NIL") {
		t.Fatalf("expected H7_INPUT_NIL, got %+v", report.Errors)
	}
}

func TestValidateLegacyV3Basic_RejectsV4Schema(t *testing.T) {
	input := legacyV3BaseInput()
	input.SchemaVersion = SchemaVersionV4
	report, err := ValidateLegacyV3Basic(input)
	if err != nil {
		t.Fatalf("expected nil error for invalid document, got %v", err)
	}
	if report.Valid || !hasLegacyV3Error(report, "H7_SCHEMA_VERSION") {
		t.Fatalf("expected H7_SCHEMA_VERSION for v4 schema, got %+v", report.Errors)
	}
}

func TestValidateLegacyV3Basic_StructuralErrors(t *testing.T) {
	t.Run("missing_pages", func(t *testing.T) {
		input := legacyV3BaseInput()
		input.Pages = nil
		report, _ := ValidateLegacyV3Basic(input)
		if report.Valid || !hasLegacyV3Error(report, "H3_PAGES") {
			t.Fatalf("expected H3_PAGES, got %+v", report.Errors)
		}
	})

	t.Run("missing_page_fields", func(t *testing.T) {
		input := legacyV3BaseInput()
		input.Pages[0].Name = ""
		input.Pages[0].Paths = nil
		input.Pages[0].UserNeed = ""
		input.Pages[0].Description = "   "
		report, _ := ValidateLegacyV3Basic(input)
		for _, code := range []string{"H7_PAGE_NAME", "H7_PAGE_PATHS", "H3_PAGE_NEED", "H3_PAGE_DESCRIPTION"} {
			if !hasLegacyV3Error(report, code) {
				t.Fatalf("expected %s, got %+v", code, report.Errors)
			}
		}
	})

	t.Run("duplicate_page_key", func(t *testing.T) {
		input := legacyV3BaseInput()
		input.Pages = append(input.Pages, input.Pages[0])
		report, _ := ValidateLegacyV3Basic(input)
		if report.Valid || !hasLegacyV3Error(report, "H7_PAGE_DUPLICATE") {
			t.Fatalf("expected H7_PAGE_DUPLICATE, got %+v", report.Errors)
		}
	})

	t.Run("missing_control_title_and_purpose", func(t *testing.T) {
		input := legacyV3BaseInput()
		input.Controls[0].Title = " "
		input.Controls[1].Purpose = ""
		input.Controls[1].Unknown = ""
		report, _ := ValidateLegacyV3Basic(input)
		if report.Valid || !hasLegacyV3Error(report, "H4_TITLE") || !hasLegacyV3Error(report, "H4_PURPOSE") {
			t.Fatalf("expected H4_TITLE and H4_PURPOSE, got %+v", report.Errors)
		}
	})

	t.Run("structured_unknown_is_accepted", func(t *testing.T) {
		input := legacyV3BaseInput()
		input.Controls[2].Purpose = ""
		input.Controls[2].Unknown = "Runtime evidence is missing, so results cannot be verified."
		report, _ := ValidateLegacyV3Basic(input)
		if !report.Valid {
			t.Fatalf("structured unknown should cover the control, got %+v", report.Errors)
		}
	})

	t.Run("duplicate_control_id", func(t *testing.T) {
		input := legacyV3BaseInput()
		input.Controls = append(input.Controls, input.Controls[0])
		report, _ := ValidateLegacyV3Basic(input)
		if report.Valid || !hasLegacyV3Error(report, "H7_CONTROL_DUPLICATE") {
			t.Fatalf("expected H7_CONTROL_DUPLICATE, got %+v", report.Errors)
		}
	})

	t.Run("unknown_page_reference", func(t *testing.T) {
		input := legacyV3BaseInput()
		input.Controls[0].PageKey = "missing"
		report, _ := ValidateLegacyV3Basic(input)
		if report.Valid || !hasLegacyV3Error(report, "H7_CONTROL_PAGE") {
			t.Fatalf("expected H7_CONTROL_PAGE, got %+v", report.Errors)
		}
	})

	t.Run("unknown_kind", func(t *testing.T) {
		input := legacyV3BaseInput()
		input.Controls[0].Kind = "hologram"
		report, _ := ValidateLegacyV3Basic(input)
		if report.Valid || !hasLegacyV3Error(report, "H7_KIND") {
			t.Fatalf("expected H7_KIND, got %+v", report.Errors)
		}
	})

	t.Run("kind_overrides_validation_and_merge", func(t *testing.T) {
		input := legacyV3BaseInput()
		input.KindOverrides = map[string]string{
			input.Controls[0].EvidenceID: "display",
			"evi:control:missing":        "display",
			input.Controls[1].EvidenceID: "hologram",
		}
		report, _ := ValidateLegacyV3Basic(input)
		if report.Valid || !hasLegacyV3Error(report, "H7_KIND_OVERRIDE_KEY") || !hasLegacyV3Error(report, "H7_KIND_OVERRIDE_KIND") {
			t.Fatalf("expected kind override errors, got %+v", report.Errors)
		}
		if input.Controls[0].Kind != "display" {
			t.Fatalf("expected valid kind override to merge into control kind, got %q", input.Controls[0].Kind)
		}
	})
}

func TestRenderSemanticMarkdown(t *testing.T) {
	input := legacyV3BaseInput()
	input.Controls[2].Purpose = ""
	input.Controls[2].Unknown = "Missing runtime evidence"
	md := RenderSemanticMarkdown(input)
	for _, want := range []string{
		"# App Semantic Spec",
		"## Page: Home (`/`)",
		"**User Need**: Start a deployment",
		"### Interactive Controls",
		"`evi:control:home:btn_deploy`",
		"(unknown: Missing runtime evidence)",
		"## Exclusions",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("expected markdown to contain %q, got:\n%s", want, md)
		}
	}
	if RenderSemanticMarkdown(nil) != "" {
		t.Fatal("nil input must render empty markdown")
	}
}

func TestBuildSemanticTaskV4(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "index.html"), []byte(`<a href="/docs">Docs</a><button>Go</button>`), 0644)
	idx := &evidence.EvidenceIndex{
		SchemaVersion: "2.0.0",
		AppID:         "app_authoring_v4",
		Routes: []evidence.RouteEvidence{
			{EvidenceID: "r1", RoutePath: "/", RouteName: "Home", FilePath: "index.html"},
		},
		Controls: []evidence.ControlEvidence{
			{EvidenceID: "c1", RoutePath: "/", SourceLoc: "index.html:1", Tag: "button"},
		},
	}
	ledger := evidence.ConservationLedger{
		Participating: 2, Expected: 2, Processed: 2, SilentSkipped: 0, DisplayOnly: 0, UnreferencedFile: 0, Gated: 0,
	}
	idxV3 := &evidence.EvidenceIndexV3{
		VersionContentLock: evidence.VersionContentLock{
			SchemaVersion:  "3.3.0",
			DictVersion:    "dict-v4-test",
			RulesVersion:   "rules-v4-test",
			SourceTreeHash: "sha256:tree-v4-test",
		},
		AppID:              "app_authoring_v4",
		ConservationLedger: ledger,
	}
	task := BuildSemanticTaskV4("app_authoring_v4", ".loopie/contexts/app_authoring_v4.evidence.json", root, idxV3, idx)

	if task["task"] != "author_static_semantic_v4" {
		t.Fatalf("task = %v, want author_static_semantic_v4", task["task"])
	}
	if task["schema_version"] != "4.0.0" {
		t.Fatalf("schema_version = %v, want 4.0.0", task["schema_version"])
	}
	if task["dict_version"] != "dict-v4-test" || task["rules_version"] != "rules-v4-test" || task["source_tree_hash"] != "sha256:tree-v4-test" {
		t.Fatalf("unexpected lock fields: %v %v %v", task["dict_version"], task["rules_version"], task["source_tree_hash"])
	}
	if gotLedger, ok := task["conservation_ledger"].(evidence.ConservationLedger); !ok || gotLedger.Expected != 2 || gotLedger.Processed != 2 {
		t.Fatalf("unexpected conservation_ledger: %#v", task["conservation_ledger"])
	}
	order, ok := task["order"].([]string)
	if !ok || len(order) != 4 || order[0] != "product_profile" || order[1] != "core_tasks" || order[2] != "pages" || order[3] != "controls" {
		t.Fatalf("unexpected order: %#v", task["order"])
	}
	if task["apply_command"] != "loopie context apply --file <semantic.json> --json" {
		t.Fatalf("unexpected apply_command: %v", task["apply_command"])
	}
	gates, ok := task["gates"].([]map[string]string)
	if !ok {
		t.Fatalf("expected gates slice, got %T", task["gates"])
	}
	gateNames := map[string]bool{}
	for _, g := range gates {
		gateNames[g["gate"]] = true
	}
	for _, want := range []string{"H1", "H2", "H3", "H4", "H5", "H6", "H7", "D1", "D3", "Conservation", "DictVersionLock"} {
		if !gateNames[want] {
			t.Fatalf("gates missing %q: %+v", want, gates)
		}
	}
	summary, ok := task["context_summary"].(*ContextSummary)
	if !ok || summary == nil {
		t.Fatalf("expected context_summary in semantic task, got %T", task["context_summary"])
	}
	if summary.Totals.PageCount != 1 || summary.Totals.ControlCount != 1 || summary.Totals.SourceFileCount != 1 {
		t.Fatalf("unexpected task context_summary totals: %+v", summary.Totals)
	}
	instructions, _ := task["instructions"].(string)
	for _, requiredPhrase := range []string{
		"Page Descriptions",
		"No visual context, no forced spatial directions",
		"No verifiable static count, no forced numbers",
		"Never rely on external prior memory or fabricate features",
		"evidence_notes",
		"Never merge child controls onto a container",
		"three_evidence",
		"locator",
	} {
		if !strings.Contains(instructions, requiredPhrase) {
			t.Fatalf("authoring instructions missing phrase %q", requiredPhrase)
		}
	}

	tpl, ok := task["template"].(map[string]any)
	if !ok {
		t.Fatalf("expected template map, got %T", task["template"])
	}
	if tpl["schema_version"] != SchemaVersionV4 || tpl["dict_version"] != "dict-v4-test" || tpl["rules_version"] != "rules-v4-test" || tpl["source_tree_hash"] != "sha256:tree-v4-test" {
		t.Fatalf("template lock fields mismatch: %#v", tpl)
	}
	for _, field := range []string{"app_id", "generated_by", "generated_at", "conservation_ledger", "product_profile", "core_tasks", "pages", "controls", "exclusions"} {
		if _, exists := tpl[field]; !exists {
			t.Fatalf("template missing field %q", field)
		}
	}
	controls, ok := tpl["controls"].([]map[string]any)
	if !ok || len(controls) != 1 {
		t.Fatalf("expected one template control, got %#v", tpl["controls"])
	}
	for _, field := range []string{"evidence_id", "page_key", "title", "purpose", "unknown", "kind", "three_evidence", "locator"} {
		if _, exists := controls[0][field]; !exists {
			t.Fatalf("template control missing field %q", field)
		}
	}

	// Nil idxV3 falls back to embedded dict version and zero ledger; nil summary omits context_summary.
	taskNoCtx := BuildSemanticTaskV4("app_no_ctx", "ev.json", root, nil, nil)
	if taskNoCtx["dict_version"] != assets.DictVersion() {
		t.Fatalf("expected embedded dict_version fallback, got %v", taskNoCtx["dict_version"])
	}
	if _, exists := taskNoCtx["context_summary"]; exists {
		t.Fatalf("context_summary must be omitted when idxForSummary is nil")
	}
}

func TestContextSummary_ObjectiveStaticCountsAndLiteralArrays(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0755); err != nil {
		t.Fatal(err)
	}
	appTSX := `const items: string[] = ["Alpha", "Beta", "Gamma",];
const nav = [
  { label: "Home", to: "/" },
  { label: "Shop", to: "/shop" },
];
const dyn = [...base, "Extra"];
const broken = [1, 2, 3
export function App() {
  return (
    <div>
      <!-- <a href="/commented">Commented</a> -->
      <a href="/a">A</a>
      <a href="/b">B</a>
      <a name="anchor">Top</a>
      <input type="text" />
      <input type="hidden" name="csrf" />
      <select></select>
      <textarea></textarea>
    </div>
  );
}
`
	if err := os.WriteFile(filepath.Join(root, "src", "App.tsx"), []byte(appTSX), 0644); err != nil {
		t.Fatal(err)
	}

	idx := &evidence.EvidenceIndex{
		SchemaVersion: "2.0.0",
		AppID:         "app_ctx_summary",
		Routes: []evidence.RouteEvidence{
			{EvidenceID: "r1", RoutePath: "/", RouteName: "Home", FilePath: "src/App.tsx"},
		},
		Controls: []evidence.ControlEvidence{
			{EvidenceID: "c1", RoutePath: "/", SourceLoc: "src/App.tsx:12", Tag: "a"},
			{EvidenceID: "c2", RoutePath: "/", SourceLoc: "src/App.tsx:15", Tag: "input"},
		},
		Gaps: []evidence.FactGapEvidence{
			{EvidenceID: "g1", RoutePath: "/", SourceLoc: "src/App.tsx:10", GapType: evidence.GapTypeCanvasWorkspace},
		},
	}

	summary := BuildContextSummary(root, idx)
	if summary.Totals.RouteCount != 1 || summary.Totals.PageCount != 1 || summary.Totals.ControlCount != 2 || summary.Totals.GapCount != 1 {
		t.Fatalf("unexpected summary totals: %+v", summary.Totals)
	}
	if len(summary.Pages) != 1 {
		t.Fatalf("expected 1 page summary, got %d", len(summary.Pages))
	}
	p := summary.Pages[0]
	if p.ControlCount != 2 || p.GapCount != 1 || p.SourceFileCount != 1 {
		t.Fatalf("unexpected page summary: %+v", p)
	}
	if len(summary.Files) != 1 {
		t.Fatalf("expected 1 file summary, got %d", len(summary.Files))
	}
	f := summary.Files[0]
	if f.Links != 2 {
		t.Fatalf("expected 2 links (excluding comment and anchor without href), got %d", f.Links)
	}
	if f.FormControls != 3 {
		t.Fatalf("expected 3 visible form controls (excluding hidden input), got %d", f.FormControls)
	}
	if len(f.LiteralArrays) != 3 {
		t.Fatalf("expected 3 valid literal arrays (broken omitted), got %d (%+v)", len(f.LiteralArrays), f.LiteralArrays)
	}
	if f.LiteralArrays[0].Name != "items" || f.LiteralArrays[0].Length != 3 {
		t.Fatalf("expected items length 3 (trailing comma ignored), got %+v", f.LiteralArrays[0])
	}
	if f.LiteralArrays[1].Name != "nav" || f.LiteralArrays[1].Length != 2 || len(f.LiteralArrays[1].FirstItems) != 2 {
		t.Fatalf("expected nav object array length 2, got %+v", f.LiteralArrays[1])
	}
	if !f.LiteralArrays[2].HasSpread {
		t.Fatalf("expected dyn array to flag has_spread=true, got %+v", f.LiteralArrays[2])
	}
}
