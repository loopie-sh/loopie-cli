package dashboard

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type cohortEntry struct {
	id    string
	first Event
}

type preparedDataset struct {
	config          Config
	data            Dataset
	loc             *time.Location
	events          []Event
	missingIdentity bool
	eventsByID      map[string][]Event
	cohortsByDay    map[int64][]cohortEntry
}

func prepareDataset(c Config, data Dataset) (*preparedDataset, error) {
	if err := Validate(c); err != nil {
		return nil, err
	}
	loc, _ := time.LoadLocation(c.Timezone)
	seen := map[string]bool{}
	events := make([]Event, 0, len(data.Events))
	missingIdentity := false
	for _, e := range data.Events {
		if e.CreatedAt.IsZero() {
			return nil, fmt.Errorf("event %q has no timestamp", e.EventID)
		}
		if !data.CoverageStart.IsZero() && (e.CreatedAt.Before(data.CoverageStart) || !e.CreatedAt.Before(data.CoverageEnd)) {
			return nil, fmt.Errorf("event %q is outside declared coverage", e.EventID)
		}
		if e.EventID != "" {
			if seen[e.EventID] {
				continue
			}
			seen[e.EventID] = true
		}
		if eventIdentity(c, e) == "" {
			missingIdentity = true
			continue
		}
		events = append(events, e)
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].CreatedAt.Before(events[j].CreatedAt) })
	return &preparedDataset{
		config:          c,
		data:            data,
		loc:             loc,
		events:          events,
		missingIdentity: missingIdentity,
	}, nil
}

func (p *preparedDataset) ensureCohortIndex() {
	if p.cohortsByDay != nil {
		return
	}
	p.eventsByID = make(map[string][]Event)
	first := make(map[string]Event)
	for _, e := range p.events {
		id := eventIdentity(p.config, e)
		p.eventsByID[id] = append(p.eventsByID[id], e)
		if isVisit(e) {
			if _, ok := first[id]; !ok {
				first[id] = e
			}
		}
	}
	p.cohortsByDay = make(map[int64][]cohortEntry)
	for id, entry := range first {
		dayKey := day(entry.CreatedAt, p.loc).Unix()
		p.cohortsByDay[dayKey] = append(p.cohortsByDay[dayKey], cohortEntry{id: id, first: entry})
	}
}

func eventsInWindow(sorted []Event, start, end time.Time) []Event {
	if len(sorted) == 0 {
		return nil
	}
	lo := sort.Search(len(sorted), func(i int) bool { return !sorted[i].CreatedAt.Before(start) })
	hi := sort.Search(len(sorted), func(i int) bool { return !sorted[i].CreatedAt.Before(end) })
	if lo >= hi {
		return nil
	}
	return sorted[lo:hi]
}

func evaluatePrepared(prep *preparedDataset, metrics []Metric, start, end, now time.Time) ([]MetricResult, error) {
	if start.IsZero() || !start.Before(end) || end.After(now) {
		return nil, fmt.Errorf("invalid evaluation window: require start < end <= now")
	}
	c := prep.config
	data := prep.data
	loc := prep.loc
	results := make([]MetricResult, 0, len(metrics))
	var windowEvents []Event
	windowSliced := false
	for _, m := range metrics {
		r := MetricResult{ID: m.ID, Status: "no_data", Rating: "unrated", Label: "Awaiting Data", Explanation: "No computable data yet; missing data does not mean zero.", Unit: "%"}
		if m.Kind == "dau" {
			r.Unit = "visitors/day"
		}
		if m.Kind == "visible_duration" {
			r.Unit = "s"
		}
		switch {
		case !strings.EqualFold(c.Product.Carrier, "web"):
			r.Status = "unsupported_platform"
			r.Label = "Unsupported Platform"
			r.Explanation = "v1.0 only supports the Web frontend SDK; detecting another carrier does not imply collection support."
		case (m.Kind == "core_rate" || m.Kind == "channel_activation") && m.EventName == "":
			r.Status = "needs_definition"
			r.Label = "Core Action Undefined"
			r.Explanation = "Define the concrete success outcome that delivers user value, then map or add a frontend event."
		case (m.Kind == "core_rate" || m.Kind == "channel_activation") && !instrumented(c, m.EventName):
			r.Status = "needs_instrumentation"
			r.Label = "Needs Instrumentation"
			r.Explanation = "The success event is not instrumented yet; raw clicks cannot substitute for completion."
		case (m.Kind == "core_rate" || m.Kind == "channel_activation") && beforeMeasurement(c, m.EventName, start):
			r.Status = "measurement_not_ready"
			r.Label = "Window Before Effective Date"
			for _, i := range c.Instrumentation {
				if i.EventName == m.EventName {
					r.Explanation = "The success event has been collected since " + i.EffectiveFrom.In(loc).Format(time.RFC3339) + ". Choose a window after that time; earlier periods cannot be treated as zero."
				}
			}
		case len(data.Events) == 0: // retain no_data
		case !data.Complete || data.CoverageStart.IsZero() || data.CoverageEnd.IsZero() || data.CoverageStart.After(start) || data.CoverageEnd.Before(end):
			r.Status = "incomplete_data"
			r.Label = "Incomplete Data Coverage"
			r.Explanation = "The event export does not cover the full evaluation window; missing records cannot be treated as non-usage."
		case prep.missingIdentity:
			r.Status = "identity_unavailable"
			r.Label = "Incomplete Identity"
			r.Explanation = "Events are missing the identity required by the current mode. Populate the identity or switch to anonymous mode; cross-device identities are not stitched automatically."
		default:
			var err error
			if m.Kind == "d1_retention" || m.Kind == "channel_activation" {
				prep.ensureCohortIndex()
				r = cohortResultPrepared(prep, m, start, end, now, data.CoverageEnd, r)
			} else {
				if !windowSliced {
					windowEvents = eventsInWindow(prep.events, start, end)
					windowSliced = true
				}
				r, err = periodResult(c, m, windowEvents, start, end, loc, r)
			}
			if err != nil {
				return nil, err
			}
			if r.Value != nil {
				applyInterpretation(m, &r)
			}
		}
		results = append(results, r)
	}
	return results, nil
}

