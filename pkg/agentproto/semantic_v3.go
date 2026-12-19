package agentproto

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// SemanticPage is the page-first part of the semantic contract (shared by legacy v3 and v4).
type SemanticPage struct {
	Key                  string   `json:"key"`
	PageID               string   `json:"page_id,omitempty"`
	Name                 string   `json:"name"`
	Paths                []string `json:"paths"`
	UserNeed             string   `json:"user_need"`
	Description          string   `json:"description"`
	EvidenceNotes        string   `json:"evidence_notes,omitempty"`
	VisualContext        bool     `json:"visual_context,omitempty"`
	Screenshot           string   `json:"screenshot,omitempty"`
	LayoutRegionsSummary any      `json:"layout_regions_summary,omitempty"`
	EntryFile            string   `json:"entry_file,omitempty"`
	EntryFiles           []string `json:"entry_files,omitempty"`
	SourceFiles          []string `json:"source_files,omitempty"`
}

// Identify returns the page key with the engine-compatible page_id alias.
func (p SemanticPage) Identify() string {
	if strings.TrimSpace(p.Key) != "" {
		return strings.TrimSpace(p.Key)
	}
	return strings.TrimSpace(p.PageID)
}

// SemanticInstanceLabels is the optional instance label declaration.
type SemanticInstanceLabels struct {
	Mode       string   `json:"mode"`
	SourceFile string   `json:"source_file,omitempty"`
	Labels     []string `json:"labels,omitempty"`
	DataSource string   `json:"data_source,omitempty"`
	Reason     string   `json:"reason,omitempty"`
}

// SemanticControl is one annotated control under a page.
type SemanticControl struct {
	EvidenceID     string                  `json:"evidence_id"`
	ElementID      string                  `json:"element_id,omitempty"`
	PageKey        string                  `json:"page_key,omitempty"`
	PageID         string                  `json:"page_id,omitempty"`
	Title          string                  `json:"title"`
	Purpose        string                  `json:"purpose"`
	Unknown        string                  `json:"unknown"`
	Kind           string                  `json:"kind,omitempty"`
	InstanceScope  string                  `json:"instance_scope,omitempty"`
	ScopeReason    string                  `json:"scope_reason,omitempty"`
	InstanceLabels *SemanticInstanceLabels `json:"instance_labels,omitempty"`
}

// Identify returns the evidence id with the engine-compatible element_id alias.
func (c SemanticControl) Identify() string {
	if strings.TrimSpace(c.EvidenceID) != "" {
		return strings.TrimSpace(c.EvidenceID)
	}
	return strings.TrimSpace(c.ElementID)
}

// PageIdentify returns the page key with the engine-compatible page_id alias.
func (c SemanticControl) PageIdentify() string {
	if strings.TrimSpace(c.PageKey) != "" {
		return strings.TrimSpace(c.PageKey)
	}
	return strings.TrimSpace(c.PageID)
}

