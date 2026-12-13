package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/engine"
	"github.com/wasilak/nim/pkg/output"
	"github.com/wasilak/nim/pkg/style"
)

var (
	lockNamespaceFlag string
	lockOutputFlag    string
)

var lockCmd = &cobra.Command{
	Use:   "lock",
	Short: "Record installed package versions in nim.lock",
	Long: `lock writes nim.lock in the dotfiles root with the installed version of every
managed npm, cargo, go, Homebrew and App Store item. It installs nothing.

npm, cargo and go versions are enforced: an item without a version in its
manifest is installed at the locked version. Homebrew and App Store versions
are only recorded; plan warns when they differ. Entries for other namespaces
and profiles are kept.`,
	Example: `  nim lock
  nim lock update 'NpmPackages/dev[typescript]'
  nim lock verify            # exit 2 when installed versions differ`,
	SilenceUsage: true,
	Args:         cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runLockRefresh(cmd.Context(), nil)
	},
}

var lockUpdateCmd = &cobra.Command{
	Use:   "update [TARGET...]",
	Short: "Record the currently installed versions of some items",
	Long: `update re-records the installed version of the given targets (all when none
is given). It does not upgrade anything: upgrade with the package manager
(brew upgrade, npm update -g, ...) first, then run nim lock update.`,
	Example: `  brew upgrade ripgrep && nim lock update 'HomeBrewPackages/cli[ripgrep]'
  nim lock update                # every item`,
	SilenceUsage:      true,
	ValidArgsFunction: completeResourceID,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runLockRefresh(cmd.Context(), args)
	},
}

var lockVerifyCmd = &cobra.Command{
	Use:   "verify",
	Short: "Check installed versions against nim.lock (exit 2 on mismatch)",
	Example: `  nim lock verify
  nim lock verify --output json`,
	SilenceUsage: true,
	Args:         cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runLockVerify(cmd.Context())
	},
}

func init() {
	lockCmd.PersistentFlags().StringVarP(&lockNamespaceFlag, "namespace", "n", "", "Active namespace (overrides NIM_NAMESPACE)")
	lockVerifyCmd.Flags().StringVarP(&lockOutputFlag, "output", "o", "", "Output format (plain, json)")
	lockCmd.AddCommand(lockUpdateCmd, lockVerifyCmd)
	rootCmd.AddCommand(lockCmd)
}

func lockEngine(ctx context.Context) (*engine.Engine, string, error) {
	eng, err := engine.NewEngine(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("failed to initialize: %w", err)
	}
	explicit := config.ExplicitNamespace(lockNamespaceFlag)
	eng.TemplateContext.Namespace = eng.TemplateNamespace(explicit)
	return eng, eng.ActiveNamespace(explicit), nil
}

func runLockRefresh(ctx context.Context, targets []string) error {
	eng, ns, err := lockEngine(ctx)
	if err != nil {
		return err
	}
	rows, lock, _, err := eng.LockStatus(ctx, ns, targets)
	if err != nil {
		return err
	}
	changed, err := eng.RefreshLock(rows, lock, "nim "+Version)
	if err != nil {
		return err
	}
	missing := 0
	for _, r := range rows {
		if r.Installed == "" {
			missing++
		}
	}
	fmt.Println(style.Iconf(style.StyledIconSuccess, style.Success, "nim.lock: %d entries checked, %d changed", len(rows), changed))
	if missing > 0 {
		fmt.Printf("%s %d item(s) are not installed and were not recorded\n", style.Warning.Render("⚠"), missing)
	}
	return nil
}

func runLockVerify(ctx context.Context) error {
	if err := checkOutputFlag(lockOutputFlag, output.FormatPlain, output.FormatJSON); err != nil {
		return err
	}
	eng, ns, err := lockEngine(ctx)
	if err != nil {
		return err
	}
	rows, _, exists, err := eng.LockStatus(ctx, ns, nil)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("no nim.lock (create it with 'nim lock')")
	}
	var bad []engine.LockRow
	for _, r := range rows {
		if r.Locked != "" && !r.Matches() {
			bad = append(bad, r)
		}
	}
	if lockOutputFlag == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(bad); err != nil {
			return err
		}
	} else {
		for _, r := range bad {
			installed := r.Installed
			if installed == "" {
				installed = "not installed"
			}
			fmt.Printf("%s %s: installed %s, locked %s (%s)\n", style.Warning.Render("≠"), r.ID, installed, r.Locked, r.Mode)
		}
	}
	if len(bad) > 0 {
		return withExitCode(2, "%d item(s) differ from nim.lock", len(bad))
	}
	if lockOutputFlag != "json" {
		fmt.Println(style.Iconf(style.StyledIconSuccess, style.Success, "installed versions match nim.lock"))
	}
	return nil
}