func instrumented(c Config, name string) bool {
	for _, i := range c.Instrumentation {
		if i.EventName == name && (i.Status == "installed" || i.Status == "verified") {
			return true
		}
	}
	return false
}

func beforeMeasurement(c Config, name string, start time.Time) bool {
	for _, i := range c.Instrumentation {
		if i.EventName == name && i.EffectiveFrom != nil && start.Before(*i.EffectiveFrom) {
			return true
		}
	}
	return false
}

func eventIdentity(c Config, e Event) string {
	if c.Identity == "user" {
		return e.UserID
	}
	return e.AnonymousID
}
func isVisit(e Event) bool { return e.EventType == "pageview" || e.EventType == "navigation" }
func day(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}
func inWindow(t, start, end time.Time) bool { return !t.Before(start) && t.Before(end) }
func visitorDay(c Config, e Event, loc *time.Location) string {
	return day(e.CreatedAt, loc).Format("2006-01-02") + "\x00" + eventIdentity(c, e)
}

func periodResult(c Config, m Metric, events []Event, start, end time.Time, loc *time.Location, r MetricResult) (MetricResult, error) {
	visitors := map[string]bool{}
	success := map[string]bool{}
	durations := map[string]float64{}
	for _, e := range events {
		if !inWindow(e.CreatedAt, start, end) {
			continue
		}
		id := visitorDay(c, e, loc)
		if isVisit(e) {
			visitors[id] = true
		}
		if e.EventName == m.EventName && m.EventName != "" {
			success[id] = true
		}
		if m.Kind == "visible_duration" && e.EventType == "engagement" {
			raw, ok := e.Properties["visible_duration_ms"]
			if !ok {
				continue
			}
			v, ok := number(raw)
			if !ok || v < 0 {
				return r, fmt.Errorf("invalid visible_duration_ms in event %q", e.EventID)
			}
			durations[id] += v / 1000
			if math.IsInf(durations[id], 0) {
				return r, fmt.Errorf("visible duration overflow for event %q", e.EventID)
			}
		}
	}
	var value float64
	switch m.Kind {
	case "dau":
		if len(visitors) == 0 {
			return r, nil
		}
		days := 0
		for d := day(start, loc); d.Before(end); d = d.AddDate(0, 0, 1) {
			days++
		}
		r.Numerator = len(visitors)
		r.Denominator = days
		value = float64(len(visitors)) / float64(days)
		r.Explanation = fmt.Sprintf("%d visiting visitor-days across %d calendar days; shows daily average visitors, not deduplicated unique visitors over the full range.", len(visitors), days)
	case "core_rate":
		if len(visitors) == 0 {
			return r, nil
		}
		r.Denominator = len(visitors)
		for id := range visitors {
			if success[id] {
				r.Numerator++
			}
		}
		value = 100 * float64(r.Numerator) / float64(r.Denominator)
		r.Explanation = fmt.Sprintf("%d of %d visiting visitor-days completed the core action on the same day.", r.Numerator, r.Denominator)
	case "visible_duration":
		if len(durations) == 0 {
			r.Label = "Awaiting Duration Data"
			r.Explanation = "No valid visible-duration events yet; missing duration is not zero-filled."
			return r, nil
		}
		values := make([]float64, 0, len(durations))
		for _, v := range durations {
			values = append(values, v)
		}
		sort.Float64s(values)
		value = values[len(values)/2]
		if len(values)%2 == 0 {
			value = (value + values[len(values)/2-1]) / 2
		}
		r.Numerator = len(durations)
		r.Denominator = len(visitors)
		r.Explanation = fmt.Sprintf("%d visitor-days recorded duration out of %d visiting visitor-days. Visibility does not equal active interaction, and multiple tabs may overlap.", len(durations), len(visitors))
	}
	r.Value = &value
	r.Status = "ok"
	r.Label = "No Target Set"
	return r, nil
}

