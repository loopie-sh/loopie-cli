package query

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// AnomalyPoint represents a detected statistical anomaly in a series.
type AnomalyPoint struct {
	Timestamp string  `json:"timestamp"`
	Value     float64 `json:"value"`
	ZScore    float64 `json:"z_score"`
	Reason    string  `json:"reason"`
}

// CurrencyRevenueSummary aggregates revenue for a single currency (never summed across currencies).
type CurrencyRevenueSummary struct {
	Currency     string  `json:"currency"`
	NetRevenue   float64 `json:"net_revenue"`
	GrossRevenue float64 `json:"gross_revenue"`
	RefundAmount float64 `json:"refund_amount"`
	Orders       int64   `json:"orders"`
	RefundCount  int64   `json:"refund_count"`
}

// MetricInsights holds statistical summaries and business insights for compact agent context.
type MetricInsights struct {
	MetricName       string                   `json:"metric_name"`
	Total            float64                  `json:"total"`
	TotalNonAdditive bool                     `json:"total_non_additive,omitempty"`
	TotalNote        string                   `json:"total_note,omitempty"`
	Average          float64                  `json:"average"`
	PeakValue        float64                  `json:"peak_value"`
	PeakTime         string                   `json:"peak_time"`
	TroughValue      float64                  `json:"trough_value"`
	TroughTime       string                   `json:"trough_time"`
	DeltaPct         float64                  `json:"delta_pct"`       // Second-half vs. first-half mean percentage change
	TrendDirection   string                   `json:"trend_direction"` // "growing", "declining", "stable", "categorical", "multi_currency", "no_data"
	Anomalies        []AnomalyPoint           `json:"anomalies,omitempty"`
	CurrencySummary  []CurrencyRevenueSummary `json:"currency_summary,omitempty"`
	AgentBrief       string                   `json:"agent_brief"`
}

// IsDeduplicatedCountMetric reports whether a metric is a distinct/deduplicated user count (e.g. UV)
// whose per-day or per-page bucket counts must never be summed to approximate a whole-window total.
func IsDeduplicatedCountMetric(metricName string) bool {
	m := strings.ToLower(strings.TrimSpace(metricName))
	switch m {
	case "uv", "unique_visitor", "unique_visitors", "visitor", "visitors",
		"dau", "wau", "mau", "active_users", "unique_users", "unique_user":
		return true
	}
	return strings.Contains(m, "unique_visitor") || strings.Contains(m, "unique_user")
}

// IsNonAdditiveMetric reports whether a metric is a ratio, average, retention rate, or deduplicated count that cannot be summed directly across buckets.
func IsNonAdditiveMetric(metricName string) bool {
	if IsDeduplicatedCountMetric(metricName) {
		return true
	}
	m := strings.ToLower(strings.TrimSpace(metricName))
	switch m {
	case "bounce_rate", "avg_duration", "avg_duration_sec",
		"average_session_duration_seconds", "duration",
		"retention", "daily_retention", "conversion_rate",
		"conversion_funnel", "funnel":
		return true
	}
	nonAdditiveSubstrings := []string{
		"rate", "ratio", "avg", "average", "duration", "retention", "pct", "percent", "funnel",
	}
	for _, sub := range nonAdditiveSubstrings {
		if strings.Contains(m, sub) {
			return true
		}
	}
	return false
}

func formatInsightValue(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	if v == math.Trunc(v) {
		return fmt.Sprintf("%.0f", v)
	}
	if math.Abs(v) < 1 {
		rounded := math.Round(v*10000) / 10000
		return strconv.FormatFloat(rounded, 'f', -1, 64)
	}
	rounded := math.Round(v*100) / 100
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}

