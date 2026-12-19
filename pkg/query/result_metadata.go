package query

import "fmt"

const (
	ValueObserved  = "observed"
	ValueEstimated = "estimated"
	ValueUnknown   = "unknown"
)

type AnalyticsWindow struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// ResultMetadata describes the response body. Request parameters and collection headers
// are deliberately outside this contract.
type ResultMetadata struct {
	ValueState     string           `json:"value_state"`
	ValueHint      string           `json:"value_hint"`
	Estimated      *bool            `json:"estimated,omitempty"`
	SamplingScope  string           `json:"sampling_scope,omitempty"`
	ExactMetrics   []string         `json:"exact_metrics,omitzero"`
	SampledMetrics []string         `json:"sampled_metrics,omitzero"`
	Sampling       any              `json:"sampling,omitempty"`
	SampleRate     any              `json:"sample_rate,omitempty"`
	Window         *AnalyticsWindow `json:"window,omitempty"`
	AppliedFilters any              `json:"applied_filters,omitempty"`
}

func ReadResultMetadata(scopes ...map[string]any) ResultMetadata {
	meta := ResultMetadata{ValueState: ValueUnknown, ValueHint: "Metadata unknown: the backend did not confirm whether the result is estimated."}
	var hasSampling bool
	for _, scope := range scopes {
		for _, source := range []map[string]any{scope, resultObject(scope["metadata"]), resultObject(scope["meta"])} {
			if meta.Window == nil {
				window := resultObject(source["window"])
				start, _ := window["start"].(string)
				end, _ := window["end"].(string)
				if start != "" && end != "" {
					meta.Window = &AnalyticsWindow{Start: start, End: end}
				}
			}
			if meta.AppliedFilters == nil {
				meta.AppliedFilters = source["applied_filters"]
			}
			if hasSampling {
				continue
			}
			meta.Sampling = source["sampling"]
			meta.SampleRate = source["sample_rate"]
			sampling := resultObject(meta.Sampling)
			meta.SamplingScope, _ = sampling["scope"].(string)
			meta.ExactMetrics = metricNames(sampling["exact_metrics"])
			meta.SampledMetrics = metricNames(sampling["sampled_metrics"])
			estimated := source["estimated"]
			if estimated == nil {
				estimated = sampling["estimated"]
			}
			hasSampling = estimated != nil || meta.Sampling != nil || meta.SampleRate != nil
			if value, ok := estimated.(bool); ok {
				meta.Estimated = &value
				meta.ValueState = ValueObserved
				meta.ValueHint = "Observed value: confirmed by the backend."
				if value {
					meta.ValueState = ValueEstimated
					meta.ValueHint = "Estimated value: use the backend result as returned."
					if meta.SamplingScope == "interactions_only" {
						meta.ValueHint = "Core metrics (UV, PV, retention, revenue) are 100% exact observed values. Only interaction metrics such as clicks, scrolling and heatmaps are weighted estimates."
					}
				}
			}
		}
	}
	return meta
}

func resultObject(value any) map[string]any {
	object, _ := value.(map[string]any)
	return object
}

// ReadVisitorCount prefers explicit UV fields across all response objects.
// A numeric zero is a value, and legacy fields retain their original source.
func ReadVisitorCount(scopes ...map[string]any) (any, string) {
	for _, key := range []string{"unique_visitors", "uv", "anonymous_visitor_count", "anonymous_visitors", "total_uv", "total_users"} {
		for _, scope := range scopes {
			switch value := scope[key].(type) {
			case float64, int64, int:
				return value, key
			}
		}
	}
	return nil, ""
}

func VisitorSourceHint(source string) string {
	if source == "" {
		return "The response supplied no visitor count."
	}
	return fmt.Sprintf("Visitor count uses the legacy %s field. The response does not confirm unified identity deduplication for this field.", source)
}

const UnifiedUVDefinition = "Unified UV deduplicates anonymous IDs and signed-in user IDs through identity aliases. Query the full window for period UV and query across all platforms for cross-platform UV."

func metricNames(raw any) []string {
	if names, ok := raw.([]string); ok {
		return names
	}
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		if name, ok := item.(string); ok {
			names = append(names, name)
		}
	}
	return names
}

// AnnotateResult preserves command-specific fields and the original sampling object.
func AnnotateResult(res map[string]any) ResultMetadata {
	meta := ReadResultMetadata(res)
	res["value_state"] = meta.ValueState
	res["value_hint"] = meta.ValueHint
	if meta.SamplingScope != "" {
		res["sampling_scope"] = meta.SamplingScope
	}
	if meta.ExactMetrics != nil {
		res["exact_metrics"] = meta.ExactMetrics
	}
	if meta.SampledMetrics != nil {
		res["sampled_metrics"] = meta.SampledMetrics
	}
	return meta
}
