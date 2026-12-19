package semanticv4

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/loopie/cli/pkg/evidence"
)

const (
	// InventorySchemaVersion matches the R4 v4.8 static inventory schema.
	InventorySchemaVersion = 4
	// InventoryRulesVersion matches the R4 v4.8 ruleset version.
	InventoryRulesVersion = "4.8"
	// PrefilterRulesVersion identifies the T32 F-E★ prefilter ruleset.
	PrefilterRulesVersion = "t32-v1"
	// DefaultEvidenceChars is the default bounded character budget per evidence window.
	DefaultEvidenceChars = 400
	// DefaultMaxASTFileBytes is the single-file AST parse limit (2 MiB).
	DefaultMaxASTFileBytes = 2 * 1024 * 1024
	// DefaultMaxASTTotalBytes is the whole-tree AST parse budget (96 MiB).
	DefaultMaxASTTotalBytes = 96 * 1024 * 1024
	// GeneratedLineCharsThreshold flags minified/generated single-line files.
	GeneratedLineCharsThreshold = 4000
	// MaxSymbolResolveDepth prevents unbounded barrel re-export recursion.
	MaxSymbolResolveDepth = 12
)

// FrameworkKind enumerates detected frontend frameworks in priority order.
type FrameworkKind string

const (
	FrameworkNextAppRouter   FrameworkKind = "nextjs-app-router"
	FrameworkNextPagesRouter FrameworkKind = "nextjs-pages-router"
	FrameworkNuxt            FrameworkKind = "nuxt"
	FrameworkVue             FrameworkKind = "vue"
	FrameworkSvelteKit       FrameworkKind = "sveltekit"
	FrameworkSvelte          FrameworkKind = "svelte"
	FrameworkAstro           FrameworkKind = "astro"
	FrameworkViteReact       FrameworkKind = "vite-react"
	FrameworkAngular         FrameworkKind = "angular"
	FrameworkPlainHTML       FrameworkKind = "plain-html"
	FrameworkHashRouter      FrameworkKind = "hash-router"
	FrameworkUnknown         FrameworkKind = "unknown"
)

// SourceFile represents a participating source file in the scanned workspace.
type SourceFile struct {
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	Bytes    int    `json:"bytes,omitempty"`
	Language string `json:"language,omitempty"`
}

// RouteCandidate represents a discovered page or route entry.
// Hash routes (e.g. "/#/settings") are preserved verbatim and never truncated at '#'.
type RouteCandidate struct {
	Path        string        `json:"path"`
	EntryFile   string        `json:"entry_file"`
	Framework   FrameworkKind `json:"framework,omitempty"`
	RouterType  string        `json:"router_type,omitempty"`
	IsHashRoute bool          `json:"is_hash_route,omitempty"`
	Confidence  string        `json:"confidence,omitempty"`
	LineRange   [2]int        `json:"line_range,omitempty"`
}

// ToRouteEvidence maps a RouteCandidate into the frozen Stage 1 evidence.RouteEvidence contract.
func (r RouteCandidate) ToRouteEvidence(contentHash string) evidence.RouteEvidence {
	idPayload := r.Path + "\x00" + r.EntryFile + "\x00" + r.RouterType
	sum := sha256.Sum256([]byte(idPayload))
	evID := "route:" + hex.EncodeToString(sum[:8])
	lr := r.LineRange
	if lr[0] == 0 {
		lr = [2]int{1, 1}
	}
	routeName := strings.TrimPrefix(r.Path, "/")
	if routeName == "" {
		routeName = "root"
	}
	return evidence.RouteEvidence{
		EvidenceID:  evID,
		RoutePath:   r.Path,
		RouteName:   routeName,
		RouterType:  r.RouterType,
		FilePath:    r.EntryFile,
		LineRange:   lr,
		ContentHash: contentHash,
	}
}

// ConditionHint records a conditional rendering expression and its bounded source snippet.
type ConditionHint struct {
	Path              string `json:"path"`
	SHA256            string `json:"sha256"`
	Expression        string `json:"expression"`
	Offset            int    `json:"offset"`
	StartLine         int    `json:"start_line"`
	EndLine           int    `json:"end_line"`
	Snippet           string `json:"snippet"`
	SnippetTruncated  bool   `json:"snippet_truncated,omitempty"`
	SnippetSpan       []int  `json:"snippet_span,omitempty"`
	StartOffset       int    `json:"start_offset,omitempty"`
	EndOffset         int    `json:"end_offset,omitempty"`
	SnippetOverBudget bool   `json:"snippet_over_budget,omitempty"`
	SnippetChars      int    `json:"snippet_chars,omitempty"`
}

