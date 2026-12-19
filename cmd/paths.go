package cmd

import (
	"encoding/json"
	"fmt"

	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/loopie/cli/pkg/query"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var (
	pathsRange    string
	pathsFrom     string
	pathsTo       string
	pathsTimezone string
	pathsEnv      string
)

var pathsCmd = &cobra.Command{
	Use:   "paths",
	Short: "Analyze user navigation paths and flow transitions",
	Long: `Analyze user navigation paths and flow transitions.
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

		loc, tzName, err := query.ResolveLocation(pathsTimezone)
		if err != nil {
			return exitcode.NewInvalidArgs(fmt.Sprintf("Invalid timezone: %v", err))
		}
		ianaTZ := query.ResolveIANATimezone(tzName, loc)
		dateRange, err := query.ParseDateRangeBounds(pathsRange, pathsFrom, pathsTo, loc)
		if err != nil {
			return exitcode.NewInvalidArgs(fmt.Sprintf("Invalid date range: %v", err))
		}

		res, err := client.PathsWithWindow(appId, dateRange.Raw, pathsEnv, ianaTZ, dateRange)
		if err != nil {
			return err
		}

		res = contextgen.InjectContextMeta(appId, res)

		meta := query.AnnotateResult(res)
		if output.IsJSONMode() {
			return output.PrintJSON(res)
		}

		output.PrintTextLine("%s", meta.ValueHint)
		output.PrintTextLine("User Navigation Flow Analysis (App ID: %s, Range: %s)", appId, pathsRange)

		// 1. Entry Pages
		entryItems, ok := res["top_entry_pages"].([]interface{})
		if !ok || len(entryItems) == 0 {
			entryItems, _ = res["entry_pages"].([]interface{})
		}
		if len(entryItems) > 0 {
			output.PrintTextLine("\nTop Entry Pages:")
			for i, e := range entryItems {
				if i >= 5 {
					break
				}
				if m, ok := e.(map[string]interface{}); ok {
					path := m["path"]
					if path == nil {
						path = m["page"]
					}
					count := m["sessions"]
					if count == nil {
						count = m["count"]
					}
					share := ""
					if s, ok := m["share"].(float64); ok {
						share = fmt.Sprintf(" (%.1f%%)", s*100)
					}
					output.PrintTextLine("  [%d] %v (%v sessions%s)", i+1, path, count, share)
				}
			}
		}

		// 2. Exit Pages
		exitItems, ok := res["top_exit_pages"].([]interface{})
		if !ok || len(exitItems) == 0 {
			exitItems, _ = res["exit_pages"].([]interface{})
		}
		if len(exitItems) > 0 {
			output.PrintTextLine("\nTop Exit Pages:")
			for i, e := range exitItems {
				if i >= 5 {
					break
				}
				if m, ok := e.(map[string]interface{}); ok {
					path := m["path"]
					if path == nil {
						path = m["page"]
					}
					count := m["sessions"]
					if count == nil {
						count = m["count"]
					}
					share := ""
					if s, ok := m["share"].(float64); ok {
						share = fmt.Sprintf(" (%.1f%%)", s*100)
					}
					output.PrintTextLine("  [%d] %v (%v exits%s)", i+1, path, count, share)
				}
			}
		}

		// 3. Transitions
		transItems, ok := res["top_transitions"].([]interface{})
		if !ok || len(transItems) == 0 {
			transItems, _ = res["transitions"].([]interface{})
		}
		if len(transItems) > 0 {
			output.PrintTextLine("\nTop Transitions:")
			for i, p := range transItems {
				if i >= 8 {
					break
				}
				if m, ok := p.(map[string]interface{}); ok {
					from := m["from_path"]
					if from == nil {
						from = m["from"]
					}
					to := m["to_path"]
					if to == nil {
						to = m["to"]
					}
					count := m["sessions"]
					if count == nil {
						count = m["count"]
					}
					output.PrintTextLine("  [%d] %v -> %v (%v transitions)", i+1, from, to, count)
				}
			}
		} else if pathsList, ok := res["paths"].([]interface{}); ok && len(pathsList) > 0 {
			output.PrintTextLine("\nTop Paths:")
			for i, p := range pathsList {
				if i >= 8 {
					break
				}
				if m, ok := p.(map[string]interface{}); ok {
					from := m["entry_path"]
					if from == nil {
						from = m["from"]
					}
					to := m["exit_path"]
					if to == nil {
						to = m["to"]
					}
					count := m["session_count"]
					if count == nil {
						count = m["sessions"]
					}
					output.PrintTextLine("  [%d] %v -> %v (%v sessions)", i+1, from, to, count)
				}
			}
		} else {
			b, _ := json.MarshalIndent(res, "", "  ")
			output.PrintTextLine("%s", string(b))
		}

		return nil
	},
}

func init() {
	pathsCmd.Flags().StringVar(&pathsRange, "range", "7d", "Time range: default 7d (last 7d vs prior 7d), 24h, 30d, or explicit YYYY-MM-DD..YYYY-MM-DD")
	pathsCmd.Flags().StringVar(&pathsFrom, "from", "", "Explicit window start date/time (YYYY-MM-DD or RFC3339; overrides --range)")
	pathsCmd.Flags().StringVar(&pathsTo, "to", "", "Explicit window end date/time (YYYY-MM-DD or RFC3339; overrides --range)")
	pathsCmd.Flags().StringVar(&pathsTimezone, "timezone", "", "Timezone (alias: --tz; default: auto-detected local timezone)")
	pathsCmd.Flags().StringVar(&pathsEnv, "env", "production", "Target environment")
	pathsCmd.Flags().SetNormalizeFunc(func(f *pflag.FlagSet, name string) pflag.NormalizedName {
		if name == "tz" {
			name = "timezone"
		}
		return pflag.NormalizedName(name)
	})
	RootCmd.AddCommand(pathsCmd)
}
