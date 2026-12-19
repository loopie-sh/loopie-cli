package query

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func TestNormalizeGrain(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want TimeGrain
	}{
		{"1h", Grain1Hour},
		{"day", Grain1Day},
		{"week", Grain1Week},
		{"15min", Grain15Min},
	} {
		if got, err := ParseGrain(tc.raw); err != nil || got != tc.want {
			t.Errorf("ParseGrain(%q) = (%s, %v), want %s", tc.raw, got, err, tc.want)
		}
	}
}

func TestParseGrain(t *testing.T) {
	if g, err := ParseGrain(""); err != nil || g != Grain1Day {
		t.Fatalf("expected empty grain to default to 1d without error, got (%q, %v)", g, err)
	}
	if g, err := ParseGrain("   "); err != nil || g != Grain1Day {
		t.Fatalf("expected whitespace grain to default to 1d without error, got (%q, %v)", g, err)
	}
	if g, err := ParseGrain("1M"); err != nil || g != Grain1Mon {
		t.Fatalf("expected 1M -> Grain1Mon, got (%q, %v)", g, err)
	}
	for _, bad := range []string{"2h", "bogus", "10d", "year"} {
		if _, err := ParseGrain(bad); err == nil {
			t.Errorf("expected unknown grain %q to return INVALID_ARGS error", bad)
		}
	}
}

func TestParseFilterRule(t *testing.T) {
	// 1. Equal
	f1, err := ParseFilterRule("path = /pricing")
	if err != nil || f1.Field != "path" || f1.Operator != OpEquals || f1.Value != "/pricing" {
		t.Fatalf("Failed to parse filter f1: %+v, err: %v", f1, err)
	}

	// 2. Greater than or equal with number
	f2, err := ParseFilterRule("duration >= 10.5")
	if err != nil || f2.Field != "duration" || f2.Operator != OpGreaterThanOrEq || f2.Value != 10.5 {
		t.Fatalf("Failed to parse filter f2: %+v, err: %v", f2, err)
	}

	// 3. Not equal
	f3, err := ParseFilterRule("browser != Chrome")
	if err != nil || f3.Field != "browser" || f3.Operator != OpNotEquals || f3.Value != "Chrome" {
		t.Fatalf("Failed to parse filter f3: %+v, err: %v", f3, err)
	}

	// 4. In list
	f4, err := ParseFilterRule("country in US,CN,JP")
	if err != nil || f4.Field != "country" || f4.Operator != OpIn {
		t.Fatalf("Failed to parse filter f4: %+v, err: %v", f4, err)
	}
	list, ok := f4.Value.([]string)
	if !ok || len(list) != 3 || list[0] != "US" || list[1] != "CN" || list[2] != "JP" {
		t.Fatalf("Expected [US CN JP], got %v", f4.Value)
	}

	// 5. Invalid
	_, err = ParseFilterRule("invalid_filter_without_operator")
	if err == nil {
		t.Fatalf("Expected error for invalid filter string")
	}
}

func TestParseDateRange(t *testing.T) {
	loc := time.UTC
	r1, err := ParseDateRange("7d", loc)
	if err != nil || !r1.IsRelative || r1.EndTime.Before(r1.StartTime) {
		t.Fatalf("Failed to parse 7d date range: %+v, err: %v", r1, err)
	}

	r2, err := ParseDateRange("2026-08-01..2026-08-31", loc)
	if err != nil || r2.IsRelative {
		t.Fatalf("Failed to parse absolute date range: %+v, err: %v", r2, err)
	}
	if r2.StartTime.Format("2006-01-02") != "2026-08-01" {
		t.Errorf("Expected start date 2026-08-01, got %s", r2.StartTime.Format("2006-01-02"))
	}
	if r2.EndTime.Format("2006-01-02") != "2026-08-31" {
		t.Errorf("Expected end date 2026-08-31, got %s", r2.EndTime.Format("2006-01-02"))
	}
}

