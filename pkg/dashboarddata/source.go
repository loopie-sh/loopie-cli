// Package dashboarddata reads complete, bounded production event exports.
package dashboarddata

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/loopie/cli/pkg/api"
	"github.com/loopie/cli/pkg/dashboard"
	"github.com/loopie/cli/pkg/sqlguard"
)

const pageSize = 1000
const maxEvents = 20000

type eventSchema struct {
	timestamp, identity, path, environment string
	appID, userID                          bool
}

func standardEventSchema() eventSchema {
	return eventSchema{
		timestamp:   "created_at",
		identity:    "anonymous_id",
		path:        "path",
		environment: "environment",
		appID:       true,
		userID:      true,
	}
}

// Fetch is deliberately network-active: callers must invoke it only on explicit refresh.
// It returns no partial dataset on any schema, export, or decoding failure.
// Default environment is "production".
func Fetch(client *api.APIClient, appID string, start, end time.Time) (dashboard.Dataset, error) {
	return FetchEnvironment(client, appID, "production", start, end)
}

// FetchEnvironment reads complete, bounded event exports for a specified environment ("production" or "staging").
func FetchEnvironment(client *api.APIClient, appID, environment string, start, end time.Time) (dashboard.Dataset, error) {
	if client == nil || strings.TrimSpace(appID) == "" || strings.TrimSpace(appID) != appID || start.IsZero() || !start.Before(end) {
		return dashboard.Dataset{}, fmt.Errorf("dashboard export: client, app ID and a valid time window are required")
	}
	if environment == "" {
		environment = "production"
	}
	start, end = start.UTC(), end.UTC()
	schema := standardEventSchema()

	projection := fmt.Sprintf("event_id, event_type, JSONExtractString(properties, 'event_name') AS event_name, %s AS anonymous_id, toString(%s, 'UTC') AS created_at_utc, %s AS path, properties", schema.identity, schema.timestamp, schema.path)
	if schema.userID {
		projection += ", user_id"
	}
	where := fmt.Sprintf("%s = %s AND %s >= parseDateTime64BestEffort(%s, 9, 'UTC') AND %s < parseDateTime64BestEffort(%s, 9, 'UTC')", schema.environment, sqlString(environment), schema.timestamp, sqlString(start.Format(time.RFC3339Nano)), schema.timestamp, sqlString(end.Format(time.RFC3339Nano)))
	if schema.appID {
		where += " AND app_id = " + sqlString(appID)
	}
	expected, err := countEvents(client, appID, where)
	if err != nil {
		return dashboard.Dataset{}, err
	}
	if expected > maxEvents {
		return dashboard.Dataset{}, fmt.Errorf("dashboard export incomplete: more than %d events; choose a shorter window", maxEvents)
	}
	dataset := dashboard.Dataset{Events: []dashboard.Event{}, CoverageStart: start, CoverageEnd: end}
	if expected == 0 {
		dataset.Complete = true
		return dataset, nil
	}
	var previous dashboard.Event
	seen := map[string]bool{}
	for {
		condition := where
		if len(dataset.Events) > 0 {
			condition += fmt.Sprintf(" AND (%s, event_id) > (parseDateTime64BestEffort(%s, 9, 'UTC'), %s)", schema.timestamp, sqlString(previous.CreatedAt.Format(time.RFC3339Nano)), sqlString(previous.EventID))
		}
		statement := fmt.Sprintf("SELECT %s FROM events WHERE %s ORDER BY %s ASC, event_id ASC LIMIT %d", projection, condition, schema.timestamp, pageSize)
		rows, err := queryRows(client, appID, statement)
		if err != nil {
			return dashboard.Dataset{}, err
		}
		if len(rows) > pageSize {
			return dashboard.Dataset{}, fmt.Errorf("dashboard export: server exceeded page limit")
		}
		if len(dataset.Events)+len(rows) > maxEvents {
			return dashboard.Dataset{}, fmt.Errorf("dashboard export incomplete: more than %d events; choose a shorter window", maxEvents)
		}
		for _, row := range rows {
			event, err := decodeEvent(row, schema)
			if err != nil {
				return dashboard.Dataset{}, err
			}
			if event.CreatedAt.Before(start) || !event.CreatedAt.Before(end) {
				return dashboard.Dataset{}, fmt.Errorf("dashboard export: event timestamp outside requested window")
			}
			if seen[event.EventID] || (!previous.CreatedAt.IsZero() && (event.CreatedAt.Before(previous.CreatedAt) || (event.CreatedAt.Equal(previous.CreatedAt) && event.EventID <= previous.EventID))) {
				return dashboard.Dataset{}, fmt.Errorf("dashboard export incomplete: duplicate event ID or non-increasing pagination key")
			}
			seen[event.EventID] = true
			dataset.Events = append(dataset.Events, event)
			previous = event
		}
		if len(rows) < pageSize {
			if len(dataset.Events) != expected {
				return dashboard.Dataset{}, fmt.Errorf("dashboard export incomplete: expected %d events, received %d", expected, len(dataset.Events))
			}
			finalCount, err := countEvents(client, appID, where)
			if err != nil {
				return dashboard.Dataset{}, err
			}
			if finalCount != expected {
				return dashboard.Dataset{}, fmt.Errorf("dashboard export incomplete: event count changed during pagination; refresh again")
			}
			dataset.Complete = true
			return dataset, nil
		}
	}
}

