package dashboard

import (
	"testing"
	"time"
)

func TestTimelineCardPeriodComparisonAndGaps(t *testing.T) {
	c := testConfig()
	c.Metrics = c.Metrics[:2]
	d := Dataset{Complete: true, CoverageStart: stamp("2026-09-01T00:00:00+08:00"), CoverageEnd: stamp("2026-10-04T01:00:00+08:00"), Events: []Event{
		event("a", "alice", "pageview", "", "2026-10-02T12:00:00+08:00"),
		event("b", "alice", "pageview", "", "2026-10-03T12:00:00+08:00"),
		event("c", "bob", "pageview", "", "2026-10-03T12:00:00+08:00"),
		event("s", "alice", "custom", "cart_add_succeeded", "2026-10-03T13:00:00+08:00"),
	}}
	r, err := EvaluateTimeline(c, DefaultView(c), d, stamp("2026-10-01T00:00:00+08:00"), stamp("2026-10-04T00:00:00+08:00"), d.CoverageEnd)
	if err != nil {
		t.Fatal(err)
	}
	if *r[0].Value != 2 || *r[0].Comparison.Value != 1 || *r[0].Comparison.Percent != 100 {
		t.Fatalf("card is not last complete day: %+v", r[0])
	}
	if len(r[0].Series) != 3 || r[0].Series[0].Value != nil || *r[0].Series[1].Value != 1 {
		t.Fatalf("daily series lost null semantics: %+v", r[0].Series)
	}
	if *r[1].Value != 50 || *r[1].Comparison.Delta != 50 || r[1].Comparison.Unit != "pp" || r[1].Comparison.Percent != nil {
		t.Fatalf("zero baseline or percentage points mishandled: %+v", r[1])
	}
	short, err := EvaluateTimeline(c, DefaultView(c), d, stamp("2026-10-02T00:00:00+08:00"), stamp("2026-10-04T00:00:00+08:00"), d.CoverageEnd)
	if err != nil || *short[0].Value != *r[0].Value {
		t.Fatal("trend window changed card meaning", err)
	}
	view := DefaultView(c)
	view.Cards[0].DisplayDays = 7
	r, err = EvaluateTimeline(c, view, d, stamp("2026-10-01T00:00:00+08:00"), stamp("2026-10-04T00:00:00+08:00"), d.CoverageEnd)
	if err != nil || r[0].PeriodDays != 7 || r[0].Comparison.Delta != nil {
		t.Fatal("unknown previous period must not yield change", err)
	}
}

func TestTimelineMatureCohortsAndDST(t *testing.T) {
	c := testConfig()
	c.Metrics = c.Metrics[2:3]
	d := Dataset{Complete: true, CoverageStart: stamp("2026-09-01T00:00:00+08:00"), CoverageEnd: stamp("2026-10-04T01:00:00+08:00"), Events: []Event{
		event("first", "alice", "pageview", "", "2026-10-02T12:00:00+08:00"),
		event("return", "alice", "pageview", "", "2026-10-03T12:00:00+08:00"),
		event("immature", "bob", "pageview", "", "2026-10-03T23:00:00+08:00"),
	}}
	r, err := EvaluateTimeline(c, DefaultView(c), d, stamp("2026-10-02T00:00:00+08:00"), stamp("2026-10-04T00:00:00+08:00"), d.CoverageEnd)
	if err != nil || *r[0].Value != 100 || r[0].Series[1].Value != nil || r[0].Series[1].Status != "pending_window" {
		t.Fatalf("immature cohort scored: %+v %v", r, err)
	}
	c = testConfig()
	c.Timezone = "America/New_York"
	c.Metrics = c.Metrics[:1]
	loc, _ := time.LoadLocation(c.Timezone)
	end := time.Date(2026, 3, 9, 0, 0, 0, 0, loc)
	d = Dataset{Complete: true, CoverageStart: end.AddDate(0, 0, -40), CoverageEnd: end.Add(time.Hour), Events: []Event{{EventID: "dst", AnonymousID: "alice", EventType: "pageview", CreatedAt: time.Date(2026, 3, 8, 12, 0, 0, 0, loc)}}}
	r, err = EvaluateTimeline(c, DefaultView(c), d, end.AddDate(0, 0, -2), end, d.CoverageEnd)
	if err != nil || r[0].PeriodStart.Hour() != 0 || r[0].Series[1].Date != "2026-03-08" || *r[0].Value != 1 {
		t.Fatalf("DST calendar boundary broken: %+v %v", r, err)
	}
}

func TestDefaultViewAndReconcile(t *testing.T) {
	c := testConfig()
	v := DefaultView(c)
	if !v.Cards[0].Pinned || !v.Cards[1].Pinned || v.Cards[2].Pinned {
		t.Fatal("only first two cards should be pinned by default")
	}
	v.Cards[0].Pinned = false
	v.Cards[1].Hidden = true
	c.Metrics = append(c.Metrics, Metric{ID: "extra", Title: "Extra", Kind: "dau"})
	v = ReconcileView(v, c)
	if v.Cards[0].Pinned || !v.Cards[1].Hidden || len(v.Cards) != 6 || v.Cards[5].Pinned {
		t.Fatal("explicit layout choices were reset")
	}
	if err := ValidateView(v, c); err != nil {
		t.Fatal(err)
	}
	v.Cards[0].Chart = "imaginary"
	if ValidateView(v, c) == nil {
		t.Fatal("invalid built-in chart accepted")
	}
}
