package contextgen

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/loopie/cli/pkg/evidence"
)

const (
	// SemanticBundleSchema is the frozen single-file external semantic contract schema.
	SemanticBundleSchema = "loopie-semantic-bundle-v1"
	// SemanticArchiveIndexSchema is the local historical archive index schema.
	SemanticArchiveIndexSchema = "loopie-semantic-archive-index-v1"
	// DefaultBundleMaxGzipBytes is the soft gzip size budget (12 KB) for external SDK delivery.
	DefaultBundleMaxGzipBytes = 12 * 1024
)

// BundleAnchors captures multi-dimensional DOM/control anchors for lightweight SDK claiming.
type BundleAnchors struct {
	DataLoopieID    string   `json:"data_loopie_id,omitempty"`
	Role              string   `json:"role,omitempty"`
	Name              string   `json:"name,omitempty"`
	Text              string   `json:"text,omitempty"`
	Selector          string   `json:"selector,omitempty"`
	AriaLabel         string   `json:"aria_label,omitempty"`
	ObjectID          string   `json:"object_id,omitempty"`
	State             string   `json:"state,omitempty"`
	Scope             string   `json:"scope,omitempty"`
	Ordinal           *int     `json:"ordinal,omitempty"`
	DOMCandidates     []string `json:"dom_candidates,omitempty"`
	HandlerCandidates []string `json:"handler_candidates,omitempty"`
}

// HasAny reports whether at least one usable anchor is populated.
func (a BundleAnchors) HasAny() bool {
	if strings.TrimSpace(a.DataLoopieID) != "" ||
		strings.TrimSpace(a.Role) != "" ||
		strings.TrimSpace(a.Name) != "" ||
		strings.TrimSpace(a.Text) != "" ||
		strings.TrimSpace(a.Selector) != "" ||
		strings.TrimSpace(a.AriaLabel) != "" ||
		strings.TrimSpace(a.ObjectID) != "" ||
		strings.TrimSpace(a.State) != "" ||
		strings.TrimSpace(a.Scope) != "" {
		return true
	}
	for _, s := range a.DOMCandidates {
		if strings.TrimSpace(s) != "" {
			return true
		}
	}
	for _, s := range a.HandlerCandidates {
		if strings.TrimSpace(s) != "" {
			return true
		}
	}
	return false
}

// BundleStateGuard declares runtime state conditions required for a binding to match.
type BundleStateGuard struct {
	AuthState       string            `json:"auth_state,omitempty"` // authenticated | anonymous | any
	RequiredAttrs   map[string]string `json:"required_attrs,omitempty"`
	ExcludeDisabled bool              `json:"exclude_disabled,omitempty"`
	Condition       string            `json:"condition,omitempty"`
}

// BundleRoute declares a normalized route template covered by the bundle.
type BundleRoute struct {
	RouteTemplate string `json:"route_template"`
	PageKey       string `json:"page_key,omitempty"`
	Name          string `json:"name,omitempty"`
}

// BundleBinding declares one external semantic control binding.
type BundleBinding struct {
	SemanticEventID string             `json:"semantic_event_id"`
	EvidenceID      string             `json:"evidence_id,omitempty"`
	Kind            string             `json:"kind"`
	RouteTemplate   string             `json:"route_template"`
	Label           string             `json:"label,omitempty"`
	Purpose         string             `json:"purpose,omitempty"`
	Anchors         BundleAnchors      `json:"anchors"`
	StateGuards     []BundleStateGuard `json:"state_guards,omitempty"`
	Aliases         []string           `json:"aliases,omitempty"`
	Replaces        []string           `json:"replaces,omitempty"`
	Status          string             `json:"status,omitempty"`
}

// SemanticBundle is the standardized single-file external semantic deployment contract.
type SemanticBundle struct {
	Schema         string            `json:"schema"`
	AppID          string            `json:"app_id"`
	SchemaVersion  string            `json:"schema_version,omitempty"`
	DictVersion    string            `json:"dict_version,omitempty"`
	ContextVersion string            `json:"context_version"`
	ContentHash    string            `json:"content_hash"`
	GeneratedAt    string            `json:"generated_at,omitempty"`
	Routes         []BundleRoute     `json:"routes"`
	Bindings       []BundleBinding   `json:"bindings"`
	Aliases        map[string]string `json:"aliases,omitempty"`
}

