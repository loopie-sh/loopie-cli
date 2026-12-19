package query

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/loopie/cli/pkg/exitcode"
)

// TimeGrain defines the time aggregation granularity.
type TimeGrain string

const (
	GrainNone  TimeGrain = "none"
	Grain1Min  TimeGrain = "1m"
	Grain5Min  TimeGrain = "5m"
	Grain15Min TimeGrain = "15m"
	Grain1Hour TimeGrain = "1h"
	Grain1Day  TimeGrain = "1d"
	Grain1Week TimeGrain = "1w"
	Grain1Mon  TimeGrain = "1M"
)

// ParseGrain strictly parses a time grain string: empty defaults to 1d; unknown values return INVALID_ARGS (exit code 2).
func ParseGrain(raw string) (TimeGrain, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Grain1Day, nil
	}
	if trimmed == "1M" {
		return Grain1Mon, nil
	}
	switch strings.ToLower(trimmed) {
	case "none", "no", "total", "summary":
		return GrainNone, nil
	case "minute", "1m", "1min":
		return Grain1Min, nil
	case "5m", "5min":
		return Grain5Min, nil
	case "15m", "15min":
		return Grain15Min, nil
	case "hour", "1h", "1hour":
		return Grain1Hour, nil
	case "day", "1d", "1day", "daily":
		return Grain1Day, nil
	case "week", "1w", "1week", "weekly":
		return Grain1Week, nil
	case "month", "1m_month", "1mon", "monthly":
		return Grain1Mon, nil
	default:
		return "", exitcode.NewInvalidArgs(fmt.Sprintf(
			"Invalid time grain %q. Supported grains: 1m, 5m, 15m, 1h (hour), 1d (day), 1w (week), 1M (month), none.",
			raw,
		))
	}
}

// Duration returns the approximate duration of a time grain.
func (g TimeGrain) Duration() time.Duration {
	switch g {
	case Grain1Min:
		return time.Minute
	case Grain5Min:
		return 5 * time.Minute
	case Grain15Min:
		return 15 * time.Minute
	case Grain1Hour:
		return time.Hour
	case Grain1Day:
		return 24 * time.Hour
	case Grain1Week:
		return 7 * 24 * time.Hour
	case Grain1Mon:
		return 30 * 24 * time.Hour
	default:
		return 24 * time.Hour
	}
}

// FilterOperator defines a structured query filter operator.
type FilterOperator string

const (
	OpEquals          FilterOperator = "eq"
	OpNotEquals       FilterOperator = "neq"
	OpGreaterThan     FilterOperator = "gt"
	OpGreaterThanOrEq FilterOperator = "gte"
	OpLessThan        FilterOperator = "lt"
	OpLessThanOrEq    FilterOperator = "lte"
	OpIn              FilterOperator = "in"
	OpNotIn           FilterOperator = "not_in"
	OpContains        FilterOperator = "contains"
	OpIsNull          FilterOperator = "is_null"
	OpIsNotNull       FilterOperator = "is_not_null"
)

// FilterRule represents a structured query filter condition.
type FilterRule struct {
	Field    string         `json:"field"`
	Operator FilterOperator `json:"operator"`
	Value    interface{}    `json:"value"`
}

// Semantic event fields shared by the CLI query contract and the event contract.
// The API remains extensible, but callers should use these names for cross-layer joins.
const (
	DimensionEventID         = "event_id"
	DimensionSemanticEventID = "semantic_event_id"
	DimensionEventType       = "event_type"
	DimensionBindingSource   = "binding_source"
	DimensionContextVersion  = "context_version"
	DimensionPolicyStatus    = "policy_status"
	DimensionAuthState       = "auth_state"
	MeasureControlActions    = "control_actions"
	MeasureSuccessEvents     = "success_events"
	MeasureConversionRate    = "conversion_rate"
)

