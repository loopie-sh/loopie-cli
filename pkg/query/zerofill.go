package query

import (
	"sort"
	"time"
)

// TruncateToGrain aligns a timestamp to the start of its bucket for the given grain.
func TruncateToGrain(t time.Time, grain TimeGrain, loc *time.Location) time.Time {
	t = t.In(loc)
	switch grain {
	case Grain1Min:
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc)
	case Grain5Min:
		min := (t.Minute() / 5) * 5
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), min, 0, 0, loc)
	case Grain15Min:
		min := (t.Minute() / 15) * 15
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), min, 0, 0, loc)
	case Grain1Hour:
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, loc)
	case Grain1Day:
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	case Grain1Week:
		// Align to Monday.
		weekday := int(t.Weekday())
		if weekday == 0 {
			weekday = 7 // Treat Sunday as day 7 of the week.
		}
		daysToSub := weekday - 1
		monday := t.AddDate(0, 0, -daysToSub)
		return time.Date(monday.Year(), monday.Month(), monday.Day(), 0, 0, 0, 0, loc)
	case Grain1Mon:
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
	default:
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	}
}

// NextBucket computes the next bucket timestamp using calendar arithmetic for day/week/month grains to avoid DST drift.
func NextBucket(current time.Time, grain TimeGrain, loc *time.Location) time.Time {
	current = current.In(loc)
	switch grain {
	case Grain1Min:
		return current.Add(time.Minute)
	case Grain5Min:
		return current.Add(5 * time.Minute)
	case Grain15Min:
		return current.Add(15 * time.Minute)
	case Grain1Hour:
		return current.Add(time.Hour)
	case Grain1Day:
		return TruncateToGrain(current.AddDate(0, 0, 1), Grain1Day, loc)
	case Grain1Week:
		return TruncateToGrain(current.AddDate(0, 0, 7), Grain1Week, loc)
	case Grain1Mon:
		return TruncateToGrain(current.AddDate(0, 1, 0), Grain1Mon, loc)
	default:
		return TruncateToGrain(current.AddDate(0, 0, 1), Grain1Day, loc)
	}
}

// FormatBucketTimestamp formats a bucket timestamp into a normalized ISO-style string.
func FormatBucketTimestamp(t time.Time, grain TimeGrain) string {
	switch grain {
	case Grain1Min, Grain5Min, Grain15Min, Grain1Hour:
		return t.Format("2006-01-02 15:04:05")
	case Grain1Day:
		return t.Format("2006-01-02")
	case Grain1Week:
		return t.Format("2006-01-02 (W)")
	case Grain1Mon:
		return t.Format("2006-01")
	default:
		return t.Format("2006-01-02")
	}
}

func bucketMapKey(bucket time.Time, grain TimeGrain) string {
	switch grain {
	case Grain1Min, Grain5Min, Grain15Min, Grain1Hour:
		// Sub-day grains use UTC timestamps as keys to avoid collisions during DST fallback hours.
		return bucket.UTC().Format(time.RFC3339)
	default:
		// Day/week/month grains use local calendar bucket labels to avoid DST day-boundary drift.
		return FormatBucketTimestamp(bucket, grain)
	}
}

// ZeroFillTimeSeries fills missing buckets in a sparse time series with zeros, summing duplicate points in the same bucket.
func ZeroFillTimeSeries(points []TimeSeriesPoint, start, end time.Time, grain TimeGrain, loc *time.Location) []TimeSeriesPoint {
	if grain == GrainNone || grain == "none" {
		return points
	}
	if loc == nil {
		loc = time.Local
	}

	startBucket := TruncateToGrain(start, grain, loc)
	endBucket := TruncateToGrain(end, grain, loc)

	// Map existing points into pointMap, summing values that land in the same bucket.
	pointMap := make(map[string]TimeSeriesPoint)
	layouts := []string{
		time.RFC3339,
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}

	for _, p := range points {
		var pt time.Time
		var err error
		for _, layout := range layouts {
			pt, err = time.ParseInLocation(layout, p.Timestamp, loc)
			if err == nil {
				break
			}
		}
		if err != nil {
			pt = p.Time
		}
		if !pt.IsZero() {
			bucket := TruncateToGrain(pt, grain, loc)
			key := bucketMapKey(bucket, grain)
			p.Time = bucket
			if existing, exists := pointMap[key]; exists {
				existing.Value += p.Value
				pointMap[key] = existing
			} else {
				pointMap[key] = p
			}
		}
	}

	var result []TimeSeriesPoint
	current := startBucket

	// Cap at 2000 buckets to guard against runaway loops on bad input.
	maxIterations := 2000
	iter := 0

	for !current.After(endBucket) && iter < maxIterations {
		iter++
		key := bucketMapKey(current, grain)
		if p, found := pointMap[key]; found {
			p.Timestamp = FormatBucketTimestamp(current, grain)
			p.Time = current
			result = append(result, p)
		} else {
			result = append(result, TimeSeriesPoint{
				Timestamp: FormatBucketTimestamp(current, grain),
				Time:      current,
				Value:     0.0,
			})
		}
		current = NextBucket(current, grain, loc)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].Time.Before(result[j].Time)
	})

	return result
}