func TestZeroFillTimeSeries(t *testing.T) {
	loc := time.UTC
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, loc)
	end := time.Date(2026, 9, 5, 0, 0, 0, 0, loc)

	// Sparse points: only 2026-09-01 and 2026-09-04
	sparse := []TimeSeriesPoint{
		{Timestamp: "2026-09-01", Value: 100},
		{Timestamp: "2026-09-04", Value: 250},
	}

	filled := ZeroFillTimeSeries(sparse, start, end, Grain1Day, loc)
	if len(filled) != 5 {
		t.Fatalf("Expected 5 daily buckets for Sep 1~5, got %d", len(filled))
	}

	// Verify Sep 1 has 100, Sep 2 has 0, Sep 3 has 0, Sep 4 has 250, Sep 5 has 0
	if filled[0].Value != 100 || filled[0].Timestamp != "2026-09-01" {
		t.Errorf("Day 1 mismatch: %+v", filled[0])
	}
	if filled[1].Value != 0 || filled[1].Timestamp != "2026-09-02" {
		t.Errorf("Day 2 should be zero-filled: %+v", filled[1])
	}
	if filled[2].Value != 0 || filled[2].Timestamp != "2026-09-03" {
		t.Errorf("Day 3 should be zero-filled: %+v", filled[2])
	}
	if filled[3].Value != 250 || filled[3].Timestamp != "2026-09-04" {
		t.Errorf("Day 4 mismatch: %+v", filled[3])
	}
	if filled[4].Value != 0 || filled[4].Timestamp != "2026-09-05" {
		t.Errorf("Day 5 should be zero-filled: %+v", filled[4])
	}
}

func TestGenerateInsights(t *testing.T) {
	points := []TimeSeriesPoint{
		{Timestamp: "2026-09-01", Value: 10},
		{Timestamp: "2026-09-02", Value: 12},
		{Timestamp: "2026-09-03", Value: 11},
		{Timestamp: "2026-09-04", Value: 15},
		{Timestamp: "2026-09-05", Value: 95}, // Massive spike
		{Timestamp: "2026-09-06", Value: 14},
	}

	insights := GenerateInsightsWithOptions("pv", points, "7d", "UTC", true)
	if insights.Total != 157 {
		t.Errorf("Expected total 157, got %v", insights.Total)
	}
	if insights.PeakValue != 95 || insights.PeakTime != "2026-09-05" {
		t.Errorf("Peak value mismatch: %v (%s)", insights.PeakValue, insights.PeakTime)
	}
	if insights.TroughValue != 10 || insights.TroughTime != "2026-09-01" {
		t.Errorf("Trough value mismatch: %v (%s)", insights.TroughValue, insights.TroughTime)
	}
	if insights.TrendDirection != "growing" {
		t.Errorf("Expected growing trend, got %s", insights.TrendDirection)
	}
	if len(insights.Anomalies) == 0 {
		t.Errorf("Expected anomaly detection for massive spike")
	}
	if !strings.Contains(insights.AgentBrief, "Peak=95") {
		t.Errorf("AgentBrief should contain peak info: %s", insights.AgentBrief)
	}
}

func TestNormalizeGrain_MonthVsMinute(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want TimeGrain
	}{
		{"1M", Grain1Mon},
		{" 1M ", Grain1Mon},
		{"1m", Grain1Min},
		{"month", Grain1Mon},
		{"minute", Grain1Min},
	} {
		if got, err := ParseGrain(tc.raw); err != nil || got != tc.want {
			t.Errorf("ParseGrain(%q) = (%s, %v), want %s", tc.raw, got, err, tc.want)
		}
	}
}

func TestParseFilterRule_EdgeValues(t *testing.T) {
	cases := []struct {
		expr    string
		wantVal interface{}
	}{
		{"status = 0", float64(0)},
		{"rate >= 0.5", float64(0.5)},
		{"delta < -0.5", float64(-0.5)},
		{"zip = 00123", "00123"},
		{"val = NaN", "NaN"},
		{"val = Inf", "Inf"},
		{"val = +Inf", "+Inf"},
		{"val = -Inf", "-Inf"},
		{"val = -Infinity", "-Infinity"},
	}

	for _, tc := range cases {
		rule, err := ParseFilterRule(tc.expr)
		if err != nil {
			t.Fatalf("ParseFilterRule(%q) failed: %v", tc.expr, err)
		}
		if rule.Value != tc.wantVal {
			t.Errorf("ParseFilterRule(%q): expected %#v (%T), got %#v (%T)", tc.expr, tc.wantVal, tc.wantVal, rule.Value, rule.Value)
		}
	}
}

