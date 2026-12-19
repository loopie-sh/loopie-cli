package dashboard

import (
	"math"
	"testing"
	"time"
)

func stamp(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}
func event(id, who, kind, name, when string) Event {
	return Event{EventID: id, AnonymousID: who, EventType: kind, EventName: name, CreatedAt: stamp(when)}
}
func testConfig() Config {
	c := DefaultConfig("app_test", "Test", Product{Type: "ecommerce", Carrier: "web"})
	c.Instrumentation[0].Status = "installed"
	since := stamp("2000-01-01T00:00:00Z")
	c.Instrumentation[0].EffectiveFrom = &since
	return c
}
func evaluateWindow(c Config, data Dataset, start, end, now time.Time) ([]MetricResult, error) {
	prep, err := prepareDataset(c, data)
	if err != nil {
		return nil, err
	}
	return evaluatePrepared(prep, c.Metrics, start, end, now)
}
func result(t *testing.T, c Config, d Dataset, start, end string) map[string]MetricResult {
	t.Helper()
	rs, err := evaluateWindow(c, d, stamp(start), stamp(end), d.CoverageEnd)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]MetricResult{}
	for _, r := range rs {
		out[r.ID] = r
	}
	return out
}

func TestThresholdBoundariesAndSampleGate(t *testing.T) {
	m := testConfig().Metrics[1]
	for _, tc := range []struct {
		value float64
		want  string
	}{{0, "poor"}, {24.99, "poor"}, {25, "fair"}, {34.99, "fair"}, {35, "good"}, {45, "good"}, {45.01, "excellent"}} {
		r := MetricResult{Value: &tc.value, Denominator: 100, Status: "ok"}
		applyInterpretation(m, &r)
		if r.Rating != tc.want {
			t.Errorf("%v: %s != %s", tc.value, r.Rating, tc.want)
		}
	}
	m.MinSample = 10
	v := 80.0
	r := MetricResult{Value: &v, Denominator: 9, Status: "ok", Rating: "unrated"}
	applyInterpretation(m, &r)
	if r.Status != "insufficient_sample" || r.Rating != "unrated" || r.Value == nil {
		t.Fatalf("sample gating lost value or rated too soon: %+v", r)
	}
}

func TestInvalidRulesAndConfig(t *testing.T) {
	for _, mutate := range []func(*Config){
		func(c *Config) { c.AppID = "" }, func(c *Config) { c.Metrics[1].ID = c.Metrics[0].ID },
		func(c *Config) { c.Metrics[1].Interpretation.Rules[1].MinInclusive = false },
		func(c *Config) { v := math.Inf(1); c.Metrics[1].Interpretation.Rules[0].Max = &v },
		func(c *Config) { c.Metrics[1].Interpretation.Direction = "lower" },
		func(c *Config) { c.Metrics[2].WindowDays = 7 }, func(c *Config) { c.Timezone = "invalid" },
	} {
		c := testConfig()
		mutate(&c)
		if Validate(c) == nil {
			t.Error("invalid config was accepted")
		}
	}
	if err := Validate(testConfig()); err != nil {
		t.Fatal(err)
	}
}

func TestDailyCoreCountsDeduplicateAndIntersect(t *testing.T) {
	d := Dataset{Complete: true, CoverageStart: stamp("2026-10-01T00:00:00+08:00"), CoverageEnd: stamp("2026-10-03T00:00:00+08:00"), Events: []Event{
		event("a", "alice", "pageview", "", "2026-10-01T12:00:00+08:00"),
		event("b", "bob", "navigation", "", "2026-10-01T12:00:00+08:00"),
		event("c", "alice", "custom", "cart_add_succeeded", "2026-10-01T13:00:00+08:00"),
		event("d", "no_visit", "custom", "cart_add_succeeded", "2026-10-01T13:00:00+08:00"),
		event("a", "alice", "pageview", "", "2026-10-01T12:00:00+08:00"),
		event("e", "alice", "pageview", "", "2026-10-02T12:00:00+08:00"),
	}}
	r := result(t, testConfig(), d, "2026-10-01T00:00:00+08:00", "2026-10-03T00:00:00+08:00")
	if *r["dau"].Value != 1.5 {
		t.Fatalf("DAU is not average over visitor-days: %+v", r["dau"])
	}
	core := r["core_rate"]
	if core.Numerator != 1 || core.Denominator != 3 || math.Abs(*core.Value-100.0/3) > 1e-9 {
		t.Fatalf("invalid core intersection: %+v", core)
	}
}

