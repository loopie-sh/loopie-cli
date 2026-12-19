package contextgen

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf16"
)

const (
	// EventContractV2Schema is the external semantic click contract consumed by the Loopie SDK.
	EventContractV2Schema = "loopie-event-contract-v2"
	// EventContractV2SchemaVersion is the frozen schema_version for the v2 contract.
	EventContractV2SchemaVersion = "2"
	// ContractV2MaxIdentifierLen mirrors the SDK identifier() guard (<=128 chars).
	ContractV2MaxIdentifierLen = 128
	// ContractV2MaxAnchorTextLen mirrors the SDK readAnchor() text slice (50 chars).
	ContractV2MaxAnchorTextLen = 50
)

// ContractV2Anchor is the strict SDK anchor whitelist. Only these keys may ever
// be emitted; selector/name-style anchors are rejected by parseContract().
type ContractV2Anchor struct {
	TestID    string `json:"test_id,omitempty"`
	AriaLabel string `json:"aria_label,omitempty"`
	Text      string `json:"text,omitempty"`
	Tag       string `json:"tag,omitempty"`
	Role      string `json:"role,omitempty"`
	Ordinal   *int   `json:"ordinal,omitempty"`
	ObjectID  string `json:"object_id,omitempty"`
	State     string `json:"state,omitempty"`
	Scope     string `json:"scope,omitempty"`
}

// ContractV2Binding is one external semantic click binding.
type ContractV2Binding struct {
	SemanticEventID string           `json:"semantic_event_id"`
	Kind            string           `json:"kind,omitempty"`
	Label           string           `json:"label,omitempty"`
	Status          string           `json:"status,omitempty"`
	Replaces        []string         `json:"replaces,omitempty"`
	Anchor          ContractV2Anchor `json:"anchor"`
}

// ContractV2Page groups bindings by normalized path template.
type ContractV2Page struct {
	PathTemplate string              `json:"path_template"`
	PageKey      string              `json:"page_key,omitempty"`
	Name         string              `json:"name,omitempty"`
	Bindings     []ContractV2Binding `json:"bindings"`
}

// ContractV2 is the single-file external contract in `loopie-event-contract-v2` shape.
type ContractV2 struct {
	Schema         string            `json:"schema"`
	SchemaVersion  string            `json:"schema_version"`
	AppID          string            `json:"app_id,omitempty"`
	ContextVersion string            `json:"context_version"`
	DictVersion    string            `json:"dict_version,omitempty"`
	ContentHash    string            `json:"content_hash,omitempty"`
	GeneratedAt    string            `json:"generated_at,omitempty"`
	Pages          []ContractV2Page  `json:"pages"`
	Aliases        map[string]string `json:"aliases"`
}

var contractV2TagPattern = regexp.MustCompile(`^[a-z][a-z0-9.-]*$`)

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func truncateUTF16(s string, maxUnits int) string {
	if maxUnits <= 0 || utf16Len(s) <= maxUnits {
		return s
	}
	units := utf16.Encode([]rune(s))
	if len(units) <= maxUnits {
		return s
	}
	cut := units[:maxUnits]
	// Avoid leaving a dangling high surrogate at the cut boundary.
	if len(cut) > 0 && cut[len(cut)-1] >= 0xD800 && cut[len(cut)-1] <= 0xDBFF {
		cut = cut[:len(cut)-1]
	}
	return string(utf16.Decode(cut))
}

func normalizeContractText(value string) string {
	fields := strings.Fields(strings.TrimSpace(value))
	joined := strings.Join(fields, " ")
	return truncateUTF16(joined, ContractV2MaxAnchorTextLen)
}

func normalizeAnchorValue(value string) string {
	joined := strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
	return truncateUTF16(joined, ContractV2MaxIdentifierLen)
}

func normalizeContractTag(tags []string) string {
	for _, raw := range tags {
		tag := strings.ToLower(strings.TrimSpace(raw))
		if tag == "link" {
			return "a"
		}
		if contractV2TagPattern.MatchString(tag) {
			return tag
		}
	}
	return ""
}

