package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/engine"
	"github.com/wasilak/nim/pkg/output"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/style"
)

var (
	whyOutputFlag    string
	whyNamespaceFlag string
)

var whyCmd = &cobra.Command{
	Use:          "why PATH|NAME|ID",
	Short:        "Explain where a file or package comes from",
	SilenceUsage: true,
	Long: `why explains a managed item: the manifest and line that declare it, whether it
is active on this machine, its source or template, dependencies, handlers,
state and git history.

When the item has a metadata.when condition, why shows the condition and the
facts of this machine that it reads (for example custom.role=work), so you can
see at once why an item is on or off here.

The argument is a destination path (~ and symlinks are resolved), an item
name (all kinds are searched) or a resource ID.`,
	Example: `  nim why ~/.zshrc
  nim why ripgrep
  nim why 'HomeBrewPackages/cli[ripgrep]'
  nim why ripgrep --output json`,
	Args:              cobra.ExactArgs(1),
	ValidArgsFunction: completeResourceID,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := checkOutputFlag(whyOutputFlag, output.FormatPlain, output.FormatJSON); err != nil {
			return err
		}
		eng, err := engine.NewEngine(cmd.Context())
		if err != nil {
			return fmt.Errorf("failed to initialize: %w", err)
		}
		explicit := config.ExplicitNamespace(whyNamespaceFlag)
		eng.TemplateContext.Namespace = eng.TemplateNamespace(explicit)
		res, err := eng.Why(cmd.Context(), args[0], eng.ActiveNamespace(explicit))
		if err != nil {
			return err
		}
		if whyOutputFlag == "json" {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(res)
		}
		printWhy(res)
		return nil
	},
}

func init() {
	whyCmd.Flags().StringVarP(&whyOutputFlag, "output", "o", "", "Output format (plain, json)")
	whyCmd.Flags().StringVarP(&whyNamespaceFlag, "namespace", "n", "", "Active namespace (overrides NIM_NAMESPACE)")
	rootCmd.AddCommand(whyCmd)
}

// whyMachineFacts renders the facts of this machine that a condition reads.
func whyMachineFacts(mf map[string]string) string {
	paths := make([]string, 0, len(mf))
	for p := range mf {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	parts := make([]string, 0, len(paths))
	for _, p := range paths {
		parts = append(parts, p+"="+mf[p])
	}
	return strings.Join(parts, ", ")
}

func printWhy(res *engine.WhyResult) {
	if len(res.Matches) == 0 {
		fmt.Printf("%s %s\n", style.Warning.Render(res.Query+":"), res.Hint)
		return
	}
	if len(res.Matches) > 1 {
		fmt.Println(style.DimStyle.Render(fmt.Sprintf("%d matches for %q", len(res.Matches), res.Query)))
	}
	row := func(label, value string) {
		if value != "" {
			fmt.Printf("  %-14s %s\n", label+":", value)
		}
	}
	for i, m := range res.Matches {
		if i > 0 {
			fmt.Println()
		}
		fmt.Println(style.Bold.Render(resource.FormatAddress(m.Kind, m.Group, m.Item)))
		if m.OrphanOnly {
			row("status", style.Warning.Render("only in state: no manifest declares it (next apply removes it)"))
		} else if m.Active {
			row("status", style.Success.Render("active on this machine"))
		} else {
			row("status", style.Warning.Render("not active: "+m.Inactive))
		}
		row("namespace", m.Namespace)
		if m.When != "" {
			row("needs", m.When)
			row("this machine", whyMachineFacts(m.MachineFacts))
		}
		row("declared in", m.DeclaredIn)
		row("generated from", m.GeneratedFrom)
		row("template", m.TemplateSource)
		row("source file", m.SourceFile)
		row("depends on", strings.Join(m.DependsOn, ", "))
		row("needed by", strings.Join(m.Dependents, ", "))
		row("notifies", strings.Join(m.Notifies, ", "))
		state := "absent"
		if m.InState {
			state = "present"
			if m.Version != "" {
				state += ", version " + m.Version
			}
			if !m.AppliedAt.IsZero() {
				state += ", applied " + m.AppliedAt.Local().Format("2006-01-02 15:04")
			}
		}
		row("state", state)
		if m.Checksum != "" {
			row("checksum", m.Checksum[:min(12, len(m.Checksum))])
		}
		row("lock", m.LockEntry)
		row("added in", m.GitAdded)
		row("last change", m.GitLast)
	}
}
