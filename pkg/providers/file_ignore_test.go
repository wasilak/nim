package providers

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/planctx"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/textregion"
)

const markedSource = "export EDITOR=nvim\n# nim:ignore-start\n# local lines\n# nim:ignore-end\nTOKEN=x # nim:ignore-line\nalias ll='ls -la'\n"

// ignoreCase builds a group with one inline item and a state entry for it.
func ignoreCase(t *testing.T, source, dest string, writeDest bool) (*FileProvider, []resource.ResourceGroup[any], []provider.ResourceState, string) {
	t.Helper()
	tmp := t.TempDir()
	path := filepath.Join(tmp, "zshrc")
	if writeDest {
		if err := os.WriteFile(path, []byte(dest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	item := resource.ResourceItem{Name: path, FileExtra: &resource.FileItemExtra{Source: "(inline)", Inline: source, Destination: path}}
	groups := []resource.ResourceGroup[any]{{Kind: "ManagedFile", Name: "zsh", Items: []resource.ResourceItem{item}}}
	state := stateWithItem("ManagedFile", "zsh", path, "")
	return NewFileProvider(tmp), groups, state, path
}

func TestFileProvider_IgnoreMarkers(t *testing.T) {
	tests := []struct {
		name         string
		dest         string
		wantInSync   bool
		wantModified bool
		wantNote     string
	}{
		{"identical", markedSource, true, false, ""},
		{"edit inside region", strings.Replace(markedSource, "# local lines\n", "export PATH=/work/bin:$PATH\nexport X=1\n", 1), true, false, ""},
		{"edit on ignore-line", strings.Replace(markedSource, "TOKEN=x", "TOKEN=secret", 1), true, false, ""},
		{"edit outside region", strings.Replace(markedSource, "nvim", "vim", 1), false, true, "content changed (1 ignored region, 1 ignored line)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, groups, state, _ := ignoreCase(t, markedSource, tt.dest, true)
			plan := p.Reconcile(t.Context(), groups, state)
			if got := len(plan.InSync) > 0; got != tt.wantInSync {
				t.Fatalf("in sync = %v, plan = %+v", got, plan)
			}
			if got := len(plan.Modifications) > 0; got != tt.wantModified {
				t.Fatalf("modified = %v, plan = %+v", got, plan)
			}
			if tt.wantModified && plan.Modifications[0].Changes[0].Diff != tt.wantNote {
				t.Fatalf("note = %q, want %q", plan.Modifications[0].Changes[0].Diff, tt.wantNote)
			}
		})
	}
}

func TestFileProvider_IgnoreMarkersDiffAndApply(t *testing.T) {
	dest := strings.Replace(strings.Replace(markedSource, "nvim", "vim", 1), "# local lines\n", "LOCAL=1\n", 1)
	dest = strings.Replace(dest, "TOKEN=x", "TOKEN=secret", 1)
	p, groups, state, path := ignoreCase(t, markedSource, dest, true)

	ctx := t.Context()
	plan := p.Reconcile(withDiff(ctx), groups, state)
	if len(plan.Modifications) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	ch := plan.Modifications[0].Changes[0]
	if ch.OldContent != dest {
		t.Fatalf("OldContent = %q", ch.OldContent)
	}
	// Desired keeps the local region and line: the diff shows only the EDITOR change.
	wantNew := strings.Replace(dest, "vim", "nvim", 1)
	if ch.NewContent != wantNew {
		t.Fatalf("NewContent = %q, want %q", ch.NewContent, wantNew)
	}

	applyAll(t, p, plan)
	got, _ := os.ReadFile(path)
	if string(got) != wantNew {
		t.Fatalf("after apply = %q, want %q", got, wantNew)
	}

	// State checksum is masked: later edits inside the region keep it stable.
	before, _ := FileChecksum(path, textregion.DefaultMarkers())
	if err := os.WriteFile(path, []byte(strings.Replace(wantNew, "LOCAL=1", "LOCAL=2", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	after, _ := FileChecksum(path, textregion.DefaultMarkers())
	if before != after {
		t.Fatal("masked checksum changed after a region edit")
	}
}

func TestFileProvider_IgnoreMarkersSeedAndErrors(t *testing.T) {
	ctx := t.Context()

	t.Run("missing destination is seeded with source", func(t *testing.T) {
		p, groups, state, path := ignoreCase(t, markedSource, "", false)
		plan := p.Reconcile(ctx, groups, state)
		if len(plan.Additions) != 1 || plan.Additions[0].Items[0].Metadata[resource.MetaPlanNote] != "1 ignored region, 1 ignored line" {
			t.Fatalf("plan = %+v", plan)
		}
		applyAll(t, p, plan)
		if got, _ := os.ReadFile(path); string(got) != markedSource {
			t.Fatalf("seed = %q", got)
		}
	})

	t.Run("broken source markers are an item error", func(t *testing.T) {
		p, groups, state, _ := ignoreCase(t, "a\n# nim:ignore-start\n", "a\n", true)
		plan := p.Reconcile(ctx, groups, state)
		if len(plan.Modifications)+len(plan.InSync)+len(plan.Additions) != 0 {
			t.Fatalf("broken item must be skipped: %+v", plan)
		}
		if len(plan.Warnings) != 1 || plan.Warnings[0].Severity != "error" || !strings.Contains(plan.Warnings[0].Message, "line 2") {
			t.Fatalf("warnings = %+v", plan.Warnings)
		}
	})

	t.Run("broken destination markers are a warning", func(t *testing.T) {
		p, groups, state, _ := ignoreCase(t, markedSource, "# nim:ignore-start\n", true)
		plan := p.Reconcile(ctx, groups, state)
		if len(plan.Modifications) != 1 || len(plan.Warnings) == 0 || plan.Warnings[0].Severity != "warning" {
			t.Fatalf("plan = %+v", plan)
		}
	})

	t.Run("disabled markers compare raw content", func(t *testing.T) {
		disabled := true
		p, groups, state, _ := ignoreCase(t, markedSource, strings.Replace(markedSource, "# local lines", "LOCAL", 1), true)
		groups[0].Items[0].FileExtra.IgnoreMarkers = &resource.IgnoreMarkersSpec{Disabled: &disabled}
		if plan := p.Reconcile(ctx, groups, state); len(plan.Modifications) != 1 {
			t.Fatalf("plan = %+v", plan)
		}
	})
}

func withDiff(ctx context.Context) context.Context {
	return context.WithValue(ctx, planctx.PlanShowDiffKey, true)
}

func applyAll(t *testing.T, p *FileProvider, plan provider.GroupPlan) {
	t.Helper()
	results, err := p.Apply(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Err != nil {
			t.Fatal(r.Err)
		}
	}
}
