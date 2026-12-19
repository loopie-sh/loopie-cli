package evidence

import "time"

const (
	// SchemaVersion is the current version of EvidenceIndex schema
	SchemaVersion = "2.0.0"
)

// GapType defines categories of detected fact gaps
type GapType string

const (
	GapTypeCanvasWorkspace  GapType = "canvas_workspace"  // Canvas/WebGL drawing/workspace without static DOM controls
	GapTypeIconWithoutLabel GapType = "icon_without_label" // Pure icon button lacking readable text / aria-label
)

// EvidenceIndex is the comprehensive structured evidence index (Single Source of Truth)
type EvidenceIndex struct {
	SchemaVersion   string                `json:"schema_version"`
	AppID           string                `json:"app_id"`
	AppName         string                `json:"app_name"`
	GeneratedAt     string                `json:"generated_at"`
	SourceCommit    string                `json:"source_commit,omitempty"`
	Summary         EvidenceSummary       `json:"summary"`
	ProjectIdentity ProjectIdentity       `json:"project_identity"`
	Routes          []RouteEvidence       `json:"routes"`
	Components      []ComponentEvidence   `json:"components,omitempty"`
	Controls        []ControlEvidence     `json:"controls"`
	AuthorClaims    []AuthorClaimEvidence `json:"author_claims,omitempty"`
	Gaps            []FactGapEvidence     `json:"gaps,omitempty"`
}

// EvidenceSummary summarizes counts of evidence entities
type EvidenceSummary struct {
	TotalPages      int `json:"total_pages"`
	TotalComponents int `json:"total_components"`
	TotalControls   int `json:"total_controls"`
	TotalGaps       int `json:"total_gaps"`
}

// ProjectIdentity holds evidence regarding the overall application identity
type ProjectIdentity struct {
	EvidenceID      string                 `json:"evidence_id"`
	ContentHash     string                 `json:"content_hash"`
	GitCommit       string                 `json:"git_commit,omitempty"`
	GitRemote       string                 `json:"git_remote,omitempty"`
	GitBranch       string                 `json:"git_branch,omitempty"`
	Framework       string                 `json:"framework"`
	PackageManager  string                 `json:"package_manager,omitempty"`
	EntryFiles      []string               `json:"entry_files,omitempty"`
	Dependencies    map[string]string      `json:"dependencies,omitempty"`
	HostEnvironment map[string]interface{} `json:"host_environment,omitempty"`
}

// RouteEvidence represents a discovered page or route
type RouteEvidence struct {
	EvidenceID   string   `json:"evidence_id"`
	RoutePath    string   `json:"route_path"`
	RouteName    string   `json:"route_name"`
	RouterType   string   `json:"router_type"`
	FilePath     string   `json:"file_path"`
	LineRange    [2]int   `json:"line_range"`
	ContentHash  string   `json:"content_hash"`
	ComponentIDs []string `json:"component_ids,omitempty"`
	ControlIDs   []string `json:"control_ids,omitempty"`
	FactGapIDs   []string `json:"fact_gap_ids,omitempty"`
}

// ComponentEvidence represents an extracted React/Vue/Blade/HTML component
type ComponentEvidence struct {
	EvidenceID    string `json:"evidence_id"`
	Name          string `json:"name"`
	FilePath      string `json:"file_path"`
	RoutePath     string `json:"route_path,omitempty"`
	ParentCompID  string `json:"parent_comp_id,omitempty"`
	ComponentType string `json:"component_type"` // "page", "layout", "module", "subcomponent"
	LineRange     [2]int `json:"line_range"`
	ContentHash   string `json:"content_hash"`
}

// ControlEvidence represents an interactive element (button, link, input, custom action)
type ControlEvidence struct {
	EvidenceID     string            `json:"evidence_id"`
	RoutePath      string            `json:"route_path"`
	ComponentID    string            `json:"component_id,omitempty"`
	Tag            string            `json:"tag"`
	RawSnippet     string            `json:"raw_snippet,omitempty"`
	SourceLoc      string            `json:"source_loc"`
	LineRange      [2]int            `json:"line_range"`
	StaticText     string            `json:"static_text,omitempty"`
	StaticAttrs    map[string]string `json:"static_attrs,omitempty"`
	Handlers       []HandlerEvidence `json:"handlers,omitempty"`
	LegacyRoleHint string            `json:"legacy_role_hint,omitempty"`
	Status         string            `json:"status"` // "verified_positive", "gap_present"
	ContentHash    string            `json:"content_hash"`
}

// HandlerEvidence represents an event handler attached to a control
type HandlerEvidence struct {
	Event       string `json:"event"`        // e.g. "click", "change", "submit"
	HandlerExpr string `json:"handler_expr"` // e.g. "handleCheckout", "addToCart"
	BodySnippet string `json:"body_snippet,omitempty"`
	NavTarget   string `json:"nav_target,omitempty"`
	ApiEndpoint string `json:"api_endpoint,omitempty"`
}

