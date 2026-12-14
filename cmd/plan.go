package cmd

import (
	"context"
	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/output"
)

var planOutputFlag string
var planTargetFlags []string
var planDiffFlag bool
var planNamespaceFlag string

// planCmd represents the plan command
var planCmd = &cobra.Command{
	ValidArgsFunction: cobra.NoFileCompletions,
	Use:               "plan",
	SilenceUsage:      true,
	Short:             "Show what would change",
	Example: `  nim plan
  nim plan -d                        # with unified diffs
  nim plan -t ManagedFile -o tree
  nim plan --detailed-exitcode       # exit 2 when there are changes (CI)`,
	Long: "Compute and display the changes that would be made without applying them. Supports plain, tree, and json outputs.",
	RunE: func(cmd *cobra.Command, args []string) error {
		return runPlan(cmd.Context())
	},
}

var planInteractiveFlag bool
var planDetailedExitFlag bool

func init() {
	planCmd.Flags().StringVarP(&planOutputFlag, "output", "o", "", "Output format (plain, tree, json)")
	planCmd.Flags().StringArrayVarP(&planTargetFlags, "target", "t", nil, "Target specific resources (Kind, Kind/Group, Kind/Group[Item], module.<name>[.Kind/Group], /regex/, or @changed|@drifted|@pending|@orphan)")
	planCmd.Flags().BoolVarP(&planDiffFlag, "diff", "d", false, "Show contextual diffs for file/package changes (unified view)")
	planCmd.Flags().StringVarP(&planNamespaceFlag, "namespace", "n", "", "Active namespace for this invocation (overrides NIM_NAMESPACE env var)")
	planCmd.Flags().BoolVarP(&planInteractiveFlag, "interactive", "i", false, "Pick targets interactively (built-in fzf below the prompt); also -t '?'")
	planCmd.Flags().BoolVar(&planDetailedExitFlag, "detailed-exitcode", false, "Exit 0 when there are no changes, 2 when there are changes, 1 on error")
	registerTargetCompletion(planCmd)
}

func runPlan(ctx context.Context) error {
	outputFormat := output.Format(planOutputFlag)
	return runPlanApply(ctx, PlanApplyOptions{
		IsApply:          false,
		Confirm:          false,
		OutputFormat:     string(outputFormat),
		Targets:          planTargetFlags,
		ShowDiff:         planDiffFlag,
		Interactive:      planInteractiveFlag,
		DetailedExitCode: planDetailedExitFlag,
		Namespace:        config.ExplicitNamespace(planNamespaceFlag),
	})
}
