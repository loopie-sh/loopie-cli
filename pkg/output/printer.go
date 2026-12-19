package output

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/loopie/cli/pkg/exitcode"
)

// OutputFormat defines the CLI output format.
type OutputFormat string

const (
	FormatTable OutputFormat = "table"
	FormatJSON  OutputFormat = "json"
	FormatJSONL OutputFormat = "jsonl"
	FormatCSV   OutputFormat = "csv"
	FormatTSV   OutputFormat = "tsv"
	FormatPlain OutputFormat = "plain"
)

var (
	jsonMode                   = false
	currentFormat OutputFormat = FormatTable
	stdout        io.Writer    = os.Stdout
	stderr        io.Writer    = os.Stderr
)

// SetOutputFormat sets the global output format.
func SetOutputFormat(raw string) {
	switch raw {
	case "json":
		currentFormat = FormatJSON
		jsonMode = true
	case "jsonl", "ndjson":
		currentFormat = FormatJSONL
		jsonMode = false
	case "csv":
		currentFormat = FormatCSV
		jsonMode = false
	case "tsv":
		currentFormat = FormatTSV
		jsonMode = false
	case "plain", "raw":
		currentFormat = FormatPlain
		jsonMode = false
	default:
		currentFormat = FormatTable
		jsonMode = false
	}
}

// GetOutputFormat returns the currently configured output format.
func GetOutputFormat() OutputFormat {
	if jsonMode {
		return FormatJSON
	}
	return currentFormat
}

// IsMachineReadable reports whether the current output format is machine-readable (JSON/JSONL/CSV/TSV).
func IsMachineReadable() bool {
	f := GetOutputFormat()
	return f == FormatJSON || f == FormatJSONL || f == FormatCSV || f == FormatTSV
}

func SetJSONMode(enabled bool) {
	jsonMode = enabled
	if enabled {
		currentFormat = FormatJSON
	} else if currentFormat == FormatJSON {
		currentFormat = FormatTable
	}
}

func IsJSONMode() bool {
	return jsonMode || currentFormat == FormatJSON
}

func IsTTY(f *os.File) bool {
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func SetWriters(out, err io.Writer) {
	stdout = out
	stderr = err
}

// marshalJSON formats as single-line JSON for non-TTY (pipes/agents) and pretty-printed JSON for TTY.
func marshalJSON(v interface{}) ([]byte, error) {
	if IsTTY(os.Stdout) {
		return json.MarshalIndent(v, "", "  ")
	}
	return json.Marshal(v)
}

// PrintJSON writes JSON-formatted data to stdout.
// Pretty-prints on TTY; outputs compact single-line JSON on non-TTY (agents/pipes).
func PrintJSON(v interface{}) error {
	var data []byte
	var err error
	switch val := v.(type) {
	case []byte:
		// Re-marshal raw JSON bytes to enforce compact single-line output when non-TTY.
		var raw interface{}
		if jsonErr := json.Unmarshal(val, &raw); jsonErr == nil {
			data, err = marshalJSON(raw)
		} else {
			data = val
		}
	case string:
		// Same handling for JSON strings.
		var raw interface{}
		if jsonErr := json.Unmarshal([]byte(val), &raw); jsonErr == nil {
			data, err = marshalJSON(raw)
		} else {
			data = []byte(val)
		}
	default:
		data, err = marshalJSON(v)
		if err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(stdout, string(data))
	return err
}

// PrintJSONLine writes a single compact JSON line to stdout (used by streaming JSONL commands).
func PrintJSONLine(v interface{}) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, string(data))
	return err
}

// ErrorEnvelope is the flat top-level CLI error envelope.
// All fields live at the top level without a nested "error" object so agents can
// parse .code, .message, and .remedy directly.
type ErrorEnvelope struct {
	OK               bool                   `json:"ok"`
	Code             string                 `json:"code"`
	Source           string                 `json:"source,omitempty"`
	Message          string                 `json:"message"`
	Remedy           string                 `json:"remedy,omitempty"`
	NextAction       string                 `json:"next_action,omitempty"`
	SuggestedCommand string                 `json:"suggested_command,omitempty"`
	ActionURL        string                 `json:"action_url,omitempty"`
	ExitCode         int                    `json:"exit_code"`
	Details          map[string]interface{} `json:"details,omitempty"`
}

// PrintError outputs a standard error envelope.
// In JSON mode, writes compact single-line JSON to stdout for agents.
// In text mode, writes human-readable error lines to stderr.
func PrintError(err error) {
	var appErr *exitcode.AppError
	if ae, ok := err.(*exitcode.AppError); ok {
		appErr = ae
	} else {
		appErr = exitcode.New("cli", "UNKNOWN_ERROR", err.Error(), exitcode.ExitInvalidArgs)
		appErr.Remedy = "If the issue persists, run `loopie doctor --json` for environment diagnostics."
	}

	if jsonMode {
		// Error envelope goes to stdout as a flat single-line JSON object.
		env := ErrorEnvelope{
			OK:               false,
			Code:             appErr.Code,
			Source:           appErr.Source,
			Message:          appErr.Message,
			Remedy:           appErr.Remedy,
			NextAction:       appErr.NextAction,
			SuggestedCommand: appErr.SuggestedCommand,
			ActionURL:        appErr.ActionURL,
			ExitCode:         appErr.ExitCode,
			Details:          appErr.Details,
		}
		// Always emit single-line JSON for direct jq/agent parsing.
		data, _ := json.Marshal(env)
		fmt.Fprintln(stdout, string(data))
	} else {
		if appErr.Code != "" {
			fmt.Fprintf(stderr, "Error [%s]: %s\n", appErr.Code, appErr.Message)
		} else {
			fmt.Fprintf(stderr, "Error: %s\n", appErr.Message)
		}
		if appErr.Remedy != "" {
			fmt.Fprintf(stderr, "Remedy: %s\n", appErr.Remedy)
		}
		if appErr.NextAction != "" {
			fmt.Fprintf(stderr, "NextAction: %s\n", appErr.NextAction)
		}
		if appErr.SuggestedCommand != "" {
			fmt.Fprintf(stderr, "Suggested: %s\n", appErr.SuggestedCommand)
		}
		if appErr.ActionURL != "" {
			fmt.Fprintf(stderr, "Action: %s\n", appErr.ActionURL)
		}
	}
}

func PrintText(format string, a ...interface{}) {
	if jsonMode {
		return
	}
	fmt.Fprintf(stdout, format, a...)
}

func PrintTextLine(format string, a ...interface{}) {
	if jsonMode {
		return
	}
	fmt.Fprintf(stdout, format+"\n", a...)
}

func PrintLog(format string, a ...interface{}) {
	if jsonMode {
		return
	}
	fmt.Fprintf(stderr, format+"\n", a...)
}