// AuthorClaimEvidence represents documentation features declared by authors (README, API docs)
type AuthorClaimEvidence struct {
	EvidenceID  string   `json:"evidence_id"`
	Source      string   `json:"source"` // "readme_features", "readme_api", "package_keywords"
	SourceLoc   string   `json:"source_loc"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Category    string   `json:"category,omitempty"`
	Keywords    []string `json:"keywords,omitempty"`
	ContentHash string   `json:"content_hash"`
}

// FactGapEvidence declares a factual gap where static scanning cannot infer behavior
type FactGapEvidence struct {
	GapID             string           `json:"gap_id"`
	EvidenceID        string           `json:"evidence_id"`
	GapType           GapType          `json:"gap_type"`
	RoutePath         string           `json:"route_path"`
	SourceLoc         string           `json:"source_loc"`
	EnclosingTag      string           `json:"enclosing_tag,omitempty"`
	ObjectFingerprint string           `json:"object_fingerprint"`
	Reason            string           `json:"reason"`
	DetectedHints     []string         `json:"detected_hints,omitempty"`
	Status            string           `json:"status"` // "unresolved", "resolved_by_override"
	OverrideBinding   *OverrideBinding `json:"override_binding,omitempty"`
	ContentHash       string           `json:"content_hash"`
}

// OverrideBinding contains metadata when a FactGap is resolved via .loopie/overrides.json
type OverrideBinding struct {
	OverrideID     string    `json:"override_id"`
	Source         string    `json:"source"` // "user_manual_override", "agent_applied"
	BoundAt        time.Time `json:"bound_at"`
	Fingerprint    string    `json:"fingerprint"`
	ResolvedRole   string    `json:"resolved_role,omitempty"`
	ResolvedLabel  string    `json:"resolved_label,omitempty"`
	ResolvedAction string    `json:"resolved_action,omitempty"`
}

// OverrideConfig represents the structure of .loopie/overrides.json
type OverrideConfig struct {
	Schema    string         `json:"$schema,omitempty"`
	Version   string         `json:"version"`
	AppID     string         `json:"app_id,omitempty"`
	Overrides []OverrideItem `json:"overrides"`
}

// OverrideItem represents an individual override specification
type OverrideItem struct {
	TargetGapID        string                   `json:"target_gap_id"`
	TargetFingerprint  string                   `json:"target_fingerprint,omitempty"`
	ResolvedSemantics  OverrideResolvedSemantics `json:"resolved_semantics"`
}

// OverrideResolvedSemantics specifies semantic definitions supplied by human/agent
type OverrideResolvedSemantics struct {
	Role            string                   `json:"role,omitempty"`
	Label           string                   `json:"label,omitempty"`
	ConversionRole  string                   `json:"conversion_role,omitempty"`
	Action          string                   `json:"action,omitempty"`
	CustomActions   []map[string]interface{} `json:"custom_actions,omitempty"`
}

// EvidenceDetail is returned when querying a single evidence ID
type EvidenceDetail struct {
	OK                 bool              `json:"ok"`
	EvidenceID         string            `json:"evidence_id"`
	Type               string            `json:"type"`
	ContentHash        string            `json:"content_hash"`
	SourceFile         string            `json:"source_file,omitempty"`
	LineRange          [2]int            `json:"line_range"`
	ContextCode        string            `json:"context_code,omitempty"`
	Item               interface{}       `json:"item"`
	AssociatedHandlers []HandlerEvidence `json:"associated_handlers,omitempty"`
	FactGaps           []FactGapEvidence `json:"fact_gaps,omitempty"`
}

// PaginatedRouteResult is returned when querying controls for a route with pagination
type PaginatedRouteResult struct {
	OK         bool                `json:"ok"`
	RoutePath  string              `json:"route_path"`
	Pagination RoutePagination     `json:"pagination"`
	Items      []ControlEvidence   `json:"items"`
	Components []ComponentEvidence `json:"components,omitempty"`
	Gaps       []FactGapEvidence   `json:"gaps,omitempty"`
}

// RoutePagination holds pagination metadata
type RoutePagination struct {
	Page       int  `json:"page"`
	Limit      int  `json:"limit"`
	TotalItems int  `json:"total_items"`
	TotalPages int  `json:"total_pages"`
	HasMore    bool `json:"has_more"`
	NextPage   int  `json:"next_page,omitempty"`
}

// FileSliceResult is returned when reading a line-sliced range of source code
type FileSliceResult struct {
	OK          bool   `json:"ok"`
	FilePath    string `json:"file_path"`
	StartLine   int    `json:"start_line"`
	EndLine     int    `json:"end_line"`
	TotalLines  int    `json:"total_lines"`
	Content     string `json:"content"`
	ContentHash string `json:"content_hash"`
}
