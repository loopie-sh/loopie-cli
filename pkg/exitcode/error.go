package exitcode

import "fmt"

// AppError is the standard CLI error envelope, serialized as top-level JSON fields.
type AppError struct {
	Source           string                 `json:"source"`                      // "cli" or "upstream"
	Code             string                 `json:"code"`                        // Machine-readable code, e.g. "AUTH_REQUIRED", "INVALID_ARGS"
	Message          string                 `json:"message"`                     // Concise error message
	Remedy           string                 `json:"remedy,omitempty"`            // Suggested next step to resolve the error
	NextAction       string                 `json:"next_action,omitempty"`       // Machine-readable next action code, e.g. "PROMPT_USER_FOR_SECRET"
	SuggestedCommand string                 `json:"suggested_command,omitempty"` // Suggested command for an agent to run directly
	ActionURL        string                 `json:"action_url,omitempty"`        // URL guiding the user to complete the action
	ExitCode         int                    `json:"exit_code"`                   // Corresponding exit code (2-8, 10-13)
	Details          map[string]interface{} `json:"details,omitempty"`           // Optional structured diagnostic details
}

func (e *AppError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("[%s] %s", e.Code, e.Message)
	}
	return e.Message
}

func New(source, code, message string, exitCode int, actionURL ...string) *AppError {
	url := ""
	if len(actionURL) > 0 {
		url = actionURL[0]
	}
	return &AppError{
		Source:    source,
		Code:      code,
		Message:   message,
		ActionURL: url,
		ExitCode:  exitCode,
	}
}

// NewWithRemedy creates a standard AppError with a remediation hint.
func NewWithRemedy(source, code, message, remedy string, exitCode int, actionURL ...string) *AppError {
	e := New(source, code, message, exitCode, actionURL...)
	e.Remedy = remedy
	return e
}

func NewInvalidArgs(message string, actionURL ...string) *AppError {
	e := New("cli", "INVALID_ARGS", message, ExitInvalidArgs, actionURL...)
	e.Remedy = "Check command arguments and run `loopie <command> --help` for usage."
	e.SuggestedCommand = "loopie --help"
	return e
}

func NewFileNotFound(message string, actionURL ...string) *AppError {
	e := New("cli", "FILE_NOT_FOUND", message, ExitInvalidArgs, actionURL...)
	e.Remedy = "Verify the file path exists in the current workspace and retry."
	return e
}

func NewAuthRequired(message string, actionURL ...string) *AppError {
	url := "https://loopie.one/settings/api-keys"
	if len(actionURL) > 0 && actionURL[0] != "" {
		url = actionURL[0]
	}
	e := New("cli", "AUTH_REQUIRED", message, ExitAuthRequired, url)
	e.Remedy = "Run `loopie auth set --secret-stdin` to configure your Access Secret, or set the LOOPIE_ACCESS_SECRET environment variable."
	e.NextAction = "PROMPT_USER_FOR_SECRET"
	e.SuggestedCommand = "loopie auth set --secret-stdin"
	return e
}

func NewRateLimited(message string, actionURL ...string) *AppError {
	e := New("upstream", "RATE_LIMITED", message, ExitRateLimited, actionURL...)
	e.Remedy = "Rate limit exceeded. Wait about 60 seconds and try again."
	return e
}

func NewNetworkError(message string, actionURL ...string) *AppError {
	e := New("cli", "NETWORK_ERROR", message, ExitNetworkError, actionURL...)
	e.Remedy = "Check your network connection or specify a reachable Loopie endpoint via --api-url."
	return e
}

func NewUpstreamError(message string, actionURL ...string) *AppError {
	e := New("upstream", "UPSTREAM_ERROR", message, ExitUpstreamError, actionURL...)
	e.Remedy = "Upstream service error. Try again later or check https://status.loopie.one."
	return e
}