func TestGenerateInsights_FlatSeriesIsStableZeroShift(t *testing.T) {
	for _, days := range []int{7, 31} {
		var pts []TimeSeriesPoint
		for i := 0; i < days; i++ {
			pts = append(pts, TimeSeriesPoint{
				Timestamp: fmt.Sprintf("2026-10-%02d", i+1),
				Value:     100,
			})
		}
		ins := GenerateInsightsWithOptions("pv", pts, fmt.Sprintf("%dd", days), "UTC", true)
		if ins.DeltaPct != 0.0 {
			t.Errorf("%d-day flat series: expected DeltaPct=0.0, got %v", days, ins.DeltaPct)
		}
		if ins.TrendDirection != "stable" {
			t.Errorf("%d-day flat series: expected TrendDirection='stable', got %q", days, ins.TrendDirection)
		}
	}
}

func TestGenerateInsights_NonAdditiveMetrics(t *testing.T) {
	pts := []TimeSeriesPoint{
		{Timestamp: "2026-09-01", Value: 0.40},
		{Timestamp: "2026-09-02", Value: 0.44},
		{Timestamp: "2026-09-03", Value: 0.42},
	}
	ins := GenerateInsightsWithOptions("bounce_rate", pts, "3d", "UTC", true)
	if strings.Contains(ins.AgentBrief, "Total=") {
		t.Errorf("Non-additive metric AgentBrief must not contain Total=: %s", ins.AgentBrief)
	}
	if !strings.Contains(ins.AgentBrief, "0.42") || !strings.Contains(ins.AgentBrief, "0.44") || !strings.Contains(ins.AgentBrief, "0.4") {
		t.Errorf("Non-additive metric AgentBrief lost decimal precision: %s", ins.AgentBrief)
	}
	if ins.Total != 0 {
		t.Errorf("Expected non-additive metric Total=0, got %v", ins.Total)
	}
	if math.Abs(ins.Average-0.42) > 1e-9 {
		t.Errorf("Expected Average=0.42, got %v", ins.Average)
	}
}

func TestGenerateInsights_CategoricalDimension(t *testing.T) {
	pts := []TimeSeriesPoint{
		{Timestamp: "US", Value: 500},
		{Timestamp: "CN", Value: 300},
		{Timestamp: "JP", Value: 100},
	}
	ins := GenerateInsightsWithOptions("pv", pts, "7d", "UTC", false)
	if ins.TrendDirection != "categorical" {
		t.Errorf("Expected TrendDirection='categorical', got %q", ins.TrendDirection)
	}
	if ins.DeltaPct != 0 {
		t.Errorf("Expected DeltaPct=0 for categorical dimension, got %v", ins.DeltaPct)
	}
	if strings.Contains(ins.AgentBrief, "Shift=") {
		t.Errorf("Categorical AgentBrief must not contain Shift=: %s", ins.AgentBrief)
	}
}

