package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/loopie/cli/pkg/query"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var (
	queryMetrics    string
	queryRange      string
	queryFrom       string
	queryTo         string
	queryGrain      string
	queryGroupBy    string
	queryFilter     []string
	queryFile       string
	queryLimit      int
	queryChartType  string
	queryEnv        string
	queryTimezone   string
	queryZeroFill   bool
	queryOutputFlag string
	queryJSONLFlag  bool
	queryCSVFlag    bool
	queryTSVFlag    bool
)

var queryCmd = &cobra.Command{
	Use:   "query",
	Short: "Multi-dimensional timeseries metrics and aggregated queries",
	Long: `Query multi-dimensional analytics metrics with strong-typed contracts, automatic timezone alignment, gap-filling, and Agent insights.

Time Window Rules:
  • For specific historical dates or calendar periods (e.g. yesterday, last month), compute explicit dates from the current date and pass --range YYYY-MM-DD..YYYY-MM-DD (or --from / --to).
  • When no time window is specified, defaults to the last 7 days (compared against the prior 7 days, days 8–14).

Features:
  • Strong-typed measures, dimensions, and filter rules (=, !=, >, <, >=, <=, in).
  • Automatic local timezone inference (e.g. Asia/Shanghai) with --timezone / --tz override.
  • Gap-filling (Zero-Fill) ensuring continuous, unbroken timeseries curves.
  • Low-token Agent insights block (Peak, Trough, Shift %, Spikes).
  • Multi-format export: table, json, jsonl, csv, tsv.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		appId, err := ResolveAppID()
		if err != nil {
			return err
		}
		client, err := RequireAuthenticatedClient()
		if err != nil {
			return err
		}

		// 1. Resolve timezone.
		loc, tzName, err := query.ResolveLocation(queryTimezone)
		if err != nil {
			return exitcode.NewInvalidArgs(fmt.Sprintf("Invalid timezone: %v", err))
		}

		// 2. Parse date range (explicit --from/--to or --range YYYY-MM-DD..YYYY-MM-DD, default 7d).
		dateRange, err := query.ParseDateRangeBounds(queryRange, queryFrom, queryTo, loc)
		if err != nil {
			return exitcode.NewInvalidArgs(fmt.Sprintf("Invalid date range: %v", err))
		}

		// 3. Parse filter rules.
		var filterRules []query.FilterRule
		for _, f := range queryFilter {
			rule, err := query.ParseFilterRule(f)
			if err != nil {
				return exitcode.NewInvalidArgs(fmt.Sprintf("Failed to parse filter '%s': %v", f, err))
			}
			filterRules = append(filterRules, *rule)
		}

		// 4. Normalize time grain (unknown grain fails with exit code 2).
		grain, err := query.ParseGrain(queryGrain)
		if err != nil {
			return err
		}
		if strings.EqualFold(queryRange, "all") && !cmd.Flags().Changed("grain") {
			grain = query.GrainNone
		}

		// 5. Split measures.
		var measures []string
		for _, m := range strings.Split(queryMetrics, ",") {
			if trimmed := strings.TrimSpace(m); trimmed != "" {
				measures = append(measures, trimmed)
			}
		}

		// 6. Build strongly typed query definition.
		qDef := &query.QueryDefinition{
			AppID:     appId,
			Env:       queryEnv,
			Measures:  measures,
			TimeGrain: grain,
			DateRange: dateRange,
			Filters:   filterRules,
			Timezone:  tzName,
			Limit:     queryLimit,
			ChartType: queryChartType,
			ZeroFill:  queryZeroFill,
		}
		if queryGroupBy != "" {
			qDef.Dimensions = []string{queryGroupBy}
		}

		// Load external JSON query definition if specified.
		if queryFile != "" {
			data, err := os.ReadFile(queryFile)
			if err != nil {
				return exitcode.NewInvalidArgs(fmt.Sprintf("Query config file not found: %s", queryFile))
			}
			if err := json.Unmarshal(data, qDef); err != nil {
				return exitcode.NewInvalidArgs(fmt.Sprintf("Failed to parse query config file (%s): %v", queryFile, err))
			}
		}

		// 7. Set output format (default "table" must not override global JSON mode).
		if queryJSONLFlag {
			output.SetOutputFormat("jsonl")
		} else if queryCSVFlag {
			output.SetOutputFormat("csv")
		} else if queryTSVFlag {
			output.SetOutputFormat("tsv")
		} else if queryOutputFlag != "" && queryOutputFlag != "table" {
			output.SetOutputFormat(queryOutputFlag)
		}

		// 8. Execute analytics query.
		res, err := client.QueryAnalyticsTyped(appId, qDef)
		if err != nil {
			return err
		}

		// Attach context metadata and semantic diagnostics (version-aware decoding, policy gap, and drift alerts).
		meta := contextgen.GetContextMeta(appId)
		if meta != nil && meta["context_available"] == true {
			res.ContextMeta = meta
		}
		if bundles, _, bErr := contextgen.LoadArchivedBundles(".", appId); bErr == nil {
			query.EnrichAnalyticsResponseWithSemantics(res, bundles, query.DriftDetectionConfig{})
		}

		// 9. Handle machine-readable JSON output.
		currentFmt := output.GetOutputFormat()
		if currentFmt == output.FormatJSON && !queryJSONLFlag && !queryCSVFlag && !queryTSVFlag {
			return output.PrintJSON(res)
		}

		// 10. Handle streaming tabular formats (CSV / TSV / JSONL).
		if currentFmt == output.FormatCSV || currentFmt == output.FormatTSV || currentFmt == output.FormatJSONL {
			for _, panel := range res.Panels {
				cmd.PrintErrf("%s: %s\n", panel.Title, panel.ValueHint)
			}
			if len(res.Panels) == 0 {
				cmd.PrintErrln(res.ValueHint)
			}
			hasDim := len(qDef.Dimensions) > 0 && qDef.Dimensions[0] != ""
			hasCurrency := false
			for _, p := range res.Panels {
				for _, pt := range p.Data {
					if !hasDim {
						if d, ok := pt.Dimensions["dimension"]; ok && d != nil && fmt.Sprintf("%v", d) != "" {
							hasDim = true
						}
					}
					if !hasCurrency {
						if c, ok := pt.Dimensions["currency"]; ok && c != nil && strings.TrimSpace(fmt.Sprintf("%v", c)) != "" {
							hasCurrency = true
						}
					}
				}
			}

			var headers []string
			var rows [][]interface{}
			dimHeader := "dimension"
			if len(qDef.Dimensions) > 0 && qDef.Dimensions[0] != "" {
				dimHeader = qDef.Dimensions[0]
			}
			headers = []string{"panel", "metric", "timestamp"}
			if hasDim {
				headers = append(headers, dimHeader)
			}
			if hasCurrency {
				headers = append(headers, "currency")
			}
			headers = append(headers, "value")

			for _, p := range res.Panels {
				for _, pt := range p.Data {
					row := []interface{}{p.Title, p.Metric, pt.Timestamp}
					if hasDim {
						dimVal := pt.Timestamp
						if d, ok := pt.Dimensions["dimension"]; ok && d != nil && fmt.Sprintf("%v", d) != "" {
							dimVal = fmt.Sprintf("%v", d)
						}
						row = append(row, dimVal)
					}
					if hasCurrency {
						curVal := "-"
						if c, ok := pt.Dimensions["currency"]; ok && c != nil && strings.TrimSpace(fmt.Sprintf("%v", c)) != "" {
							curVal = strings.ToUpper(strings.TrimSpace(fmt.Sprintf("%v", c)))
						}
						row = append(row, curVal)
					}
					row = append(row, pt.Value)
					rows = append(rows, row)
				}
			}
			return output.RenderDataset(headers, rows, 0)
		}

		// 11. Default terminal presentation (Table + Agent Brief).
		tzDisplay := query.FormatTimezoneDisplay(loc)
		output.PrintTextLine("📊 Metrics Query Overview")
		output.PrintTextLine("  App ID:   %s", appId)
		output.PrintTextLine("  Range:    %s", res.Range)
		if res.Window != nil {
			output.PrintTextLine("  Backend window: %s to %s", res.Window.Start, res.Window.End)
		}
		output.PrintTextLine("  Timezone: %s", tzDisplay)
		output.PrintTextLine("  Env:      %s | Grain: %s\n", queryEnv, grain)

		if len(res.Panels) == 0 {
			output.PrintTextLine("%s", res.ValueHint)
			output.PrintTextLine("(No matching analytics data retrieved)")
			return nil
		}

		for idx, p := range res.Panels {
			output.PrintTextLine("─── [%d] %s (%s) ───", idx+1, p.Title, p.Metric)
			output.PrintTextLine("%s", p.ValueHint)
			if p.Insights != nil && p.Insights.AgentBrief != "" {
				output.PrintTextLine("%s\n", p.Insights.AgentBrief)
			}

			if len(p.Data) > 0 {
				hasDim := false
				hasCurrency := false
				for _, pt := range p.Data {
					if !hasDim {
						if d, ok := pt.Dimensions["dimension"]; ok && d != nil && fmt.Sprintf("%v", d) != "" {
							hasDim = true
						}
					}
					if !hasCurrency {
						if c, ok := pt.Dimensions["currency"]; ok && c != nil && strings.TrimSpace(fmt.Sprintf("%v", c)) != "" {
							hasCurrency = true
						}
					}
				}

				headers := []string{"#", "Timestamp"}
				if hasDim {
					headers = append(headers, "Dimension")
				}
				if hasCurrency {
					headers = append(headers, "Currency")
				}
				headers = append(headers, fmt.Sprintf("Value (%s)", p.Metric))

				var rows [][]interface{}
				for i, pt := range p.Data {
					row := []interface{}{i + 1, pt.Timestamp}
					if hasDim {
						dimVal := "-"
						if d, ok := pt.Dimensions["dimension"]; ok && d != nil {
							dimVal = fmt.Sprintf("%v", d)
						}
						row = append(row, dimVal)
					}
					if hasCurrency {
						curVal := "-"
						if c, ok := pt.Dimensions["currency"]; ok && c != nil && strings.TrimSpace(fmt.Sprintf("%v", c)) != "" {
							curVal = strings.ToUpper(strings.TrimSpace(fmt.Sprintf("%v", c)))
						}
						row = append(row, curVal)
					}
					row = append(row, pt.Value)
					rows = append(rows, row)
				}
				_ = output.RenderDataset(headers, rows, queryLimit, output.FormatTable)
				output.PrintTextLine("")
			}
		}

		if res.SemanticDiagnostics != nil {
			diag := res.SemanticDiagnostics
			output.PrintTextLine("─── Semantic Diagnostics ───")
			output.PrintTextLine("  Semantic Bound:    %.0f | Unbound Native: %.0f | Policy Gap: %.0f",
				diag.ThreeState.SemanticBoundClicks,
				diag.ThreeState.UnboundNativeClicks,
				diag.ThreeState.PolicyGapClicks,
			)
			if diag.AmbiguousVersionCount > 0 {
				output.PrintTextLine("  Ambiguous Version: %d event(s) without context_version conflicted across historical dictionaries", diag.AmbiguousVersionCount)
			}
			if diag.HasPolicyGap && diag.PolicyGapNotice != "" {
				output.PrintTextLine("  ⚠️  %s", diag.PolicyGapNotice)
			}
			if diag.DriftAlert != nil && diag.DriftAlert.Triggered {
				output.PrintTextLine("  ⚠️  %s (unresolved=%.1f%%, baseline=%.1f%%)",
					diag.DriftAlert.Message,
					diag.DriftAlert.CurrentUnresolvedRatio*100,
					diag.DriftAlert.BaselineUnresolvedRatio*100,
				)
				if diag.DriftAlert.SuggestedCommand != "" {
					output.PrintTextLine("      Suggested: %s", diag.DriftAlert.SuggestedCommand)
				}
			}
			output.PrintTextLine("")
		}

		return nil
	},
}

func init() {
	queryCmd.Flags().StringVar(&queryMetrics, "metrics", "pageviews", "Comma-separated metric names (e.g. pv, uv, pageviews)")
	queryCmd.Flags().StringVar(&queryRange, "range", "7d", "Time range: default 7d (last 7d vs prior 7d), 24h, 30d, or explicit YYYY-MM-DD..YYYY-MM-DD")
	queryCmd.Flags().StringVar(&queryFrom, "from", "", "Explicit window start date/time (YYYY-MM-DD or RFC3339; overrides --range)")
	queryCmd.Flags().StringVar(&queryTo, "to", "", "Explicit window end date/time (YYYY-MM-DD or RFC3339; overrides --range)")
	queryCmd.Flags().StringVar(&queryGrain, "grain", "day", "Time granularity (1m, 5m, 1h, 1d, 1w, 1M)")
	queryCmd.Flags().StringVar(&queryGroupBy, "group-by", "", "Group-by dimension field (e.g. path, browser, os)")
	queryCmd.Flags().StringArrayVar(&queryFilter, "filter", []string{}, "Filter conditions (supports =, !=, >, <, >=, <=, in)")
	queryCmd.Flags().StringVar(&queryFile, "file", "", "Path to external JSON query definition file")
	queryCmd.Flags().IntVar(&queryLimit, "limit", 30, "Limit number of returned records per panel")
	queryCmd.Flags().StringVar(&queryChartType, "chart-type", "line", "Chart type (line, bar, pie)")
	queryCmd.Flags().StringVar(&queryEnv, "env", "production", "Target environment (production, staging, development)")
	queryCmd.Flags().StringVar(&queryTimezone, "timezone", "", "Timezone (alias: --tz; default: auto-detected local timezone, e.g. Asia/Shanghai, UTC)")
	queryCmd.Flags().BoolVarP(&queryZeroFill, "zero-fill", "z", true, "Automatically zero-fill missing time intervals for smooth timeseries")
	queryCmd.Flags().StringVarP(&queryOutputFlag, "output", "o", "table", "Output format (table, json, jsonl, csv, tsv)")
	queryCmd.Flags().BoolVar(&queryJSONLFlag, "jsonl", false, "Shortcut for --output jsonl (streaming JSON lines)")
	queryCmd.Flags().BoolVar(&queryCSVFlag, "csv", false, "Shortcut for --output csv")
	queryCmd.Flags().BoolVar(&queryTSVFlag, "tsv", false, "Shortcut for --output tsv")
	queryCmd.Flags().SetNormalizeFunc(func(f *pflag.FlagSet, name string) pflag.NormalizedName {
		switch name {
		case "metric":
			name = "metrics"
		case "tz":
			name = "timezone"
		}
		return pflag.NormalizedName(name)
	})
	RootCmd.AddCommand(queryCmd)
}
