package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/dashboard"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/spf13/cobra"
)

var (
	contextExportContextVersion string
	contextExportArchive        bool
	contextExportInputFile      string
)

var dataLoopieIDPattern = regexp.MustCompile(`data-loopie-id\s*=\s*["']([^"']+)["']`)
var dataTestIDPattern = regexp.MustCompile(`data-testid\s*=\s*["']([^"']+)["']`)
var ariaLabelPattern = regexp.MustCompile(`aria-label\s*=\s*["']([^"']+)["']`)
var dataLoopieObjectPattern = regexp.MustCompile(`data-loopie-object-id\s*=\s*["']([^"']+)["']`)
var dataLoopieStatePattern = regexp.MustCompile(`data-loopie-state\s*=\s*["']([^"']+)["']`)
var dataLoopieScopePattern = regexp.MustCompile(`data-loopie-scope\s*=\s*["']([^"']+)["']`)

func extractDataLoopieID(snippet string) string {
	m := dataLoopieIDPattern.FindStringSubmatch(snippet)
	if len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func extractPatternValue(pattern *regexp.Regexp, snippet string) string {
	if m := pattern.FindStringSubmatch(snippet); len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func staticAttr(attrs map[string]string, names ...string) string {
	for _, name := range names {
		if v, ok := attrs[name]; ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	for key, v := range attrs {
		for _, name := range names {
			if strings.EqualFold(key, name) && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

// fillSdkAnchors copies the SDK-observable anchor attributes from static evidence into
// the bundle anchors so the external v2 contract can be emitted without selector guesses.
func fillSdkAnchors(anchors *contextgen.BundleAnchors, ec evidence.ControlEvidenceV3) {
	snippet := ec.RawSnippet
	if anchors.DataLoopieID == "" {
		anchors.DataLoopieID = firstNonEmpty(
			staticAttr(ec.StaticAttrs, "data-testid"),
			extractPatternValue(dataTestIDPattern, snippet),
			extractDataLoopieID(snippet),
		)
	}
	if anchors.AriaLabel == "" {
		anchors.AriaLabel = firstNonEmpty(
			staticAttr(ec.StaticAttrs, "aria-label"),
			extractPatternValue(ariaLabelPattern, snippet),
		)
	}
	if anchors.ObjectID == "" {
		anchors.ObjectID = firstNonEmpty(
			staticAttr(ec.StaticAttrs, "data-loopie-object-id"),
			extractPatternValue(dataLoopieObjectPattern, snippet),
		)
	}
	if anchors.State == "" {
		anchors.State = firstNonEmpty(
			staticAttr(ec.StaticAttrs, "data-loopie-state"),
			extractPatternValue(dataLoopieStatePattern, snippet),
		)
	}
	if anchors.Scope == "" {
		anchors.Scope = firstNonEmpty(
			staticAttr(ec.StaticAttrs, "data-loopie-scope"),
			extractPatternValue(dataLoopieScopePattern, snippet),
		)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func deriveSemanticEventID(eid, routePath string) string {
	eventID := evidence.Slugify(eid)
	if parts := strings.Split(eid, ":"); len(parts) > 0 && parts[len(parts)-1] != "" {
		prefix := contextgen.GenerateRoutePrefix(routePath)
		tail := strings.TrimPrefix(parts[len(parts)-1], prefix+"_")
		if prefix != "" && tail != "" {
			eventID = prefix + "_" + evidence.Slugify(tail)
		} else {
			eventID = evidence.Slugify(parts[len(parts)-1])
		}
	}
	return eventID
}

// semanticEventKind maps a semantic control kind to its event contract kind.
func semanticEventKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "link", "a":
		return "navigation"
	case "display":
		return "exposure"
	default:
		return "control_action"
	}
}

func newEventDefinition(eventID, kind, routePath, label, rawKind, source, srcRef string, binding contextgen.EventBinding) contextgen.EventDefinition {
	var tags []string
	if strings.TrimSpace(rawKind) != "" {
		tags = append(tags, strings.TrimSpace(rawKind))
	}
	return contextgen.EventDefinition{
		EventID:      eventID,
		Kind:         kind,
		Page:         routePath,
		Label:        strings.TrimSpace(label),
		SemanticTags: tags,
		Source:       source,
		SourceRef:    srcRef,
		Confidence:   1.0,
		Binding:      binding,
		Status:       "pending",
	}
}

func buildBundleRouteIndex(pages []agentproto.SemanticPage, addRootFallback bool) ([]contextgen.BundleRoute, map[string]string, map[string]bool) {
	routes := make([]contextgen.BundleRoute, 0, len(pages))
	routeSeen := make(map[string]bool)
	pagePathByKey := make(map[string]string, len(pages))
	for _, p := range pages {
		key := p.Identify()
		for _, rp := range p.Paths {
			rp = strings.TrimSpace(rp)
			if rp == "" {
				continue
			}
			if !strings.HasPrefix(rp, "/") {
				rp = "/" + rp
			}
			if pagePathByKey[key] == "" {
				pagePathByKey[key] = rp
			}
			if !routeSeen[rp] {
				routeSeen[rp] = true
				routes = append(routes, contextgen.BundleRoute{
					RouteTemplate: rp,
					PageKey:       key,
					Name:          strings.TrimSpace(p.Name),
				})
			}
		}
	}
	if addRootFallback && len(routes) == 0 {
		routes = append(routes, contextgen.BundleRoute{RouteTemplate: "/", PageKey: "root", Name: "root"})
		routeSeen["/"] = true
	}
	return routes, pagePathByKey, routeSeen
}

func uniqueBundleEventID(eid, routePath string, eventIDs map[string]bool, ordinal int) string {
	eventID := deriveSemanticEventID(eid, routePath)
	if eventID == "" {
		eventID = fmt.Sprintf("ctrl_%d", ordinal)
	}
	if eventIDs[eventID] {
		suffix := 2
		for eventIDs[fmt.Sprintf("%s_%d", eventID, suffix)] {
			suffix++
		}
		eventID = fmt.Sprintf("%s_%d", eventID, suffix)
	}
	eventIDs[eventID] = true
	return eventID
}

func attachBundleAliases(bindings []contextgen.BundleBinding, eventIDs map[string]bool, rawAliases map[string]string) map[string]string {
	bundleAliases := make(map[string]string)
	for legacyID, targetID := range rawAliases {
		if eventIDs[targetID] && !eventIDs[legacyID] && legacyID != targetID {
			bundleAliases[legacyID] = targetID
			for i := range bindings {
				if bindings[i].SemanticEventID == targetID {
					bindings[i].Replaces = append(bindings[i].Replaces, legacyID)
					break
				}
			}
		}
	}
	if len(bundleAliases) == 0 {
		return nil
	}
	return bundleAliases
}

func loadLocalEventAliases(wd string) map[string]string {
	raw, err := os.ReadFile(contextgen.EventAliasPath(wd))
	if err != nil || len(raw) == 0 {
		return nil
	}
	var manifest contextgen.EventAliasManifest
	if json.Unmarshal(raw, &manifest) == nil && manifest.Schema == contextgen.EventAliasSchema && manifest.Aliases != nil {
		return manifest.Aliases
	}
	var bare map[string]string
	if json.Unmarshal(raw, &bare) == nil {
		return bare
	}
	return nil
}

func buildBundleFromV4(wd, appID string, doc *agentproto.SemanticV4Document, idxV3 *evidence.EvidenceIndexV3) *contextgen.SemanticBundle {
	routes, pagePathByKey, routeSeen := buildBundleRouteIndex(doc.Pages, true)

	ctrlByID := make(map[string]evidence.ControlEvidenceV3)
	if idxV3 != nil {
		for _, c := range idxV3.Controls {
			ctrlByID[c.EvidenceID] = c
		}
	}

	rawAliases := loadLocalEventAliases(wd)
	bindings := make([]contextgen.BundleBinding, 0, len(doc.Controls))
	eventIDs := make(map[string]bool)

	for _, sc := range doc.Controls {
		if sc.ThreeEvidence.StaticStatus == evidence.StaticStatusDisplayOnly ||
			sc.ThreeEvidence.BubblingContainer ||
			strings.EqualFold(strings.TrimSpace(sc.Kind), "display") {
			continue
		}
		eid := sc.Identify()
		routePath := pagePathByKey[sc.PageIdentify()]
		var anchors contextgen.BundleAnchors
		anchors.Name = strings.TrimSpace(sc.Title)
		anchors.Text = strings.TrimSpace(sc.Title)

		if ec, ok := ctrlByID[eid]; ok {
			if routePath == "" && strings.TrimSpace(ec.RoutePath) != "" {
				routePath = strings.TrimSpace(ec.RoutePath)
			}
			tag := strings.ToLower(strings.TrimSpace(ec.Tag))
			if tag != "" {
				anchors.DOMCandidates = append(anchors.DOMCandidates, tag)
				switch tag {
				case "button":
					anchors.Role = "button"
				case "a":
					anchors.Role = "link"
				case "input":
					anchors.Role = "textbox"
				}
			}
			if strings.TrimSpace(ec.StaticText) != "" {
				anchors.Text = strings.TrimSpace(ec.StaticText)
			}
			if did := extractDataLoopieID(ec.RawSnippet); did != "" {
				anchors.DataLoopieID = did
			}
			fillSdkAnchors(&anchors, ec)
		}
		if anchors.Role == "" && strings.TrimSpace(sc.Kind) != "" {
			anchors.Role = strings.ToLower(strings.TrimSpace(sc.Kind))
		}
		if len(anchors.DOMCandidates) == 0 && strings.TrimSpace(sc.Kind) != "" {
			anchors.DOMCandidates = append(anchors.DOMCandidates, strings.ToLower(strings.TrimSpace(sc.Kind)))
		}
		if routePath == "" {
			routePath = "/"
		}
		if !routeSeen[routePath] {
			routeSeen[routePath] = true
			routes = append(routes, contextgen.BundleRoute{RouteTemplate: routePath})
		}

		eventID := uniqueBundleEventID(eid, routePath, eventIDs, len(bindings)+1)
		bindings = append(bindings, contextgen.BundleBinding{
			SemanticEventID: eventID,
			EvidenceID:      eid,
			Kind:            semanticEventKind(sc.Kind),
			RouteTemplate:   routePath,
			Label:           strings.TrimSpace(sc.Title),
			Purpose:         strings.TrimSpace(sc.Purpose),
			Anchors:         anchors,
			Status:          "active",
		})
	}

	// Attach matching aliases from .loopie/event-aliases.json
	bundleAliases := attachBundleAliases(bindings, eventIDs, rawAliases)

	return &contextgen.SemanticBundle{
		Schema:        contextgen.SemanticBundleSchema,
		AppID:         appID,
		SchemaVersion: doc.SchemaVersion,
		DictVersion:   doc.DictVersion,
		Routes:        routes,
		Bindings:      bindings,
		Aliases:       bundleAliases,
	}
}

func buildBundleFromLegacyV3(wd, appID string, doc *agentproto.AgentSemanticInput) *contextgen.SemanticBundle {
	routes, pagePathByKey, routeSeen := buildBundleRouteIndex(doc.Pages, len(doc.Controls) > 0)

	rawAliases := loadLocalEventAliases(wd)
	bindings := make([]contextgen.BundleBinding, 0, len(doc.Controls))
	eventIDs := make(map[string]bool)

	for _, sc := range doc.Controls {
		if strings.EqualFold(strings.TrimSpace(sc.Kind), "display") {
			continue
		}
		eid := sc.Identify()
		routePath := pagePathByKey[sc.PageIdentify()]
		if routePath == "" {
			routePath = "/"
		}
		if !routeSeen[routePath] {
			routeSeen[routePath] = true
			routes = append(routes, contextgen.BundleRoute{RouteTemplate: routePath})
		}
		eventID := uniqueBundleEventID(eid, routePath, eventIDs, len(bindings)+1)
		anchors := contextgen.BundleAnchors{
			Name: strings.TrimSpace(sc.Title),
			Text: strings.TrimSpace(sc.Title),
		}
		if strings.TrimSpace(sc.Kind) != "" {
			anchors.Role = strings.ToLower(strings.TrimSpace(sc.Kind))
			anchors.DOMCandidates = []string{strings.ToLower(strings.TrimSpace(sc.Kind))}
		}

		bindings = append(bindings, contextgen.BundleBinding{
			SemanticEventID: eventID,
			EvidenceID:      eid,
			Kind:            semanticEventKind(sc.Kind),
			RouteTemplate:   routePath,
			Label:           strings.TrimSpace(sc.Title),
			Purpose:         strings.TrimSpace(sc.Purpose),
			Anchors:         anchors,
			Status:          "active",
		})
	}

	bundleAliases := attachBundleAliases(bindings, eventIDs, rawAliases)

	return &contextgen.SemanticBundle{
		Schema:        contextgen.SemanticBundleSchema,
		AppID:         appID,
		SchemaVersion: doc.SchemaVersion,
		Routes:        routes,
		Bindings:      bindings,
		Aliases:       bundleAliases,
	}
}

func runContextBundleExport(wd, appId string) error {
	var bundle *contextgen.SemanticBundle
	legacyDegraded := false
	var unavailableDims []string
	upgradeHint := ""

	if strings.TrimSpace(contextExportInputFile) != "" {
		raw, err := os.ReadFile(contextExportInputFile)
		if err != nil {
			return exitcode.New("cli", "FILE_NOT_FOUND", fmt.Sprintf("Failed to read bundle input file %s: %v", contextExportInputFile, err), exitcode.ExitInvalidArgs)
		}
		var parsed contextgen.SemanticBundle
		var schemaProbe struct {
			Schema string `json:"schema"`
		}
		_ = json.Unmarshal(raw, &schemaProbe)
		if schemaProbe.Schema == contextgen.EventContractV2Schema {
			var contract contextgen.ContractV2
			dec := json.NewDecoder(strings.NewReader(string(raw)))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&contract); err != nil {
				return exitcode.New("cli", "INVALID_BUNDLE_CONTRACT", fmt.Sprintf("Failed to parse event contract v2 JSON (unknown or invalid fields): %v", err), exitcode.ExitInvalidArgs)
			}
			if vErrs := contextgen.ValidateContractV2(&contract); len(vErrs) > 0 {
				fail := &contextgen.BundleValidationFailure{Errors: vErrs}
				errObj := exitcode.New("cli", "INVALID_BUNDLE_CONTRACT", fail.Error(), exitcode.ExitInvalidArgs)
				errObj.Details = map[string]interface{}{"app_id": appId, "validation_errors": vErrs}
				return errObj
			}
			parsed = *contextgen.BundleFromContractV2(&contract)
		} else if err := json.Unmarshal(raw, &parsed); err != nil {
			return exitcode.New("cli", "INVALID_BUNDLE_CONTRACT", fmt.Sprintf("Failed to parse bundle JSON: %v", err), exitcode.ExitInvalidArgs)
		}
		if strings.TrimSpace(parsed.AppID) == "" {
			parsed.AppID = appId
		}
		bundle = &parsed
	} else {
		evidencePath := filepath.Join(wd, ".loopie", "contexts", fmt.Sprintf("%s.evidence.json", appId))
		idxV3, isV3Ev, evErr := loadEvidenceIndexV3(evidencePath)
		if isV3Ev && evErr != nil {
			return exitcode.New("cli", "INVALID_SCHEMA", fmt.Sprintf("Failed to parse EvidenceIndex v3 file %s: %v", evidencePath, evErr), exitcode.ExitInvalidArgs)
		}
		var idxForBundle *evidence.EvidenceIndexV3
		if isV3Ev && idxV3 != nil {
			idxForBundle = idxV3
		}

		src, srcErr := loadLocalSemanticSource(wd, appId)
		if srcErr != nil {
			return srcErr
		}
		if src.Kind == semanticSourceV4 {
			bundle = buildBundleFromV4(wd, appId, src.V4, idxForBundle)
		} else {
			semLegacy := src.V3
			if semLegacy == nil {
				loaded, lErr := agentproto.LoadSemanticOutput(wd, appId)
				if lErr != nil || loaded == nil {
					return exitcode.New("cli", "FILE_NOT_FOUND", fmt.Sprintf("Semantic document not found for app %s. Run `loopie context apply --file <semantic.json>` first.", appId), exitcode.ExitInvalidArgs)
				}
				semLegacy = loaded
			}
			legacyDegraded = true
			unavailableDims = append([]string(nil), dashboard.LegacyV3UnavailableDimensions...)
			upgradeHint = legacyUpgradeHintMessage
			bundle = buildBundleFromLegacyV3(wd, appId, semLegacy)
			if len(bundle.Bindings) == 0 {
				// A15 graceful degradation: legacy file lacks usable controls/bindings -> do not crash or fabricate
				resp := map[string]interface{}{
					"ok":                     true,
					"action":                 "export",
					"app_id":                 appId,
					"source":                 "bundle",
					"schema_version":         semLegacy.SchemaVersion,
					"legacy_v3_detected":     true,
					"legacy_degraded":        true,
					"analysis_feasible":      false,
					"degradation_mode":       "infeasible",
					"missing_fields":         []string{"controls", "dict_version", "three_evidence"},
					"unavailable_dimensions": unavailableDims,
					"infeasible_reason":      "Legacy semantic file lacks usable control definitions (controls) and v4 anchor metadata; cannot bundle an external semantic contract without guessing. Re-run semantic generation with the latest CLI.",
					"upgrade_hint":           upgradeHint,
				}
				if isJSONOutput {
					return output.PrintJSON(resp)
				}
				fmt.Printf("⚠️  %s\n", resp["infeasible_reason"])
				return nil
			}
		}
	}

	if strings.TrimSpace(contextExportContextVersion) != "" {
		bundle.ContextVersion = strings.TrimSpace(contextExportContextVersion)
	}

	exportRes, err := contextgen.ExportAndArchiveBundleAs(wd, bundle, contextExportOutput, contextExportArchive, true)
	if err != nil {
		var valFail *contextgen.BundleValidationFailure
		if errors.As(err, &valFail) {
			errObj := exitcode.New("cli", "INVALID_BUNDLE_CONTRACT", valFail.Error(), exitcode.ExitInvalidArgs)
			errObj.Details = map[string]interface{}{
				"app_id":            appId,
				"validation_errors": valFail.Errors,
			}
			return errObj
		}
		return fmt.Errorf("failed to export semantic bundle: %w", err)
	}

	resp := map[string]interface{}{
		"ok":                     true,
		"action":                 "export",
		"app_id":                 exportRes.Bundle.AppID,
		"source":                 "bundle",
		"schema":                 contextgen.EventContractV2Schema,
		"contract_schema":        contextgen.EventContractV2Schema,
		"schema_version":         contextgen.EventContractV2SchemaVersion,
		"dict_version":           exportRes.Bundle.DictVersion,
		"context_version":        exportRes.Bundle.ContextVersion,
		"content_hash":           exportRes.Bundle.ContentHash,
		"output_file":            exportRes.OutputPath,
		"archive_dir":            exportRes.ArchiveDir,
		"archive_index":          exportRes.ArchiveIndexPath,
		"archive_file":           exportRes.ArchiveFilePath,
		"idempotent":             exportRes.Idempotent,
		"pages_count":            len(exportRes.Bundle.Routes),
		"routes_count":           len(exportRes.Bundle.Routes),
		"bindings_count":         exportRes.EmittedBindingsCount,
		"skipped_bindings":       exportRes.SkippedBindings,
		"skipped_bindings_count": len(exportRes.SkippedBindings),
		"raw_bytes":              exportRes.RawBytes,
		"gzip_bytes":             exportRes.GzipBytes,
		"within_gzip_budget":     exportRes.WithinGzipBudget,
		"bundle":                 exportRes.Bundle,
	}
	if legacyDegraded {
		resp["legacy_v3_detected"] = true
		resp["legacy_degraded"] = true
		resp["analysis_feasible"] = true
		resp["degradation_mode"] = "partial"
		resp["unavailable_dimensions"] = unavailableDims
		resp["upgrade_hint"] = upgradeHint
	}

	if isJSONOutput {
		return output.PrintJSON(resp)
	}
	fmt.Printf("✅ Semantic bundle exported to %s (context_version=%s, content_hash=%s, bindings=%d, gzip=%dB, idempotent=%v).\n",
		exportRes.OutputPath, exportRes.Bundle.ContextVersion, exportRes.Bundle.ContentHash, len(exportRes.Bundle.Bindings), exportRes.GzipBytes, exportRes.Idempotent)
	if legacyDegraded {
		fmt.Printf("ℹ️  %s\n", upgradeHint)
	}
	return nil
}

var contextBundleCmd = &cobra.Command{
	Use:   "bundle",
	Short: "Validate, export, and archive a single-file external semantic contract bundle",
	Long:  "Validate structural integrity and key uniqueness, compute content hash, atomically export a single external semantic bundle file, and maintain a local historical version archive.",
	RunE: func(cmd *cobra.Command, args []string) error {
		appId, err := resolveValidatedAppID(contextExportAppID)
		if err != nil {
			return err
		}
		return runContextBundleExport(currentWorkDir(), appId)
	},
}