// runtimeRole drops derived roles that the SDK cannot observe at runtime.
// role(target) returns getAttribute("role") ?? (tag === "button" ? "button" : undefined),
// so a derived "link" role for <a> would never match and must not be emitted.
func runtimeRole(tag, role string) string {
	role = strings.ToLower(strings.TrimSpace(role))
	if tag == "button" && role == "button" {
		return "button"
	}
	return ""
}

func anchorPrimaryRank(a ContractV2Anchor) int {
	switch {
	case a.TestID != "":
		return 3
	case a.AriaLabel != "" || a.Text != "":
		return 2
	case a.Role != "" && a.Tag != "":
		return 1
	default:
		return 0
	}
}

func contractV2AnchorKey(a ContractV2Anchor) string {
	ordinal := ""
	if a.Ordinal != nil {
		ordinal = fmt.Sprintf("%d", *a.Ordinal)
	}
	return strings.Join([]string{a.TestID, a.AriaLabel, a.Text, a.Tag, a.Role, ordinal, a.ObjectID, a.State, a.Scope}, "\x00")
}

func buildContractV2Anchor(bd *BundleBinding) (ContractV2Anchor, bool) {
	a := ContractV2Anchor{
		TestID:    normalizeAnchorValue(bd.Anchors.DataLoopieID),
		AriaLabel: normalizeAnchorValue(bd.Anchors.AriaLabel),
		Text:      normalizeContractText(bd.Anchors.Text),
		Tag:       normalizeContractTag(bd.Anchors.DOMCandidates),
		ObjectID:  normalizeAnchorValue(bd.Anchors.ObjectID),
		State:     normalizeAnchorValue(bd.Anchors.State),
		Scope:     normalizeAnchorValue(bd.Anchors.Scope),
	}
	if bd.Anchors.Ordinal != nil && *bd.Anchors.Ordinal >= 0 {
		ord := *bd.Anchors.Ordinal
		a.Ordinal = &ord
	}
	if a.Text == "" {
		a.Text = normalizeContractText(bd.Label)
	}
	if a.Text == "" {
		a.Text = normalizeContractText(bd.Purpose)
	}
	if a.Tag == "" {
		// Older bundles synthesize DOM candidates from the semantic kind.
		a.Tag = normalizeContractTag([]string{bd.Kind})
	}
	a.Role = runtimeRole(a.Tag, bd.Anchors.Role)
	return a, anchorPrimaryRank(a) > 0
}

