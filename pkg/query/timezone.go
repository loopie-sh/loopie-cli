package query

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

var offsetToIANA = map[int]string{
	0:      "UTC",
	3600:   "Europe/Paris",
	7200:   "Europe/Helsinki",
	10800:  "Europe/Moscow",
	14400:  "Asia/Dubai",
	18000:  "Asia/Karachi",
	19800:  "Asia/Kolkata",
	20700:  "Asia/Kathmandu",
	21600:  "Asia/Dhaka",
	25200:  "Asia/Bangkok",
	28800:  "Asia/Shanghai",
	32400:  "Asia/Tokyo",
	34200:  "Australia/Darwin",
	36000:  "Australia/Sydney",
	43200:  "Pacific/Auckland",
	-3600:  "Atlantic/Azores",
	-10800: "America/Sao_Paulo",
	-14400: "America/Halifax",
	-18000: "America/New_York",
	-21600: "America/Chicago",
	-25200: "America/Denver",
	-28800: "America/Los_Angeles",
	-32400: "America/Anchorage",
	-36000: "Pacific/Honolulu",
}

// ResolveIANATimezone normalizes a local or fixed-offset timezone into a valid IANA timezone name (falling back to UTC).
func ResolveIANATimezone(tzName string, loc *time.Location) string {
	trimmed := strings.TrimSpace(tzName)
	if trimmed != "" && !strings.EqualFold(trimmed, "local") {
		if _, err := time.LoadLocation(trimmed); err == nil {
			return trimmed
		}
	}
	if tzEnv := strings.TrimSpace(os.Getenv("TZ")); tzEnv != "" && !strings.EqualFold(tzEnv, "local") {
		if _, err := time.LoadLocation(tzEnv); err == nil {
			return tzEnv
		}
	}
	if loc != nil {
		locName := loc.String()
		if locName != "" && locName != "Local" && !strings.HasPrefix(locName, "UTC+") && !strings.HasPrefix(locName, "UTC-") {
			if _, err := time.LoadLocation(locName); err == nil {
				return locName
			}
		}
		_, offset := time.Now().In(loc).Zone()
		if iana, ok := offsetToIANA[offset]; ok {
			return iana
		}
	}
	return "UTC"
}

// DetectLocalTimezone detects the client OS timezone and returns a valid IANA name.
func DetectLocalTimezone() (string, *time.Location) {
	loc := time.Local
	name := loc.String()
	if name == "" || name == "Local" {
		name = ResolveIANATimezone("", loc)
	}
	return name, loc
}

// ResolveLocation parses a timezone identifier supporting IANA names (e.g. Asia/Shanghai) and fixed offsets (e.g. UTC+8, UTC+05:30, +08:00, UTC).
func ResolveLocation(tzName string) (*time.Location, string, error) {
	tzName = strings.TrimSpace(tzName)
	if tzName == "" || strings.EqualFold(tzName, "local") {
		name, loc := DetectLocalTimezone()
		return loc, name, nil
	}

	if strings.EqualFold(tzName, "utc") {
		return time.UTC, "UTC", nil
	}

	// Try loading via the standard IANA timezone database.
	if loc, err := time.LoadLocation(tzName); err == nil && loc != nil && loc.String() != "Local" {
		return loc, tzName, nil
	}

	// Strictly parse offset formats: +08:00, -05:00, UTC+8, UTC+05:30, GMT-5 (reject bare numbers or trailing garbage).
	upper := strings.ToUpper(tzName)
	hasPrefix := false
	if strings.HasPrefix(upper, "UTC") {
		upper = strings.TrimPrefix(upper, "UTC")
		hasPrefix = true
	} else if strings.HasPrefix(upper, "GMT") {
		upper = strings.TrimPrefix(upper, "GMT")
		hasPrefix = true
	}

	sign := 1
	if strings.HasPrefix(upper, "-") {
		sign = -1
		upper = strings.TrimPrefix(upper, "-")
		hasPrefix = true
	} else if strings.HasPrefix(upper, "+") {
		upper = strings.TrimPrefix(upper, "+")
		hasPrefix = true
	}

	if !hasPrefix || upper == "" {
		return nil, "", fmt.Errorf("unknown or invalid timezone '%s', please use IANA format like 'Asia/Shanghai' or 'UTC'", tzName)
	}

	parts := strings.Split(upper, ":")
	if len(parts) > 2 {
		return nil, "", fmt.Errorf("unknown or invalid timezone '%s', please use IANA format like 'Asia/Shanghai' or 'UTC'", tzName)
	}

	hours, errH := strconv.Atoi(parts[0])
	if errH != nil || hours < 0 || hours > 14 {
		return nil, "", fmt.Errorf("unknown or invalid timezone '%s', hours must be between 0 and 14", tzName)
	}

	mins := 0
	if len(parts) == 2 {
		if len(parts[1]) != 2 {
			return nil, "", fmt.Errorf("unknown or invalid timezone '%s', minutes must be 2 digits", tzName)
		}
		var errM error
		mins, errM = strconv.Atoi(parts[1])
		if errM != nil || mins < 0 || mins >= 60 {
			return nil, "", fmt.Errorf("unknown or invalid timezone '%s', minutes must be between 00 and 59", tzName)
		}
	}
	if hours == 14 && mins > 0 {
		return nil, "", fmt.Errorf("unknown or invalid timezone '%s', offset out of range", tzName)
	}

	offsetSec := sign * (hours*3600 + mins*60)
	loc := time.FixedZone(tzName, offsetSec)
	return loc, tzName, nil
}

// FormatTimezoneDisplay formats a timezone label while preserving minute offsets (e.g. "UTC+05:30" or "Asia/Shanghai (UTC+8)").
func FormatTimezoneDisplay(loc *time.Location) string {
	if loc == nil {
		loc = time.Local
	}
	now := time.Now().In(loc)
	zoneName, offset := now.Zone()
	sign := "+"
	absOffset := offset
	if offset < 0 {
		sign = "-"
		absOffset = -offset
	}
	hours := absOffset / 3600
	mins := (absOffset % 3600) / 60

	var offsetStr string
	if mins != 0 {
		offsetStr = fmt.Sprintf("UTC%s%02d:%02d", sign, hours, mins)
	} else {
		offsetStr = fmt.Sprintf("UTC%s%d", sign, hours)
	}

	locName := loc.String()
	if locName == "Local" || locName == "" {
		return fmt.Sprintf("%s (%s)", zoneName, offsetStr)
	}
	if strings.Contains(strings.ToUpper(locName), strings.ToUpper(offsetStr)) || locName == "UTC" {
		return locName
	}
	if strings.HasPrefix(strings.ToUpper(locName), "UTC+") || strings.HasPrefix(strings.ToUpper(locName), "UTC-") ||
		strings.HasPrefix(locName, "+") || strings.HasPrefix(locName, "-") {
		return offsetStr
	}
	return fmt.Sprintf("%s (%s)", locName, offsetStr)
}
