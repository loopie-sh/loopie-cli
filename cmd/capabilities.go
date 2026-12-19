package cmd

import (
	"sort"
	"strings"

	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/output"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type ArgumentDef struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	Default     string   `json:"default,omitempty"`
	Values      []string `json:"values,omitempty"`
	Description string   `json:"description,omitempty"`
}

type CommandDef struct {
	Name         string        `json:"name"`
	Description  string        `json:"description"`
	AuthRequired bool          `json:"auth_required"`
	Aliases      []string      `json:"aliases,omitempty"`
	Arguments    []ArgumentDef `json:"arguments"`
}

type CapabilitiesResponse struct {
	Schema          string          `json:"$schema"`
	CLIVersion      string          `json:"cli_version"`
	ProtocolVersion int             `json:"protocol_version"`
	Features        map[string]bool `json:"features"`
	GlobalFlags     []ArgumentDef   `json:"global_flags,omitempty"`
	Commands        []CommandDef    `json:"commands"`
}

var authRequiredCommandSet = map[string]bool{
	"summary":             true,
	"schema":              true,
	"query":               true,
	"pages":               true,
	"paths":               true,
	"heatmap":             true,
	"sql":                 true,
	"apps list":           true,
	"apps bind":           true,
	"apps delete":         true,
	"apps update":         true,
	"auth whoami":         true,
	"auth secret":         true,
	"context push":        true,
	"context pull":        true,
	"dashboard refresh":   true,
}

func mapPflagType(t string) string {
	switch t {
	case "bool":
		return "boolean"
	case "int", "int64", "uint", "uint64":
		return "integer"
	case "stringArray", "stringSlice":
		return "array"
	case "duration":
		return "duration"
	default:
		return "string"
	}
}

func collectFlags(fs *pflag.FlagSet) []ArgumentDef {
	if fs == nil {
		return []ArgumentDef{}
	}
	var args []ArgumentDef
	fs.VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" {
			return
		}
		defVal := f.DefValue
		if defVal == "[]" {
			defVal = ""
		}
		args = append(args, ArgumentDef{
			Name:        f.Name,
			Type:        mapPflagType(f.Value.Type()),
			Required:    false,
			Default:     defVal,
			Description: f.Usage,
		})
	})
	if args == nil {
		return []ArgumentDef{}
	}
	return args
}

func collectCommandsFromCobra(root *cobra.Command) []CommandDef {
	var defs []CommandDef
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c == nil || c.Hidden || c.Name() == "help" || c.Name() == "completion" {
			return
		}
		if c != root && (c.RunE != nil || c.Run != nil) {
			name := strings.TrimSpace(strings.TrimPrefix(c.CommandPath(), root.Name()))
			defs = append(defs, CommandDef{
				Name:         name,
				Description:  c.Short,
				AuthRequired: authRequiredCommandSet[name],
				Aliases:      c.Aliases,
				Arguments:    collectFlags(c.NonInheritedFlags()),
			})
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(root)
	sort.Slice(defs, func(i, j int) bool {
		return defs[i].Name < defs[j].Name
	})
	return defs
}

var capabilitiesCmd = &cobra.Command{
	Use:   "capabilities",
	Short: "Output machine-readable CLI capability metadata and parameter catalog",
	RunE: func(cmd *cobra.Command, args []string) error {
		resp := CapabilitiesResponse{
			Schema:          "https://loopie.one/schema/cli/capabilities.v1.json",
			CLIVersion:      config.Version,
			ProtocolVersion: 1,
			Features: map[string]bool{
				"local_project_dashboard": true,
				"ast_scanning":            true,
				"context_generation":      true,
				"taxonomy_inference":      true,
				"offline_auth_status":     true,
				"stdin_auth":              true,
				"native_binary":           true,
			},
			GlobalFlags: collectFlags(RootCmd.PersistentFlags()),
			Commands:    collectCommandsFromCobra(RootCmd),
		}

		if output.IsJSONMode() {
			return output.PrintJSON(resp)
		}

		output.PrintTextLine("Loopie CLI v%s Capabilities (Protocol v%d)", resp.CLIVersion, resp.ProtocolVersion)
		output.PrintTextLine("Commands count: %d", len(resp.Commands))
		for _, c := range resp.Commands {
			output.PrintTextLine("  • %-24s %s", c.Name, c.Description)
		}
		return nil
	},
}

func init() {
	RootCmd.AddCommand(capabilitiesCmd)
}