func cohortResultPrepared(prep *preparedDataset, m Metric, start, end, now, coverageEnd time.Time, r MetricResult) MetricResult {
	loc := prep.loc
	channels := map[string]*ChannelResult{}
	pending := 0
	startDay := day(start, loc)
	endDay := day(end, loc)
	for d := startDay; !d.After(endDay); d = d.AddDate(0, 0, 1) {
		for _, ce := range prep.cohortsByDay[d.Unix()] {
			id := ce.id
			entry := ce.first
			if !inWindow(entry.CreatedAt, start, end) {
				continue
			}
			returnStart := entry.CreatedAt
			returnEnd := entry.CreatedAt.Add(time.Duration(m.WindowDays) * 24 * time.Hour)
			if m.Kind == "d1_retention" {
				returnStart = day(entry.CreatedAt, loc).AddDate(0, 0, 1)
				returnEnd = returnStart.AddDate(0, 0, 1)
			}
			if returnEnd.After(now) || returnEnd.After(coverageEnd) {
				pending++
				continue
			}
			r.Denominator++
			converted := false
			for _, e := range prep.eventsByID[id] {
				if !inWindow(e.CreatedAt, returnStart, returnEnd) {
					continue
				}
				if (m.Kind == "d1_retention" && isVisit(e)) || (m.Kind == "channel_activation" && e.EventName == m.EventName) {
					converted = true
					break
				}
			}
			if converted {
				r.Numerator++
			}
			if m.Kind == "channel_activation" {
				channel := eventChannel(entry)
				ch := channels[channel]
				if ch == nil {
					ch = &ChannelResult{Channel: channel}
					channels[channel] = ch
				}
				ch.Denominator++
				if converted {
					ch.Numerator++
				}
			}
		}
	}
	if r.Denominator == 0 {
		if pending > 0 {
			r.Status = "pending_window"
			r.Label = "Observation Window Open"
			r.Explanation = fmt.Sprintf("%d first-seen visitors have not finished the observation window yet and cannot be counted as churned or unactivated.", pending)
		}
		return r
	}
	value := 100 * float64(r.Numerator) / float64(r.Denominator)
	r.Value = &value
	r.Status = "ok"
	r.Label = "No Target Set"
	r.Explanation = fmt.Sprintf("%d mature visitors in the first-seen cohort, %d converted, and %d still pending. First-seen does not equal all-time new users.", r.Denominator, r.Numerator, pending)
	for _, ch := range channels {
		ch.Value = 100 * float64(ch.Numerator) / float64(ch.Denominator)
		r.Channels = append(r.Channels, *ch)
	}
	sort.Slice(r.Channels, func(i, j int) bool { return r.Channels[i].Channel < r.Channels[j].Channel })
	return r
}

func eventChannel(e Event) string {
	for _, key := range []string{"source", "utm_source", "referrer_host", "referrer"} {
		if value, ok := e.Properties[key].(string); ok && value != "" {
			return value
		}
	}
	return "unknown"
}

func number(raw any) (float64, bool) {
	var value float64
	switch v := raw.(type) {
	case float64:
		value = v
	case float32:
		value = float64(v)
	case int:
		value = float64(v)
	case int64:
		value = float64(v)
	case json.Number:
		var err error
		value, err = v.Float64()
		if err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	return value, !math.IsNaN(value) && !math.IsInf(value, 0)
}

func applyInterpretation(m Metric, r *MetricResult) {
	sample := r.Denominator
	if m.Kind == "dau" || m.Kind == "visible_duration" {
		sample = r.Numerator
	}
	if sample < m.MinSample {
		r.Status = "insufficient_sample"
		r.Label = "Insufficient Sample"
		r.Explanation += fmt.Sprintf(" Current sample %d is below the configured minimum of %d.", sample, m.MinSample)
		return
	}
	if m.Interpretation == nil {
		return
	}
	if m.MinSample == 0 {
		r.Explanation += " No minimum sample threshold is configured; review the numerator and denominator carefully."
	}
	for _, rule := range m.Interpretation.Rules {
		v := *r.Value
		if rule.Min != nil && (v < *rule.Min || (v == *rule.Min && !rule.MinInclusive)) {
			continue
		}
		if rule.Max != nil && (v > *rule.Max || (v == *rule.Max && !rule.MaxInclusive)) {
			continue
		}
		r.Rating = rule.Rating
		r.Label = rule.Label
		r.Explanation += " " + rule.Explanation
		if m.Interpretation.Provisional {
			r.Explanation += " This is a provisional target, not an industry benchmark."
		}
		return
	}
}
