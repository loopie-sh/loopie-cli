package dashboard

import "testing"

func TestDeletionDiffFlagsRemovedMetric(t *testing.T) {
	oldCfg := Config{
		Metrics: []Metric{
			{ID: "pv", Title: "Pageviews", EventName: "pageview"},
			{ID: "signup", Title: "Signups", EventName: "signup_submit"},
		},
	}
	nextCfg := Config{
		Metrics: []Metric{
			{ID: "pv", Title: "Pageviews", EventName: "pageview"},
		},
	}

	changes := DeletionDiff(oldCfg, nextCfg)
	if len(changes) != 1 {
		t.Fatalf("expected 1 metric_removed change, got %d (%+v)", len(changes), changes)
	}
	if changes[0].Kind != "metric_removed" || changes[0].ID != "signup" {
		t.Fatalf("unexpected change: %+v", changes[0])
	}
}
