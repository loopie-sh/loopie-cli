package dashboard

import "time"

const ConfigVersion = 1

type Product struct {
	Summary   string `json:"summary"`
	Audience  string `json:"audience"`
	CoreValue string `json:"core_value"`
	Aha       string `json:"aha"`
	Carrier   string `json:"carrier"`
	Type      string `json:"type"`
}

type Config struct {
	Version         int               `json:"version"`
	AppID           string            `json:"app_id"`
	AppName         string            `json:"app_name"`
	Revision        int               `json:"revision"`
	UpdatedAt       time.Time         `json:"updated_at"`
	Timezone        string            `json:"timezone"`
	Identity        string            `json:"identity"`
	Product         Product           `json:"product"`
	Metrics         []Metric          `json:"metrics"`
	Instrumentation []Instrumentation `json:"instrumentation"`
}

type Metric struct {
	ID             string          `json:"id"`
	Title          string          `json:"title"`
	Kind           string          `json:"kind"`
	EventName      string          `json:"event_name,omitempty"`
	WindowDays     int             `json:"window_days,omitempty"`
	MinSample      int             `json:"min_sample"`
	Priority       bool            `json:"priority"`
	Why            string          `json:"why"`
	Definition     string          `json:"definition"`
	NextAction     string          `json:"next_action"`
	Caveat         string          `json:"caveat"`
	Interpretation *Interpretation `json:"interpretation,omitempty"`
}

// Rules are ordered from poor to excellent and partition the real number line.
type Interpretation struct {
	Direction   string `json:"direction"`
	Source      string `json:"source"`
	Provisional bool   `json:"provisional"`
	Rules       []Rule `json:"rules"`
}

type Rule struct {
	Rating       string   `json:"rating"`
	Label        string   `json:"label"`
	Min          *float64 `json:"min,omitempty"`
	Max          *float64 `json:"max,omitempty"`
	MinInclusive bool     `json:"min_inclusive"`
	MaxInclusive bool     `json:"max_inclusive"`
	Explanation  string   `json:"explanation"`
}

type Instrumentation struct {
	ID             string     `json:"id"`
	EventName      string     `json:"event_name"`
	Status         string     `json:"status"` // planned, installed, verified
	EffectiveFrom  *time.Time `json:"effective_from,omitempty"`
	Trigger        string     `json:"trigger"`
	SourceLocation string     `json:"source_location,omitempty"`
	Properties     []string   `json:"properties,omitempty"`
}

type InstrumentationChange struct {
	ID     string           `json:"id"`
	Kind   string           `json:"kind"`
	Before Instrumentation  `json:"before"`
	After  *Instrumentation `json:"after,omitempty"`
}

type Event struct {
	EventID     string         `json:"event_id"`
	EventType   string         `json:"event_type"`
	EventName   string         `json:"event_name"`
	AnonymousID string         `json:"anonymous_id"`
	UserID      string         `json:"user_id"`
	CreatedAt   time.Time      `json:"created_at"`
	Path        string         `json:"path"`
	Properties  map[string]any `json:"properties"`
}

// Coverage must describe the complete event export, including any pre-cohort history.
type Dataset struct {
	Events        []Event   `json:"events"`
	CoverageStart time.Time `json:"coverage_start"`
	CoverageEnd   time.Time `json:"coverage_end"`
	Complete      bool      `json:"complete"`
}

type MetricResult struct {
	ID          string          `json:"id"`
	Value       *float64        `json:"value"`
	Unit        string          `json:"unit"`
	Numerator   int             `json:"numerator"`
	Denominator int             `json:"denominator"`
	Status      string          `json:"status"`
	Rating      string          `json:"rating"`
	Label       string          `json:"label"`
	Explanation string          `json:"explanation"`
	Channels    []ChannelResult `json:"channels,omitempty"`
	PeriodStart time.Time       `json:"period_start,omitempty"`
	PeriodEnd   time.Time       `json:"period_end,omitempty"`
	PeriodDays  int             `json:"period_days,omitempty"`
	Comparison  *Comparison     `json:"comparison,omitempty"`
	Series      []TimelinePoint `json:"series,omitempty"`
}

type TimelinePoint struct {
	Date        string   `json:"date"`
	Value       *float64 `json:"value"`
	Status      string   `json:"status"`
	Numerator   int      `json:"numerator"`
	Denominator int      `json:"denominator"`
}

type Comparison struct {
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Value   *float64  `json:"value"`
	Status  string    `json:"status"`
	Delta   *float64  `json:"delta"`
	Percent *float64  `json:"percent"`
	Unit    string    `json:"unit"`
}

type ChannelResult struct {
	Channel     string  `json:"channel"`
	Numerator   int     `json:"numerator"`
	Denominator int     `json:"denominator"`
	Value       float64 `json:"value"`
}

type Capability struct {
	Event   string   `json:"event"`
	Fields  []string `json:"fields"`
	Meaning string   `json:"meaning"`
}

type CapabilityCatalog struct {
	Version        int          `json:"version"`
	ContractSource string       `json:"contract_source"`
	CustomAPI      string       `json:"custom_api"`
	Carrier        string       `json:"carrier"`
	DefaultEvents  []Capability `json:"default_events"`
	CustomEvents   bool         `json:"custom_events"`
	Identity       string       `json:"identity"`
	Limits         []string     `json:"limits"`
}

type WorkflowState string

const (
	WorkflowStateNeedsContext        WorkflowState = "needs_context"
	WorkflowStateNeedsMetricDesign   WorkflowState = "needs_metric_design"
	WorkflowStateNeedsInstrumentation WorkflowState = "needs_instrumentation"
	WorkflowStateNeedsVerification   WorkflowState = "needs_verification"
	WorkflowStateConfigured          WorkflowState = "configured"
	WorkflowStateBlocked             WorkflowState = "blocked"
)

type Workflow struct {
	Version          int           `json:"version"`
	AppID            string        `json:"app_id"`
	WorkflowRevision int           `json:"workflow_revision"`
	State            WorkflowState `json:"state"`
	NextAction       string        `json:"next_action"`
	EvidenceRefs     []string      `json:"evidence_refs,omitempty"`
	BlockReason      string        `json:"block_reason,omitempty"`
	UpdatedAt        time.Time     `json:"updated_at"`
}
