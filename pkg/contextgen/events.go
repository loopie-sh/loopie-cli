package contextgen

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const EventContractSchema = "loopie-event-contract-v1"
const EventAliasSchema = "loopie-event-aliases-v1"

type EventAliasManifest struct {
	Schema  string            `json:"schema"`
	Aliases map[string]string `json:"aliases"`
}

type EventBinding struct {
	DOMCandidates     []string `json:"dom_candidates,omitempty"`
	HandlerCandidates []string `json:"handler_candidates,omitempty"`
}

type EventDefinition struct {
	EventID       string       `json:"event_id"`
	Kind          string       `json:"kind"`
	Page          string       `json:"page"`
	Region        string       `json:"region,omitempty"`
	Label         string       `json:"label,omitempty"`
	SemanticTags  []string     `json:"semantic_tags,omitempty"`
	Source        string       `json:"source"`
	SourceRef     string       `json:"source_ref,omitempty"`
	Confidence    float64      `json:"confidence"`
	Binding       EventBinding `json:"binding"`
	SuccessEvents []string     `json:"success_events,omitempty"`
	Status        string       `json:"status"`
	Replaces      []string     `json:"replaces,omitempty"`
	Compatibility string       `json:"compatibility,omitempty"`
	LegacyHint    *LegacyHint  `json:"legacy_hint,omitempty"`
}

type EventContract struct {
	Schema          string            `json:"schema"`
	AppID           string            `json:"app_id"`
	ContractVersion string            `json:"contract_version"`
	Events          []EventDefinition `json:"events"`
}

func EventContractPath(dir, appID string) string {
	return filepath.Join(dir, ".loopie", "contexts", fmt.Sprintf("%s.events.json", appID))
}

func EventAliasPath(dir string) string {
	return filepath.Join(dir, ".loopie", "event-aliases.json")
}

func parseEventAliases(data []byte) (map[string]string, error) {
	var manifest EventAliasManifest
	if err := json.Unmarshal(data, &manifest); err == nil && manifest.Schema != "" {
		if manifest.Schema != EventAliasSchema || manifest.Aliases == nil {
			return nil, fmt.Errorf("invalid event alias manifest schema")
		}
		return manifest.Aliases, nil
	}
	// Accept the pre-v1 bare map so existing projects can migrate in place.
	var aliases map[string]string
	if err := json.Unmarshal(data, &aliases); err != nil {
		return nil, err
	}
	return aliases, nil
}

func BuildEventDefinition(control ControlItem, page string, viewTypes ...string) EventDefinition {
	viewType := ""
	if len(viewTypes) > 0 {
		viewType = viewTypes[0]
	}
	eventID := strings.TrimSpace(control.EventID)
	if eventID == "" {
		eventID = control.ID
	}
	label := strings.TrimSpace(control.Text)
	if label == "" {
		label = strings.TrimSpace(control.ActionHint)
	}
	tags := []string{}
	if control.ConversionRole != "" {
		tags = append(tags, control.ConversionRole)
	}
	dom := []string{}
	if control.Tag != "" {
		dom = append(dom, strings.ToLower(control.Tag))
	}
	handlers := []string{}
	if control.ActionHint != "" {
		handlers = append(handlers, control.ActionHint)
	}
	if control.Handler != "" {
		handlers = append(handlers, control.Handler)
	}
	status, confidence := "candidate", 0.65
	view := strings.ToLower(viewType)
	isRuntime := control.Tag == "canvas" || strings.Contains(strings.ToLower(control.ActionHint), "canvas") ||
		strings.Contains(view, "canvas") || strings.Contains(view, "whiteboard") || strings.Contains(view, "game") ||
		strings.HasPrefix(control.Tag, "virtual:")

	if isRuntime {
		status, confidence = "runtime_required", 0.55
	} else if control.Label != "" || strings.HasPrefix(control.ID, "lbl_") || strings.Contains(control.ActionHint, "loopie-label") {
		confidence = 0.95
	} else if control.Handler != "" && control.Text != "" {
		confidence = 0.85
	} else {
		confidence = 0.65
	}

	successEvents := []string{}
	sourceRef := strings.TrimSpace(control.SourceLoc)
	if sourceRef == "" && status == "runtime_required" {
		sourceRef = fmt.Sprintf("runtime://%s/%s", page, eventID)
	}
	source := "static"
	if status == "runtime_required" {
		source = "runtime"
	}
	var legacyHint *LegacyHint
	if control.LegacyHint != nil {
		legacyHint = control.LegacyHint
	} else if control.ConversionRole != "" {
		legacyHint = &LegacyHint{
			Role:        control.ConversionRole,
			Provenance:  "heuristic_v1_legacy",
			Confidence:  0.50,
			Description: control.Description,
		}
	}
	return EventDefinition{
		EventID: eventID, Kind: "control_action", Page: page, Region: control.Region, Label: label,
		SemanticTags: tags, Source: source, SourceRef: sourceRef, Confidence: confidence,
		Binding:       EventBinding{DOMCandidates: dom, HandlerCandidates: handlers},
		SuccessEvents: successEvents, Status: status,
		LegacyHint:    legacyHint,
	}
}

