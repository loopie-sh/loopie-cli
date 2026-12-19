package agentproto

const (
	// SchemaVersion is the legacy business-semantic schema version.
	SchemaVersion = "2.0.0"
	// SchemaVersionV3 is the page-first static semantic schema (v3.2/v3.3 contract).
	SchemaVersionV3 = "3.3.0"
)

// ActionRole defines the role of an interactive control
type ActionRole string

const (
	ActionRoleActionTrigger ActionRole = "action_trigger"
)

// ConversionRole defines the candidate role of the control in user conversion
type ConversionRole string

const (
	ConversionRoleOECCandidate ConversionRole = "oec_candidate"
)

// ProductProfile describes high-level product identity inferred by external agent
type ProductProfile struct {
	AppType        string `json:"app_type"`
	TargetAudience string `json:"target_audience"`
	CoreValueProp  string `json:"core_value_prop"`
	AhaMoment      string `json:"aha_moment"`
}

// CoreTaskItem defines a primary user task or journey
type CoreTaskItem struct {
	TaskID      string   `json:"task_id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Steps       []string `json:"steps,omitempty"`
}

// ControlSemanticItem defines the semantic annotation for an interactive control
type ControlSemanticItem struct {
	EvidenceID       string `json:"evidence_id"`
	EvidenceHash     string `json:"evidence_hash"`
	ActionRole       string `json:"action_role"`               // navigation, input, action_trigger, config, reset
	BusinessBoundary string `json:"business_boundary"`         // trigger_only, runtime_required, verified_success, unknown
	ConversionRole   string `json:"conversion_role,omitempty"` // oec_candidate, secondary_conversion, non_conversion
	Notes            string `json:"notes,omitempty"`
}

// AgentSemanticInput is the contract payload submitted by external AI agent.
// v2 inputs populate ControlSemantics; v3 inputs populate Pages/Controls.
type AgentSemanticInput struct {
	SchemaVersion    string                `json:"schema_version"`
	AppID            string                `json:"app_id"`
	GeneratedBy      string                `json:"generated_by"`
	AgentSessionID   string                `json:"agent_session_id,omitempty"`
	ProductProfile   ProductProfile        `json:"product_profile"`
	CoreTasks        []CoreTaskItem        `json:"core_tasks"`
	ControlSemantics []ControlSemanticItem `json:"control_semantics"`

	Pages         []SemanticPage      `json:"pages,omitempty"`
	Controls      []SemanticControl   `json:"controls,omitempty"`
	ReadFiles     []SemanticReadFile  `json:"read_files,omitempty"`
	Exclusions    []SemanticExclusion `json:"exclusions,omitempty"`
	KindOverrides map[string]string   `json:"kind_overrides,omitempty"`
}

// ValidationError records a specific validation error in the agent input
type ValidationError struct {
	Field      string `json:"field,omitempty"`
	EvidenceID string `json:"evidence_id,omitempty"`
	Message    string `json:"message"`
	Code       string `json:"code"`
}
