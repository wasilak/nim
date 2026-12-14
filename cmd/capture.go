package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/capture"
	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/diff"
	"github.com/wasilak/nim/pkg/engine"
	"github.com/wasilak/nim/pkg/providers"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/style"
	"github.com/wasilak/nim/pkg/ui"
)

var (
	captureDryRun    bool
	captureYes       bool
	captureGitAdd    bool
	captureCommit    bool
	captureMessage   string
	captureNamespace string
)

var captureCmd = &cobra.Command{
	Use:          "capture PATH|ID",
	Short:        "Copy local edits of a managed file back into the dotfiles repo",
	SilenceUsage: true,
	Long: `capture is the reverse of apply: it writes the current destination content
back into the source.

  sourceFile (template: false)  the source file is replaced
  source: | (inline)             the block in the manifest is rewritten in place
  template: true / generator     literal template text is patched; parts that
                                 come from {{ ... }} are reported with the
                                 template line and the values.yaml key

Ignored regions and lines (nim:ignore-*) are never copied into the repo.`,
	Example: `  nim capture ~/.zshrc
  nim capture 'ManagedFile/git[/Users/me/.gitconfig]' --dry-run
  nim capture ~/.zshrc --yes --git-add --commit -m "zsh: add alias"`,
	Args:              cobra.ExactArgs(1),
	ValidArgsFunction: completeResourceID,
	RunE: func(cmd *cobra.Command, args []string) error {
		if captureCommit && captureMessage == "" {
			return fmt.Errorf("--commit needs -m MESSAGE")
		}
		return runCapture(cmd.Context(), args[0])
	},
}

func init() {
	captureCmd.Flags().BoolVar(&captureDryRun, "dry-run", false, "Show the changes, write nothing")
	captureCmd.Flags().BoolVarP(&captureYes, "yes", "y", false, "Write without asking")
	captureCmd.Flags().BoolVar(&captureGitAdd, "git-add", false, "Stage the changed files in the dotfiles repo")
	captureCmd.Flags().BoolVar(&captureCommit, "commit", false, "Commit the changed files (never pushes); needs -m")
	captureCmd.Flags().StringVarP(&captureMessage, "message", "m", "", "Commit message for --commit")
	captureCmd.Flags().StringVarP(&captureNamespace, "namespace", "n", "", "Active namespace (overrides NIM_NAMESPACE)")
	rootCmd.AddCommand(captureCmd)
}

