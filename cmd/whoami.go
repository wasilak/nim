package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/engine"
	"github.com/wasilak/nim/pkg/output"
	"github.com/wasilak/nim/pkg/profiles"
	"github.com/wasilak/nim/pkg/style"
)

var (
	whoamiFactsFlag  bool
	whoamiOutputFlag string
)

var whoamiCmd = &cobra.Command{
	ValidArgsFunction: cobra.NoFileCompletions,
	Use:               "whoami",
	Short:             "Show the active profile, why it was chosen, and machine facts",
	SilenceUsage:      true,
	Example: `  nim whoami
  nim whoami --facts
  nim whoami --output json
  nim --profile work whoami`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := checkOutputFlag(whoamiOutputFlag, output.FormatPlain, output.FormatJSON); err != nil {
			return err
		}
		eng, err := engine.NewEngine(cmd.Context())
		if err != nil {
			return fmt.Errorf("failed to initialize: %w", err)
		}
		explicit := config.ExplicitNamespace("")
		return printWhoami(eng.TemplateContext, explicit, eng.ActiveNamespace(explicit))
	},
}

func init() {
	whoamiCmd.Flags().BoolVar(&whoamiFactsFlag, "facts", false, "Also print every machine fact")
	whoamiCmd.Flags().StringVarP(&whoamiOutputFlag, "output", "o", "", "Output format (plain, json)")
	rootCmd.AddCommand(whoamiCmd)
}

// whoamiOutput is the JSON shape of nim whoami.
type whoamiOutput struct {
	profiles.Result
	Namespace         string         `json:"namespace_filter"`
	ExplicitNamespace string         `json:"explicit_namespace,omitempty"`
	Facts             map[string]any `json:"facts,omitempty"`
}

func printWhoami(tctx *config.TemplateContext, explicitNS, activeNS string) error {
	r := tctx.ProfileInfo
	out := whoamiOutput{Result: r, Namespace: activeNS, ExplicitNamespace: explicitNS}
	if whoamiFactsFlag {
		out.Facts = tctx.Facts.Flatten()
	}
	if whoamiOutputFlag == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}

	if r.Source == profiles.SourceNone {
		fmt.Printf("%s no profile (no %s, no --profile, no NIM_PROFILE)\n", style.Bold.Render("Profile:"), profiles.FileName)
	} else {
		fmt.Printf("%s %s\n", style.Bold.Render("Profile:"), style.Success.Render(r.Primary))
		fmt.Printf("%s %s\n", style.Bold.Render("Chosen by:"), describeSource(r))
		if len(r.Active) > 1 {
			fmt.Printf("%s %s\n", style.Bold.Render("Active set:"), strings.Join(r.Active, ", "))
		}
	}
	ns := activeNS
	if explicitNS != "" {
		ns += style.DimStyle.Render(" (explicit --namespace/NIM_NAMESPACE)")
	}
	fmt.Printf("%s %s\n", style.Bold.Render("Namespace filter:"), ns)

	if whoamiFactsFlag {
		fmt.Println()
		fmt.Println(style.Bold.Render("Facts:"))
		flat := tctx.Facts.Flatten()
		for _, k := range tctx.Facts.Keys() {
			fmt.Printf("  %s = %v\n", k, flat[k])
		}
	}
	return nil
}

func describeSource(r profiles.Result) string {
	switch r.Source {
	case profiles.SourceFlag:
		return "--profile flag"
	case profiles.SourceEnv:
		return "NIM_PROFILE"
	case profiles.SourceRule:
		return "rule " + r.Rule
	case profiles.SourceDefault:
		return "default (no rule matched)"
	}
	return string(r.Source)
}
