package exitcode

import "testing"

func TestExitCodes_10To13(t *testing.T) {
	if ConservationImbalance != 10 || ExitAccountingImbalance != 10 {
		t.Fatalf("ConservationImbalance = %d, want 10", ConservationImbalance)
	}
	if DictVersionDrift != 11 || ExitDictVersionMismatch != 11 {
		t.Fatalf("DictVersionDrift = %d, want 11", DictVersionDrift)
	}
	if HardGateBlocked != 12 || ExitGateViolation != 12 {
		t.Fatalf("HardGateBlocked = %d, want 12", HardGateBlocked)
	}
	if WriteGuardBlocked != 13 || ExitWriteGuardFailed != 13 {
		t.Fatalf("WriteGuardBlocked = %d, want 13", WriteGuardBlocked)
	}

	cases := []struct {
		err      *AppError
		wantCode string
		wantExit int
	}{
		{NewConservationImbalance("imbalance"), "ACCOUNTING_IMBALANCE", 10},
		{NewDictVersionDrift("drift"), "DICT_VERSION_MISMATCH", 11},
		{NewHardGateBlocked("blocked"), "GATE_VIOLATION", 12},
		{NewWriteGuardBlocked("sandbox"), "WRITE_GUARD_FAILED", 13},
	}
	for _, tc := range cases {
		if tc.err.Code != tc.wantCode || tc.err.ExitCode != tc.wantExit {
			t.Fatalf("got (%s, %d), want (%s, %d)", tc.err.Code, tc.err.ExitCode, tc.wantCode, tc.wantExit)
		}
		mc, label := DescribeExitCode(tc.wantExit)
		if mc != tc.wantCode || label == "" {
			t.Fatalf("DescribeExitCode(%d) = (%q, %q), want (%q, non-empty)", tc.wantExit, mc, label, tc.wantCode)
		}
	}
}
