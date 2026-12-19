package cmd

import (
	"fmt"
	"os"

	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/loopie/cli/pkg/query"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var (
	pagesRange      string
	pagesFrom       string
	pagesTo         string
	pagesTimezone   string
	pagesEnv        string
	pagesLimit      int
	pagesOutputFlag string
	pagesJSONLFlag  bool
	pagesCSVFlag    bool
	pagesTSVFlag    bool
)

var pagesCmd = &cobra.Command{
	Use:   "pages",
	Short: "Analyze top visited pages and dwell time ranking",
	Long: `Analyze top visited pages and dwell time ranking.
Use explicit --range YYYY-MM-DD..YYYY-MM-DD (or --from / --to) for specific dates; defaults to last 7d (compared against prior 7d, days 8–14).`,
	RunE: func(cmd *cobra.Command, args []string) error {
		appId, err := ResolveAppID()
		if err != nil {
			return err
		}
		client, err := RequireAuthenticatedClient()
		if err != nil {
			return err
		}

		loc, tzName, err := query.ResolveLocation(pagesTimezone)
		if err != nil {
			return exitcode.NewInvalidArgs(fmt.Sprintf("Invalid timezone: %v", err))
		}
		ianaTZ := query.ResolveIANATimezone(tzName, loc)
		dateRange, err := query.ParseDateRangeBounds(pagesRange, pagesFrom, pagesTo, loc)
		if err != nil {
			return exitcode.NewInvalidArgs(fmt.Sprintf("Invalid date range: %v", err))
		}

		// Configure output format.
		if pagesJSONLFlag {
			output.SetOutputFormat("jsonl")
		} else if pagesCSVFlag {
			output.SetOutputFormat("csv")
		} else if pagesTSVFlag {
			output.SetOutputFormat("tsv")
		} else if pagesOutputFlag != "" && pagesOutputFlag != "table" {
			output.SetOutputFormat(pagesOutputFlag)
		}

		res, err := client.PagesWithWindow(appId, dateRange.Raw, pagesEnv, ianaTZ, pagesLimit, dateRange)
		if err != nil {
			return err
		}

		if _, hasPages := res["pages"]; !hasPages {
			if dataList, ok := res["data"].([]interface{}); ok {
				res["pages"] = dataList
			}
		}

		res = contextgen.InjectContextMeta(appId, res)
		meta := query.AnnotateResult(res)

		currentFmt := output.GetOutputFormat()
		if currentFmt == output.FormatJSON && !pagesJSONLFlag && !pagesCSVFlag && !pagesTSVFlag {
			return output.PrintJSON(res)
		}

		export := currentFmt == output.FormatCSV || currentFmt == output.FormatTSV || currentFmt == output.FormatJSONL
		if export {
			cmd.PrintErrln(meta.ValueHint)
		} else {
			output.PrintTextLine("%s", meta.ValueHint)
		}
		headers := []string{"#", "Page Path", "PV", "UV", "Avg Duration (s)"}
		pagesList, _ := res["pages"].([]interface{})
		if len(pagesList) == 0 {
			if export {
				return output.RenderDataset(headers, nil, 0)
			}
			output.PrintTextLine("(No page visit data found)")
			return nil
		}

		var rows [][]interface{}
		var hasLegacyVisitors bool
		for i, item := range pagesList {
			m, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			pathStr := fmt.Sprintf("%v", m["path"])
			if pathStr == "<nil>" || pathStr == "" {
				pathStr = fmt.Sprintf("%v", m["template_id"])
			}
			pvStr := m["pv"]
			if pvStr == nil {
				pvStr = m["pageviews"]
			}
			uv, source := query.ReadVisitorCount(m)
			var legacyVisitors any
			if source != "" && source != "uv" && source != "unique_visitors" {
				legacyVisitors = uv
				uv = nil
				hasLegacyVisitors = true
			}
			durStr := m["avg_duration_s"]
			if durStr == nil {
				durStr = m["avg_session_duration_s"]
			}

			rows = append(rows, []interface{}{
				i + 1,
				pathStr,
				pvStr,
				uv,
				durStr,
				legacyVisitors,
			})
		}

		if hasLegacyVisitors {
			headers = append(headers, "Legacy Visitor Count")
		} else {
			for i := range rows {
				rows[i] = rows[i][:len(headers)]
			}
		}
		if currentFmt == output.FormatTable && output.IsTTY(os.Stdout) {
			output.PrintTextLine("Page Visit Statistics (App ID: %s, Range: %s, Top %d)", appId, pagesRange, pagesLimit)
		}

		return output.RenderDataset(headers, rows, pagesLimit)
	},
}

func init() {
	pagesCmd.Flags().StringVar(&pagesRange, "range", "7d", "Time range: default 7d (last 7d vs prior 7d), 24h, 30d, or explicit YYYY-MM-DD..YYYY-MM-DD")
	pagesCmd.Flags().StringVar(&pagesFrom, "from", "", "Explicit window start date/time (YYYY-MM-DD or RFC3339; overrides --range)")
	pagesCmd.Flags().StringVar(&pagesTo, "to", "", "Explicit window end date/time (YYYY-MM-DD or RFC3339; overrides --range)")
	pagesCmd.Flags().StringVar(&pagesTimezone, "timezone", "", "Timezone (alias: --tz; default: auto-detected local timezone)")
	pagesCmd.Flags().StringVar(&pagesEnv, "env", "production", "Target environment")
	pagesCmd.Flags().IntVar(&pagesLimit, "limit", 10, "Limit number of returned pages")
	pagesCmd.Flags().StringVarP(&pagesOutputFlag, "output", "o", "table", "Output format (table, json, jsonl, csv, tsv)")
	pagesCmd.Flags().BoolVar(&pagesJSONLFlag, "jsonl", false, "Shortcut for --output jsonl (streaming JSON lines)")
	pagesCmd.Flags().BoolVar(&pagesCSVFlag, "csv", false, "Shortcut for --output csv")
	pagesCmd.Flags().BoolVar(&pagesTSVFlag, "tsv", false, "Shortcut for --output tsv")
	pagesCmd.Flags().SetNormalizeFunc(func(f *pflag.FlagSet, name string) pflag.NormalizedName {
		if name == "tz" {
			name = "timezone"
		}
		return pflag.NormalizedName(name)
	})
	RootCmd.AddCommand(pagesCmd)
}
