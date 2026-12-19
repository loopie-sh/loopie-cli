package agentproto

import (
	"fmt"
	"sort"
	"strings"

	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/evidence"
)

const semanticLanguage = "Write prose in the language the user requests. Otherwise use the conversation language, then the product UI language, falling back to English. Preserve original UI labels, identifiers and quoted evidence."

// SemanticV4Spec is the page-first authoring guidance for the Semantic v4 task.
// It follows the Context-not-Control principles (provide context, never force or
// guess) and requires verbatim three-evidence and locator facts from EvidenceIndex.
const SemanticV4Spec = "[Semantic v4 Authoring Task (Page Descriptions first, then controls)] " +
	"Write pages first, then controls; pages are the primary unit. " +
	"Follow the field order: product_profile, core_tasks, pages, controls. " +
	"Every page in pages[] must have key, name, paths, user_need (one concise sentence), and description: " +
	"explain in plain natural language (1) what users come to this page to do; " +
	"(2) the main workflow: what they do first, what they do next, and where results appear; " +
	"(3) the major functional areas on the page; " +
	"(4) when a group of similar entry points has a verifiable static count, state the count and record the source basis in evidence_notes. " +
	"\n[Three-Evidence and Locator Guidance] " +
	"Every control must copy evidence_id verbatim from EvidenceIndex and bind to its page via page_key. " +
	"three_evidence (click_binding, interactive_role, keyboard_focusable, bubbling_container, static_status, needs_runtime_verify) " +
	"and locator (loopie_id, call_site, render_site, locator_type) are objective static facts: copy them verbatim from EvidenceIndex, never fabricate or guess them. " +
	"State purpose or unknown for every control; use unknown to explain missing evidence instead of deleting controls or altering their kind. " +
	"\n[Context not Control Authoring Guidelines (Provide context, never force or guess)] " +
	"(1) No visual context, no forced spatial directions: Only describe spatial positions (top/bottom/left/right) when you have real screenshots or layout coordinates. " +
	"During static source analysis without visual context, describe functional areas without guessing positions. " +
	"(2) No verifiable static count, no forced numbers: Cite exact counts directly when provided by context_summary or a verified static list; otherwise describe the functional grouping honestly without guessing. " +
	"(3) Never rely on external prior memory or fabricate features: Rely strictly on this repository's static evidence and source code. " +
	"(4) Keep prose natural and move code references to dedicated fields: pages[].description is for business readers; put source references and count origins in the optional evidence_notes field. " +
	"(5) Never merge child controls onto a container: annotate each real interactive child element individually. " +
	"\n" + semanticLanguage +
	" Descriptions that only repeat the page name or list buttons without explaining the workflow must be rewritten."

// SemanticGateSummary is the v4 hard-gate reference shown in the task file.
func SemanticGateSummary() []map[string]string {
	return []map[string]string{
		{"gate": "H1", "rule": "Evidence truth: source files, line numbers, and snippets referenced by controls and exclusions must exist and match."},
		{"gate": "H2", "rule": "Complete reading queue: every source file referenced by EvidenceIndex must be marked read or excluded (with a reason)."},
		{"gate": "H3", "rule": "Page coverage: every page must have non-empty user_need and description, and every scanned route must be covered."},
		{"gate": "H4", "rule": "Purpose quality: every control must have a non-empty title and either purpose or unknown; generic fluff and paraphrased boilerplate are rejected."},
		{"gate": "H5", "rule": "Verbatim title quotes: text inside double quotes in title must appear verbatim in source code or locale files."},
		{"gate": "H6", "rule": "Explicit disposal: exclusions require reason_code and reviewed_sources; high-suspicion signals must be annotated or excluded; child controls must never be merged into containers."},
		{"gate": "H7", "rule": "Schema contract: schema_version 4.0.0, app_id, generated_by, generated_at, required fields, three_evidence and locator contracts must be valid."},
		{"gate": "D1", "rule": "Anti-fluff: generic filler phrases are rejected in page descriptions and control purposes."},
		{"gate": "D3", "rule": "Vague outcome: control purposes must describe the concrete outcome or state change, not a vague action."},
		{"gate": "Conservation", "rule": "Conservation ledger: conservation_ledger must balance with zero silent_skipped."},
		{"gate": "DictVersionLock", "rule": "Dictionary version lock: dict_version must match the embedded semantic dictionary version."},
	}
}

