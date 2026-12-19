package query

import (
	"strings"
	"testing"
	"time"
)

func TestParseDateRangeBoundsExplicitAndSingleDay(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)

	// 1. Explicit --from and --to
	dr, err := ParseDateRangeBounds("7d", "2026-03-08", "2026-03-08", loc)
	if err != nil {
		t.Fatalf("ParseDateRangeBounds explicit single day failed: %v", err)
	}
	if dr.IsRelative {
		t.Fatal("expected IsRelative=false for explicit --from/--to")
	}
	if dr.Raw != "2026-03-08..2026-03-08" {
		t.Fatalf("expected Raw=2026-03-08..2026-03-08, got %q", dr.Raw)
	}
	startUTC, endUTC := dr.EffectiveUTCWindow(time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC))
	if startUTC.Format(time.RFC3339) != "2026-03-07T16:00:00Z" {
		t.Fatalf("unexpected startUTC: %s", startUTC.Format(time.RFC3339))
	}
	if endUTC.Format(time.RFC3339) != "2026-03-08T15:59:59Z" {
		t.Fatalf("unexpected endUTC: %s", endUTC.Format(time.RFC3339))
	}

	// 2. Single explicit date via --range
	drSingle, err := ParseDateRangeBounds("2026-03-08", "", "", loc)
	if err != nil {
		t.Fatalf("ParseDateRangeBounds single date failed: %v", err)
	}
	if drSingle.IsRelative || drSingle.Raw != "2026-03-08..2026-03-08" {
		t.Fatalf("unexpected single date range: %+v", drSingle)
	}

	// 3. Explicit --range YYYY-MM-DD..YYYY-MM-DD
	drSpan, err := ParseDateRangeBounds("2026-03-01..2026-03-07", "", "", time.UTC)
	if err != nil {
		t.Fatalf("ParseDateRangeBounds span failed: %v", err)
	}
	if drSpan.IsRelative || drSpan.StartTime.Format("2006-01-02") != "2026-03-01" || drSpan.EndTime.Format("2006-01-02") != "2026-03-07" {
		t.Fatalf("unexpected span range: %+v", drSpan)
	}

	// 4. --to without --from rejected
	if _, err := ParseDateRangeBounds("7d", "", "2026-03-08", time.UTC); err == nil {
		t.Fatal("expected error when --to is provided without --from")
	}

	// 5. Inverted range rejected
	if _, err := ParseDateRangeBounds("7d", "2026-03-10", "2026-03-08", time.UTC); err == nil {
		t.Fatal("expected error when --from is after --to")
	}
}

func TestUniqueVisitorsNonAdditiveAcrossBuckets(t *testing.T) {
	// Per-day time-series UV must NOT be summed into Total
	dailyPoints := []TimeSeriesPoint{
		{Timestamp: "2026-03-01", Value: 10},
		{Timestamp: "2026-03-02", Value: 12},
		{Timestamp: "2026-03-03", Value: 8},
	}
	dailyInsights := GenerateInsightsWithOptions("unique_visitors", dailyPoints, "2026-03-01..2026-03-03", "UTC", true)
	if !dailyInsights.TotalNonAdditive {
		t.Fatal("expected TotalNonAdditive=true for daily unique_visitors")
	}
	if dailyInsights.Total != 0 {
		t.Fatalf("expected Total=0 (never sum bucket UV=30), got %v", dailyInsights.Total)
	}
	if dailyInsights.TotalNote == "" {
		t.Fatal("expected non-empty TotalNote explaining non-additive UV")
	}
	if !strings.Contains(dailyInsights.AgentBrief, "Total=N/A") {
		t.Fatalf("expected AgentBrief to mention Total=N/A, got %q", dailyInsights.AgentBrief)
	}

	// Per-page breakdown UV must NOT be summed into Total
	pagePoints := []TimeSeriesPoint{
		{Timestamp: "/home", Value: 15},
		{Timestamp: "/pricing", Value: 9},
	}
	pageInsights := GenerateInsightsWithOptions("uv", pagePoints, "7d", "UTC", false)
	if !pageInsights.TotalNonAdditive || pageInsights.Total != 0 {
		t.Fatalf("expected non-additive Total=0 for page breakdown uv, got total=%v nonAdditive=%v", pageInsights.Total, pageInsights.TotalNonAdditive)
	}

	// Single whole-window server-deduplicated point IS exact
	wholeWindow := []TimeSeriesPoint{{Timestamp: "total", Value: 21}}
	wholeInsights := GenerateInsightsWithOptions("unique_visitors", wholeWindow, "7d", "UTC", false)
	if wholeInsights.TotalNonAdditive || wholeInsights.Total != 21 {
		t.Fatalf("expected exact whole-window Total=21 with TotalNonAdditive=false, got total=%v nonAdditive=%v", wholeInsights.Total, wholeInsights.TotalNonAdditive)
	}
}
