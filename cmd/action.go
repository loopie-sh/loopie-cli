package cmd

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/spf13/cobra"
)

type ActionDef struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Category   string   `json:"category"`
	Suffix     string   `json:"suffix,omitempty"`
	Prompt     string   `json:"prompt,omitempty"`
	Steps      []string `json:"steps,omitempty"`
	Commands   []string `json:"commands,omitempty"`
	Foundation string   `json:"foundation,omitempty"`
	Source     string   `json:"source,omitempty"`
}

type ActionsFile struct {
	Actions []ActionDef `json:"actions"`
}

var loadedActions []ActionDef

func LoadActions() []ActionDef {
	if len(loadedActions) > 0 {
		return loadedActions
	}
	var f ActionsFile
	if err := json.Unmarshal(assets.ActionsJSON, &f); err == nil {
		loadedActions = f.Actions
	}
	return loadedActions
}

// FindSimilarActions returns action IDs whose normalized ID or title matches the query.
func FindSimilarActions(id string, all []ActionDef) []string {
	norm := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(id, "-", ""), "_", ""))
	var res []string
	for _, a := range all {
		aNorm := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(a.ID, "-", ""), "_", ""))
		if strings.Contains(aNorm, norm) || strings.Contains(norm, aNorm) || strings.Contains(strings.ToLower(a.Title), strings.ToLower(id)) {
			res = append(res, a.ID)
			if len(res) >= 3 {
				break
			}
		}
	}
	return res
}

var actionCmd = &cobra.Command{
	Use:   "action [action_id]",
	Short: "Catalog and fuzzy search for canonical analytics actions",
	RunE: func(cmd *cobra.Command, args []string) error {
		actions := LoadActions()
		rawId := ""
		if len(args) > 0 && args[0] != "list" {
			rawId = args[0]
		}

		if rawId == "" || (len(args) > 0 && args[0] == "list") {
			type ActionSummary struct {
				ID       string   `json:"id"`
				Title    string   `json:"title"`
				Category string   `json:"category"`
				Commands []string `json:"commands"`
			}
			var list []ActionSummary
			for _, a := range actions {
				list = append(list, ActionSummary{
					ID:       a.ID,
					Title:    a.Title,
					Category: a.Category,
					Commands: a.Commands,
				})
			}

			resp := map[string]interface{}{
				"ok":      true,
				"total":   len(actions),
				"actions": list,
			}

			if output.IsJSONMode() {
				return output.PrintJSON(resp)
			}

			output.PrintTextLine("Loopie Analytics Actions Catalog (%d scenarios available):\n", len(actions))
			var categoryOrder []string
			grouped := make(map[string][]ActionDef)
			for _, a := range actions {
				if _, exists := grouped[a.Category]; !exists {
					categoryOrder = append(categoryOrder, a.Category)
				}
				grouped[a.Category] = append(grouped[a.Category], a)
			}
			for _, cat := range categoryOrder {
				items := grouped[cat]
				output.PrintTextLine("  [%s]:", cat)
				for _, item := range items {
					output.PrintTextLine("    • %-28s - %s", item.ID, item.Title)
				}
				output.PrintTextLine("")
			}
			output.PrintTextLine("Usage: loopie action <action_id> [--json]")
			return nil
		}

		targetId := strings.ToLower(strings.TrimSpace(rawId))
		var matched *ActionDef
		for _, a := range actions {
			if strings.ToLower(a.ID) == targetId {
				matched = &a
				break
			}
		}

		if matched == nil {
			suggestions := FindSimilarActions(targetId, actions)
			msg := fmt.Sprintf("Action preset '%s' not found.", rawId)
			if len(suggestions) > 0 {
				msg += fmt.Sprintf(" Did you mean: %s?", strings.Join(suggestions, ", "))
			}
			return exitcode.NewInvalidArgs(msg)
		}

		resp := map[string]interface{}{
			"ok":     true,
			"action": matched,
		}

		if output.IsJSONMode() {
			return output.PrintJSON(resp)
		}

		output.PrintTextLine("[%s] %s", matched.ID, matched.Title)
		output.PrintTextLine("Category: %s", matched.Category)
		if matched.Suffix != "" {
			output.PrintTextLine("Tags: %s", matched.Suffix)
		}
		output.PrintTextLine("\nExecution Steps:")
		for _, s := range matched.Steps {
			output.PrintTextLine("  %s", s)
		}
		if len(matched.Commands) > 0 {
			output.PrintTextLine("\nRecommended Commands:")
			for _, c := range matched.Commands {
				output.PrintTextLine("  $ %s", c)
			}
		}
		if matched.Foundation != "" {
			output.PrintTextLine("\nTheoretical Foundation:\n  %s", matched.Foundation)
		}
		if matched.Source != "" {
			output.PrintTextLine("\nReference Source:\n  %s", matched.Source)
		}
		return nil
	},
}

func init() {
	RootCmd.AddCommand(actionCmd)
}