// GenerateInsightsWithOptions generates insights with an explicit time-series flag (categorical breakdowns skip period-over-period delta).
func GenerateInsightsWithOptions(metricName string, points []TimeSeriesPoint, timeRange, tz string, isTimeSeries bool) *MetricInsights {
	if len(points) == 0 {
		return &MetricInsights{
			MetricName:     metricName,
			TrendDirection: "no_data",
			AgentBrief:     fmt.Sprintf("[%s]: No data points found in range %s.", metricName, timeRange),
		}
	}

	if hasCurrencyRevenuePoints(metricName, points) {
		return generateCurrencyRevenueInsights(metricName, points, timeRange)
	}

	isDedupCount := IsDeduplicatedCountMetric(metricName)
	isSingleWholeWindowTotal := len(points) == 1 && !isTimeSeries && strings.EqualFold(strings.TrimSpace(points[0].Timestamp), "total")
	nonAdditive := IsNonAdditiveMetric(metricName)
	if isDedupCount && isSingleWholeWindowTotal {
		// Single whole-window server-deduplicated point IS the exact deduplicated UV total.
		nonAdditive = false
	}

	var total float64
	peakVal := -math.MaxFloat64
	peakTime := ""
	troughVal := math.MaxFloat64
	troughTime := ""

	for _, p := range points {
		total += p.Value
		if p.Value > peakVal {
			peakVal = p.Value
			peakTime = p.Timestamp
		}
		if p.Value < troughVal {
			troughVal = p.Value
			troughTime = p.Timestamp
		}
	}

	n := float64(len(points))
	avg := total / n

	// Variance and standard deviation.
	var varianceSum float64
	for _, p := range points {
		diff := p.Value - avg
		varianceSum += diff * diff
	}
	stdDev := math.Sqrt(varianceSum / n)

	// Anomaly detection: flag positive spikes (z >= 2.0) and steep drops (z <= -2.0), avoiding divide-by-zero when avg == 0.
	var anomalies []AnomalyPoint
	if stdDev > 0 {
		for _, p := range points {
			z := (p.Value - avg) / stdDev
			if z >= 2.0 {
				reason := fmt.Sprintf("Spike detected (z=%.2f)", z)
				if avg > 0 {
					reason = fmt.Sprintf("Spike +%.1f%% over average", ((p.Value-avg)/avg)*100)
				}
				anomalies = append(anomalies, AnomalyPoint{
					Timestamp: p.Timestamp,
					Value:     p.Value,
					ZScore:    math.Round(z*100) / 100,
					Reason:    reason,
				})
			} else if z <= -2.0 {
				reason := fmt.Sprintf("Drop detected (z=%.2f)", z)
				if avg > 0 {
					reason = fmt.Sprintf("Drop %.1f%% below average", ((p.Value-avg)/avg)*100)
				}
				anomalies = append(anomalies, AnomalyPoint{
					Timestamp: p.Timestamp,
					Value:     p.Value,
					ZScore:    math.Round(z*100) / 100,
					Reason:    reason,
				})
			}
		}
	}

	// Period-over-period shift: compare first-half mean vs. second-half mean for time-series data only.
	var deltaPct float64
	trend := "stable"
	if !isTimeSeries {
		deltaPct = 0
		trend = "categorical"
	} else if len(points) >= 2 {
		mid := len(points) / 2
		var firstHalf, secondHalf float64
		for i := 0; i < mid; i++ {
			firstHalf += points[i].Value
		}
		for i := mid; i < len(points); i++ {
			secondHalf += points[i].Value
		}

		firstAvg := firstHalf / float64(mid)
		secondAvg := secondHalf / float64(len(points)-mid)
		if firstAvg > 0 {
			deltaPct = math.Round(((secondAvg-firstAvg)/firstAvg)*1000) / 10.0
			if deltaPct == 0 {
				deltaPct = 0
			}
			if deltaPct > 5.0 {
				trend = "growing"
			} else if deltaPct < -5.0 {
				trend = "declining"
			}
		}
	}

	reportedTotal := total
	totalNonAdditive := false
	totalNote := ""
	if nonAdditive {
		reportedTotal = 0
		totalNonAdditive = true
		if isDedupCount {
			totalNote = "Non-additive deduplicated metric: per-bucket UV must not be summed. Query with --grain none (without --group-by) or check summary for whole-window deduplicated UV."
		}
	}

	roundedAvg := math.Round(avg*100) / 100
	if math.Abs(avg) < 1 && avg != 0 {
		roundedAvg = math.Round(avg*10000) / 10000
	}

	// Build a compact, low-token business brief for AI agents.
	var sb strings.Builder
	avgStr := formatInsightValue(avg)
	peakStr := formatInsightValue(peakVal)
	troughStr := formatInsightValue(troughVal)

	if isTimeSeries {
		deltaSign := "+"
		if deltaPct < 0 {
			deltaSign = ""
		}
		if nonAdditive {
			if isDedupCount {
				sb.WriteString(fmt.Sprintf("• %s Trend [%s]: Total=N/A (non-additive across periods; do not sum bucket UV), Avg=%s/period, Shift=%s%.1f%% (%s)\n",
					strings.ToUpper(metricName), timeRange, avgStr, deltaSign, deltaPct, trend))
			} else {
				sb.WriteString(fmt.Sprintf("• %s Trend [%s]: Avg=%s/period, Shift=%s%.1f%% (%s)\n",
					strings.ToUpper(metricName), timeRange, avgStr, deltaSign, deltaPct, trend))
			}
		} else {
			sb.WriteString(fmt.Sprintf("• %s Trend [%s]: Total=%s, Avg=%s/period, Shift=%s%.1f%% (%s)\n",
				strings.ToUpper(metricName), timeRange, formatInsightValue(total), avgStr, deltaSign, deltaPct, trend))
		}
	} else {
		if nonAdditive {
			if isDedupCount {
				sb.WriteString(fmt.Sprintf("• %s Breakdown [%s]: Total=N/A (non-additive across buckets; do not sum bucket UV), Avg=%s/bucket (%s)\n",
					strings.ToUpper(metricName), timeRange, avgStr, trend))
			} else {
				sb.WriteString(fmt.Sprintf("• %s Breakdown [%s]: Avg=%s/bucket (%s)\n",
					strings.ToUpper(metricName), timeRange, avgStr, trend))
			}
		} else {
			sb.WriteString(fmt.Sprintf("• %s Breakdown [%s]: Total=%s, Avg=%s/bucket (%s)\n",
				strings.ToUpper(metricName), timeRange, formatInsightValue(total), avgStr, trend))
		}
	}
	sb.WriteString(fmt.Sprintf("  Peak=%s (%s) | Trough=%s (%s)\n", peakStr, peakTime, troughStr, troughTime))
	if len(anomalies) > 0 {
		var anomStrs []string
		for _, a := range anomalies {
			anomStrs = append(anomStrs, fmt.Sprintf("%s (%s, z=%.1f)", a.Timestamp, formatInsightValue(a.Value), a.ZScore))
		}
		sb.WriteString(fmt.Sprintf("  Anomalies Detected: %s\n", strings.Join(anomStrs, "; ")))
	}

	return &MetricInsights{
		MetricName:       metricName,
		Total:            reportedTotal,
		TotalNonAdditive: totalNonAdditive,
		TotalNote:        totalNote,
		Average:          roundedAvg,
		PeakValue:        peakVal,
		PeakTime:         peakTime,
		TroughValue:      troughVal,
		TroughTime:       troughTime,
		DeltaPct:         deltaPct,
		TrendDirection:   trend,
		Anomalies:        anomalies,
		AgentBrief:       strings.TrimSpace(sb.String()),
	}
}

