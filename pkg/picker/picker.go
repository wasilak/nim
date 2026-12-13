// Package picker lets the user choose resource IDs with fzf, embedded as a
// Go library: no fzf binary is needed. The layout is compact and below the
// prompt (like fzf's Ctrl-R); "?" shows a preview.
package picker

import (
	"errors"
	"fmt"
	"strings"

	fzf "github.com/junegunn/fzf/src"
)

// Item is one selectable resource.
type Item struct {
	ID     string
	Status string
	Origin string
}

// Options controls one pick.
type Options struct {
	// Query pre-fills the search.
	Query string
	// Preview is a shell command; {1} is replaced by the ID (fzf syntax).
	Preview string
	// SelectOne accepts a single match without showing fzf; with no match
	// nothing is shown and ErrCancelled is returned (completion behaviour).
	SelectOne bool
	// Single allows only one selection (no TAB multi-select).
	Single bool
	// Prompt replaces the default "target> ".
	Prompt string
}

// ErrCancelled is returned when the user leaves fzf without choosing, or
// when nothing matches the query.
var ErrCancelled = errors.New("selection cancelled")

// args builds the fzf command-line options for opts.
func args(opts Options) []string {
	prompt := opts.Prompt
	if prompt == "" {
		prompt = "target> "
	}
	header := "TAB select · ENTER confirm · ESC cancel"
	if opts.Single {
		header = "ENTER confirm · ESC cancel"
	}
	if opts.Preview != "" {
		header = strings.Replace(header, "ESC cancel", "? diff · ESC cancel", 1)
	}
	a := []string{
		"--ansi", "--delimiter=\t", "--with-nth=1,2",
		"--height=40%", "--layout=reverse", "--prompt=" + prompt,
		"--header=" + header, "--query=" + opts.Query,
	}
	if !opts.Single {
		a = append(a, "--multi")
	}
	if opts.SelectOne {
		a = append(a, "--select-1", "--exit-0")
	}
	if opts.Preview != "" {
		a = append(a, "--preview="+opts.Preview, "--preview-window=right:60%,wrap,hidden", "--bind=?:toggle-preview")
	}
	return a
}

// Pick runs fzf over items and returns the chosen IDs. FZF_DEFAULT_OPTS
// applies, so the user's colors and key bindings carry over.
func Pick(items []Item, opts Options) ([]string, error) {
	return pickWithArgs(items, args(opts))
}

// pickWithArgs runs the embedded fzf with argv.
func pickWithArgs(items []Item, argv []string) ([]string, error) {
	fopts, err := fzf.ParseOptions(true, argv)
	if err != nil {
		return nil, fmt.Errorf("fzf options: %w", err)
	}
	input := make(chan string)
	go func() {
		defer close(input)
		for _, it := range items {
			input <- it.ID + "\t" + strings.TrimSpace(it.Status+" "+it.Origin)
		}
	}()
	fopts.Input = input
	var picked []string
	fopts.Printer = func(line string) {
		if id, _, _ := strings.Cut(line, "\t"); id != "" {
			picked = append(picked, id)
		}
	}
	code, err := fzf.Run(fopts)
	switch {
	case err != nil:
		return nil, fmt.Errorf("fzf: %w", err)
	case code == fzf.ExitNoMatch || code == fzf.ExitInterrupt:
		return nil, ErrCancelled
	case code != fzf.ExitOk:
		return nil, fmt.Errorf("fzf exited with code %d", code)
	}
	if len(picked) == 0 {
		return nil, ErrCancelled
	}
	return picked, nil
}
