package cmd

import (
	"fmt"
	"strings"

	"github.com/loopie/cli/pkg/output"
	"github.com/loopie/cli/pkg/query"
	"github.com/spf13/cobra"
)

var schemaCmd = &cobra.Command{
	Use:     "schema [app_id]",
	Aliases: []string{"dimensions", "meta"},
	Short:   "Inspect available analytics metrics, dimensions, and filter operators",
	Long: `Inspect available analytics metrics, dimensions, and filter operators for the application.

Metadata-Driven Three-Step Query SOP:
  1. loopie apps list
  2. loopie schema [app_id]
  3. loopie query --metrics <metric> --filter <field>=<value>`,
	RunE: func(cmd *cobra.Command, args []string) error {
		var appId string
		if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
			appId = strings.TrimSpace(args[0])
		} else {
			var err error
			appId, err = ResolveAppID()
			if err != nil {
				return err
			}
		}

		client, err := RequireAuthenticatedClient()
		if err != nil {
			return err
		}

		res, err := client.GetAppMetadata(appId)
		if err != nil {
			return err
		}

		if output.IsJSONMode() {
			res["cli_uv_definition"] = query.UnifiedUVDefinition
			return output.PrintJSON(res)
		}

		renderSchemaOutput(appId, res)
		return nil
	},
}

func renderSchemaOutput(appId string, res map[string]interface{}) {
	output.PrintTextLine("================================================================================")
	output.PrintTextLine("📊 Loopie Application Metadata & Data Schema")
	output.PrintTextLine("   App ID: %s", appId)
	output.PrintTextLine("================================================================================\n")

	// 1. Available Metrics
	if metrics, ok := res["metrics"].([]interface{}); ok && len(metrics) > 0 {
		output.PrintTextLine("📈 Available Metrics (%d):", len(metrics))
		var headers = []string{"Metric Key", "Name / Label", "Description", "Chart"}
		var rows [][]string
		for _, item := range metrics {
			if m, ok := item.(map[string]interface{}); ok {
				key := fmt.Sprintf("%v", m["key"])
				label := fmt.Sprintf("%v", m["label"])
				desc := fmt.Sprintf("%v", m["description"])
				if key == "unique_visitors" {
					desc = query.UnifiedUVDefinition
				}
				chart := fmt.Sprintf("%v", m["default_chart_type"])
				if chart == "<nil>" || chart == "" {
					chart = "-"
				}
				rows = append(rows, []string{key, label, desc, chart})
			}
		}
		output.RenderTable(headers, rows)
		output.PrintTextLine("")
	}

	// 2. Dimensions & Filterable Fields
	if dims, ok := res["dimensions"].([]interface{}); ok && len(dims) > 0 {
		output.PrintTextLine("🔍 Dimensions & Filterable Fields (%d):", len(dims))
		var headers = []string{"Dimension Key", "Name / Label", "Description"}
		var rows [][]string
		for _, item := range dims {
			if d, ok := item.(map[string]interface{}); ok {
				key := fmt.Sprintf("%v", d["key"])
				label := fmt.Sprintf("%v", d["label"])
				desc := fmt.Sprintf("%v", d["description"])
				rows = append(rows, []string{key, label, desc})
			}
		}
		output.RenderTable(headers, rows)
		output.PrintTextLine("")
	}

	// 3. Supported Filter Operators
	if ops, ok := res["filter_operators"].([]interface{}); ok && len(ops) > 0 {
		var opDetails []string
		for _, opItem := range ops {
			if op, ok := opItem.(map[string]interface{}); ok {
				opDetails = append(opDetails, fmt.Sprintf("%v (%v: %v)", op["key"], op["label"], op["description"]))
			} else {
				opDetails = append(opDetails, fmt.Sprintf("%v", opItem))
			}
		}
		output.PrintTextLine("⚡ Supported Filter Operators:")
		for _, od := range opDetails {
			output.PrintTextLine("   • %s", od)
		}
		output.PrintTextLine("")
	}

	// 4. Quick Action Example
	output.PrintTextLine("💡 Quick Action Example:")
	output.PrintTextLine("   loopie query --app-id %s --metrics pageviews --range 7d --filter country=CN\n", appId)
}

func init() {
	RootCmd.AddCommand(schemaCmd)
}
