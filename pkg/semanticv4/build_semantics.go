package semanticv4

import (
	"fmt"
	"strings"

	"github.com/loopie/cli/pkg/exitcode"
)

// ApplySemanticsOptions configures gated atomic semantic persistence.
type ApplySemanticsOptions struct {
	TargetPath string
	Guard      *PathGuard
	GateInput  GateCheckInput
}

// ApplySemanticsResult captures the gate verdict and whether any file was written.
type ApplySemanticsResult struct {
	GateResult GateCheckResult `json:"gate_result"`
	Written    bool            `json:"written"`
	TargetPath string          `json:"target_path"`
	ExitCode   int             `json:"exit_code"`
	Err        error           `json:"-"`
}

// ApplySemantics runs the full gate suite BEFORE touching disk.
// On ANY gate failure or PathGuard violation, target file is NEVER modified.
func ApplySemantics(opts ApplySemanticsOptions) ApplySemanticsResult {
	res := ApplySemanticsResult{
		TargetPath: opts.TargetPath,
	}

	// 1. Validate write target against PathGuard before any work so sandbox violations return exit 13.
	if opts.Guard != nil && strings.TrimSpace(opts.TargetPath) != "" {
		if err := opts.Guard.CheckWrite(opts.TargetPath, "apply semantics target"); err != nil {
			res.ExitCode = exitcode.WriteGuardBlocked
			res.Err = err
			res.GateResult.ExitCode = exitcode.WriteGuardBlocked
			return res
		}
	}

	// 2. Run full hard gates (Schema -> Dict/Version Lock -> Conservation -> H1-H7 & D1-D3).
	gateRes := RunHardGates(opts.GateInput)
	res.GateResult = gateRes
	res.ExitCode = gateRes.ExitCode
	if !gateRes.Passed {
		res.Err = fmt.Errorf("apply semantics blocked by %d gate error(s) (exit %d)", len(gateRes.Errors), gateRes.ExitCode)
		return res
	}

	// 3. Only after 100% pass: atomically write target file.
	if strings.TrimSpace(opts.TargetPath) == "" {
		res.ExitCode = exitcode.ExitInvalidArgs
		res.Err = fmt.Errorf("apply semantics: target_path is required")
		return res
	}
	if err := AtomicWriteJSON(opts.Guard, opts.TargetPath, opts.GateInput.Document, "apply semantics"); err != nil {
		if IsPathSandboxError(err) {
			res.ExitCode = exitcode.WriteGuardBlocked
		} else {
			res.ExitCode = exitcode.ExitInvalidArgs
		}
		res.Err = err
		return res
	}
	res.Written = true

	res.ExitCode = exitcode.ExitSuccess
	return res
}