func BuildEventContract(appID string, routes map[string]RouteDict) EventContract {
	return BuildEventContractWithAliases(appID, routes, nil)
}

// BuildEventContractWithAliases preserves historical telemetry IDs without
// changing user source files. aliases maps legacy ID -> current event ID.
func BuildEventContractWithAliases(appID string, routes map[string]RouteDict, aliases map[string]string) EventContract {
	events := make([]EventDefinition, 0)
	paths := make([]string, 0, len(routes))
	for path := range routes {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		route := routes[path]
		ids := make([]string, 0, len(route.ControlsByID))
		for id := range route.ControlsByID {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			events = append(events, BuildEventDefinition(route.ControlsByID[id], path, route.ViewType))
		}
	}
	byID := make(map[string]*EventDefinition, len(events))
	for i := range events {
		byID[events[i].EventID] = &events[i]
	}
	for legacyID, currentID := range aliases {
		if legacyID == "" || currentID == "" || legacyID == currentID {
			continue
		}
		if event := byID[currentID]; event != nil {
			event.Replaces = append(event.Replaces, legacyID)
			event.Compatibility = "alias"
		}
	}
	for i := range events {
		sort.Strings(events[i].Replaces)
	}
	return newEventContract(appID, events)
}

// newEventContract builds the event contract envelope and derives its v1-<12 hex> version hash from the events payload.
func newEventContract(appID string, events []EventDefinition) EventContract {
	versionData, _ := json.Marshal(events)
	digest := sha256.Sum256(versionData)
	return EventContract{
		Schema:          EventContractSchema,
		AppID:           appID,
		ContractVersion: "v1-" + hex.EncodeToString(digest[:])[:12],
		Events:          events,
	}
}

func WriteEventContractTo(contextsDir, sourceDir, appID string, routes map[string]RouteDict) (string, error) {
	if contextsDir == "" {
		contextsDir = filepath.Join(sourceDir, ".loopie", "contexts")
	}
	path := filepath.Join(contextsDir, fmt.Sprintf("%s.events.json", appID))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return path, err
	}
	aliases := map[string]string{}
	if sourceDir != "" {
		if aliasData, readErr := os.ReadFile(EventAliasPath(sourceDir)); readErr == nil && len(aliasData) > 0 {
			parsed, err := parseEventAliases(aliasData)
			if err != nil {
				return path, fmt.Errorf("invalid event alias manifest: %w", err)
			}
			aliases = parsed
		}
	}
	mergePreviousContractAliases(path, routes, aliases)
	contract := BuildEventContractWithAliases(appID, routes, aliases)
	knownIDs := make(map[string]bool, len(contract.Events))
	for _, event := range contract.Events {
		if event.EventID == "" || knownIDs[event.EventID] {
			return path, fmt.Errorf("duplicate or missing event id %q", event.EventID)
		}
		knownIDs[event.EventID] = true
	}
	for legacyID, currentID := range aliases {
		if legacyID == "" || currentID == "" || legacyID == currentID {
			return path, fmt.Errorf("invalid event alias %q -> %q", legacyID, currentID)
		}
		if !knownIDs[currentID] {
			return path, fmt.Errorf("event alias %q targets unknown event %q", legacyID, currentID)
		}
	}
	// Protect existing confirmed events and assets against silent overwrites
	_, _ = ProtectExistingAssets(contextsDir, sourceDir, appID, &contract)

	data, err := json.MarshalIndent(contract, "", "  ")
	if err != nil {
		return path, err
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0644); err != nil {
		return path, err
	}
	return path, nil
}

