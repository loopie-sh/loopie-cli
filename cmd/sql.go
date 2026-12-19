package cmd

import (
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"

	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/loopie/cli/pkg/sqlguard"
	"github.com/spf13/cobra"
)

var (
	sqlQueryFlag    string
	sqlAliasFlag    string
	sqlStdinFlag    bool
	sqlOutputFlag   string
	sqlJSONLFlag    bool
	sqlCSVFlag      bool
	sqlTSVFlag      bool
	sqlTimeoutFlag  int
	sqlMaxRowsFlag  int64
	sqlDisplayLimit int
	sqlParamsFlag   []string
)

var sqlCmd = &cobra.Command{
	Use:   "sql [query_string]",
	Short: "Execute read-only SQL queries against ClickHouse with client safety guardrails",
	Long: `Execute read-only analytical SQL queries against ClickHouse.

Guards & Features:
  • Enforces read-only statements (SELECT, WITH, SHOW, DESCRIBE, EXPLAIN).
  • Blocks destructive operations (DROP, ALTER, TRUNCATE, DELETE, INSERT, etc.).
  • Defends against multi-statement SQL injection attacks.
  • Injects default protection quotas (30s execution timeout, 5,000,000 scanned rows limit).
  • Supports parameter binding via --param key=value (:key or {key} syntax in SQL).
  • Multi-format streaming export: --output table|json|jsonl|csv|tsv, or --csv, --jsonl, --tsv.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		appId, err := ResolveAppID()
		if err != nil {
			return err
		}
		client, err := RequireAuthenticatedClient()
		if err != nil {
			return err
		}

		queryStr := sqlQueryFlag
		if queryStr == "" {
			queryStr = sqlAliasFlag
		}
		if queryStr == "" && len(args) > 0 {
			queryStr = strings.Join(args, " ")
		}

		if sqlStdinFlag {
			data, err := io.ReadAll(os.Stdin)
			if err == nil {
				piped := strings.TrimSpace(string(data))
				if piped != "" {
					queryStr = piped
				}
			}
		}

		if strings.TrimSpace(queryStr) == "" {
			return exitcode.NewInvalidArgs("SQL query string cannot be empty. Pass --query \"SELECT ...\" or pipe via --stdin.")
		}

		// 1. Bind parameters first, then run client SQL guardrails on the final boundSQL.
		paramsMap, err := sqlguard.ParseParamFlags(sqlParamsFlag)
		if err != nil {
			return exitcode.NewInvalidArgs(fmt.Sprintf("Failed to parse --param flags: %v", err))
		}
		boundSQL, err := sqlguard.BindParameters(queryStr, paramsMap)
		if err != nil {
			return exitcode.NewInvalidArgs(fmt.Sprintf("Failed to bind query parameters: %v", err))
		}
		if err := sqlguard.ValidateSQL(boundSQL); err != nil {
			return err
		}

		// 2. Build ClickHouse safety settings and HTTP timeout (avoid shadowing root --timeout).
		execTimeoutSec := sqlTimeoutFlag
		timeoutDuration := time.Duration(execTimeoutSec) * time.Second
		if cmd.Flags().Changed("timeout") {
			if timeoutFlag <= 0 {
				execTimeoutSec = 0
				timeoutDuration = -1 // Disable 30s HTTP timeout when --timeout 0 is passed explicitly.
			} else {
				timeoutDuration = timeoutFlag
				if !cmd.Flags().Changed("query-timeout") {
					execTimeoutSec = int(math.Ceil(timeoutFlag.Seconds()))
				}
			}
		} else if cmd.Flags().Changed("query-timeout") {
			if sqlTimeoutFlag <= 0 {
				execTimeoutSec = 0
				timeoutDuration = -1
			} else {
				execTimeoutSec = sqlTimeoutFlag
				timeoutDuration = time.Duration(sqlTimeoutFlag) * time.Second
			}
		}

		settings := sqlguard.BuildClickHouseSettings(execTimeoutSec, sqlMaxRowsFlag, true)

		// 3. Set output format (default "table" must not override global JSON mode).
		if sqlJSONLFlag {
			output.SetOutputFormat("jsonl")
		} else if sqlCSVFlag {
			output.SetOutputFormat("csv")
		} else if sqlTSVFlag {
			output.SetOutputFormat("tsv")
		} else if sqlOutputFlag != "" && sqlOutputFlag != "table" {
			output.SetOutputFormat(sqlOutputFlag)
		}

		// 4. Execute SQL and measure latency (parameters are already bound locally).
		res, err := client.ExecuteSQLAdvanced(appId, boundSQL, settings, nil, timeoutDuration)
		if err != nil {
			return err
		}

		// Return raw JSON when --json or FormatJSON is active without streaming flags.
		if output.GetOutputFormat() == output.FormatJSON && !sqlJSONLFlag && !sqlCSVFlag && !sqlTSVFlag {
			return output.PrintJSON(res)
		}

		// Extract column headers and rows.
		rawCols, _ := res["columns"].([]interface{})
		rawRows, _ := res["rows"].([]interface{})

		var headers []string
		for _, col := range rawCols {
			headers = append(headers, fmt.Sprintf("%v", col))
		}

		var datasetRows [][]interface{}
		for _, rowItem := range rawRows {
			if rowArr, ok := rowItem.([]interface{}); ok {
				datasetRows = append(datasetRows, rowArr)
			} else {
				datasetRows = append(datasetRows, []interface{}{rowItem})
			}
		}

		// Print execution summary line in interactive table mode.
		if output.GetOutputFormat() == output.FormatTable && output.IsTTY(os.Stdout) {
			elapsed, _ := res["elapsed_ms"]
			output.PrintTextLine("Query completed in %v ms | Rows returned: %d\n", elapsed, len(datasetRows))
		}

		if len(datasetRows) == 0 && len(headers) == 0 {
			output.PrintTextLine("(Query returned 0 rows)")
			return nil
		}

		return output.RenderDataset(headers, datasetRows, sqlDisplayLimit)
	},
}

func init() {
	sqlCmd.Flags().StringVarP(&sqlQueryFlag, "query", "q", "", "SQL query string")
	sqlCmd.Flags().StringVar(&sqlAliasFlag, "sql", "", "SQL query string (alias)")
	sqlCmd.Flags().BoolVar(&sqlStdinFlag, "stdin", false, "Read SQL query from standard input")
	sqlCmd.Flags().StringVarP(&sqlOutputFlag, "output", "o", "table", "Output format (table, json, jsonl, csv, tsv, plain)")
	sqlCmd.Flags().BoolVar(&sqlJSONLFlag, "jsonl", false, "Shortcut for --output jsonl (stream line-by-line JSON)")
	sqlCmd.Flags().BoolVar(&sqlCSVFlag, "csv", false, "Shortcut for --output csv")
	sqlCmd.Flags().BoolVar(&sqlTSVFlag, "tsv", false, "Shortcut for --output tsv (tab-separated)")
	sqlCmd.Flags().IntVar(&sqlTimeoutFlag, "query-timeout", 30, "Maximum ClickHouse execution timeout in seconds (0 to disable)")
	sqlCmd.Flags().Int64Var(&sqlMaxRowsFlag, "max-rows", 5000000, "Maximum scanned rows guardrail (0 for unlimited)")
	sqlCmd.Flags().IntVar(&sqlDisplayLimit, "limit", 100, "Display rows limit in table mode (0 to show all rows)")
	sqlCmd.Flags().StringArrayVar(&sqlParamsFlag, "param", []string{}, "Parameterized query binding (e.g. --param date=2026-09-01)")
	RootCmd.AddCommand(sqlCmd)
}