func TestD1CalendarMaturityAndCohortAttribution(t *testing.T) {
	d := Dataset{Complete: true, CoverageStart: stamp("2026-10-01T00:00:00+08:00"), CoverageEnd: stamp("2026-10-03T12:00:00+08:00"), Events: []Event{
		event("1", "old", "pageview", "", "2026-10-01T12:00:00+08:00"),
		event("2", "old", "navigation", "", "2026-10-02T12:00:00+08:00"),
		event("3", "late", "pageview", "", "2026-10-02T23:00:00+08:00"),
		event("4", "old", "custom", "cart_add_succeeded", "2026-10-02T11:59:00+08:00"),
		event("5", "late", "custom", "cart_add_succeeded", "2026-10-03T01:00:00+08:00"),
	}}
	d.Events[0].Properties = map[string]any{"source": "search"}
	d.Events[2].Properties = map[string]any{"source": "social"}
	r := result(t, testConfig(), d, "2026-10-01T00:00:00+08:00", "2026-10-03T00:00:00+08:00")
	if r["d1_retention"].Denominator != 1 || *r["d1_retention"].Value != 100 {
		t.Fatalf("immature cohort included: %+v", r["d1_retention"])
	}
	ch := r["channel_activation"]
	if ch.Denominator != 1 || len(ch.Channels) != 1 || ch.Channels[0].Channel != "search" || ch.Channels[0].Numerator != 1 {
		t.Fatalf("wrong channel cohort: %+v", ch)
	}
	r = result(t, testConfig(), d, "2026-10-02T00:00:00+08:00", "2026-10-03T00:00:00+08:00")
	if r["d1_retention"].Status != "pending_window" || r["d1_retention"].Value != nil {
		t.Fatalf("late cohort counted as loss: %+v", r["d1_retention"])
	}
}

func TestDurationMedianAndZeroCore(t *testing.T) {
	d := Dataset{Complete: true, CoverageStart: stamp("2026-10-01T00:00:00Z"), CoverageEnd: stamp("2026-10-02T00:00:00Z"), Events: []Event{
		event("1", "a", "pageview", "", "2026-10-01T01:00:00Z"),
		event("2", "a", "engagement", "", "2026-10-01T02:00:00Z"),
		event("3", "b", "engagement", "", "2026-10-01T02:00:00Z"),
	}}
	d.Events[1].Properties = map[string]any{"visible_duration_ms": 1000.0}
	d.Events[2].Properties = map[string]any{"visible_duration_ms": 3000.0}
	r := result(t, testConfig(), d, "2026-10-01T00:00:00Z", "2026-10-02T00:00:00Z")
	if *r["visible_duration"].Value != 2 {
		t.Fatal("milliseconds not converted or median wrong")
	}
	if r["core_rate"].Value == nil || *r["core_rate"].Value != 0 {
		t.Fatal("valid zero numerator was treated as missing")
	}
	d.Events[1].Properties["visible_duration_ms"] = -1.0
	if _, err := evaluateWindow(testConfig(), d, d.CoverageStart, d.CoverageEnd, d.CoverageEnd); err == nil {
		t.Fatal("negative duration accepted")
	}
}

func TestUnavailableStatesNeverBecomeZero(t *testing.T) {
	c := testConfig()
	d := Dataset{Complete: true, CoverageStart: stamp("2026-10-01T00:00:00Z"), CoverageEnd: stamp("2026-10-02T00:00:00Z")}
	r := result(t, c, d, "2026-10-01T00:00:00Z", "2026-10-02T00:00:00Z")
	if r["dau"].Status != "no_data" || r["dau"].Value != nil {
		t.Fatal("no data became zero")
	}
	d.Events = []Event{event("1", "a", "pageview", "", "2026-10-01T12:00:00Z")}
	d.Complete = false
	r = result(t, c, d, "2026-10-01T00:00:00Z", "2026-10-02T00:00:00Z")
	if r["dau"].Status != "incomplete_data" || r["dau"].Value != nil {
		t.Fatal("partial export became zero")
	}
	d.Complete = true
	c.Instrumentation[0].Status = "planned"
	r = result(t, c, d, "2026-10-01T00:00:00Z", "2026-10-02T00:00:00Z")
	if r["core_rate"].Status != "needs_instrumentation" || r["core_rate"].Value != nil {
		t.Fatal("missing instrumentation became zero")
	}
	c.Identity = "user"
	r = result(t, c, d, "2026-10-01T00:00:00Z", "2026-10-02T00:00:00Z")
	if r["dau"].Status != "identity_unavailable" {
		t.Fatal("anonymous ID silently used as user ID")
	}
}