// BuildSemanticTaskV4 returns the page-first Semantic v4 authoring task enriched
// with an objective static ContextSummary (page/file-level counts without guessing).
func BuildSemanticTaskV4(appID, evidenceIndexRel, rootDir string, idxV3 *evidence.EvidenceIndexV3, idxForSummary *evidence.EvidenceIndex) map[string]any {
	kinds := make([]string, 0, len(supportedSemanticKinds))
	for kind := range supportedSemanticKinds {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)

	dictVersion := assets.DictVersion()
	rulesVersion := ""
	sourceTreeHash := ""
	var ledger evidence.ConservationLedger
	if idxV3 != nil {
		if strings.TrimSpace(idxV3.DictVersion) != "" {
			dictVersion = idxV3.DictVersion
		}
		rulesVersion = idxV3.RulesVersion
		sourceTreeHash = idxV3.SourceTreeHash
		ledger = idxV3.ConservationLedger
	}

	task := map[string]any{
		"task":                "author_static_semantic_v4",
		"schema_version":      SchemaVersionV4,
		"app_id":              appID,
		"evidence_index_file": evidenceIndexRel,
		"dict_version":        dictVersion,
		"rules_version":       rulesVersion,
		"source_tree_hash":    sourceTreeHash,
		"conservation_ledger": ledger,
		"order":               []string{"product_profile", "core_tasks", "pages", "controls"},
		"instructions":        SemanticV4Spec,
		"gates":               SemanticGateSummary(),
		"supported_kinds":     kinds,
		"template":            SemanticTemplateV4(appID, dictVersion, rulesVersion, sourceTreeHash, ledger),
		"apply_command":       "loopie context apply --file <semantic.json> --json",
	}
	if idxForSummary != nil {
		task["context_summary"] = BuildContextSummary(rootDir, idxForSummary)
	}
	return task
}

// SemanticTemplateV4 is a structural example. It is not product fact.
func SemanticTemplateV4(appID, dictVersion, rulesVersion, sourceTreeHash string, ledger evidence.ConservationLedger) map[string]any {
	return map[string]any{
		"schema_version":      SchemaVersionV4,
		"dict_version":        dictVersion,
		"rules_version":       rulesVersion,
		"source_tree_hash":    sourceTreeHash,
		"app_id":              appID,
		"generated_by":        "agent:<model>",
		"generated_at":        "<RFC3339 UTC timestamp>",
		"conservation_ledger": ledger,
		"product_profile": map[string]any{
			"app_type":        "<application category>",
			"target_audience": "<primary users>",
			"core_value_prop": "<core value in one sentence>",
			"aha_moment":      "<first moment of value>",
		},
		"core_tasks": []map[string]any{{
			"task_id":     "task_home",
			"name":        "<primary user task>",
			"description": "<what the user accomplishes>",
			"steps":       []string{"<step one>", "<step two>"},
		}},
		"pages": []map[string]any{{
			"key":            "home",
			"name":           "<actual page name>",
			"paths":          []string{"/"},
			"user_need":      "<one sentence: what the user comes to this page to achieve>",
			"description":    "<natural language: user goal, main workflow, key functional areas; no guessed spatial directions without visual context, no guessed counts, no file paths or code symbols>",
			"evidence_notes": "<optional: source file paths and static count origins>",
		}},
		"controls": []map[string]any{{
			"evidence_id": "<verbatim evidence_id copied from EvidenceIndex>",
			"page_key":    "home",
			"title":       "\"<verbatim UI label>\" button",
			"purpose":     "<what it does in this page's workflow and what happens after interaction>",
			"unknown":     "",
			"kind":        "<supported kind or empty>",
			"three_evidence": map[string]any{
				"click_binding":        "<confirmed|absent|unknown>",
				"interactive_role":     "<confirmed|absent|unknown>",
				"keyboard_focusable":   "<confirmed|absent|unknown>",
				"bubbling_container":   false,
				"static_status":        "<static_status copied from EvidenceIndex>",
				"needs_runtime_verify": false,
			},
			"locator": map[string]any{
				"loopie_id":   "<loopie_id from EvidenceIndex when present>",
				"call_site":   map[string]any{"file_path": "<relative source path>", "line": 1},
				"render_site": map[string]any{"file_path": "<relative source path>", "line": 1},
				"locator_type": "<locator_type copied from EvidenceIndex>",
			},
		}},
		"exclusions": []map[string]any{{
			"evidence_id":      "<excluded evidence_id>",
			"reason_code":      "non_interactive",
			"reviewed_sources": []string{"<relative source path>:<line>"},
			"delegates_to":     []string{},
		}},
	}
}