// parseNumericFilterValue parses strict decimal numbers while preserving multi-digit leading-zero codes (e.g. "00123") and rejecting NaN/Inf.
func parseNumericFilterValue(valStr string) (float64, bool) {
	if valStr == "" {
		return 0, false
	}
	unsigned := valStr
	if unsigned[0] == '+' || unsigned[0] == '-' {
		unsigned = unsigned[1:]
	}
	if unsigned == "" {
		return 0, false
	}
	// Keep multi-digit leading-zero strings like "00123" or "01" as strings, while allowing "0", "0.5", "-0.5".
	if len(unsigned) > 1 && unsigned[0] == '0' && unsigned[1] >= '0' && unsigned[1] <= '9' {
		return 0, false
	}
	// Reject underscores, hex floats, and other non-standard numeric forms.
	if strings.ContainsAny(valStr, "_xXpP") {
		return 0, false
	}
	num, err := strconv.ParseFloat(valStr, 64)
	if err != nil || math.IsNaN(num) || math.IsInf(num, 0) {
		return 0, false
	}
	return num, true
}

// ParseFilterRule parses a CLI filter expression supporting =, !=, >=, <=, >, <, in, not in, and ~.
func ParseFilterRule(raw string) (*FilterRule, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("empty filter rule")
	}

	ops := []struct {
		symbol string
		op     FilterOperator
	}{
		{">=", OpGreaterThanOrEq},
		{"<=", OpLessThanOrEq},
		{"!=", OpNotEquals},
		{" not in ", OpNotIn},
		{" in ", OpIn},
		{"=", OpEquals},
		{">", OpGreaterThan},
		{"<", OpLessThan},
		{"~", OpContains},
	}

	for _, o := range ops {
		idx := strings.Index(raw, o.symbol)
		if idx > 0 {
			field := strings.TrimSpace(raw[:idx])
			valStr := strings.TrimSpace(raw[idx+len(o.symbol):])
			var parsedVal interface{} = valStr

			if o.op == OpIn || o.op == OpNotIn {
				parts := strings.Split(valStr, ",")
				var list []string
				for _, p := range parts {
					if item := strings.TrimSpace(p); item != "" {
						list = append(list, item)
					}
				}
				parsedVal = list
			} else if num, ok := parseNumericFilterValue(valStr); ok {
				parsedVal = num
			} else if b, err := strconv.ParseBool(valStr); err == nil {
				parsedVal = b
			}

			return &FilterRule{
				Field:    field,
				Operator: o.op,
				Value:    parsedVal,
			}, nil
		}
	}

	return nil, fmt.Errorf("invalid filter expression '%s', must contain operators (=, !=, >, <, >=, <=, in)", raw)
}

// DateRange represents a resolved query time window.
type DateRange struct {
	Raw        string    `json:"raw"` // e.g. "24h", "7d", "30d", "2026-08-01..2026-08-31"
	StartTime  time.Time `json:"start_time"`
	EndTime    time.Time `json:"end_time"`
	IsRelative bool      `json:"is_relative"`
	Timezone   string    `json:"timezone"`
}