func TestDeletionDiffProtectsSemanticChanges(t *testing.T) {
	old := testConfig()
	next := testConfig()
	next.Instrumentation[0].Status = "verified"
	if len(DeletionDiff(old, next)) != 0 {
		t.Fatal("deployment status requires deletion approval")
	}
	next.Instrumentation[0].Properties = append(next.Instrumentation[0].Properties, "extra_context")
	if len(DeletionDiff(old, next)) != 0 {
		t.Fatal("adding a property must not require deletion approval")
	}
	next.Instrumentation[0].Trigger = "on click"
	if changes := DeletionDiff(old, next); len(changes) != 1 || changes[0].Kind != "changed" {
		t.Fatal("semantic overwrite bypassed approval")
	}
	next.Instrumentation = nil
	if changes := DeletionDiff(old, next); len(changes) != 1 || changes[0].Kind != "removed" {
		t.Fatal("removed event not detected")
	}
}

func TestMeasurementEffectiveDateAndUnsupportedCarrier(t *testing.T) {
	c := DefaultConfig("app_test", "Test", Product{Type: "ecommerce", Carrier: "web"})
	if c.Instrumentation[0].EffectiveFrom != nil {
		t.Fatal("default configuration invented an instrumentation date")
	}
	c.Instrumentation[0].Status = "installed"
	if Validate(c) == nil {
		t.Fatal("installed status accepted without effective date")
	}
	since := stamp("2026-10-02T00:00:00Z")
	c.Instrumentation[0].EffectiveFrom = &since
	d := Dataset{Complete: true, CoverageStart: stamp("2026-10-01T00:00:00Z"), CoverageEnd: stamp("2026-10-03T00:00:00Z"), Events: []Event{event("1", "a", "pageview", "", "2026-10-01T12:00:00Z")}}
	r := result(t, c, d, "2026-10-01T00:00:00Z", "2026-10-03T00:00:00Z")
	for _, id := range []string{"core_rate", "channel_activation"} {
		if r[id].Status != "measurement_not_ready" || r[id].Value != nil {
			t.Fatalf("pre-instrumentation data calculated: %+v", r[id])
		}
	}
	c.Product.Carrier = "native_app"
	r = result(t, c, d, "2026-10-01T00:00:00Z", "2026-10-03T00:00:00Z")
	for _, v := range r {
		if v.Status != "unsupported_platform" || v.Value != nil {
			t.Fatalf("unsupported platform calculated: %+v", v)
		}
	}
}

func TestInstrumentationTransitions(t *testing.T) {
	old := DefaultConfig("app_test", "Test", Product{Type: "ecommerce", Carrier: "web"})
	next := testConfig()
	next.Instrumentation[0].SourceLocation = "src/cart.ts:12"
	if changes := DeletionDiff(old, next); len(changes) != 0 {
		t.Fatalf("initial installation required deletion approval: %+v", changes)
	}
	old = testConfig()
	next = testConfig()
	next.Instrumentation[0].Status = "planned"
	if len(DeletionDiff(old, next)) != 1 {
		t.Fatal("deactivation bypassed deletion approval")
	}
	next = testConfig()
	since := next.Instrumentation[0].EffectiveFrom.Add(time.Hour)
	next.Instrumentation[0].EffectiveFrom = &since
	if len(DeletionDiff(old, next)) != 1 {
		t.Fatal("postponing effective date silently changed historical interpretation")
	}
	old.Instrumentation[0].Status = "verified"
	next = testConfig()
	if len(DeletionDiff(old, next)) != 1 {
		t.Fatal("downgrading verified status bypassed approval")
	}
}