func extractDimFloat(dm map[string]interface{}, key string) (float64, bool) {
	if dm == nil {
		return 0, false
	}
	raw, ok := dm[key]
	if !ok || raw == nil {
		return 0, false
	}
	switch v := raw.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case int32:
		return float64(v), true
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f, true
		}
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

func hasCurrencyRevenuePoints(metricName string, points []TimeSeriesPoint) bool {
	if strings.EqualFold(strings.TrimSpace(metricName), "revenue_composition") {
		return true
	}
	for _, p := range points {
		if p.Dimensions != nil {
			if c, ok := p.Dimensions["currency"]; ok && c != nil && strings.TrimSpace(fmt.Sprintf("%v", c)) != "" {
				return true
			}
		}
	}
	return false
}

func generateCurrencyRevenueInsights(metricName string, points []TimeSeriesPoint, timeRange string) *MetricInsights {
	byCurrency := make(map[string]*CurrencyRevenueSummary)
	for _, p := range points {
		cur := ""
		if p.Dimensions != nil {
			if c, ok := p.Dimensions["currency"]; ok && c != nil {
				cur = strings.ToUpper(strings.TrimSpace(fmt.Sprintf("%v", c)))
			}
		}
		if cur == "" {
			cur = "USD"
		}
		entry, exists := byCurrency[cur]
		if !exists {
			entry = &CurrencyRevenueSummary{Currency: cur}
			byCurrency[cur] = entry
		}

		net := p.Value
		if rev, ok := extractDimFloat(p.Dimensions, "revenue"); ok {
			net = rev
		}
		gross, hasGross := extractDimFloat(p.Dimensions, "gross_revenue")
		if !hasGross {
			gross = math.Max(net, 0)
		}
		refundAmt, hasRefund := extractDimFloat(p.Dimensions, "refund_amount")
		if !hasRefund {
			refundAmt = math.Max(gross-net, 0)
		}
		orders, _ := extractDimFloat(p.Dimensions, "orders")
		refundCount, _ := extractDimFloat(p.Dimensions, "refund_count")

		entry.NetRevenue += net
		entry.GrossRevenue += gross
		entry.RefundAmount += refundAmt
		entry.Orders += int64(math.Round(orders))
		entry.RefundCount += int64(math.Round(refundCount))
	}

	currencies := make([]string, 0, len(byCurrency))
	for c := range byCurrency {
		currencies = append(currencies, c)
	}
	sort.Strings(currencies)

	summaries := make([]CurrencyRevenueSummary, 0, len(currencies))
	briefParts := make([]string, 0, len(currencies))
	for _, c := range currencies {
		s := byCurrency[c]
		s.NetRevenue = math.Round(s.NetRevenue*100) / 100
		s.GrossRevenue = math.Round(s.GrossRevenue*100) / 100
		s.RefundAmount = math.Round(s.RefundAmount*100) / 100
		summaries = append(summaries, *s)
		briefParts = append(briefParts, fmt.Sprintf(
			"%s: net=%.2f, orders=%d, refunds=%d, refund_amount=%.2f",
			s.Currency, s.NetRevenue, s.Orders, s.RefundCount, s.RefundAmount,
		))
	}

	var reportedTotal, reportedAvg, peakVal, troughVal float64
	var peakTime, troughTime string
	trend := "multi_currency"
	var brief string

	if len(summaries) == 1 {
		reportedTotal = summaries[0].NetRevenue
		reportedAvg = math.Round((reportedTotal/float64(len(points)))*100) / 100
		peakVal = -math.MaxFloat64
		troughVal = math.MaxFloat64
		for _, p := range points {
			if p.Value > peakVal {
				peakVal = p.Value
				peakTime = p.Timestamp
			}
			if p.Value < troughVal {
				troughVal = p.Value
				troughTime = p.Timestamp
			}
		}
		trend = "stable"
		brief = fmt.Sprintf("• %s [%s]: %s", strings.ToUpper(metricName), timeRange, briefParts[0])
	} else {
		reportedTotal = 0
		reportedAvg = 0
		brief = fmt.Sprintf(
			"• %s [%s] (by currency, not summed across currencies): %s",
			strings.ToUpper(metricName), timeRange, strings.Join(briefParts, " | "),
		)
	}

	return &MetricInsights{
		MetricName:      metricName,
		Total:           reportedTotal,
		Average:         reportedAvg,
		PeakValue:       peakVal,
		PeakTime:        peakTime,
		TroughValue:     troughVal,
		TroughTime:      troughTime,
		DeltaPct:        0,
		TrendDirection:  trend,
		CurrencySummary: summaries,
		AgentBrief:      brief,
	}
}
