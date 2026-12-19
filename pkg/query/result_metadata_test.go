package query

import (
	"slices"
	"strings"
	"testing"
)

func TestInteractionSampling(t *testing.T) {
	for _, estimated := range []bool{true, false} {
		res := map[string]any{"sampling": map[string]any{"scope": "interactions_only", "estimated": estimated, "exact_metrics": []any{"uv", "pv"}, "sampled_metrics": []any{"clicks", "scroll"}}}
		m := AnnotateResult(res)
		if m.Estimated == nil || *m.Estimated != estimated || m.SamplingScope != "interactions_only" || !slices.Equal(m.ExactMetrics, []string{"uv", "pv"}) || !slices.Equal(m.SampledMetrics, []string{"clicks", "scroll"}) {
			t.Fatalf("metadata: %+v", m)
		}
		if estimated {
			if m.ValueState != ValueEstimated || !strings.Contains(m.ValueHint, "UV, PV, retention, revenue") || !strings.Contains(m.ValueHint, "100% exact") || !strings.Contains(m.ValueHint, "weighted estimates") {
				t.Fatal(m)
			}
		} else if m.ValueState != ValueObserved || strings.Contains(m.ValueHint, "estimates") {
			t.Fatal(m)
		}
		if res["sampling_scope"] != m.SamplingScope || res["value_hint"] != m.ValueHint || !slices.Equal(res["exact_metrics"].([]string), m.ExactMetrics) || !slices.Equal(res["sampled_metrics"].([]string), m.SampledMetrics) {
			t.Fatal(res)
		}
	}
}

func TestInteractionEmptyMetrics(t *testing.T) {
	res := map[string]any{"metadata": map[string]any{"sampling": map[string]any{"scope": "interactions_only", "sampled_metrics": []any{}, "sample_rate": 0.2}}}
	m := AnnotateResult(res)
	if m.ValueState != ValueUnknown || m.SampledMetrics == nil || len(m.SampledMetrics) != 0 || res["sampled_metrics"] == nil || m.ExactMetrics != nil {
		t.Fatal(m)
	}
}
