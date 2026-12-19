package cmd

import (
	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/loopie/cli/pkg/query"
	"github.com/spf13/cobra"
)

var (
	heatmapTemplate string
	heatmapEnv      string
	heatmapDomHash  string
)

var heatmapCmd = &cobra.Command{
	Use:   "heatmap",
	Short: "Display page click heatmap and skeleton visualization",
	RunE: func(cmd *cobra.Command, args []string) error {
		appId, err := ResolveAppID()
		if err != nil {
			return err
		}
		client, err := RequireAuthenticatedClient()
		if err != nil {
			return err
		}

		templateId := heatmapTemplate
		if templateId == "" && len(args) > 0 {
			templateId = args[0]
		}
		if templateId == "" {
			return exitcode.NewInvalidArgs("Specify target page template ID via --template <id>")
		}

		res, err := client.Heatmap(appId, templateId, heatmapEnv, heatmapDomHash)
		if err != nil {
			return err
		}

		res = contextgen.InjectContextMeta(appId, res)

		// Support both current backend fields (total_clicks / preview.url / points_sample) and legacy aliases (clicks_total / skeleton_svg_url / elements).
		if _, ok := res["total_clicks"]; !ok {
			if v, ok2 := res["clicks_total"]; ok2 {
				res["total_clicks"] = v
			}
		}
		if _, ok := res["clicks_total"]; !ok {
			if v, ok2 := res["total_clicks"]; ok2 {
				res["clicks_total"] = v
			}
		}
		if _, ok := res["skeleton_svg_url"]; !ok {
			if prev, ok2 := res["preview"].(map[string]interface{}); ok2 {
				if u, ok3 := prev["url"].(string); ok3 && u != "" {
					res["skeleton_svg_url"] = u
				}
			}
		}

		meta := query.AnnotateResult(res)
		if output.IsJSONMode() {
			return output.PrintJSON(res)
		}

		output.PrintTextLine("%s", meta.ValueHint)
		output.PrintTextLine("Page Heatmap Analysis (Template: %v, DOM Hash: %v)", res["template_id"], res["dom_hash"])
		if svgURL, ok := res["skeleton_svg_url"].(string); ok && svgURL != "" {
			output.PrintTextLine("Skeleton SVG preview URL: %s", svgURL)
		}
		output.PrintTextLine("Total clicks: %v\n", res["total_clicks"])
		items, _ := res["elements"].([]interface{})
		if len(items) == 0 {
			items, _ = res["points_sample"].([]interface{})
		}
		if len(items) > 0 {
			output.PrintTextLine("Top Clicked Elements:")
			for i, el := range items {
				if m, ok := el.(map[string]interface{}); ok {
					label := m["label"]
					if label == nil {
						label = m["target_signature"]
					}
					selector := m["selector"]
					if selector == nil {
						selector = m["target_signature"]
					}
					clicks := m["clicks"]
					if clicks == nil {
						clicks = m["count"]
					}
					output.PrintTextLine("[%d] Element: %v (Selector: %v)", i+1, label, selector)
					if clicks != nil {
						output.PrintTextLine("    Clicks: %v | Position: (%v, %v)", clicks, m["x_pct"], m["y_pct"])
					} else {
						output.PrintTextLine("    Position: (%v, %v)", m["x_pct"], m["y_pct"])
					}
				}
			}
		} else {
			output.PrintTextLine("(No click data found for this template)")
		}

		return nil
	},
}

func init() {
	heatmapCmd.Flags().StringVar(&heatmapTemplate, "template", "", "Page template identifier")
	heatmapCmd.Flags().StringVar(&heatmapEnv, "env", "production", "Target environment (production, staging, development)")
	heatmapCmd.Flags().StringVar(&heatmapDomHash, "dom-hash", "", "DOM structure hash")
	RootCmd.AddCommand(heatmapCmd)
}