func NewEnvUnavailable(message string, actionURL ...string) *AppError {
	e := New("cli", "ENV_UNAVAILABLE", message, ExitEnvUnavailable, actionURL...)
	e.Remedy = "Run `loopie doctor --json` for detailed environment diagnostics."
	e.NextAction = "RUN_DOCTOR"
	e.SuggestedCommand = "loopie doctor --json"
	return e
}

func NewInstallFailed(message string, actionURL ...string) *AppError {
	e := New("cli", "INSTALL_FAILED", message, ExitInstallFailed, actionURL...)
	e.Remedy = "Check your network connection and retry installation, or download the latest release manually."
	e.NextAction = "RETRY_INSTALL"
	e.SuggestedCommand = "loopie upgrade"
	return e
}

func NewConservationImbalance(message string, details ...map[string]interface{}) *AppError {
	e := New("cli", "ACCOUNTING_IMBALANCE", message, ConservationImbalance)
	e.Remedy = "Inspect the conservation ledger to ensure silent_skipped=0 and expected == processed + silent_skipped, then retry."
	e.NextAction = "FIX_CONSERVATION_LEDGER"
	e.SuggestedCommand = "loopie context generate --json"
	if len(details) > 0 {
		e.Details = details[0]
	}
	return e
}

func NewDictVersionDrift(message string, details ...map[string]interface{}) *AppError {
	e := New("cli", "DICT_VERSION_MISMATCH", message, DictVersionDrift)
	e.Remedy = "Re-run `loopie context generate` to refresh the semantic dictionary version lock before submitting."
	e.NextAction = "REGENERATE_EVIDENCE_WITH_CURRENT_DICT"
	e.SuggestedCommand = "loopie context generate --json"
	if len(details) > 0 {
		e.Details = details[0]
	}
	return e
}

func NewHardGateBlocked(message string, details ...map[string]interface{}) *AppError {
	e := New("cli", "GATE_VIOLATION", message, HardGateBlocked)
	e.Remedy = "Fix the hard-gate validation errors and re-run `loopie context apply --file <semantic.json>`."
	e.NextAction = "FIX_SEMANTIC_GATES"
	e.SuggestedCommand = "loopie context apply --file <semantic.json> --json"
	if len(details) > 0 {
		e.Details = details[0]
	}
	return e
}

func NewWriteGuardBlocked(message string, details ...map[string]interface{}) *AppError {
	e := New("cli", "WRITE_GUARD_FAILED", message, WriteGuardBlocked)
	e.Remedy = "Check the target write path and read-only sandbox root; writing to read-only source trees or out-of-bounds paths is forbidden."
	e.NextAction = "FIX_WRITE_GUARD_BOUNDARY"
	if len(details) > 0 {
		e.Details = details[0]
	}
	return e
}

// DescribeExitCode returns the canonical machine code and human-readable label for an exit code.
func DescribeExitCode(code int) (machineCode string, label string) {
	switch code {
	case ExitSuccess:
		return "OK", "Success"
	case ExitInvalidArgs:
		return "INVALID_ARGS", "Invalid arguments or syntax error"
	case ExitAuthRequired:
		return "AUTH_REQUIRED", "Missing or invalid access secret"
	case ExitRateLimited:
		return "RATE_LIMITED", "Rate limit exceeded"
	case ExitNetworkError:
		return "NETWORK_ERROR", "Network connection error"
	case ExitUpstreamError:
		return "UPSTREAM_ERROR", "Upstream service error"
	case ExitEnvUnavailable:
		return "ENV_UNAVAILABLE", "Environment or dependency unavailable"
	case ExitInstallFailed:
		return "INSTALL_FAILED", "Installation or upgrade failed"
	case ConservationImbalance:
		return "ACCOUNTING_IMBALANCE", "Conservation ledger imbalance"
	case DictVersionDrift:
		return "DICT_VERSION_MISMATCH", "Dictionary version lock mismatch"
	case HardGateBlocked:
		return "GATE_VIOLATION", "Blocked by hard gate"
	case WriteGuardBlocked:
		return "WRITE_GUARD_FAILED", "Blocked by write guard"
	default:
		return "UNKNOWN_ERROR", "Unknown error"
	}
}