func countEvents(client *api.APIClient, appID, where string) (int, error) {
	rows, err := queryRows(client, appID, "SELECT toString(count()) AS event_count FROM events WHERE "+where)
	if err != nil {
		return 0, err
	}
	if len(rows) != 1 {
		return 0, fmt.Errorf("dashboard export: missing event count")
	}
	value, ok := rows[0]["event_count"].(string)
	if !ok {
		return 0, fmt.Errorf("dashboard export: invalid event count")
	}
	count, err := strconv.Atoi(value)
	if err != nil || count < 0 {
		return 0, fmt.Errorf("dashboard export: invalid event count")
	}
	return count, nil
}

// EscapeSQLLiteral is shared with the CLI. Its numeric inference is overridden for
// this string-only contract so IDs such as "1e3" remain the original string.
func sqlString(value string) string {
	escaped := sqlguard.EscapeSQLLiteral(value)
	if !strings.HasPrefix(escaped, "'") {
		return "'" + strings.TrimSpace(value) + "'"
	}
	return escaped
}

func queryRows(client *api.APIClient, appID, statement string) ([]map[string]any, error) {
	if err := sqlguard.ValidateSQL(statement); err != nil {
		return nil, err
	}
	settings := sqlguard.BuildClickHouseSettings(30, 5000000, true)
	settings["result_overflow_mode"] = "throw"
	settings["max_result_rows"] = "1000"
	response, err := client.ExecuteSQLAdvanced(appID, statement, settings, nil)
	if err != nil {
		return nil, err
	}
	if success, exists := response["ok"]; exists && success != true {
		return nil, fmt.Errorf("dashboard export: SQL response reported failure")
	}
	for _, key := range []string{"truncated", "has_more", "incomplete"} {
		if value, ok := response[key]; ok && value != false {
			return nil, fmt.Errorf("dashboard export incomplete: response %s flag", key)
		}
	}
	columns, ok := response["columns"].([]any)
	if !ok || len(columns) == 0 {
		return nil, fmt.Errorf("dashboard export: missing SQL response columns")
	}
	names := make([]string, len(columns))
	seen := map[string]bool{}
	for i, value := range columns {
		name, ok := value.(string)
		if !ok || name == "" || seen[name] {
			return nil, fmt.Errorf("dashboard export: invalid or duplicate SQL column")
		}
		names[i], seen[name] = name, true
	}
	values, ok := response["rows"].([]any)
	if !ok {
		return nil, fmt.Errorf("dashboard export: missing SQL response rows")
	}
	rows := make([]map[string]any, 0, len(values))
	for _, value := range values {
		cells, ok := value.([]any)
		if !ok || len(cells) != len(names) {
			return nil, fmt.Errorf("dashboard export: SQL row does not match columns")
		}
		row := make(map[string]any, len(names))
		for i, name := range names {
			row[name] = cells[i]
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func decodeEvent(row map[string]any, schema eventSchema) (dashboard.Event, error) {
	var event dashboard.Event
	for key, target := range map[string]*string{"event_id": &event.EventID, "event_type": &event.EventType, "anonymous_id": &event.AnonymousID} {
		value, ok := row[key].(string)
		if !ok || strings.TrimSpace(value) == "" || strings.TrimSpace(value) != value {
			return event, fmt.Errorf("dashboard export: invalid %s", key)
		}
		*target = value
	}
	if rawPath, exists := row["path"]; !exists {
		return event, fmt.Errorf("dashboard export: invalid path")
	} else if rawPath != nil {
		pathStr, ok := rawPath.(string)
		if !ok || strings.TrimSpace(pathStr) != pathStr {
			return event, fmt.Errorf("dashboard export: invalid path")
		}
		event.Path = pathStr
	}

	if value, exists := row["user_id"]; exists && value != nil {
		text, ok := value.(string)
		if !ok {
			return event, fmt.Errorf("dashboard export: invalid user_id")
		}
		event.UserID = text
	}

	rawTS, hasTS := row["created_at_utc"]
	if !hasTS {
		rawTS = row["created_at"]
	}
	text, ok := rawTS.(string)
	if !ok {
		return event, fmt.Errorf("dashboard export: invalid event timestamp")
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999"} {
		if parsed, err := time.Parse(layout, text); err == nil {
			event.CreatedAt = parsed.UTC()
			break
		}
	}
	if event.CreatedAt.IsZero() {
		return event, fmt.Errorf("dashboard export: invalid event timestamp")
	}
	switch properties := row["properties"].(type) {
	case string:
		if err := json.Unmarshal([]byte(properties), &event.Properties); err != nil {
			return event, fmt.Errorf("dashboard export: invalid properties JSON: %w", err)
		}
	case map[string]any:
		event.Properties = properties
	default:
		return event, fmt.Errorf("dashboard export: missing or invalid properties")
	}
	if event.Properties == nil {
		return event, fmt.Errorf("dashboard export: properties must be a JSON object")
	}

	// Prefer the event_name column, then properties.event_name. Non-custom events fall back to event_type.
	if rawName, exists := row["event_name"]; exists && rawName != nil {
		nameStr, ok := rawName.(string)
		if !ok {
			return event, fmt.Errorf("dashboard export: invalid event_name")
		}
		event.EventName = strings.TrimSpace(nameStr)
	}
	if event.EventName == "" {
		if propName, ok := event.Properties["event_name"].(string); ok {
			event.EventName = strings.TrimSpace(propName)
		}
	}
	if event.EventName == "" && event.EventType != "custom" {
		event.EventName = event.EventType
	}
	if event.EventType == "custom" && strings.TrimSpace(event.EventName) == "" {
		return event, fmt.Errorf("dashboard export: custom event missing event_name")
	}

	return event, nil
}