func TestDomainSpecificMetricsAndWorkflowState(t *testing.T) {
	// 1. E-commerce
	ecom := DefaultConfig("app_ecom", "Shop", Product{Type: "ecommerce", Carrier: "web"})
	if len(ecom.Instrumentation) != 1 || ecom.Instrumentation[0].EventName != "cart_add_succeeded" {
		t.Fatalf("unexpected ecommerce instrumentation: %+v", ecom.Instrumentation)
	}
	wfEcom := DetermineInitialWorkflow(ecom)
	if wfEcom.State != WorkflowStateNeedsInstrumentation {
		t.Fatalf("expected needs_instrumentation, got: %s", wfEcom.State)
	}

	// 2. Productivity / utility tool
	tool := DefaultConfig("app_tool", "Tool", Product{Type: "tool", Carrier: "web"})
	if len(tool.Instrumentation) != 1 || tool.Instrumentation[0].EventName != "tool_execute_succeeded" {
		t.Fatalf("unexpected tool instrumentation: %+v", tool.Instrumentation)
	}
	if tool.Metrics[1].Title != "Core Tool Completion Rate" {
		t.Fatalf("unexpected tool metric title: %s", tool.Metrics[1].Title)
	}

	// 3. Game
	game := DefaultConfig("app_game", "Game", Product{Type: "game", Carrier: "web"})
	if len(game.Instrumentation) != 1 || game.Instrumentation[0].EventName != "game_settle_succeeded" {
		t.Fatalf("unexpected game instrumentation: %+v", game.Instrumentation)
	}
	if game.Metrics[1].Title != "Game Match / Level Completion Rate" {
		t.Fatalf("unexpected game metric title: %s", game.Metrics[1].Title)
	}

	// 4. Workflow state progression
	ecom.Instrumentation[0].Status = "installed"
	now := time.Now().UTC()
	ecom.Instrumentation[0].EffectiveFrom = &now
	ecom.Instrumentation[0].SourceLocation = "src/cart.ts:10"
	wfInstalled := DetermineInitialWorkflow(ecom)
	if wfInstalled.State != WorkflowStateNeedsVerification {
		t.Fatalf("expected needs_verification after installed, got: %s", wfInstalled.State)
	}
}

func TestEvaluateTimeline90DaysCohortConsistency(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, loc)
	start := time.Date(2026, 8, 23, 0, 0, 0, 0, loc)
	end := time.Date(2026, 11, 21, 0, 0, 0, 0, loc)

	cfg := DefaultConfig("app_90d", "90D", Product{Type: "ecommerce", Carrier: "web"})
	eff := start.AddDate(0, 0, -30)
	cfg.Instrumentation[0].Status = "verified"
	cfg.Instrumentation[0].EffectiveFrom = &eff
	view := DefaultView(cfg)

	var events []Event
	for d := 0; d < 90; d++ {
		ts := start.AddDate(0, 0, d).Add(2 * time.Hour)
		events = append(events,
			Event{EventID: time.Duration(d).String() + "_pv1", EventType: "pageview", AnonymousID: "u_" + time.Duration(d).String(), CreatedAt: ts},
			Event{EventID: time.Duration(d).String() + "_ret", EventType: "pageview", AnonymousID: "u_" + time.Duration(d).String(), CreatedAt: ts.Add(24 * time.Hour)},
		)
	}
	ds := Dataset{Events: events, Complete: true, CoverageStart: eff, CoverageEnd: now}

	res, err := EvaluateTimeline(cfg, view, ds, start, end, now)
	if err != nil {
		t.Fatalf("EvaluateTimeline failed: %v", err)
	}
	if len(res) != len(cfg.Metrics) || len(res[0].Series) != 90 {
		t.Fatalf("expected %d metrics with 90 points each, got %d metrics (%d pts)", len(cfg.Metrics), len(res), len(res[0].Series))
	}
	// Verify prepared bucket matches a standalone single-window evaluation on a sampled day (day 10)
	d10 := start.AddDate(0, 0, 10)
	direct, err := evaluateWindow(cfg, ds, d10, d10.AddDate(0, 0, 1), now)
	if err != nil {
		t.Fatal(err)
	}
	for i := range cfg.Metrics {
		pt := res[i].Series[10]
		if pt.Status != direct[i].Status || pt.Numerator != direct[i].Numerator || pt.Denominator != direct[i].Denominator {
			t.Errorf("metric %s day 10 mismatch: timeline=%+v vs direct=%+v", cfg.Metrics[i].ID, pt, direct[i])
		}
	}
}
