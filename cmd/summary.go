package cmd

import (
	"fmt"

	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/loopie/cli/pkg/query"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var (
	summaryRange      string
	summaryFrom       string
	summaryTo         string
	summaryEnv        string
	summaryTimezone   string
	summaryOutputFlag string
	summaryJSONLFlag  bool
	summaryCSVFlag    bool
	summaryTSVFlag    bool
)

var summaryCmd = &cobra.Command{
	Use:   "summary",
	Short: "Get application traffic summary (PV, UV, duration, bounce rate)",
	Long: `Retrieve traffic overview with strong-typed fields, timezone awareness, Agent insights, and multi-format export.

Time Window Rules:
  • Compute explicit dates from the current date and pass --range YYYY-MM-DD..YYYY-MM-DD (or --from / --to) for specific dates/periods.
  • Defaults to the last 7 days (compared against the prior 7 days, days 8–14) when unspecified.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		appId, err := ResolveAppID()
		if err != nil {
			return err
		}
		client, err := RequireAuthenticatedClient()
		if err != nil {
			return err
		}

		loc, tzName, err := query.ResolveLocation(summaryTimezone)
		if err != nil {
			return exitcode.NewInvalidArgs(fmt.Sprintf("Invalid timezone: %v", err))
		}
		ianaTZ := query.ResolveIANATimezone(tzName, loc)
		dateRange, err := query.ParseDateRangeBounds(summaryRange, summaryFrom, summaryTo, loc)
		if err != nil {
			return exitcode.NewInvalidArgs(fmt.Sprintf("Invalid date range: %v", err))
		}

		// Set output format: explicit user format overrides global JSON mode.
		// Note: default --output=table must not override JSON mode set in PersistentPreRun.
		if summaryJSONLFlag {
			output.SetOutputFormat("jsonl")
		} else if summaryCSVFlag {
			output.SetOutputFormat("csv")
		} else if summaryTSVFlag {
			output.SetOutputFormat("tsv")
		} else if summaryOutputFlag != "" && summaryOutputFlag != "table" {
			// Only override global JSON mode when a non-table format is explicitly requested.
			output.SetOutputFormat(summaryOutputFlag)
		}

		res, err := client.SummaryTypedWithRange(appId, dateRange.Raw, summaryEnv, ianaTZ, dateRange)
		if err != nil {
			return err
		}

		meta := contextgen.GetContextMeta(appId)
		if meta != nil && meta["context_available"] == true {
			res.ContextMeta = meta
		}

		currentFmt := output.GetOutputFormat()
		if currentFmt == output.FormatJSON && !summaryJSONLFlag && !summaryCSVFlag && !summaryTSVFlag {
			return output.PrintJSON(res)
		}

		headers := []string{"Metric", "Value"}
		datasetRows := [][]interface{}{
			{"Pageviews (PV)", res.PV},
			{"Unique Visitors (UV)", res.UV},
			{"Avg Duration (s)", fmt.Sprintf("%.2f", res.AvgDurationSec)},
			{"Bounce Rate (%)", fmt.Sprintf("%.2f%%", res.BounceRatePct)},
		}

		if currentFmt == output.FormatCSV || currentFmt == output.FormatTSV || currentFmt == output.FormatJSONL {
			cmd.PrintErrln(res.ValueHint)
			if res.UVSource != "unique_visitors" && res.UVSource != "uv" {
				cmd.PrintErrln(query.VisitorSourceHint(res.UVSource))
			}
			return output.RenderDataset(headers, datasetRows, 0)
		}

		tzDisplay := query.FormatTimezoneDisplay(loc)
		output.PrintTextLine("📈 Traffic Overview")
		output.PrintTextLine("  App ID:   %s", appId)
		output.PrintTextLine("  Range:    %s", res.Range)
		if res.Window != nil {
			output.PrintTextLine("  Backend window: %s to %s", res.Window.Start, res.Window.End)
		}
		output.PrintTextLine("  Timezone: %s", tzDisplay)
		output.PrintTextLine("  Env:      %s\n", summaryEnv)

		if res.AgentBrief != "" {
			output.PrintTextLine("%s\n", res.AgentBrief)
		}

		_ = output.RenderDataset(headers, datasetRows, 0, output.FormatTable)
		return nil
	},
}

func init() {
	summaryCmd.Flags().StringVar(&summaryRange, "range", "7d", "Time range: default 7d (last 7d vs prior 7d), 24h, 30d, or explicit YYYY-MM-DD..YYYY-MM-DD")
	summaryCmd.Flags().StringVar(&summaryFrom, "from", "", "Explicit window start date/time (YYYY-MM-DD or RFC3339; overrides --range)")
	summaryCmd.Flags().StringVar(&summaryTo, "to", "", "Explicit window end date/time (YYYY-MM-DD or RFC3339; overrides --range)")
	summaryCmd.Flags().StringVar(&summaryEnv, "env", "production", "Environment (production, staging, development)")
	summaryCmd.Flags().StringVar(&summaryTimezone, "timezone", "", "Timezone (alias: --tz; default: auto-detected local timezone, e.g. Asia/Shanghai, UTC)")
	summaryCmd.Flags().StringVarP(&summaryOutputFlag, "output", "o", "table", "Output format (table, json, jsonl, csv, tsv)")
	summaryCmd.Flags().BoolVar(&summaryJSONLFlag, "jsonl", false, "Shortcut for --output jsonl (streaming JSON lines)")
	summaryCmd.Flags().BoolVar(&summaryCSVFlag, "csv", false, "Shortcut for --output csv")
	summaryCmd.Flags().BoolVar(&summaryTSVFlag, "tsv", false, "Shortcut for --output tsv")
	summaryCmd.Flags().SetNormalizeFunc(func(f *pflag.FlagSet, name string) pflag.NormalizedName {
		if name == "tz" {
			name = "timezone"
		}
		return pflag.NormalizedName(name)
	})
	RootCmd.AddCommand(summaryCmd)
}