// BuildContractV2WithReport converts the internal semantic bundle into the external SDK v2 contract
// and returns the semantic_event_id list of dropped bindings.
func BuildContractV2WithReport(b *SemanticBundle) (*ContractV2, []string) {
	if b == nil {
		return &ContractV2{Schema: EventContractV2Schema, SchemaVersion: EventContractV2SchemaVersion, Pages: []ContractV2Page{}, Aliases: map[string]string{}}, nil
	}
	clone := *b
	clone.Routes = append([]BundleRoute(nil), b.Routes...)
	clone.Bindings = append([]BundleBinding(nil), b.Bindings...)
	NormalizeSemanticBundle(&clone)

	c := &ContractV2{
		Schema:         EventContractV2Schema,
		SchemaVersion:  EventContractV2SchemaVersion,
		AppID:          clone.AppID,
		ContextVersion: clone.ContextVersion,
		DictVersion:    clone.DictVersion,
		ContentHash:    clone.ContentHash,
		GeneratedAt:    clone.GeneratedAt,
		Aliases:        map[string]string{},
	}
	if len(clone.Aliases) > 0 {
		for k, v := range clone.Aliases {
			c.Aliases[k] = v
		}
	}

	routeIndex := make(map[string]int, len(clone.Routes))
	pages := make([]ContractV2Page, 0, len(clone.Routes))
	for _, r := range clone.Routes {
		route := strings.TrimSpace(r.RouteTemplate)
		if _, exists := routeIndex[route]; exists {
			continue
		}
		routeIndex[route] = len(pages)
		pages = append(pages, ContractV2Page{
			PathTemplate: route,
			PageKey:      strings.TrimSpace(r.PageKey),
			Name:         strings.TrimSpace(r.Name),
		})
	}

	// Bucket bindings per route preserving declaration order for deterministic ordinals.
	buckets := make(map[string][]*BundleBinding)
	for i := range clone.Bindings {
		bd := &clone.Bindings[i]
		route := strings.TrimSpace(bd.RouteTemplate)
		buckets[route] = append(buckets[route], bd)
		if _, exists := routeIndex[route]; !exists {
			routeIndex[route] = len(pages)
			pages = append(pages, ContractV2Page{PathTemplate: route})
		}
	}

	var skipped []string
	for i := range pages {
		page := &pages[i]
		pending := make([]ContractV2Binding, 0, len(buckets[page.PathTemplate]))
		anchors := make([]ContractV2Anchor, 0, len(buckets[page.PathTemplate]))
		for _, bd := range buckets[page.PathTemplate] {
			anchor, ok := buildContractV2Anchor(bd)
			if !ok {
				skipped = append(skipped, bd.SemanticEventID)
				continue
			}
			anchors = append(anchors, anchor)
			pending = append(pending, ContractV2Binding{
				SemanticEventID: strings.TrimSpace(bd.SemanticEventID),
				Kind:            strings.TrimSpace(bd.Kind),
				Label:           strings.TrimSpace(bd.Label),
				Status:          strings.TrimSpace(bd.Status),
				Replaces:        dedupeSortedStrings(bd.Replaces),
			})
		}

		// Never fabricate fallback ordinals in CLI: SDK computes ordinal from
		// previousElementSibling(tag+role), which differs from bundle sort order.
		// Only explicit ordinals are passed through; bindings sharing an identical
		// full anchor key are omitted and reported in skipped so clicks stay safe
		// (ambiguous/unresolved) instead of being misattributed.
		anchorCount := make(map[string]int, len(anchors))
		for _, a := range anchors {
			anchorCount[contractV2AnchorKey(a)]++
		}
		kept := make([]ContractV2Binding, 0, len(pending))
		for idx := range anchors {
			a := anchors[idx]
			if anchorCount[contractV2AnchorKey(a)] > 1 {
				skipped = append(skipped, pending[idx].SemanticEventID)
				continue
			}
			pending[idx].Anchor = a
			kept = append(kept, pending[idx])
		}
		page.Bindings = kept
	}
	c.Pages = pages
	return c, skipped
}

func contractV2Identifier(value string) bool {
	trimmed := strings.TrimSpace(value)
	return trimmed != "" && utf16Len(trimmed) <= ContractV2MaxIdentifierLen
}

// ValidateContractV2 enforces every structural rule implemented by the real SDK parseContract()
// plus the v2 header fields required by the external contract spec.
func ValidateContractV2(c *ContractV2) []BundleValidationError {
	var errs []BundleValidationError
	add := func(code, field, msg string) {
		errs = append(errs, BundleValidationError{Code: code, Field: field, Message: msg})
	}
	if c == nil {
		add("INVALID_SCHEMA", "root", "event contract cannot be nil")
		return errs
	}
	if strings.TrimSpace(c.Schema) != EventContractV2Schema {
		add("INVALID_SCHEMA", "schema", fmt.Sprintf("schema %q must equal %q", c.Schema, EventContractV2Schema))
	}
	if strings.TrimSpace(c.SchemaVersion) != EventContractV2SchemaVersion {
		add("INVALID_SCHEMA_VERSION", "schema_version", fmt.Sprintf("schema_version %q must equal %q", c.SchemaVersion, EventContractV2SchemaVersion))
	}
	if !contractV2Identifier(c.ContextVersion) {
		add("REQUIRED_FIELD", "context_version", "context_version must be a non-empty identifier (<=128 chars)")
	}
	if strings.TrimSpace(c.AppID) == "" {
		add("REQUIRED_FIELD", "app_id", "app_id is required")
	}
	if len(c.Pages) == 0 {
		add("REQUIRED_FIELD", "pages", "at least one page is required")
	}

	anchorSeen := make(map[string]string)
	for pi, page := range c.Pages {
		prefix := fmt.Sprintf("pages[%d]", pi)
		if !strings.HasPrefix(page.PathTemplate, "/") {
			add("INVALID_ROUTE_TEMPLATE", prefix+".path_template", fmt.Sprintf("path_template %q must start with '/'", page.PathTemplate))
		}
		for bi, bd := range page.Bindings {
			bp := fmt.Sprintf("%s.bindings[%d]", prefix, bi)
			if !contractV2Identifier(bd.SemanticEventID) {
				add("INVALID_EVENT_ID", bp+".semantic_event_id", fmt.Sprintf("semantic_event_id %q must be a non-empty identifier (<=128 chars)", bd.SemanticEventID))
			}
			if bd.Anchor.Ordinal != nil && *bd.Anchor.Ordinal < 0 {
				add("INVALID_ORDINAL", bp+".anchor.ordinal", fmt.Sprintf("ordinal %d must be a non-negative integer", *bd.Anchor.Ordinal))
			}
			for _, field := range []struct {
				name string
				val  string
			}{
				{"test_id", bd.Anchor.TestID},
				{"aria_label", bd.Anchor.AriaLabel},
				{"text", bd.Anchor.Text},
				{"tag", bd.Anchor.Tag},
				{"role", bd.Anchor.Role},
				{"object_id", bd.Anchor.ObjectID},
				{"state", bd.Anchor.State},
				{"scope", bd.Anchor.Scope},
			} {
				if field.val != "" && !contractV2Identifier(field.val) {
					add("INVALID_ANCHOR_VALUE", bp+".anchor."+field.name, fmt.Sprintf("anchor.%s exceeds %d UTF-16 code units or is blank", field.name, ContractV2MaxIdentifierLen))
				}
			}
			if rank := anchorPrimaryRank(bd.Anchor); rank == 0 {
				add("WEAK_ANCHOR", bp+".anchor", "anchor needs test_id, aria_label, text, or a tag+role pair; tag alone is not distinguishable")
			}
			key := page.PathTemplate + "\x00" + contractV2AnchorKey(bd.Anchor)
			if prev, exists := anchorSeen[key]; exists {
				add("AMBIGUOUS_ANCHOR", bp+".anchor", fmt.Sprintf("binding %q shares an indistinguishable anchor with %q", bd.SemanticEventID, prev))
			} else {
				anchorSeen[key] = bd.SemanticEventID
			}
		}
	}
	return errs
}

