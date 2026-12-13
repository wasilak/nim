package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/picker"
	"github.com/wasilak/nim/pkg/targetindex"
	"golang.org/x/term"
)

// pickRequested reports whether the picker should open: -i was given or a
// target is "?".
func pickRequested(targets []string, interactive bool) bool {
	if interactive {
		return true
	}
	for _, t := range targets {
		if t == "?" {
			return true
		}
	}
	return false
}

// pickerItems lists the virtual @status targets first (unless idsOnly),
// then every ID.
func pickerItems(idx *targetindex.Index, idsOnly bool) []picker.Item {
	items := make([]picker.Item, 0, len(idx.Entries)+len(virtualTargetOrder))
	for _, v := range virtualTargetOrder {
		if idsOnly {
			break
		}
		items = append(items, picker.Item{ID: v, Status: fmt.Sprintf("%d items (from last plan)", len(idx.Filter(virtualTargets[v]...)))})
	}
	for _, e := range idx.Entries {
		items = append(items, picker.Item{ID: e.ID, Status: entryDescription(e)})
	}
	return items
}

// previewCommand is the fzf preview: the plan diff of one target ({1}).
func previewCommand(namespace string) string {
	exe, err := os.Executable()
	if err != nil {
		exe = "nim"
	}
	cmd := "'" + strings.ReplaceAll(exe, "'", `'\''`) + "' plan --diff --output plain"
	if namespace != "" {
		cmd += " --namespace '" + strings.ReplaceAll(namespace, "'", `'\''`) + "'"
	}
	return cmd + " --target {1} 2>/dev/null"
}

// pickTargets opens the picker when requested and returns the targets to
// plan: the picked IDs plus every explicit target other than "?".
func pickTargets(ctx context.Context, targets []string, interactive bool, namespace string) ([]string, error) {
	if !pickRequested(targets, interactive) {
		return targets, nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return nil, fmt.Errorf("interactive picker needs a terminal")
	}
	idx, err := loadTargetIndex(ctx, namespace)
	if err != nil {
		return nil, fmt.Errorf("loading target index: %w", err)
	}
	if len(idx.Entries) == 0 {
		return nil, fmt.Errorf("no resources to pick from")
	}
	picked, err := picker.Pick(pickerItems(idx, false), picker.Options{Preview: previewCommand(namespace)})
	if err != nil {
		return nil, err
	}
	out := picked
	for _, t := range targets {
		if t != "?" {
			out = append(out, t)
		}
	}
	return out, nil
}

// pickTargetsCmd is used by the zsh completion: TAB after -t runs it. It
// prints the chosen IDs, one per line; nothing (exit 1) when cancelled.
var pickTargetsCmd = &cobra.Command{
	Use:          "__pick-targets",
	Hidden:       true,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		query, _ := cmd.Flags().GetString("query")
		single, _ := cmd.Flags().GetBool("single")
		idsOnly, _ := cmd.Flags().GetBool("ids-only")
		ns := config.ExplicitNamespace("")
		idx, err := loadTargetIndex(cmd.Context(), ns)
		if err != nil {
			return err
		}
		picked, err := picker.Pick(pickerItems(idx, idsOnly), picker.Options{Query: query, Preview: previewCommand(ns), SelectOne: true, Single: single})
		if err != nil {
			return withExitCode(1, "")
		}
		for _, id := range picked {
			fmt.Println(id)
		}
		return nil
	},
}

// fzfCmd runs the built-in fzf over "value<TAB>description" lines from
// stdin and prints the chosen value. The zsh completion uses it for every
// nim completion that is not a resource ID.
var fzfCmd = &cobra.Command{
	Use:          "__fzf",
	Hidden:       true,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		query, _ := cmd.Flags().GetString("query")
		data, err := io.ReadAll(cmd.InOrStdin())
		if err != nil {
			return err
		}
		var items []picker.Item
		for line := range strings.SplitSeq(strings.TrimRight(string(data), "\n"), "\n") {
			value, desc, _ := strings.Cut(line, "\t")
			if value != "" {
				items = append(items, picker.Item{ID: value, Status: desc})
			}
		}
		picked, err := picker.Pick(items, picker.Options{Query: query, SelectOne: true, Single: true, Prompt: "nim> "})
		if err != nil {
			return withExitCode(1, "")
		}
		fmt.Println(picked[0])
		return nil
	},
}

func init() {
	pickTargetsCmd.Flags().String("query", "", "Initial query")
	pickTargetsCmd.Flags().Bool("single", false, "Allow only one selection")
	pickTargetsCmd.Flags().Bool("ids-only", false, "Leave out the virtual @status targets")
	fzfCmd.Flags().String("query", "", "Initial query")
	rootCmd.AddCommand(pickTargetsCmd, fzfCmd)
}
