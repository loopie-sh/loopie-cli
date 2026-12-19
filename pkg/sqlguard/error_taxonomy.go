package sqlguard

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/loopie/cli/pkg/exitcode"
)

// DiagnosticCategory classifies SQL execution errors.
type DiagnosticCategory string

const (
	CatSyntaxError     DiagnosticCategory = "SYNTAX_ERROR"
	CatColumnNotFound  DiagnosticCategory = "COLUMN_NOT_FOUND"
	CatTableNotFound   DiagnosticCategory = "TABLE_NOT_FOUND"
	CatTimeoutExceeded DiagnosticCategory = "QUERY_TIMEOUT"
	CatScanLimitOver   DiagnosticCategory = "SCAN_LIMIT_EXCEEDED"
	CatReadOnlyBlocked DiagnosticCategory = "READONLY_VIOLATION"
	CatGeneralSQLError DiagnosticCategory = "SQL_EXECUTION_ERROR"
)

// DiagnosticError is a structured SQL error with user-friendly explanations and action steps.
type DiagnosticError struct {
	Category    DiagnosticCategory `json:"category"`
	Code        string             `json:"code"`
	SummaryZh   string             `json:"summary_zh"`
	Original    string             `json:"original_error"`
	ActionSteps []string           `json:"action_steps"`
}

func (d *DiagnosticError) Error() string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("[%s] %s\n", d.Category, d.SummaryZh))
	if d.Original != "" {
		sb.WriteString(fmt.Sprintf("  Detail: %s\n", d.Original))
	}
	if len(d.ActionSteps) > 0 {
		sb.WriteString("  Actionable Next Steps:\n")
		for _, step := range d.ActionSteps {
			sb.WriteString(fmt.Sprintf("  • %s\n", step))
		}
	}
	return strings.TrimSpace(sb.String())
}

// ToAppError converts the diagnostic error into a standard CLI AppError.
func (d *DiagnosticError) ToAppError() *exitcode.AppError {
	msg := d.Error()
	exitCode := exitcode.ExitInvalidArgs
	if d.Category == CatTimeoutExceeded || d.Category == CatScanLimitOver {
		exitCode = exitcode.ExitRateLimited
	}
	return exitcode.New("clickhouse", string(d.Category), msg, exitCode)
}

// ClassifyClickHouseError diagnoses a raw ClickHouse error into plain-English guidance and next steps.
func ClassifyClickHouseError(errMsg string) *DiagnosticError {
	trimmed := strings.TrimSpace(errMsg)

	// 1. Code 62: Syntax error
	if strings.Contains(trimmed, "Code: 62") || strings.Contains(trimmed, "Syntax error") {
		return &DiagnosticError{
			Category:  CatSyntaxError,
			Code:      "DB_62",
			SummaryZh: "SQL syntax error. Check keywords, clauses, and punctuation in your query.",
			Original:  extractSnippet(trimmed),
			ActionSteps: []string{
				"Check SQL keywords for typos (e.g. SELECT, FROM, WHERE, GROUP BY).",
				"Verify that parentheses, single quotes, and aliases are balanced.",
				"Use standard ClickHouse date/time functions (e.g. toDate, toStartOfDay).",
			},
		}
	}

	// 2. Code 47: Column / identifier not found
	if strings.Contains(trimmed, "Code: 47") || strings.Contains(trimmed, "Unknown identifier") {
		colName := extractQuotedIdentifier(trimmed)
		summary := "Referenced column does not exist."
		if colName != "" {
			summary = fmt.Sprintf("Referenced column '%s' does not exist.", colName)
		}
		return &DiagnosticError{
			Category:  CatColumnNotFound,
			Code:      "DB_47",
			SummaryZh: summary,
			Original:  extractSnippet(trimmed),
			ActionSteps: []string{
				"Verify column spelling (e.g. path, template_id, timestamp, event, browser).",
				"For custom event properties, extract them with JSONExtractRaw(properties, 'key').",
				"Run `loopie pages` to inspect common dimensions captured for this project.",
			},
		}
	}

	// 3. Code 60: Table not found
	if strings.Contains(trimmed, "Code: 60") || strings.Contains(trimmed, "Table") && strings.Contains(trimmed, "doesn't exist") {
		return &DiagnosticError{
			Category:  CatTableNotFound,
			Code:      "DB_60",
			SummaryZh: "The specified table does not exist.",
			Original:  extractSnippet(trimmed),
			ActionSteps: []string{
				"Verify the table name; analytics data typically lives in `events` or `pageviews`.",
				"Run `loopie sql --query \"SHOW TABLES\"` to list available tables for your project.",
			},
		}
	}

	// 4. Code 159: Query timeout
	if strings.Contains(trimmed, "Code: 159") || strings.Contains(trimmed, "Timeout exceeded") {
		return &DiagnosticError{
			Category:  CatTimeoutExceeded,
			Code:      "DB_159",
			SummaryZh: "Query exceeded the client execution timeout and was safely aborted.",
			Original:  extractSnippet(trimmed),
			ActionSteps: []string{
				"Add a time filter to narrow the scan window (e.g. WHERE timestamp >= now() - INTERVAL 7 DAY).",
				"Avoid full-table scans or large JOINs on unindexed columns.",
				"If a multi-month aggregation is required, pass `--timeout 60s` (or `--query-timeout 60`).",
			},
		}
	}

	// 5. Code 158: Scan row limit exceeded
	if strings.Contains(trimmed, "Code: 158") || strings.Contains(trimmed, "Limit for rows to read exceeded") {
		return &DiagnosticError{
			Category:  CatScanLimitOver,
			Code:      "DB_158",
			SummaryZh: "Query exceeded the default scan guardrail (5M rows).",
			Original:  extractSnippet(trimmed),
			ActionSteps: []string{
				"Add a time-range filter to narrow the scan window (e.g. last 24h or 7d).",
				"If a full cross-period scan is needed, pass `--max-rows 0` to lift the row limit.",
			},
		}
	}

	// 6. Code 164: Read-only violation
	if strings.Contains(trimmed, "Code: 164") || strings.Contains(trimmed, "Cannot execute query in readonly mode") {
		return &DiagnosticError{
			Category:  CatReadOnlyBlocked,
			Code:      "DB_164",
			SummaryZh: "Loopie CLI runs in strict read-only mode; data mutations and setting changes are blocked.",
			Original:  extractSnippet(trimmed),
			ActionSteps: []string{
				"Only read-only analytical statements (SELECT, WITH, SHOW, DESCRIBE) are allowed.",
			},
		}
	}

	// 7. Generic fallback
	return &DiagnosticError{
		Category:  CatGeneralSQLError,
		Code:      "DB_ERR",
		SummaryZh: "SQL execution failed.",
		Original:  trimmed,
		ActionSteps: []string{
			"Check the SQL syntax, logic, and filter conditions.",
			"If using parameters, verify your `--param key=value` mappings.",
		},
	}
}

func extractSnippet(s string) string {
	lines := strings.Split(s, "\n")
	if len(lines) > 0 {
		return strings.TrimSpace(lines[0])
	}
	return s
}

func extractQuotedIdentifier(s string) string {
	re := regexp.MustCompile(`Unknown identifier '([^']+)'`)
	matches := re.FindStringSubmatch(s)
	if len(matches) > 1 {
		return matches[1]
	}
	return ""
}
