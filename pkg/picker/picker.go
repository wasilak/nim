// Package picker lets the user choose resource IDs interactively. It uses fzf
// when it is on PATH and falls back to a built-in bubbletea list.
package picker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Item is one selectable resource.
type Item struct {
	ID     string
	Status string
	Origin string
}

// Picker returns the IDs the user selected.
type Picker interface {
	Pick(ctx context.Context, items []Item) ([]string, error)
}

// ErrCancelled is returned when the user leaves the picker without choosing.
var ErrCancelled = errors.New("selection cancelled")

// Mode values for config ui.picker and NIM_PICKER.
const (
	ModeAuto    = "auto"
	ModeFzf     = "fzf"
	ModeBuiltin = "builtin"
)

// PreviewFunc returns preview text (usually a plan diff) for one ID.
type PreviewFunc func(ctx context.Context, id string) (string, error)

// New returns the picker for mode. previewArgv is the command (without the ID)
// that prints a preview; fzf appends {1} and the builtin picker the ID.
func New(mode string, previewArgv []string) (Picker, error) {
	switch mode {
	case "", ModeAuto:
		if path, err := exec.LookPath("fzf"); err == nil {
			return &Fzf{Bin: path, PreviewArgv: previewArgv}, nil
		}
		return &Builtin{Preview: commandPreview(previewArgv)}, nil
	case ModeFzf:
		path, err := exec.LookPath("fzf")
		if err != nil {
			return nil, fmt.Errorf("picker mode fzf: fzf not found on PATH: %w", err)
		}
		return &Fzf{Bin: path, PreviewArgv: previewArgv}, nil
	case ModeBuiltin:
		return &Builtin{Preview: commandPreview(previewArgv)}, nil
	default:
		return nil, fmt.Errorf("unknown picker mode %q (use auto, fzf or builtin)", mode)
	}
}

// ResolveMode applies NIM_PICKER over the configured mode.
func ResolveMode(configured string) string {
	if env := strings.TrimSpace(os.Getenv("NIM_PICKER")); env != "" {
		return env
	}
	return configured
}

// Fzf runs the external fzf binary.
type Fzf struct {
	Bin         string
	PreviewArgv []string
}

// Pick implements Picker.
func (f *Fzf) Pick(ctx context.Context, items []Item) ([]string, error) {
	var in bytes.Buffer
	for _, it := range items {
		fmt.Fprintf(&in, "%s\t%s\t%s\n", it.ID, it.Status, it.Origin)
	}
	args := []string{"--multi", "--ansi", "--delimiter=\t", "--with-nth=1,2", "--prompt=target> ",
		"--header=TAB select · ENTER confirm · ESC cancel"}
	if len(f.PreviewArgv) > 0 {
		args = append(args, "--preview", shellJoin(f.PreviewArgv)+" {1}", "--preview-window=right:60%")
	}
	cmd := exec.CommandContext(ctx, f.Bin, args...)
	cmd.Stdin = &in
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr // fzf draws its UI on /dev/tty; stderr carries errors
	if err := cmd.Run(); err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok && (exitErr.ExitCode() == 130 || exitErr.ExitCode() == 1) {
			return nil, ErrCancelled
		}
		return nil, fmt.Errorf("running fzf: %w", err)
	}
	return parseFzfOutput(out.String()), nil
}

// parseFzfOutput returns the first tab-separated field of each output line.
func parseFzfOutput(out string) []string {
	var ids []string
	for line := range strings.SplitSeq(strings.TrimRight(out, "\n"), "\n") {
		if line == "" {
			continue
		}
		id, _, _ := strings.Cut(line, "\t")
		ids = append(ids, id)
	}
	return ids
}

// shellJoin quotes argv for /bin/sh.
func shellJoin(argv []string) string {
	quoted := make([]string, len(argv))
	for i, a := range argv {
		quoted[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}

// commandPreview runs argv + id and returns its combined output.
func commandPreview(argv []string) PreviewFunc {
	if len(argv) == 0 {
		return nil
	}
	return func(ctx context.Context, id string) (string, error) {
		args := append(append([]string{}, argv[1:]...), id)
		out, err := exec.CommandContext(ctx, argv[0], args...).CombinedOutput()
		if err != nil {
			return string(out), fmt.Errorf("preview for %s: %w", id, err)
		}
		return string(out), nil
	}
}