// ParseDateRange parses a relative or absolute date range string.
func ParseDateRange(raw string, loc *time.Location) (*DateRange, error) {
	if loc == nil {
		loc = time.Local
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "7d"
	}

	now := time.Now().In(loc)

	// 1. Absolute date range: "2026-08-01..2026-08-31" or "2026-08-01,2026-08-31"
	sep := ""
	if strings.Contains(raw, "..") {
		sep = ".."
	} else if strings.Contains(raw, ",") {
		sep = ","
	}

	if sep != "" {
		parts := strings.SplitN(raw, sep, 2)
		startStr := strings.TrimSpace(parts[0])
		endStr := strings.TrimSpace(parts[1])

		layouts := []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02"}
		var startT, endT time.Time
		var err error

		for _, l := range layouts {
			startT, err = time.ParseInLocation(l, startStr, loc)
			if err == nil {
				break
			}
		}
		if err != nil {
			return nil, fmt.Errorf("invalid start date format '%s', expected YYYY-MM-DD", startStr)
		}

		for _, l := range layouts {
			endT, err = time.ParseInLocation(l, endStr, loc)
			if err == nil {
				break
			}
		}
		if err != nil {
			return nil, fmt.Errorf("invalid end date format '%s', expected YYYY-MM-DD", endStr)
		}

		// When only a date is provided, extend end time to 23:59:59 of that day.
		if len(endStr) == 10 {
			endT = endT.Add(24*time.Hour - time.Second)
		}
		if !startT.Before(endT) && !startT.Equal(endT) {
			return nil, fmt.Errorf("start date '%s' must not be after end date '%s'", startStr, endStr)
		}

		return &DateRange{
			Raw:        raw,
			StartTime:  startT,
			EndTime:    endT,
			IsRelative: false,
			Timezone:   loc.String(),
		}, nil
	}

	// 1b. Single explicit date: "2026-03-08"
	if len(raw) == 10 && raw[4] == '-' && raw[7] == '-' {
		if dayT, err := time.ParseInLocation("2006-01-02", raw, loc); err == nil {
			return &DateRange{
				Raw:        raw + ".." + raw,
				StartTime:  dayT,
				EndTime:    dayT.Add(24*time.Hour - time.Second),
				IsRelative: false,
				Timezone:   loc.String(),
			}, nil
		}
	}

	// 2. Relative date range: "today", "yesterday", "24h", "7d", "30d", "90d"
	lower := strings.ToLower(raw)
	var startT time.Time
	endT := now

	dayStart := func(days int) time.Time {
		if days <= 1 {
			return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		}
		d := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		return d.AddDate(0, 0, -(days - 1))
	}

	switch lower {
	case "today":
		startT = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	case "yesterday":
		y := now.AddDate(0, 0, -1)
		startT = time.Date(y.Year(), y.Month(), y.Day(), 0, 0, 0, 0, loc)
		endT = time.Date(y.Year(), y.Month(), y.Day(), 23, 59, 59, 0, loc)
	case "24h":
		startT = now.Add(-24 * time.Hour)
	case "7d":
		startT = dayStart(7)
	case "14d":
		startT = dayStart(14)
	case "30d":
		startT = dayStart(30)
	case "90d":
		startT = dayStart(90)
	case "all", "all_time", "everything":
		startT = time.Date(2020, 1, 1, 0, 0, 0, 0, loc)
	default:
		// Try parsing integer + suffix, e.g. 12h, 48h, 60d.
		if strings.HasSuffix(lower, "h") {
			hours, err := strconv.Atoi(strings.TrimSuffix(lower, "h"))
			if err != nil || hours <= 0 {
				return nil, fmt.Errorf("unrecognized time range '%s'", raw)
			}
			startT = now.Add(-time.Duration(hours) * time.Hour)
		} else if strings.HasSuffix(lower, "d") {
			days, err := strconv.Atoi(strings.TrimSuffix(lower, "d"))
			if err != nil || days <= 0 {
				return nil, fmt.Errorf("unrecognized time range '%s'", raw)
			}
			startT = dayStart(days)
		} else {
			return nil, fmt.Errorf("unrecognized time range '%s', supported: 24h, 7d, 30d, or YYYY-MM-DD..YYYY-MM-DD", raw)
		}
	}

	return &DateRange{
		Raw:        raw,
		StartTime:  startT,
		EndTime:    endT,
		IsRelative: true,
		Timezone:   loc.String(),
	}, nil
}