// DraftControl represents an extracted static interactive control draft row,
// aligning with the R4 draft row fields and convertible to Stage 1 evidence types.
type DraftControl struct {
	File            string            `json:"file"`
	Line            int               `json:"line"`
	EndLine         int               `json:"end_line"`
	Column          int               `json:"column,omitempty"`
	Tag             string            `json:"tag"`
	Kind            string            `json:"kind"`
	Name            string            `json:"name,omitempty"`
	NameSource      string            `json:"name_source,omitempty"`
	Anchor          string            `json:"anchor"`
	HasEvent        bool              `json:"has_event"`
	NeedsAIConfirm  bool              `json:"needs_ai_confirm"`
	SourceOffset    int               `json:"source_offset"`
	SourceEnd       int               `json:"source_end"`
	KindNeedsReview bool              `json:"kind_needs_review,omitempty"`
	DisplayHint     string            `json:"display_hint,omitempty"`
	DisabledFact    bool              `json:"disabled_fact,omitempty"`
	StructureRole   string            `json:"structure_role,omitempty"`
	SlotOf          string            `json:"slot_of,omitempty"`
	FactSource      string            `json:"fact_source,omitempty"`
	Attributes      map[string]string `json:"attributes,omitempty"`
	Spreads         []string          `json:"spreads,omitempty"`
	ConditionHints  []ConditionHint   `json:"condition_hints,omitempty"`

	// Internal node offsets used during drafting; omitted from final JSON output.
	NodeStart   int `json:"-"`
	NodeEnd     int `json:"-"`
	NodeOpenEnd int `json:"-"`
}

// ToSourceLocation maps a DraftControl to the frozen Stage 1 evidence.SourceLocation.
func (c DraftControl) ToSourceLocation() evidence.SourceLocation {
	return evidence.SourceLocation{
		FilePath: c.File,
		Line:     c.Line,
		Column:   c.Column,
		EndLine:  c.EndLine,
	}
}

// DroppedFile records a file excluded by the F-E★ prefilter for conservation ledger audit.
type DroppedFile struct {
	Path  string         `json:"path"`
	Rule  string         `json:"rule"`
	Stats map[string]any `json:"stats,omitempty"`
}

// SignalCandidate represents one raw static signal hit discovered during inventory scanning.
type SignalCandidate struct {
	CandidateID       string `json:"candidate_id"`
	Path              string `json:"path"`
	SHA256            string `json:"sha256"`
	Line              int    `json:"line"`
	Offset            int    `json:"offset"`
	Kind              string `json:"kind"`
	Match             string `json:"match"`
	Context           string `json:"context"`
	ContextTruncated  bool   `json:"context_truncated,omitempty"`
	ContextSpan       []int  `json:"context_span,omitempty"`
	LineChars         int    `json:"line_chars,omitempty"`
	ContextOverBudget bool   `json:"context_over_budget,omitempty"`
	ContextChars      int    `json:"context_chars,omitempty"`
	InteractiveRender *bool  `json:"interactive_render,omitempty"`
}

// InventoryResult is the output of source tree inventory scanning.
type InventoryResult struct {
	SchemaVersion      int               `json:"schema_version"`
	RulesVersion       string            `json:"rules_version"`
	Root               string            `json:"root"`
	Excludes           []string          `json:"excludes"`
	EvidenceChars      int               `json:"evidence_chars"`
	SourceTreeHash     string            `json:"source_tree_hash"`
	Framework          FrameworkKind     `json:"framework"`
	Frameworks         []FrameworkKind   `json:"frameworks,omitempty"`
	H6Grade            string            `json:"h6_grade"`
	Files              []SourceFile      `json:"files"`
	Candidates         []SignalCandidate `json:"candidates"`
	ConditionHints     []ConditionHint   `json:"condition_hints"`
	Dropped            []DroppedFile     `json:"dropped"`
	Routes             []RouteCandidate  `json:"routes"`
	ParticipatingCount int               `json:"participating_count"`
	DroppedCount       int               `json:"dropped_count"`
	CandidateFileCount int               `json:"candidate_file_count"`
}

