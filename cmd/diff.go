package cmd

import (
	"context"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/output"
)

var diffOutputFlag string
var diffTargetFlags []string
var diffNamespaceFlag string

var diffCmd = &cobra.Command{
	ValidArgsFunction: cobra.NoFileCompletions,
	Use:               "diff",
	SilenceUsage:      true,
	Short:             "Alias for 'plan --diff'",
	Example: `  nim diff
  nim diff -t 'ManagedFile/dotfiles[zshrc]'`,
	Long: "Show contextual diffs for what would change. Equivalent to 'nim plan --diff'.",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runDiff(cmd.Context())
	},
}

var diffInteractiveFlag bool
var diffDetailedExitFlag bool

func init() {
	diffCmd.Flags().StringVarP(&diffOutputFlag, "output", "o", "", "Output format (plain, tree, json)")
	diffCmd.Flags().StringArrayVarP(&diffTargetFlags, "target", "t", nil, "Target specific resources (Kind, Kind/Group, Kind/Group[Item], module.<name>[.Kind/Group], /regex/, or @changed|@drifted|@pending|@orphan)")
	diffCmd.Flags().StringVarP(&diffNamespaceFlag, "namespace", "n", "", "Active namespace for this invocation (overrides NIM_NAMESPACE env var)")

	diffCmd.Flags().BoolVarP(&diffInteractiveFlag, "interactive", "i", false, "Pick targets interactively (built-in fzf below the prompt); also -t '?'")
	diffCmd.Flags().BoolVar(&diffDetailedExitFlag, "detailed-exitcode", false, "Exit 0 when there are no changes, 2 when there are changes, 1 on error")
	registerTargetCompletion(diffCmd)
	rootCmd.AddCommand(diffCmd)
}

func runDiff(ctx context.Context) error {
	return runPlanApply(ctx, PlanApplyOptions{
		IsApply:          false,
		Confirm:          false,
		OutputFormat:     string(output.Format(diffOutputFlag)),
		Targets:          diffTargetFlags,
		ShowDiff:         true,
		Interactive:      diffInteractiveFlag,
		DetailedExitCode: diffDetailedExitFlag,
		Namespace:        config.ExplicitNamespace(diffNamespaceFlag),
	})
}