func parseExplicitBound(raw string, loc *time.Location, isEnd bool) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, fmt.Errorf("empty date bound")
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	layouts := []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02"}
	for _, l := range layouts {
		if t, err := time.ParseInLocation(l, raw, loc); err == nil {
			if isEnd && l == "2006-01-02" {
				t = t.Add(24*time.Hour - time.Second)
			}
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid date/time format '%s', expected YYYY-MM-DD or RFC3339", raw)
}

// ParseDateRangeBounds resolves explicit --from/--to flags when provided, otherwise falls back to ParseDateRange.
func ParseDateRangeBounds(rangeStr, fromStr, toStr string, loc *time.Location) (*DateRange, error) {
	if loc == nil {
		loc = time.Local
	}
	fromStr = strings.TrimSpace(fromStr)
	toStr = strings.TrimSpace(toStr)
	if fromStr == "" && toStr == "" {
		return ParseDateRange(rangeStr, loc)
	}
	if fromStr == "" {
		return nil, fmt.Errorf("--from is required when --to is specified")
	}
	startT, err := parseExplicitBound(fromStr, loc, false)
	if err != nil {
		return nil, fmt.Errorf("invalid --from: %w", err)
	}
	var endT time.Time
	if toStr == "" {
		endT = time.Now().In(loc)
		toStr = endT.Format("2006-01-02")
	} else {
		endT, err = parseExplicitBound(toStr, loc, true)
		if err != nil {
			return nil, fmt.Errorf("invalid --to: %w", err)
		}
	}
	if !startT.Before(endT) {
		return nil, fmt.Errorf("--from (%s) must be earlier than --to (%s)", fromStr, toStr)
	}
	return &DateRange{
		Raw:        fromStr + ".." + toStr,
		StartTime:  startT,
		EndTime:    endT,
		IsRelative: false,
		Timezone:   loc.String(),
	}, nil
}

// EffectiveUTCWindow returns UTC [start, end] for backend requests, clamping an in-progress end bound to now.
func (d *DateRange) EffectiveUTCWindow(now time.Time) (time.Time, time.Time) {
	if d == nil {
		return time.Time{}, time.Time{}
	}
	startUTC := d.StartTime.UTC()
	endUTC := d.EndTime.UTC()
	nowUTC := now.UTC()
	if !startUTC.IsZero() && !endUTC.IsZero() && startUTC.Before(nowUTC) && endUTC.After(nowUTC) {
		endUTC = nowUTC
	}
	return startUTC, endUTC
}

// QueryDefinition is the strongly typed multi-dimensional query contract.
type QueryDefinition struct {
	AppID      string       `json:"app_id"`
	Env        string       `json:"env"`
	Measures   []string     `json:"measures"`             // Metric measures, e.g. pv, uv, avg_duration
	Dimensions []string     `json:"dimensions,omitempty"` // Grouping dimensions, e.g. path, browser, os
	TimeGrain  TimeGrain    `json:"time_grain"`           // Time aggregation grain
	DateRange  *DateRange   `json:"date_range"`           // Resolved date range
	Filters    []FilterRule `json:"filters,omitempty"`    // Structured filter rules
	Timezone   string       `json:"timezone"`             // Timezone, e.g. Asia/Shanghai, UTC
	Limit      int          `json:"limit,omitempty"`      // Max rows to return
	ChartType  string       `json:"chart_type,omitempty"` // Chart type: line, bar, table
	ZeroFill   bool         `json:"zero_fill"`            // Whether to zero-fill missing time buckets
}

// TimeSeriesPoint represents a single time-series data point.
type TimeSeriesPoint struct {
	Timestamp  string                 `json:"timestamp"` // ISO 8601 timestamp string
	Time       time.Time              `json:"-"`
	Value      float64                `json:"value"`
	Dimensions map[string]interface{} `json:"dimensions,omitempty"`
}

// MetricPanelResult holds the aggregated result of a single metric panel.
type MetricPanelResult struct {
	ResultMetadata
	PanelID          string                   `json:"panel_id"`
	Title            string                   `json:"title"`
	Metric           string                   `json:"metric"`
	TimeGrain        string                   `json:"time_grain"`
	Total            float64                  `json:"total"`
	TotalNonAdditive bool                     `json:"total_non_additive,omitempty"`
	TotalNote        string                   `json:"total_note,omitempty"`
	Data             []TimeSeriesPoint        `json:"data"`
	CurrencySummary  []CurrencyRevenueSummary `json:"currency_summary,omitempty"`
	Insights         *MetricInsights          `json:"insights,omitempty"`
}

// AnalyticsResponse is the full analytics response DTO.
type AnalyticsResponse struct {
	ResultMetadata
	OK                  bool                   `json:"ok"`
	AppID               string                 `json:"app_id"`
	Env                 string                 `json:"env"`
	Range               string                 `json:"range"`
	Timezone            string                 `json:"timezone"`
	Panels              []MetricPanelResult    `json:"panels"`
	ContextMeta         map[string]interface{} `json:"context_meta,omitempty"`
	SemanticDiagnostics *SemanticDiagnostics   `json:"semantic_diagnostics,omitempty"`
	AgentBrief          string                 `json:"agent_brief,omitempty"` // Low-token business summary for AI agents
}

// TrafficSummary is the strongly typed core traffic overview card.
type TrafficSummary struct {
	ResultMetadata
	UVSource       string                 `json:"uv_source,omitempty"`
	OK             bool                   `json:"ok"`
	AppID          string                 `json:"app_id"`
	Range          string                 `json:"range"`
	Env            string                 `json:"env"`
	Timezone       string                 `json:"timezone"`
	PV             int64                  `json:"pv"`
	UV             int64                  `json:"uv"`
	AvgDurationSec float64                `json:"avg_duration_sec"`
	BounceRatePct  float64                `json:"bounce_rate_pct"`
	ContextMeta    map[string]interface{} `json:"context_meta,omitempty"`
	AgentBrief     string                 `json:"agent_brief,omitempty"`
}
