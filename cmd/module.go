package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/engine"
	"github.com/wasilak/nim/pkg/output"
	"github.com/wasilak/nim/pkg/style"
)

var (
	moduleListOutputFlag   string
	moduleUpdateOutputFlag string
)

var moduleCmd = &cobra.Command{
	Use:   "module",
	Short: "List and update modules",
	Long: `A module is a directory or a git repository with the layout of the dotfiles
root. A Module manifest declares it. Git modules are pinned to a commit in
nim.lock and kept in ~/.nim/modules.`,
}

var moduleListCmd = &cobra.Command{
	Use:          "list",
	Short:        "List the modules, their sources and pinned commits",
	SilenceUsage: true,
	Long: `list shows every declared module, nested ones indented: source, ref, the commit
pinned in nim.lock and whether that commit is in the local cache. It reads
nim.lock and the cache only; it never fetches and never writes.`,
	Example: `  nim module list
  nim module list --output json`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runModuleList(cmd.Context(), moduleListOutputFlag)
	},
}

var moduleUpdateCmd = &cobra.Command{
	Use:          "update [MODULE...]",
	Short:        "Move git modules to the tip of their ref and pin the new commit",
	SilenceUsage: true,
	Long: `update fetches the tip of the ref of each git module (all of them, or the named
ones), shows the commits since the pinned one and writes the new commit to
nim.lock. A module is named by address (module.corp-certs) or path (team.git).
Local modules (path: sources) are skipped: nim does not pin them.`,
	Example: `  nim module update
  nim module update module.corp-certs
  nim module update team.git --output json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runModuleUpdate(cmd.Context(), args, moduleUpdateOutputFlag)
	},
}

func init() {
	moduleListCmd.Flags().StringVarP(&moduleListOutputFlag, "output", "o", "", "Output format (plain, json)")
	moduleUpdateCmd.Flags().StringVarP(&moduleUpdateOutputFlag, "output", "o", "", "Output format (plain, json)")
	moduleCmd.AddCommand(moduleListCmd, moduleUpdateCmd)
	rootCmd.AddCommand(moduleCmd)
}

func moduleEngine(ctx context.Context) (*engine.Engine, error) {
	eng, err := engine.NewEngine(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize: %w", err)
	}
	return eng, nil
}

func runModuleList(ctx context.Context, format string) error {
	if err := checkOutputFlag(format, output.FormatPlain, output.FormatJSON); err != nil {
		return err
	}
	eng, err := moduleEngine(ctx)
	if err != nil {
		return err
	}
	infos, errs := eng.ListModules(ctx)
	if format == string(output.FormatJSON) {
		if infos == nil {
			infos = []engine.ModuleInfo{}
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(infos)
	}
	printModuleTable(infos)
	for _, e := range errs {
		fmt.Fprintf(os.Stderr, "%s %v\n", style.Warning.Render("Warning:"), e)
	}
	return nil
}

func printModuleTable(infos []engine.ModuleInfo) {
	if len(infos) == 0 {
		fmt.Println("No modules declared.")
		return
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "MODULE\tSOURCE\tREF\tLOCKED\tCACHED\tREPLACED")
	for _, m := range infos {
		locked, cached := "-", "-"
		if !m.Local && !m.Replaced {
			locked = "not pinned"
			if m.SHA != "" {
				locked, cached = shortSHA(m.SHA), yesNo(m.Cached)
			}
		}
		ref := m.Ref
		if ref == "" {
			ref = "-"
		}
		fmt.Fprintf(w, "%s%s\t%s\t%s\t%s\t%s\t%s\n", strings.Repeat("  ", m.Depth), m.Address, m.Source, ref, locked, cached, replacedCell(m))
	}
	_ = w.Flush()
}

func runModuleUpdate(ctx context.Context, names []string, format string) error {
	if err := checkOutputFlag(format, output.FormatPlain, output.FormatJSON); err != nil {
		return err
	}
	eng, err := moduleEngine(ctx)
	if err != nil {
		return err
	}
	updates, updErr := eng.UpdateModules(ctx, names)
	if format == string(output.FormatJSON) {
		if updates == nil {
			updates = []engine.ModuleUpdate{}
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(updates); err != nil {
			return err
		}
		return updErr
	}
	for _, u := range updates {
		switch {
		case u.Skipped != "":
			fmt.Printf("%s: %s, skipped\n", u.Address, u.Skipped)
		case u.Old == u.New:
			fmt.Printf("%s: up to date at %s\n", u.Address, shortSHA(u.New))
		case u.Old == "":
			fmt.Printf("%s: pinned at %s\n", u.Address, shortSHA(u.New))
		default:
			fmt.Printf("%s: %s -> %s\n", u.Address, shortSHA(u.Old), shortSHA(u.New))
			for _, l := range u.Log {
				fmt.Printf("  %s\n", l)
			}
			if u.LogErr != "" {
				fmt.Printf("  (commit log not available: %s)\n", u.LogErr)
			}
		}
	}
	return updErr
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// replacedCell shows "yes" and the replacing directory, or "no".
func replacedCell(m engine.ModuleInfo) string {
	if !m.Replaced {
		return "no"
	}
	return "yes (" + m.ReplacedBy + ")"
}