func TestGenerateInsights_ZeroAvgAndNegativeDrop(t *testing.T) {
	// Zero-average series with spike & drop must not divide by zero (+Inf)
	zeroAvgPts := []TimeSeriesPoint{
		{Timestamp: "2026-09-01", Value: -10},
		{Timestamp: "2026-09-02", Value: 0},
		{Timestamp: "2026-09-03", Value: 0},
		{Timestamp: "2026-09-04", Value: 0},
		{Timestamp: "2026-09-05", Value: 0},
		{Timestamp: "2026-09-06", Value: 0},
		{Timestamp: "2026-09-07", Value: 0},
		{Timestamp: "2026-09-08", Value: 0},
		{Timestamp: "2026-09-09", Value: 0},
		{Timestamp: "2026-09-10", Value: 10},
	}
	insZero := GenerateInsightsWithOptions("delta", zeroAvgPts, "10d", "UTC", true)
	if len(insZero.Anomalies) != 2 {
		t.Fatalf("Expected 2 anomalies (spike and drop) for zero-avg series, got %d (%+v)", len(insZero.Anomalies), insZero.Anomalies)
	}
	for _, a := range insZero.Anomalies {
		if strings.Contains(a.Reason, "Inf") || strings.Contains(a.Reason, "NaN") {
			t.Errorf("Anomaly reason contains Inf/NaN: %s", a.Reason)
		}
	}

	// Positive-average series with sudden cliff drop (z <= -2.0)
	dropPts := []TimeSeriesPoint{
		{Timestamp: "2026-09-01", Value: 100},
		{Timestamp: "2026-09-02", Value: 100},
		{Timestamp: "2026-09-03", Value: 100},
		{Timestamp: "2026-09-04", Value: 100},
		{Timestamp: "2026-09-05", Value: 100},
		{Timestamp: "2026-09-06", Value: 100},
		{Timestamp: "2026-09-07", Value: 100},
		{Timestamp: "2026-09-08", Value: 100},
		{Timestamp: "2026-09-09", Value: 100},
		{Timestamp: "2026-09-10", Value: 0},
	}
	insDrop := GenerateInsightsWithOptions("pv", dropPts, "10d", "UTC", true)
	if len(insDrop.Anomalies) != 1 || insDrop.Anomalies[0].Timestamp != "2026-09-10" || insDrop.Anomalies[0].ZScore > -2.0 {
		t.Errorf("Expected cliff drop anomaly at 2026-09-10 with z <= -2.0, got %+v", insDrop.Anomalies)
	}
}

func TestTimezoneValidationAndNonIntHour(t *testing.T) {
	loc, _, err := ResolveLocation("UTC+05:30")
	if err != nil {
		t.Fatalf("ResolveLocation('UTC+05:30') failed: %v", err)
	}
	disp := FormatTimezoneDisplay(loc)
	if !strings.Contains(disp, "05:30") {
		t.Errorf("expected FormatTimezoneDisplay to preserve :30 minutes, got %q", disp)
	}

	for _, bad := range []string{"123abc", "99", "25:00", "UTC+foo", "UTC+15:00", "UTC+08:99"} {
		if _, _, err := ResolveLocation(bad); err == nil {
			t.Errorf("expected invalid timezone %q to be rejected", bad)
		}
	}

	iana := ResolveIANATimezone("UTC+08:00", loc)
	if strings.HasPrefix(iana, "UTC+") {
		t.Errorf("expected valid IANA timezone instead of %q", iana)
	}
}

func TestDateRange7dAndZeroFillAggregationAndDST(t *testing.T) {
	dr, err := ParseDateRange("7d", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	filled7 := ZeroFillTimeSeries(nil, dr.StartTime, dr.EndTime, Grain1Day, time.UTC)
	if len(filled7) != 7 {
		t.Fatalf("expected 7d range to produce 7 daily buckets, got %d", len(filled7))
	}

	// Same-bucket aggregation instead of overwrite
	pts := []TimeSeriesPoint{
		{Timestamp: "2026-09-01 01:00:00", Value: 100},
		{Timestamp: "2026-09-01 12:00:00", Value: 50},
	}
	agg := ZeroFillTimeSeries(pts, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC), Grain1Day, time.UTC)
	if len(agg) != 2 || agg[0].Value != 150 {
		t.Fatalf("expected same-bucket values summed to 150, got %+v", agg)
	}

	// DST transition in America/New_York (2026-11-01 fall-back)
	ny, err := time.LoadLocation("America/New_York")
	if err == nil {
		start := time.Date(2026, 10, 31, 0, 0, 0, 0, ny)
		end := time.Date(2026, 11, 2, 0, 0, 0, 0, ny)
		dstFilled := ZeroFillTimeSeries([]TimeSeriesPoint{{Timestamp: "2026-11-01", Value: 42}}, start, end, Grain1Day, ny)
		if len(dstFilled) != 3 || dstFilled[1].Timestamp != "2026-11-01" || dstFilled[1].Value != 42 {
			t.Fatalf("expected DST transition days [Oct 31, Nov 1(42), Nov 2], got %+v", dstFilled)
		}
	}
}