// ToVersionContentLock constructs the frozen Stage 1 evidence.VersionContentLock
// bound to this inventory's deterministic source_tree_hash.
func (r *InventoryResult) ToVersionContentLock() evidence.VersionContentLock {
	hash := ""
	if r != nil {
		hash = r.SourceTreeHash
	}
	return evidence.NewVersionContentLock(evidence.SchemaVersionV3, hash)
}

// InitialConservationLedger constructs an initial Stage 1 evidence.ConservationLedger
// reflecting participating files and zero silent skips.
func (r *InventoryResult) InitialConservationLedger() evidence.ConservationLedger {
	if r == nil {
		return evidence.ConservationLedger{}
	}
	return evidence.ConservationLedger{
		Participating: r.ParticipatingCount,
		Expected:      r.ParticipatingCount,
		Processed:     r.ParticipatingCount,
		SilentSkipped: 0,
	}
}

// ImportBinding represents one imported symbol or side-effect import in a module.
type ImportBinding struct {
	Local    string `json:"local"`
	Imported string `json:"imported"`
	Module   string `json:"module"`
	Kind     string `json:"kind"` // "default", "named", "namespace", "side_effect", "require", "dynamic"
	Line     int    `json:"line"`
	IsType   bool   `json:"is_type,omitempty"`
}

// ExportBinding represents one local export in a module.
type ExportBinding struct {
	Local    string `json:"local"`
	Exported string `json:"exported"`
	Kind     string `json:"kind"` // "default", "named", "declaration"
	Line     int    `json:"line"`
}

// ReexportName maps one re-exported symbol name.
type ReexportName struct {
	Imported string `json:"imported"`
	Exported string `json:"exported"`
}

// ReexportBinding represents `export * from '...'` or `export { a as b } from '...'`.
type ReexportBinding struct {
	Module string         `json:"module"`
	Star   bool           `json:"star"`
	Names  []ReexportName `json:"names,omitempty"`
	Line   int            `json:"line"`
}

// SymbolDefinition represents a component, function, class, or event handler definition.
type SymbolDefinition struct {
	Name        string   `json:"name"`
	Kind        string   `json:"kind"` // "function", "arrow", "class", "const", "vue_component"
	Exported    bool     `json:"exported,omitempty"`
	Line        int      `json:"line"`
	EndLine     int      `json:"end_line,omitempty"`
	Start       int      `json:"start"`
	End         int      `json:"end,omitempty"`
	Params      []string `json:"params,omitempty"`
	IsComponent bool     `json:"is_component,omitempty"`
	IsHandler   bool     `json:"is_handler,omitempty"`
}

// ASTFileIndex holds lightweight deterministic structural facts extracted from one source file.
type ASTFileIndex struct {
	Path         string             `json:"path"`
	Language     string             `json:"language"`
	Bytes        int                `json:"bytes"`
	Parsed       bool               `json:"parsed"`
	TooLarge     bool               `json:"too_large,omitempty"`
	Generated    bool               `json:"generated,omitempty"`
	MaxLineChars int                `json:"max_line_chars,omitempty"`
	Error        string             `json:"error,omitempty"`
	Imports      []ImportBinding    `json:"imports,omitempty"`
	Exports      []ExportBinding    `json:"exports,omitempty"`
	Reexports    []ReexportBinding  `json:"reexports,omitempty"`
	Definitions  []SymbolDefinition `json:"definitions,omitempty"`
	Handlers     []SymbolDefinition `json:"handlers,omitempty"`
}

// I18nResolution holds the result of resolving an i18n translation call or expression.
// Source is one of "i18n_inline", "i18n_dict", "i18n_key", "literal", or "".
type I18nResolution struct {
	Text   string `json:"text,omitempty"`
	Source string `json:"source,omitempty"`
	Key    string `json:"key,omitempty"`
}

// ScanOptions configures source inventory scanning.
type ScanOptions struct {
	Excludes      []string
	EvidenceChars int
	// Prefilter overrides T32_PREFILTER env when non-nil; nil defaults to env (enabled unless "0").
	Prefilter     *bool
	IncludeHTML   bool
	IncludeSvelte bool
}
