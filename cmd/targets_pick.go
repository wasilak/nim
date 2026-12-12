package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/picker"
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
	items := make([]picker.Item, 0, len(idx.Entries))
	for _, e := range idx.Entries {
		items = append(items, picker.Item{ID: e.ID, Status: string(e.Status), Origin: e.Origin})
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("no resources to pick from")
	}

	cfg, err := config.LoadConfigFromDefaultPath()
	if err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}
	p, err := picker.New(picker.ResolveMode(cfg.UI.Picker), previewArgv(namespace))
	if err != nil {
		return nil, err
	}
	picked, err := p.Pick(ctx, items)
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

// previewArgv is the command that prints the plan diff of one target; the
// picker appends the ID.
func previewArgv(namespace string) []string {
	exe, err := os.Executable()
	if err != nil {
		exe = "nim"
	}
	argv := []string{exe, "plan", "--diff", "--output", "plain"}
	if namespace != "" {
		argv = append(argv, "--namespace", namespace)
	}
	return append(argv, "--target")
}