// SemanticReadFile declares one source file as read or excluded for H2.
type SemanticReadFile struct {
	Path   string `json:"path"`
	Status string `json:"status,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// SemanticExclusion disposes one scanned candidate that is not annotated.
type SemanticExclusion struct {
	EvidenceID      string   `json:"evidence_id"`
	ReasonCode      string   `json:"reason_code"`
	ReviewedSources []string `json:"reviewed_sources"`
	DelegatesTo     []string `json:"delegates_to,omitempty"`
}

// SemanticV3Report is the lightweight apply-time report for legacy v3 documents.
type SemanticV3Report struct {
	Valid             bool              `json:"valid"`
	SchemaVersion     string            `json:"schema_version"`
	AppID             string            `json:"app_id"`
	GeneratedAt       string            `json:"generated_at"`
	TotalPages        int               `json:"total_pages"`
	AnnotatedControls int               `json:"annotated_controls"`
	ExcludedControls  int               `json:"excluded_controls"`
	Errors            []ValidationError `json:"errors,omitempty"`
	Warnings          []string          `json:"warnings,omitempty"`
}

var supportedSemanticKinds = map[string]bool{
	"button": true, "link": true, "input": true, "textarea": true,
	"select": true, "checkbox": true, "radio": true, "switch": true,
	"upload": true, "menu_item": true, "tab": true, "slider": true,
	"display": true, "container": true, "unknown": true,
}

// IsV3Schema reports whether the schema version is the page-first v3.2+ contract.
func IsV3Schema(version string) bool {
	parts := strings.Split(strings.TrimSpace(version), ".")
	if len(parts) < 2 {
		return false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	return major > 3 || (major == 3 && minor >= 2)
}

func isLegacyV3Schema(version string) bool {
	parts := strings.Split(strings.TrimSpace(version), ".")
	if len(parts) < 2 {
		return false
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	return major == 3 && minor >= 2
}

// ValidateLegacyV3Basic performs pure structural sanity checks for legacy v3
// documents accepted through the A15 compatibility path. It never rescans the
// source tree and returns a report with Valid == len(Errors) == 0.
func ValidateLegacyV3Basic(input *AgentSemanticInput) (*SemanticV3Report, error) {
	report := &SemanticV3Report{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Errors:      []ValidationError{},
		Warnings:    []string{},
	}
	addErr := func(code, field, evidenceID, message string) {
		report.Errors = append(report.Errors, ValidationError{
			Field: field, EvidenceID: evidenceID, Message: message, Code: code,
		})
	}
	if input == nil {
		addErr("H7_INPUT_NIL", "root", "", "semantic input cannot be nil")
		return report, fmt.Errorf("semantic input is nil")
	}
	report.SchemaVersion = strings.TrimSpace(input.SchemaVersion)
	report.AppID = strings.TrimSpace(input.AppID)
	report.TotalPages = len(input.Pages)
	report.AnnotatedControls = len(input.Controls)
	report.ExcludedControls = len(input.Exclusions)

	if !isLegacyV3Schema(input.SchemaVersion) {
		addErr("H7_SCHEMA_VERSION", "schema_version", "", fmt.Sprintf("schema_version %q is not a legacy v3.2+ page-first contract", input.SchemaVersion))
	}

	pageKeys := map[string]bool{}
	if len(input.Pages) == 0 {
		addErr("H3_PAGES", "pages", "", "at least one page is required")
	}
	for i, page := range input.Pages {
		key := page.Identify()
		if key == "" {
			addErr("H7_PAGE_KEY", fmt.Sprintf("pages[%d].key", i), "", "page key/page_id is required")
			continue
		}
		if pageKeys[key] {
			addErr("H7_PAGE_DUPLICATE", fmt.Sprintf("pages[%d].key", i), key, "duplicate page key: "+key)
			continue
		}
		pageKeys[key] = true
		if strings.TrimSpace(page.Name) == "" {
			addErr("H7_PAGE_NAME", "pages."+key+".name", key, "page name is required: "+key)
		}
		if len(page.Paths) == 0 {
			addErr("H7_PAGE_PATHS", "pages."+key+".paths", key, "page paths are required: "+key)
		} else {
			for _, p := range page.Paths {
				if strings.TrimSpace(p) == "" {
					addErr("H7_PAGE_PATHS", "pages."+key+".paths", key, "empty page path: "+key)
				}
			}
		}
		if strings.TrimSpace(page.UserNeed) == "" {
			addErr("H3_PAGE_NEED", "pages."+key+".user_need", key, "page is missing user_need: "+key)
		}
		if strings.TrimSpace(page.Description) == "" {
			addErr("H3_PAGE_DESCRIPTION", "pages."+key+".description", key, "page is missing description: "+key)
		}
	}

	ctrlIndexByID := map[string]int{}
	declaredPurpose := 0
	for i := range input.Controls {
		ctrl := &input.Controls[i]
		eid := ctrl.Identify()
		if eid == "" {
			addErr("H7_CONTROL_KEY", fmt.Sprintf("controls[%d].evidence_id", i), "", "control evidence_id/element_id is required")
			continue
		}
		if _, dup := ctrlIndexByID[eid]; dup {
			addErr("H7_CONTROL_DUPLICATE", "controls", eid, "duplicate control evidence id: "+eid)
			continue
		}
		ctrlIndexByID[eid] = i
		pageKey := ctrl.PageIdentify()
		if pageKey == "" {
			addErr("H7_CONTROL_PAGE", "controls."+eid+".page_key", eid, "control page_key/page_id is required: "+eid)
		} else if !pageKeys[pageKey] {
			addErr("H7_CONTROL_PAGE", "controls."+eid+".page_key", eid, "control references unknown page: "+pageKey)
		}
		if strings.TrimSpace(ctrl.Title) == "" {
			addErr("H4_TITLE", "controls."+eid+".title", eid, "control is missing title: "+eid)
		}
		if strings.TrimSpace(ctrl.Purpose) != "" || strings.TrimSpace(ctrl.Unknown) != "" {
			declaredPurpose++
		} else {
			addErr("H4_PURPOSE", "controls."+eid, eid, "control has neither purpose nor unknown reason: "+eid)
		}
		if kind := strings.ToLower(strings.TrimSpace(ctrl.Kind)); kind != "" && !supportedSemanticKinds[kind] {
			addErr("H7_KIND", "controls."+eid+".kind", eid, "unknown kind "+strconv.Quote(ctrl.Kind)+": "+eid)
		}
	}
	if len(input.Controls) > 0 && declaredPurpose == 0 {
		addErr("H4_EMPTY_PURPOSE", "controls", "", "empty purpose coverage: all controls lack both purpose and unknown")
	}

	if len(input.KindOverrides) > 0 {
		keys := make([]string, 0, len(input.KindOverrides))
		for key := range input.KindOverrides {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			kind := strings.ToLower(strings.TrimSpace(input.KindOverrides[key]))
			if idx, exists := ctrlIndexByID[strings.TrimSpace(key)]; !exists {
				addErr("H7_KIND_OVERRIDE_KEY", "kind_overrides", key, "kind_overrides key binds no control: "+key)
			} else if supportedSemanticKinds[kind] {
				input.Controls[idx].Kind = kind
			}
			if !supportedSemanticKinds[kind] {
				addErr("H7_KIND_OVERRIDE_KIND", "kind_overrides."+key, key, "unknown kind override "+strconv.Quote(kind)+": "+key)
			}
		}
	}

	report.Valid = len(report.Errors) == 0
	return report, nil
}
