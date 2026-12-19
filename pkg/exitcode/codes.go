package exitcode

const (
	ExitSuccess        = 0
	ExitInvalidArgs    = 2
	ExitAuthRequired   = 3
	ExitRateLimited    = 4
	ExitNetworkError   = 5
	ExitUpstreamError  = 6
	ExitEnvUnavailable = 7
	ExitInstallFailed  = 8

	// Semantic v4 / Lab dedicated exit codes (10..13).
	ConservationImbalance = 10
	DictVersionDrift      = 11
	HardGateBlocked       = 12
	WriteGuardBlocked     = 13

	// CLI contract aliases matching cli_contract_v4_and_lab.md §4.
	ExitAccountingImbalance = ConservationImbalance
	ExitDictVersionMismatch = DictVersionDrift
	ExitGateViolation       = HardGateBlocked
	ExitWriteGuardFailed    = WriteGuardBlocked
)