// BundleValidationError describes one pre-export structural or ambiguity violation.
type BundleValidationError struct {
	Code    string `json:"code"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

// BundleValidationFailure aggregates all validation violations raised before writing files.
type BundleValidationFailure struct {
	Errors []BundleValidationError
}

func (f *BundleValidationFailure) Error() string {
	if f == nil || len(f.Errors) == 0 {
		return "semantic bundle validation failed"
	}
	first := f.Errors[0]
	return fmt.Sprintf("semantic bundle validation failed (%d error(s)): [%s] %s: %s", len(f.Errors), first.Code, first.Field, first.Message)
}

// ArchiveVersionEntry records one immutable archived bundle snapshot in index.json.
type ArchiveVersionEntry struct {
	ContextVersion string `json:"context_version"`
	ContentHash    string `json:"content_hash"`
	DictVersion    string `json:"dict_version,omitempty"`
	SchemaVersion  string `json:"schema_version,omitempty"`
	File           string `json:"file"`
	BindingsCount  int    `json:"bindings_count"`
	RawBytes       int    `json:"raw_bytes"`
	GzipBytes      int    `json:"gzip_bytes"`
	ArchivedAt     string `json:"archived_at"`
}

// SemanticArchiveIndex indexes all locally archived bundle versions for an app.
type SemanticArchiveIndex struct {
	Schema            string                `json:"schema"`
	AppID             string                `json:"app_id"`
	LatestVersion     string                `json:"latest_version"`
	LatestContentHash string                `json:"latest_content_hash"`
	Versions          []ArchiveVersionEntry `json:"versions"`
}

// BundleExportResult describes the outcome of a validated single-file export and archive run.
type BundleExportResult struct {
	Bundle           *SemanticBundle `json:"bundle"`
	OutputPath       string          `json:"output_path"`
	ArchiveDir       string          `json:"archive_dir,omitempty"`
	ArchiveIndexPath string          `json:"archive_index_path,omitempty"`
	ArchiveFilePath  string          `json:"archive_file_path,omitempty"`
	Idempotent           bool            `json:"idempotent"`
	RawBytes             int             `json:"raw_bytes"`
	GzipBytes            int             `json:"gzip_bytes"`
	WithinGzipBudget     bool            `json:"within_gzip_budget"`
	EmittedBindingsCount int             `json:"emitted_bindings_count"`
	SkippedBindings      []string        `json:"skipped_bindings,omitempty"`
}

// DefaultBundlePath returns the default single-file bundle output path for an app.
func DefaultBundlePath(dir, appID string) string {
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	return filepath.Join(dir, ".loopie", "contexts", fmt.Sprintf("%s.bundle.json", appID))
}

// SemanticArchiveDir returns the local historical archive directory for an app.
func SemanticArchiveDir(dir, appID string) string {
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	return filepath.Join(dir, ".loopie", "contexts", "archive", appID)
}

// SemanticArchiveIndexPath returns the archive index.json path for an app.
func SemanticArchiveIndexPath(dir, appID string) string {
	return filepath.Join(SemanticArchiveDir(dir, appID), "index.json")
}

func dedupeSortedStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return out
}

// NormalizeSemanticBundle canonicalizes ordering and whitespace in-place so content hashing is deterministic.
func NormalizeSemanticBundle(b *SemanticBundle) {
	if b == nil {
		return
	}
	b.Schema = strings.TrimSpace(b.Schema)
	if b.Schema == "" {
		b.Schema = SemanticBundleSchema
	}
	b.AppID = strings.TrimSpace(b.AppID)
	b.SchemaVersion = strings.TrimSpace(b.SchemaVersion)
	b.DictVersion = strings.TrimSpace(b.DictVersion)
	b.ContextVersion = strings.TrimSpace(b.ContextVersion)
	b.ContentHash = strings.TrimSpace(b.ContentHash)

	for i := range b.Routes {
		b.Routes[i].RouteTemplate = strings.TrimSpace(b.Routes[i].RouteTemplate)
		b.Routes[i].PageKey = strings.TrimSpace(b.Routes[i].PageKey)
		b.Routes[i].Name = strings.TrimSpace(b.Routes[i].Name)
	}
	sort.Slice(b.Routes, func(i, j int) bool {
		if b.Routes[i].RouteTemplate != b.Routes[j].RouteTemplate {
			return b.Routes[i].RouteTemplate < b.Routes[j].RouteTemplate
		}
		return b.Routes[i].PageKey < b.Routes[j].PageKey
	})

	for i := range b.Bindings {
		bd := &b.Bindings[i]
		bd.SemanticEventID = strings.TrimSpace(bd.SemanticEventID)
		bd.EvidenceID = strings.TrimSpace(bd.EvidenceID)
		bd.Kind = strings.TrimSpace(bd.Kind)
		bd.RouteTemplate = strings.TrimSpace(bd.RouteTemplate)
		bd.Label = strings.TrimSpace(bd.Label)
		bd.Purpose = strings.TrimSpace(bd.Purpose)
		bd.Status = strings.TrimSpace(bd.Status)
		bd.Anchors.DataLoopieID = strings.TrimSpace(bd.Anchors.DataLoopieID)
		bd.Anchors.Role = strings.TrimSpace(bd.Anchors.Role)
		bd.Anchors.Name = strings.TrimSpace(bd.Anchors.Name)
		bd.Anchors.Text = strings.TrimSpace(bd.Anchors.Text)
		bd.Anchors.Selector = strings.TrimSpace(bd.Anchors.Selector)
		bd.Anchors.AriaLabel = strings.TrimSpace(bd.Anchors.AriaLabel)
		bd.Anchors.ObjectID = strings.TrimSpace(bd.Anchors.ObjectID)
		bd.Anchors.State = strings.TrimSpace(bd.Anchors.State)
		bd.Anchors.Scope = strings.TrimSpace(bd.Anchors.Scope)
		bd.Anchors.DOMCandidates = dedupeSortedStrings(bd.Anchors.DOMCandidates)
		bd.Anchors.HandlerCandidates = dedupeSortedStrings(bd.Anchors.HandlerCandidates)
		bd.Aliases = dedupeSortedStrings(bd.Aliases)
		bd.Replaces = dedupeSortedStrings(bd.Replaces)
		for g := range bd.StateGuards {
			bd.StateGuards[g].AuthState = strings.ToLower(strings.TrimSpace(bd.StateGuards[g].AuthState))
			bd.StateGuards[g].Condition = strings.TrimSpace(bd.StateGuards[g].Condition)
		}
	}
	sort.Slice(b.Bindings, func(i, j int) bool {
		if b.Bindings[i].SemanticEventID != b.Bindings[j].SemanticEventID {
			return b.Bindings[i].SemanticEventID < b.Bindings[j].SemanticEventID
		}
		if b.Bindings[i].RouteTemplate != b.Bindings[j].RouteTemplate {
			return b.Bindings[i].RouteTemplate < b.Bindings[j].RouteTemplate
		}
		return b.Bindings[i].EvidenceID < b.Bindings[j].EvidenceID
	})

	if len(b.Aliases) > 0 {
		clean := make(map[string]string, len(b.Aliases))
		for k, v := range b.Aliases {
			ck := strings.TrimSpace(k)
			cv := strings.TrimSpace(v)
			if ck != "" || cv != "" {
				clean[ck] = cv
			}
		}
		b.Aliases = clean
	}
}

type canonicalBundleHashPayload struct {
	Schema        string            `json:"schema"`
	AppID         string            `json:"app_id"`
	SchemaVersion string            `json:"schema_version,omitempty"`
	DictVersion   string            `json:"dict_version,omitempty"`
	Routes        []BundleRoute     `json:"routes"`
	Bindings      []BundleBinding   `json:"bindings"`
	Aliases       map[string]string `json:"aliases,omitempty"`
}

// ComputeBundleContentHash computes the deterministic SHA256 content hash over canonical semantic fields.
// Volatile fields (generated_at, content_hash, context_version) are excluded so identical semantics hash identically.
func ComputeBundleContentHash(b *SemanticBundle) (string, error) {
	if b == nil {
		return "", errors.New("bundle cannot be nil")
	}
	clone := *b
	clone.Routes = append([]BundleRoute(nil), b.Routes...)
	clone.Bindings = append([]BundleBinding(nil), b.Bindings...)
	if b.Aliases != nil {
		clone.Aliases = make(map[string]string, len(b.Aliases))
		for k, v := range b.Aliases {
			clone.Aliases[k] = v
		}
	}
	NormalizeSemanticBundle(&clone)

	payload := canonicalBundleHashPayload{
		Schema:        clone.Schema,
		AppID:         clone.AppID,
		SchemaVersion: clone.SchemaVersion,
		DictVersion:   clone.DictVersion,
		Routes:        clone.Routes,
		Bindings:      clone.Bindings,
		Aliases:       clone.Aliases,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal canonical bundle payload: %w", err)
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// DeriveContextVersion derives a stable context_version from dict_version and content_hash.
func DeriveContextVersion(dictVersion, contentHash string) string {
	short := strings.TrimPrefix(strings.TrimSpace(contentHash), "sha256:")
	if len(short) > 12 {
		short = short[:12]
	}
	if short == "" {
		short = "000000000000"
	}
	dv := strings.TrimSpace(dictVersion)
	if dv != "" {
		safeDV := strings.NewReplacer("/", "-", "\\", "-", " ", "-", ":", "-").Replace(dv)
		return fmt.Sprintf("ctx-%s-%s", safeDV, short)
	}
	return fmt.Sprintf("ctx-v1-%s", short)
}

func stateGuardFingerprint(guards []BundleStateGuard) string {
	if len(guards) == 0 {
		return ""
	}
	raw, _ := json.Marshal(guards)
	return string(raw)
}

// ValidateSemanticBundle performs pre-export structural, ambiguity, duplicate-key, and hash validation.
func ValidateSemanticBundle(b *SemanticBundle) []BundleValidationError {
	var errs []BundleValidationError
	add := func(code, field, msg string) {
		errs = append(errs, BundleValidationError{Code: code, Field: field, Message: msg})
	}
	if b == nil {
		add("INVALID_SCHEMA", "root", "semantic bundle cannot be nil")
		return errs
	}
	if strings.TrimSpace(b.Schema) != SemanticBundleSchema {
		add("INVALID_SCHEMA", "schema", fmt.Sprintf("schema %q must equal %q", b.Schema, SemanticBundleSchema))
	}
	if strings.TrimSpace(b.AppID) == "" {
		add("REQUIRED_FIELD", "app_id", "app_id is required")
	}
	if len(b.Routes) == 0 {
		add("REQUIRED_FIELD", "routes", "at least one route template is required")
	}
	routeSet := make(map[string]bool, len(b.Routes))
	for i, r := range b.Routes {
		rt := strings.TrimSpace(r.RouteTemplate)
		if rt == "" || !strings.HasPrefix(rt, "/") {
			add("INVALID_ROUTE_TEMPLATE", fmt.Sprintf("routes[%d].route_template", i), fmt.Sprintf("route_template %q must start with '/'", r.RouteTemplate))
			continue
		}
		if routeSet[rt] {
			add("DUPLICATE_ROUTE_TEMPLATE", fmt.Sprintf("routes[%d].route_template", i), fmt.Sprintf("duplicate route_template %q", rt))
			continue
		}
		routeSet[rt] = true
	}

	if len(b.Bindings) == 0 {
		add("REQUIRED_FIELD", "bindings", "at least one semantic binding is required")
	}

	eventIDs := make(map[string]bool, len(b.Bindings))
	aliasOwner := make(map[string]string)
	dataIDAnchors := make(map[string]string)   // route|data_id|guards -> event_id
	selectorAnchors := make(map[string]string) // route|selector|guards -> event_id

	for i, bd := range b.Bindings {
		fieldPrefix := fmt.Sprintf("bindings[%d]", i)
		eid := strings.TrimSpace(bd.SemanticEventID)
		if eid == "" {
			add("REQUIRED_FIELD", fieldPrefix+".semantic_event_id", "semantic_event_id is required")
		} else {
			if eventIDs[eid] {
				add("DUPLICATE_EVENT_ID", fieldPrefix+".semantic_event_id", fmt.Sprintf("duplicate semantic_event_id %q", eid))
			}
			eventIDs[eid] = true
		}

		rt := strings.TrimSpace(bd.RouteTemplate)
		if rt == "" || !strings.HasPrefix(rt, "/") {
			add("INVALID_ROUTE_TEMPLATE", fieldPrefix+".route_template", fmt.Sprintf("binding route_template %q must start with '/'", bd.RouteTemplate))
		}
		if strings.TrimSpace(bd.Kind) == "" {
			add("REQUIRED_FIELD", fieldPrefix+".kind", "binding kind is required")
		}
		if !bd.Anchors.HasAny() {
			add("MISSING_ANCHOR", fieldPrefix+".anchors", fmt.Sprintf("binding %q must declare at least one anchor", eid))
		}

		for gIdx, g := range bd.StateGuards {
			auth := strings.ToLower(strings.TrimSpace(g.AuthState))
			if auth != "" && auth != "authenticated" && auth != "anonymous" && auth != "any" {
				add("INVALID_STATE_GUARD", fmt.Sprintf("%s.state_guards[%d].auth_state", fieldPrefix, gIdx),
					fmt.Sprintf("unsupported auth_state %q (allowed: authenticated, anonymous, any)", g.AuthState))
			}
		}

		// Duplicate anchor ambiguity checks within the same route + state_guard scope
		guardFP := stateGuardFingerprint(bd.StateGuards)
		if did := strings.TrimSpace(bd.Anchors.DataLoopieID); did != "" && rt != "" {
			key := rt + "\x00" + did + "\x00" + guardFP
			if prev, exists := dataIDAnchors[key]; exists && prev != eid {
				add("AMBIGUOUS_ANCHOR", fieldPrefix+".anchors.data_loopie_id",
					fmt.Sprintf("data_loopie_id %q on route %q collides between %q and %q without distinct state_guards", did, rt, prev, eid))
			} else {
				dataIDAnchors[key] = eid
			}
		}
		if sel := strings.TrimSpace(bd.Anchors.Selector); sel != "" && rt != "" {
			key := rt + "\x00" + sel + "\x00" + guardFP
			if prev, exists := selectorAnchors[key]; exists && prev != eid {
				add("AMBIGUOUS_ANCHOR", fieldPrefix+".anchors.selector",
					fmt.Sprintf("selector %q on route %q collides between %q and %q without distinct state_guards", sel, rt, prev, eid))
			} else {
				selectorAnchors[key] = eid
			}
		}

		// Collect binding-level aliases & replaces
		for _, rawAlias := range append(append([]string(nil), bd.Aliases...), bd.Replaces...) {
			al := strings.TrimSpace(rawAlias)
			if al == "" {
				continue
			}
			if al == eid {
				add("INVALID_ALIAS", fieldPrefix+".aliases", fmt.Sprintf("alias %q cannot equal its own semantic_event_id", al))
				continue
			}
			if prevOwner, exists := aliasOwner[al]; exists && prevOwner != eid {
				add("AMBIGUOUS_ALIAS", fieldPrefix+".aliases", fmt.Sprintf("alias %q is ambiguously claimed by both %q and %q", al, prevOwner, eid))
			} else {
				aliasOwner[al] = eid
			}
		}
	}

	// Cross-check alias collisions against canonical event IDs and top-level Aliases map
	for al, owner := range aliasOwner {
		if eventIDs[al] && al != owner {
			add("ALIAS_COLLIDES_WITH_EVENT_ID", "aliases."+al, fmt.Sprintf("alias %q collides with active semantic_event_id", al))
		}
	}
	for legacyID, targetID := range b.Aliases {
		lid := strings.TrimSpace(legacyID)
		tid := strings.TrimSpace(targetID)
		if lid == "" || tid == "" || lid == tid {
			add("INVALID_ALIAS", "aliases."+legacyID, fmt.Sprintf("invalid top-level alias %q -> %q", legacyID, targetID))
			continue
		}
		if !eventIDs[tid] {
			add("DANGLING_ALIAS", "aliases."+lid, fmt.Sprintf("alias %q targets unknown semantic_event_id %q", lid, tid))
			continue
		}
		if eventIDs[lid] {
			add("ALIAS_COLLIDES_WITH_EVENT_ID", "aliases."+lid, fmt.Sprintf("alias %q collides with active semantic_event_id", lid))
			continue
		}
		if prevOwner, exists := aliasOwner[lid]; exists && prevOwner != tid {
			add("AMBIGUOUS_ALIAS", "aliases."+lid, fmt.Sprintf("top-level alias %q -> %q conflicts with binding alias owner %q", lid, tid, prevOwner))
		}
	}

	// Verify content_hash when populated
	if strings.TrimSpace(b.ContentHash) != "" {
		expectedHash, err := ComputeBundleContentHash(b)
		if err != nil {
			add("HASH_COMPUTE_ERROR", "content_hash", err.Error())
		} else if strings.TrimSpace(b.ContentHash) != expectedHash {
			add("CONTENT_HASH_MISMATCH", "content_hash", fmt.Sprintf("content_hash %q does not match computed %q", b.ContentHash, expectedHash))
		}
	}

	return errs
}

// MeasureBundleGzipBytes returns the gzip-compressed byte size of data.
func MeasureBundleGzipBytes(data []byte) (int, error) {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(data); err != nil {
		_ = gw.Close()
		return 0, err
	}
	if err := gw.Close(); err != nil {
		return 0, err
	}
	return buf.Len(), nil
}

func atomicWriteBytes(path string, data []byte) error {
	return evidence.AtomicWriteFile(path, data, ".loopie-bundle-tmp-*")
}

func sanitizeArchiveFilename(version string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", " ", "_", "..", "_")
	safe := replacer.Replace(strings.TrimSpace(version))
	if safe == "" {
		safe = "ctx-unknown"
	}
	return safe + ".bundle.json"
}

// ExportAndArchiveBundleAs validates a SemanticBundle strictly in memory, computes its content hash,
// atomically writes the single deployment file, and maintains an idempotent local historical archive.
// If validation fails, no existing valid output file or archive index is modified.
// When emitV2 is true the deployed single file is serialized as the SDK-facing
// `loopie-event-contract-v2` contract, while the local historical archive keeps the
// internal semantic bundle snapshot so version decoding stays backward compatible.
func ExportAndArchiveBundleAs(wd string, b *SemanticBundle, outputPath string, enableArchive bool, emitV2 bool) (*BundleExportResult, error) {
	if b == nil {
		return nil, &BundleValidationFailure{Errors: []BundleValidationError{{
			Code: "INVALID_SCHEMA", Field: "root", Message: "semantic bundle cannot be nil",
		}}}
	}
	if strings.TrimSpace(wd) == "" {
		wd = "."
	}

	// Work on a shallow copy so we normalize & fill hash/version cleanly.
	bundle := *b
	bundle.Routes = append([]BundleRoute(nil), b.Routes...)
	bundle.Bindings = append([]BundleBinding(nil), b.Bindings...)
	if b.Aliases != nil {
		bundle.Aliases = make(map[string]string, len(b.Aliases))
		for k, v := range b.Aliases {
			bundle.Aliases[k] = v
		}
	}
	NormalizeSemanticBundle(&bundle)

	// Compute content hash if not already set (if already set, ValidateSemanticBundle will verify it!)
	if bundle.ContentHash == "" {
		h, err := ComputeBundleContentHash(&bundle)
		if err != nil {
			return nil, err
		}
		bundle.ContentHash = h
	}
	if bundle.ContextVersion == "" {
		bundle.ContextVersion = DeriveContextVersion(bundle.DictVersion, bundle.ContentHash)
	}

	// Pre-export strict validation BEFORE any filesystem mutation.
	if vErrs := ValidateSemanticBundle(&bundle); len(vErrs) > 0 {
		return nil, &BundleValidationFailure{Errors: vErrs}
	}

	if strings.TrimSpace(outputPath) == "" {
		outputPath = DefaultBundlePath(wd, bundle.AppID)
	}

	// Check existing archive index for idempotency BEFORE assigning a new GeneratedAt timestamp.
	archiveDir := SemanticArchiveDir(wd, bundle.AppID)
	archiveIndexPath := SemanticArchiveIndexPath(wd, bundle.AppID)
	var archiveIdx SemanticArchiveIndex
	var matchedArchiveEntry *ArchiveVersionEntry
	if enableArchive {
		if rawIdx, err := os.ReadFile(archiveIndexPath); err == nil {
			if json.Unmarshal(rawIdx, &archiveIdx) == nil && archiveIdx.AppID == bundle.AppID {
				for i := range archiveIdx.Versions {
					if archiveIdx.Versions[i].ContextVersion == bundle.ContextVersion {
						if archiveIdx.Versions[i].ContentHash == bundle.ContentHash {
							matchedArchiveEntry = &archiveIdx.Versions[i]
							break
						}
						return nil, &BundleValidationFailure{Errors: []BundleValidationError{{
							Code:    "CONTEXT_VERSION_CONFLICT",
							Field:   "context_version",
							Message: fmt.Sprintf("context_version %q is already archived with a different content_hash; pass a distinct --context-version or export identical content", bundle.ContextVersion),
						}}}
					}
				}
			}
		}
	}

	if bundle.GeneratedAt == "" {
		if matchedArchiveEntry != nil && matchedArchiveEntry.ArchivedAt != "" {
			bundle.GeneratedAt = matchedArchiveEntry.ArchivedAt
		} else {
			bundle.GeneratedAt = time.Now().UTC().Format(time.RFC3339)
		}
	}

	archiveEncoded, err := json.MarshalIndent(&bundle, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal semantic bundle: %w", err)
	}
	archiveEncoded = append(archiveEncoded, '\n')

	encoded := archiveEncoded
	emittedBindingsCount := len(bundle.Bindings)
	var skippedBindings []string
	if emitV2 {
		contract, skipped := BuildContractV2WithReport(&bundle)
		skippedBindings = skipped
		if vErrs := ValidateContractV2(contract); len(vErrs) > 0 {
			return nil, &BundleValidationFailure{Errors: vErrs}
		}
		emittedBindingsCount = 0
		for _, p := range contract.Pages {
			emittedBindingsCount += len(p.Bindings)
		}
		encoded, err = json.MarshalIndent(contract, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("marshal external event contract v2: %w", err)
		}
		encoded = append(encoded, '\n')
	}

	gzipBytes, err := MeasureBundleGzipBytes(encoded)
	if err != nil {
		return nil, fmt.Errorf("gzip measure semantic bundle: %w", err)
	}
	archiveGzipBytes, err := MeasureBundleGzipBytes(archiveEncoded)
	if err != nil {
		return nil, fmt.Errorf("gzip measure archived bundle: %w", err)
	}

	// Check if output file already exists with identical schema, content_hash, and context_version.
	// Including schema guarantees an existing v1 deployment file is upgraded to v2 when emitV2=true.
	expectedSchema := SemanticBundleSchema
	if emitV2 {
		expectedSchema = EventContractV2Schema
	}
	outputAlreadyMatches := false
	if existingRaw, err := os.ReadFile(outputPath); err == nil {
		var header struct {
			Schema         string `json:"schema"`
			ContentHash    string `json:"content_hash"`
			ContextVersion string `json:"context_version"`
		}
		if json.Unmarshal(existingRaw, &header) == nil &&
			header.Schema == expectedSchema &&
			header.ContentHash == bundle.ContentHash &&
			header.ContextVersion == bundle.ContextVersion {
			outputAlreadyMatches = true
		}
	}

	if !outputAlreadyMatches {
		if err := atomicWriteBytes(outputPath, encoded); err != nil {
			return nil, err
		}
	}

	res := &BundleExportResult{
		Bundle:               &bundle,
		OutputPath:           outputPath,
		Idempotent:           outputAlreadyMatches && (!enableArchive || matchedArchiveEntry != nil),
		RawBytes:             len(encoded),
		GzipBytes:            gzipBytes,
		WithinGzipBudget:     gzipBytes <= DefaultBundleMaxGzipBytes,
		EmittedBindingsCount: emittedBindingsCount,
		SkippedBindings:      skippedBindings,
	}

	if enableArchive {
		res.ArchiveDir = archiveDir
		res.ArchiveIndexPath = archiveIndexPath
		archiveFilename := sanitizeArchiveFilename(bundle.ContextVersion)
		archiveFilePath := filepath.Join(archiveDir, archiveFilename)
		res.ArchiveFilePath = archiveFilePath

		if matchedArchiveEntry == nil {
			if err := atomicWriteBytes(archiveFilePath, archiveEncoded); err != nil {
				return nil, err
			}
			if archiveIdx.Schema == "" {
				archiveIdx.Schema = SemanticArchiveIndexSchema
			}
			archiveIdx.AppID = bundle.AppID
			archiveIdx.LatestVersion = bundle.ContextVersion
			archiveIdx.LatestContentHash = bundle.ContentHash
			archiveIdx.Versions = append(archiveIdx.Versions, ArchiveVersionEntry{
				ContextVersion: bundle.ContextVersion,
				ContentHash:    bundle.ContentHash,
				DictVersion:    bundle.DictVersion,
				SchemaVersion:  bundle.SchemaVersion,
				File:           archiveFilename,
				BindingsCount:  len(bundle.Bindings),
				RawBytes:       len(archiveEncoded),
				GzipBytes:      archiveGzipBytes,
				ArchivedAt:     bundle.GeneratedAt,
			})
			idxBytes, mErr := json.MarshalIndent(&archiveIdx, "", "  ")
			if mErr != nil {
				return nil, fmt.Errorf("marshal archive index: %w", mErr)
			}
			idxBytes = append(idxBytes, '\n')
			if err := atomicWriteBytes(archiveIndexPath, idxBytes); err != nil {
				return nil, err
			}
		} else {
			// Ensure archive file on disk exists even if index already had the entry
			if _, statErr := os.Stat(archiveFilePath); errors.Is(statErr, os.ErrNotExist) {
				if err := atomicWriteBytes(archiveFilePath, archiveEncoded); err != nil {
					return nil, err
				}
			}
		}
	}

	return res, nil
}

// decodeBundleBytes accepts both the internal semantic bundle snapshot and the
// deployed `loopie-event-contract-v2` file, so historical version decoding keeps
// working even when only the v2 deployment file survived.
func decodeBundleBytes(raw []byte) (*SemanticBundle, bool) {
	var probe struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, false
	}
	if probe.Schema == EventContractV2Schema {
		var contract ContractV2
		if err := json.Unmarshal(raw, &contract); err != nil {
			return nil, false
		}
		b := BundleFromContractV2(&contract)
		if b == nil || strings.TrimSpace(b.ContextVersion) == "" {
			return nil, false
		}
		return b, true
	}
	var b SemanticBundle
	if err := json.Unmarshal(raw, &b); err != nil || strings.TrimSpace(b.ContextVersion) == "" {
		return nil, false
	}
	return &b, true
}

// LoadArchivedBundles loads all historical archived bundles for appID (plus the active bundle file if present).
func LoadArchivedBundles(wd, appID string) ([]*SemanticBundle, *SemanticArchiveIndex, error) {
	if strings.TrimSpace(wd) == "" {
		wd = "."
	}
	archiveDir := SemanticArchiveDir(wd, appID)
	indexPath := SemanticArchiveIndexPath(wd, appID)

	var bundles []*SemanticBundle
	seenVersions := make(map[string]bool)

	var idx *SemanticArchiveIndex
	if rawIdx, err := os.ReadFile(indexPath); err == nil {
		var parsed SemanticArchiveIndex
		if uErr := json.Unmarshal(rawIdx, &parsed); uErr == nil {
			idx = &parsed
			for _, entry := range parsed.Versions {
				fp := filepath.Join(archiveDir, entry.File)
				rawBundle, rErr := os.ReadFile(fp)
				if rErr != nil {
					continue
				}
				if b, ok := decodeBundleBytes(rawBundle); ok {
					if !seenVersions[b.ContextVersion] {
						seenVersions[b.ContextVersion] = true
						bundles = append(bundles, b)
					}
				}
			}
		}
	}

	// Also load active single-file bundle if not already included.
	activePath := DefaultBundlePath(wd, appID)
	if rawActive, err := os.ReadFile(activePath); err == nil {
		if b, ok := decodeBundleBytes(rawActive); ok {
			if !seenVersions[b.ContextVersion] {
				seenVersions[b.ContextVersion] = true
				bundles = append(bundles, b)
			}
		}
	}

	return bundles, idx, nil
}
