package agentproto

import (
	"fmt"
	"strings"

	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/evidence"
)

const (
	// SchemaVersionV4 is the frozen Semantic Schema v4 contract version.
	SchemaVersionV4 = "4.0.0"
)

// HardGateCode identifies a blocking validation gate in the Semantic v4 contract.
type HardGateCode string

const (
	// H1-H7 structural, evidence, coverage, anti-paraphrase, and anti-merge hard gates.
	GateH1EvidenceTruth           HardGateCode = "H1_EVIDENCE_TRUTH"
	GateH1FakeRoute               HardGateCode = "H1_FAKE_ROUTE"
	GateH1FakeFilePath            HardGateCode = "H1_FAKE_FILE_PATH"
	GateH2ReadQueueIncomplete     HardGateCode = "H2_READ_QUEUE_INCOMPLETE"
	GateH3PageCoverage            HardGateCode = "H3_PAGE_COVERAGE"
	GateH4PurposeQuality          HardGateCode = "H4_PURPOSE_QUALITY"
	GateH4AntiParaphrase          HardGateCode = "H4_ANTI_PARAPHRASE"
	GateH5TitleVerbatim           HardGateCode = "H5_TITLE_VERBATIM"
	GateH6HighSuspicionUndisposed HardGateCode = "H6_HIGH_SUSPICION_UNDISPOSED"
	GateH6ContainerMerge          HardGateCode = "H6_CONTAINER_MERGE"
	GateH7SchemaContract          HardGateCode = "H7_SCHEMA_CONTRACT"
	GateH7RequiredField           HardGateCode = "H7_REQUIRED_FIELD"

	// D1 and D3 anti-fluff / degas hard gates.
	GateD1GenericFluff HardGateCode = "D1_GENERIC_FLUFF"
	GateD3VagueOutcome HardGateCode = "D3_VAGUE_OUTCOME"

	// Cross-artifact conservation and single-source dictionary drift gates.
	GateConservationImbalance HardGateCode = "CONSERVATION_IMBALANCE"
	GateDictVersionDrift      HardGateCode = "DICT_VERSION_DRIFT"
)

// SemanticV4Control extends SemanticControl with B6 three-evidence accounting
// and B1 penetration locator metadata.
type SemanticV4Control struct {
	SemanticControl
	ThreeEvidence evidence.StaticThreeEvidence `json:"three_evidence"`
	Locator       evidence.PenetrationLocator  `json:"locator"`
}

// SemanticV4Document is the frozen v4.0.0 semantic output/apply contract.
type SemanticV4Document struct {
	evidence.VersionContentLock
	AppID              string                      `json:"app_id"`
	GeneratedBy        string                      `json:"generated_by"`
	GeneratedAt        string                      `json:"generated_at"`
	ConservationLedger evidence.ConservationLedger `json:"conservation_ledger"`
	ProductProfile     ProductProfile              `json:"product_profile"`
	CoreTasks          []CoreTaskItem              `json:"core_tasks"`
	Pages              []SemanticPage              `json:"pages"`
	Controls           []SemanticV4Control         `json:"controls"`
	Exclusions         []SemanticExclusion         `json:"exclusions,omitempty"`
	RuntimeReconcile   *evidence.RuntimeReconcile  `json:"runtime_reconcile,omitempty"`
}

// genericFluffPhrases are baseline D1 empty boilerplate phrases blocked during basic validation.
var genericFluffPhrases = []string{
	"perform action",
	"click button",
	"handle action",
	"handle user request",
	"related feature",
	"provide convenient service",
}

func isGenericFluff(text string) bool {
	norm := strings.ToLower(strings.TrimSpace(text))
	if norm == "" {
		return false
	}
	for _, phrase := range genericFluffPhrases {
		if norm == phrase || (len([]rune(norm)) <= 16 && strings.Contains(norm, phrase)) {
			return true
		}
	}
	return false
}

