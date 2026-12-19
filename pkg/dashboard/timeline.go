package dashboard

import (
	"fmt"
	"time"
)

func cardWindow(m Metric, days int, end time.Time) (time.Time, time.Time) {
	// Use fully matured cohorts for the card; recent immature days remain gaps in the trend.
	if m.Kind == "d1_retention" {
		end = end.AddDate(0, 0, -1)
	}
	if m.Kind == "channel_activation" {
		end = end.AddDate(0, 0, -m.WindowDays)
	}
	return end.AddDate(0, 0, -days), end
}

// RequiredStart covers card comparisons and the entire requested daily trend.
func RequiredStart(c Config, v View, trendStart, end time.Time) time.Time {
	first := trendStart
	cards := map[string]CardView{}
	for _, card := range v.Cards {
		cards[card.ID] = card
	}
	for _, m := range c.Metrics {
		days := cards[m.ID].DisplayDays
		if days == 0 {
			days = 1
		}
		start, _ := cardWindow(m, days, end)
		start = start.AddDate(0, 0, -days)
		if start.Before(first) {
			first = start
		}
	}
	return first.AddDate(0, 0, -30)
}

// EvaluateTimeline uses the same evaluator and complete export for every window,
// preserving identity, cohort attribution, measurement coverage and null semantics.
func EvaluateTimeline(c Config, v View, data Dataset, start, end, now time.Time) ([]MetricResult, error) {
	if start.IsZero() || !start.Before(end) || end.After(now) {
		return nil, fmt.Errorf("invalid trend window")
	}
	if err := ValidateView(v, c); err != nil {
		return nil, err
	}
	prep, err := prepareDataset(c, data)
	if err != nil {
		return nil, err
	}
	cards := map[string]CardView{}
	for _, card := range v.Cards {
		cards[card.ID] = card
	}
	results := make([]MetricResult, 0, len(c.Metrics))
	for _, m := range c.Metrics {
		days := cards[m.ID].DisplayDays
		if days == 0 {
			days = 1
		}
		currentStart, currentEnd := cardWindow(m, days, end)
		single := []Metric{m}
		current, err := evaluatePrepared(prep, single, currentStart, currentEnd, now)
		if err != nil {
			return nil, err
		}
		previousStart := currentStart.AddDate(0, 0, -days)
		previous, err := evaluatePrepared(prep, single, previousStart, currentStart, now)
		if err != nil {
			return nil, err
		}
		r := current[0]
		r.PeriodStart, r.PeriodEnd, r.PeriodDays = currentStart, currentEnd, days
		p := previous[0]
		r.Comparison = &Comparison{Start: previousStart, End: currentStart, Value: p.Value, Status: p.Status, Unit: r.Unit}
		if r.Unit == "%" {
			r.Comparison.Unit = "pp"
		}
		if r.Value != nil && p.Value != nil && r.Status == "ok" && p.Status == "ok" {
			delta := *r.Value - *p.Value
			r.Comparison.Delta = &delta
			if *p.Value != 0 {
				percent := 100 * delta / *p.Value
				r.Comparison.Percent = &percent
			}
		}
		results = append(results, r)
	}
	for date := start; date.Before(end); date = date.AddDate(0, 0, 1) {
		bucket, err := evaluatePrepared(prep, c.Metrics, date, date.AddDate(0, 0, 1), now)
		if err != nil {
			return nil, err
		}
		for i, point := range bucket {
			results[i].Series = append(results[i].Series, TimelinePoint{Date: date.Format("2006-01-02"), Value: point.Value, Status: point.Status, Numerator: point.Numerator, Denominator: point.Denominator})
		}
	}
	return results, nil
}