// BundleFromContractV2 reverses a v2 contract into the internal bundle model so
// `context export --source bundle --input contract.json` can re-validate v2 inputs.
func BundleFromContractV2(c *ContractV2) *SemanticBundle {
	if c == nil {
		return nil
	}
	b := &SemanticBundle{
		Schema:         SemanticBundleSchema,
		AppID:          strings.TrimSpace(c.AppID),
		SchemaVersion:  strings.TrimSpace(c.SchemaVersion),
		DictVersion:    strings.TrimSpace(c.DictVersion),
		ContextVersion: strings.TrimSpace(c.ContextVersion),
		GeneratedAt:    strings.TrimSpace(c.GeneratedAt),
	}
	if len(c.Aliases) > 0 {
		b.Aliases = make(map[string]string, len(c.Aliases))
		for k, v := range c.Aliases {
			b.Aliases[k] = v
		}
	}
	for _, page := range c.Pages {
		b.Routes = append(b.Routes, BundleRoute{RouteTemplate: page.PathTemplate, PageKey: page.PageKey, Name: page.Name})
		for _, bd := range page.Bindings {
			anchors := BundleAnchors{
				DataLoopieID: bd.Anchor.TestID,
				AriaLabel:      bd.Anchor.AriaLabel,
				Text:           bd.Anchor.Text,
				Role:           bd.Anchor.Role,
				ObjectID:       bd.Anchor.ObjectID,
				State:          bd.Anchor.State,
				Scope:          bd.Anchor.Scope,
				Ordinal:        bd.Anchor.Ordinal,
			}
			if tag := strings.TrimSpace(bd.Anchor.Tag); tag != "" {
				anchors.DOMCandidates = []string{tag}
			}
			b.Bindings = append(b.Bindings, BundleBinding{
				SemanticEventID: bd.SemanticEventID,
				Kind:            bd.Kind,
				RouteTemplate:   page.PathTemplate,
				Label:           bd.Label,
				Purpose:         bd.Label,
				Anchors:         anchors,
				Replaces:        append([]string(nil), bd.Replaces...),
				Status:          bd.Status,
			})
		}
	}
	sort.SliceStable(b.Routes, func(i, j int) bool { return b.Routes[i].RouteTemplate < b.Routes[j].RouteTemplate })
	return b
}