// ValidateBasic performs self-contained contract, version lock, conservation ledger,
// required-field, and baseline D1 generic-fluff validation.
func (d *SemanticV4Document) ValidateBasic() []ValidationError {
	var errs []ValidationError
	addErr := func(code HardGateCode, field, evidenceID, msg string) {
		errs = append(errs, ValidationError{
			Field:      field,
			EvidenceID: evidenceID,
			Message:    msg,
			Code:       string(code),
		})
	}

	if d == nil {
		addErr(GateH7SchemaContract, "root", "", "semantic v4 document cannot be nil")
		return errs
	}

	// 1. Version & content lock
	if strings.TrimSpace(d.SchemaVersion) != SchemaVersionV4 {
		addErr(GateH7SchemaContract, "schema_version", "",
			fmt.Sprintf("schema_version %q must equal %q", d.SchemaVersion, SchemaVersionV4))
	}
	expectedDict := assets.DictVersion()
	if strings.TrimSpace(d.DictVersion) != expectedDict {
		addErr(GateDictVersionDrift, "dict_version", "",
			fmt.Sprintf("dict_version %q does not match embedded %q", d.DictVersion, expectedDict))
	}
	if strings.TrimSpace(d.RulesVersion) == "" {
		addErr(GateH7RequiredField, "rules_version", "", "rules_version is required")
	}
	if strings.TrimSpace(d.SourceTreeHash) == "" {
		addErr(GateH7RequiredField, "source_tree_hash", "", "source_tree_hash is required")
	}

	// 2. Identity metadata
	if strings.TrimSpace(d.AppID) == "" {
		addErr(GateH7RequiredField, "app_id", "", "app_id is required")
	}
	if strings.TrimSpace(d.GeneratedBy) == "" {
		addErr(GateH7RequiredField, "generated_by", "", "generated_by is required")
	}
	if strings.TrimSpace(d.GeneratedAt) == "" {
		addErr(GateH7RequiredField, "generated_at", "", "generated_at is required")
	}

	// 3. Conservation ledger
	if err := d.ConservationLedger.Validate(); err != nil {
		addErr(GateConservationImbalance, "conservation_ledger", "", err.Error())
	}

	// 4. ProductProfile required fields
	if strings.TrimSpace(d.ProductProfile.AppType) == "" {
		addErr(GateH7RequiredField, "product_profile.app_type", "", "product_profile.app_type is required")
	}
	if strings.TrimSpace(d.ProductProfile.TargetAudience) == "" {
		addErr(GateH7RequiredField, "product_profile.target_audience", "", "product_profile.target_audience is required")
	}
	if strings.TrimSpace(d.ProductProfile.CoreValueProp) == "" {
		addErr(GateH7RequiredField, "product_profile.core_value_prop", "", "product_profile.core_value_prop is required")
	}
	if strings.TrimSpace(d.ProductProfile.AhaMoment) == "" {
		addErr(GateH7RequiredField, "product_profile.aha_moment", "", "product_profile.aha_moment is required")
	}

	// 5. Pages
	pageKeys := make(map[string]bool, len(d.Pages))
	if len(d.Pages) == 0 {
		addErr(GateH3PageCoverage, "pages", "", "at least one page is required")
	}
	for i, page := range d.Pages {
		key := page.Identify()
		if key == "" {
			addErr(GateH7RequiredField, fmt.Sprintf("pages[%d].key", i), "", "page key/page_id is required")
			continue
		}
		if pageKeys[key] {
			addErr(GateH7SchemaContract, fmt.Sprintf("pages[%d].key", i), key, "duplicate page key: "+key)
			continue
		}
		pageKeys[key] = true
		if strings.TrimSpace(page.Name) == "" {
			addErr(GateH7RequiredField, "pages."+key+".name", key, "page name is required")
		}
		if len(page.Paths) == 0 {
			addErr(GateH3PageCoverage, "pages."+key+".paths", key, "page paths are required")
		}
		if strings.TrimSpace(page.UserNeed) == "" {
			addErr(GateH3PageCoverage, "pages."+key+".user_need", key, "page user_need is required")
		} else if isGenericFluff(page.UserNeed) {
			addErr(GateD1GenericFluff, "pages."+key+".user_need", key, "page user_need contains generic fluff: "+page.UserNeed)
		}
		if strings.TrimSpace(page.Description) == "" {
			addErr(GateH3PageCoverage, "pages."+key+".description", key, "page description is required")
		} else if isGenericFluff(page.Description) {
			addErr(GateD1GenericFluff, "pages."+key+".description", key, "page description contains generic fluff: "+page.Description)
		}
	}

	// 6. Controls
	seenControls := make(map[string]bool, len(d.Controls))
	for i, ctrl := range d.Controls {
		eid := ctrl.Identify()
		if eid == "" {
			addErr(GateH7RequiredField, fmt.Sprintf("controls[%d].evidence_id", i), "", "control evidence_id/element_id is required")
			continue
		}
		if seenControls[eid] {
			addErr(GateH7SchemaContract, "controls."+eid, eid, "duplicate control evidence_id: "+eid)
			continue
		}
		seenControls[eid] = true

		pageKey := ctrl.PageIdentify()
		if pageKey == "" {
			addErr(GateH7RequiredField, "controls."+eid+".page_key", eid, "control page_key/page_id is required")
		} else if !pageKeys[pageKey] {
			addErr(GateH3PageCoverage, "controls."+eid+".page_key", eid, "control references unknown page: "+pageKey)
		}
		if strings.TrimSpace(ctrl.Title) == "" {
			addErr(GateH5TitleVerbatim, "controls."+eid+".title", eid, "control title is required")
		}
		purpose := strings.TrimSpace(ctrl.Purpose)
		unknown := strings.TrimSpace(ctrl.Unknown)
		if purpose == "" && unknown == "" {
			addErr(GateH4PurposeQuality, "controls."+eid+".purpose", eid, "control must declare purpose or unknown reason")
		} else if isGenericFluff(purpose) {
			addErr(GateD1GenericFluff, "controls."+eid+".purpose", eid, "control purpose contains generic fluff: "+purpose)
		}
		if err := ctrl.ThreeEvidence.Validate(); err != nil {
			addErr(GateH7SchemaContract, "controls."+eid+".three_evidence", eid, err.Error())
		}
		if err := ctrl.Locator.Validate(); err != nil {
			addErr(GateH7SchemaContract, "controls."+eid+".locator", eid, err.Error())
		}
	}

	// 7. Optional runtime reconcile
	if d.RuntimeReconcile != nil {
		if err := d.RuntimeReconcile.Validate(); err != nil {
			addErr(GateH7SchemaContract, "runtime_reconcile", "", err.Error())
		}
	}

	return errs
}