// WriteEventContractDefinitions writes an authoritative EventContract built from explicit definitions (e.g. V3 semantic controls),
// preserving previous verified status and replaces/aliases by SourceRef or EventID.
func WriteEventContractDefinitions(dir, appID string, defs []EventDefinition) (string, error) {
	if dir == "" {
		dir = "."
	}
	path := EventContractPath(dir, appID)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return path, err
	}

	prevBySource := make(map[string]EventDefinition)
	prevByID := make(map[string]EventDefinition)
	if data, err := os.ReadFile(path); err == nil {
		var previous EventContract
		if json.Unmarshal(data, &previous) == nil {
			for _, ev := range previous.Events {
				if ev.EventID != "" {
					prevByID[ev.EventID] = ev
				}
				if ev.SourceRef != "" {
					prevBySource[ev.SourceRef] = ev
				}
			}
		}
	}

	seenIDs := make(map[string]int, len(defs))
	events := make([]EventDefinition, 0, len(defs))
	for _, ev := range defs {
		prev, hasPrev := prevByID[ev.EventID]
		if !hasPrev && ev.SourceRef != "" {
			if p, ok := prevBySource[ev.SourceRef]; ok {
				prev = p
				hasPrev = true
				if prev.EventID != "" && prev.EventID != ev.EventID {
					ev.Replaces = append(ev.Replaces, prev.EventID)
					ev.Compatibility = "alias"
				}
			}
		}
		if hasPrev {
			if isConfirmedEvent(prev) {
				ev.Status = prev.Status
			}
			if len(prev.SuccessEvents) > 0 && len(ev.SuccessEvents) == 0 {
				ev.SuccessEvents = prev.SuccessEvents
			}
			if len(prev.Replaces) > 0 {
				ev.Replaces = append(ev.Replaces, prev.Replaces...)
			}
		}
		if strings.TrimSpace(ev.Status) == "" {
			ev.Status = "pending"
		}
		baseID := ev.EventID
		if baseID == "" {
			baseID = "ev_control"
		}
		if count := seenIDs[baseID]; count > 0 {
			ev.EventID = fmt.Sprintf("%s_%d", baseID, count+1)
		}
		seenIDs[baseID]++
		if len(ev.Replaces) > 1 {
			uniq := map[string]bool{}
			dedup := make([]string, 0, len(ev.Replaces))
			for _, r := range ev.Replaces {
				if r != "" && r != ev.EventID && !uniq[r] {
					uniq[r] = true
					dedup = append(dedup, r)
				}
			}
			sort.Strings(dedup)
			ev.Replaces = dedup
		}
		events = append(events, ev)
	}

	contract := newEventContract(appID, events)

	data, err := json.MarshalIndent(contract, "", "  ")
	if err != nil {
		return path, err
	}
	if err := os.WriteFile(path, append(data, '\n'), 0644); err != nil {
		return path, err
	}
	return path, nil
}

func mergePreviousContractAliases(path string, routes map[string]RouteDict, aliases map[string]string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var previous EventContract
	if json.Unmarshal(data, &previous) != nil {
		return
	}
	previousBySource := make(map[string][]string)
	for _, event := range previous.Events {
		if event.SourceRef != "" && event.EventID != "" {
			ids := append([]string{event.EventID}, event.Replaces...)
			previousBySource[event.SourceRef] = append(previousBySource[event.SourceRef], ids...)
		}
	}
	if len(previousBySource) == 0 {
		return
	}
	current := BuildEventContract("", routes)
	for _, event := range current.Events {
		for _, oldID := range previousBySource[event.SourceRef] {
			if oldID != "" && oldID != event.EventID {
				if _, exists := aliases[oldID]; !exists {
					aliases[oldID] = event.EventID
				}
			}
		}
	}
}