// captureTargets returns the ManagedFile items that query names: a
// destination path, a Kind/Group ID (every file) or a Kind/Group[Item] ID.
func captureTargets(resources []resource.Resource, query string) ([]capture.Input, error) {
	var path string
	if strings.HasPrefix(query, "/") || strings.HasPrefix(query, "~") || strings.HasPrefix(query, ".") {
		path = query
		if strings.HasPrefix(path, "~") {
			if home, err := os.UserHomeDir(); err == nil {
				path = home + path[1:]
			}
		}
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		if real, err := filepath.EvalSymlinks(path); err == nil {
			path = real
		}
	}
	var out []capture.Input
	for _, r := range resources {
		if r.GetKind() != resource.KindManagedFile {
			continue
		}
		g := r.ToGroup()
		for _, it := range g.Items {
			id := resource.FormatAddress(g.Kind, g.Name, it.Name)
			match := false
			if path != "" {
				dest := it.Name
				if real, err := filepath.EvalSymlinks(dest); err == nil {
					dest = real
				}
				match = dest == path
			} else if rid, err := resource.ParseResourceID(query); err == nil {
				match = strings.EqualFold(rid.Kind, g.Kind) && strings.EqualFold(rid.Group, g.Name) && (rid.Item == "" || rid.Item == it.Name)
			}
			if match {
				out = append(out, capture.Input{ID: id, Resource: r, Item: it})
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s is not a managed file (see 'nim why %s')", query, query)
	}
	return out, nil
}

func runCapture(ctx context.Context, query string) error {
	eng, err := engine.NewEngine(ctx)
	if err != nil {
		return fmt.Errorf("failed to initialize: %w", err)
	}
	explicit := config.ExplicitNamespace(captureNamespace)
	eng.TemplateContext.Namespace = eng.TemplateNamespace(explicit)
	ns := eng.ActiveNamespace(explicit)
	resources, err := eng.LoadActiveResources(ctx, ns)
	if err != nil {
		return fmt.Errorf("loading resources: %w", err)
	}
	inputs, err := captureTargets(resources, query)
	if err != nil {
		return err
	}

	global := eng.Config.Files.IgnoreMarkers.Markers()
	var changes []capture.Change
	var ids []string
	styled := diff.NewStyledEngine()
	for _, in := range inputs {
		in.Markers = providers.ResolveMarkers(in.Item.FileExtra, global)
		in.Context = eng.TemplateContext
		in.ValuesFile = filepath.Join(eng.Config.DotfilesRoot, "values.yaml")
		res, err := capture.Prepare(in)
		if err != nil {
			return err
		}
		ids = append(ids, in.ID)
		fmt.Printf("%s %s\n", style.Bold.Render(in.ID), style.DimStyle.Render("("+string(res.Mode)+")"))
		for _, n := range res.Notes {
			fmt.Printf("  %s %s\n", style.Warning.Render("⚠"), n)
		}
		for _, c := range res.Changes {
			fmt.Printf("  %s\n", style.DimStyle.Render(c.Path))
			d, err := styled.GenerateUnifiedDiff("repo", "captured", string(c.Old), string(c.New))
			if err != nil {
				return fmt.Errorf("diff for %s: %w", c.Path, err)
			}
			fmt.Print(styled.FormatUnifiedDiff(d))
		}
		for _, m := range res.Manual {
			fmt.Printf("  %s %s\n", style.Warning.Render("needs manual change:"), m)
		}
		if len(res.Changes) == 0 && len(res.Manual) == 0 {
			fmt.Println("  " + style.Success.Render("source already matches the destination"))
		}
		changes = append(changes, res.Changes...)
	}
	if len(changes) == 0 || captureDryRun {
		return nil
	}

	if !captureYes {
		fmt.Print(style.PromptPrefix(fmt.Sprintf("Write %d file(s)?", len(changes))))
		key, err := ui.ReadSingleKey()
		if err != nil {
			var resp string
			_, _ = fmt.Scanln(&resp)
			key = strings.ToLower(resp)
		}
		fmt.Println()
		if key != "y" && key != "yes" {
			fmt.Println("→ Capture cancelled.")
			return nil
		}
	}
	var written []string
	for _, c := range changes {
		mode := os.FileMode(0o644)
		if info, err := os.Stat(c.Path); err == nil {
			mode = info.Mode().Perm()
		}
		if err := os.WriteFile(c.Path, c.New, mode); err != nil {
			return fmt.Errorf("writing %s: %w", c.Path, err)
		}
		written = append(written, c.Path)
		fmt.Println(style.Iconf(style.StyledIconSuccess, style.Success, "wrote %s", c.Path))
	}

	verifyCaptured(ctx, ids, explicit)
	return gitRecord(ctx, eng.Config.DotfilesRoot, written)
}

// verifyCaptured re-plans the captured items and warns when they are not in sync.
func verifyCaptured(ctx context.Context, ids []string, explicitNS string) {
	eng, err := engine.NewEngine(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s could not verify: %v\n", style.Warning.Render("Warning:"), err)
		return
	}
	eng.TemplateContext.Namespace = eng.TemplateNamespace(explicitNS)
	result, err := eng.Plan(ctx, engine.PlanOptions{Targets: ids, Namespace: eng.ActiveNamespace(explicitNS)})
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s could not verify: %v\n", style.Warning.Render("Warning:"), err)
		return
	}
	if result.TotalModifications+result.TotalAdditions > 0 {
		fmt.Fprintf(os.Stderr, "%s 'nim plan' still shows changes for the captured items; check them with 'nim plan --diff -t ...'\n", style.Warning.Render("Warning:"))
		return
	}
	fmt.Println(style.Iconf(style.StyledIconSuccess, style.Success, "plan is in sync for the captured items"))
}

// gitRecord stages and commits written files when asked. It never pushes.
func gitRecord(ctx context.Context, root string, files []string) error {
	if !captureGitAdd && !captureCommit {
		return nil
	}
	args := append([]string{"-C", root, "add", "--"}, files...)
	if r := cmdutil.Run(ctx, "git", args, nil); r.Error != nil {
		return fmt.Errorf("git add: %s: %w", r.Stderr, r.Error)
	}
	if !captureCommit {
		return nil
	}
	args = append([]string{"-C", root, "commit", "-m", captureMessage, "--"}, files...)
	if r := cmdutil.Run(ctx, "git", args, nil); r.Error != nil {
		return fmt.Errorf("git commit: %s: %w", r.Stderr, r.Error)
	}
	fmt.Println(style.Iconf(style.StyledIconSuccess, style.Success, "committed %d file(s)", len(files)))
	return nil
}