// RenderSemanticMarkdown renders an applied legacy v3 document as a page-first manual.
func RenderSemanticMarkdown(input *AgentSemanticInput) string {
	if input == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("# App Semantic Spec\n\n")
	sb.WriteString(fmt.Sprintf("- **app_id**: `%s`\n", input.AppID))
	sb.WriteString(fmt.Sprintf("- **schema_version**: `%s`\n", input.SchemaVersion))
	if strings.TrimSpace(input.GeneratedBy) != "" {
		sb.WriteString(fmt.Sprintf("- **generated_by**: %s\n", input.GeneratedBy))
	}
	sb.WriteString(fmt.Sprintf("- **Total Pages**: %d\n", len(input.Pages)))
	sb.WriteString(fmt.Sprintf("- **Total Controls**: %d\n\n", len(input.Controls)))

	byPage := map[string][]SemanticControl{}
	for _, ctrl := range input.Controls {
		byPage[ctrl.PageIdentify()] = append(byPage[ctrl.PageIdentify()], ctrl)
	}
	for _, page := range input.Pages {
		key := page.Identify()
		sb.WriteString(fmt.Sprintf("## Page: %s (`%s`)\n\n", page.Name, strings.Join(page.Paths, "`, `")))
		if strings.TrimSpace(page.UserNeed) != "" {
			sb.WriteString(fmt.Sprintf("**User Need**: %s\n\n", page.UserNeed))
		}
		if strings.TrimSpace(page.Description) != "" {
			sb.WriteString(page.Description + "\n\n")
		}
		controls := byPage[key]
		if len(controls) == 0 {
			sb.WriteString("(No registered controls on this page)\n\n")
			continue
		}
		sb.WriteString("### Interactive Controls\n\n")
		sb.WriteString("| Title | Purpose / Unknown | Kind | Instance Scope | evidence_id |\n")
		sb.WriteString("|---|---|---|---|---|\n")
		for _, ctrl := range controls {
			usage := strings.TrimSpace(ctrl.Purpose)
			if usage == "" {
				usage = "(unknown: " + strings.TrimSpace(ctrl.Unknown) + ")"
			}
			kind := strings.TrimSpace(ctrl.Kind)
			if kind == "" {
				kind = "-"
			}
			scope := strings.TrimSpace(ctrl.InstanceScope)
			if scope == "" {
				scope = "-"
			}
			sb.WriteString(fmt.Sprintf("| %s | %s | %s | %s | `%s` |\n",
				escapeMarkdownCell(ctrl.Title), escapeMarkdownCell(usage), kind, scope, ctrl.Identify()))
		}
		sb.WriteString("\n")
	}
	if len(input.Exclusions) > 0 {
		sb.WriteString("## Exclusions\n\n")
		sb.WriteString("| evidence_id | Reason Code | Reviewed Sources |\n|---|---|---|\n")
		for _, ex := range input.Exclusions {
			sb.WriteString(fmt.Sprintf("| `%s` | %s | %s |\n",
				ex.EvidenceID, ex.ReasonCode, strings.Join(ex.ReviewedSources, ", ")))
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

func escapeMarkdownCell(text string) string {
	text = strings.ReplaceAll(text, "|", "\\|")
	text = strings.ReplaceAll(text, "\n", " ")
	return strings.TrimSpace(text)
}
