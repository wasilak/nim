package ui

import (
	"bytes"
	"os"
	"testing"

	"encoding/json"
	"github.com/wasilak/nim/pkg/engine"
	"github.com/wasilak/nim/pkg/output"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// Test that DisplayPlanResult renders provider warnings into stdout
func TestDisplayPlanResult_RendersWarnings(t *testing.T) {
	// Build a PlanResult with a single provider plan that contains a warning
	pr := &engine.PlanResult{
		ProviderPlans: map[string]provider.GroupPlan{
			"file": {
				Warnings: []provider.PlanWarning{
					{
						GroupID:    "ManagedFile/myfiles",
						ItemID:     "zshrc",
						Severity:   "warning",
						Message:    "Destination file already exists at ~/.zshrc",
						Suggestion: "nim state import ManagedFile myfiles ~/.zshrc",
					},
				},
			},
		},
		TotalAdditions: 0,
	}

	// Capture stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	// Run
	if err := DisplayPlanResult(pr, output.FormatPlain, false); err != nil {
		t.Fatalf("display failed: %v", err)
	}

	// Restore and read
	_ = w.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	os.Stdout = old

	out := buf.String()
	if !bytes.Contains([]byte(out), []byte("Warnings")) {
		t.Fatalf("expected output to contain Warnings header, got:\n%s", out)
	}
	if !bytes.Contains([]byte(out), []byte("Destination file already exists")) {
		t.Fatalf("expected warning message present, got:\n%s", out)
	}
	if !bytes.Contains([]byte(out), []byte("nim state import ManagedFile myfiles ~/.zshrc")) {
		t.Fatalf("expected suggestion present, got:\n%s", out)
	}
}

// Test that DisplayPlanResult includes warnings in JSON output
func TestDisplayPlanResult_JSONIncludesWarnings(t *testing.T) {
	pr := &engine.PlanResult{
		ProviderPlans: map[string]provider.GroupPlan{
			"file": {
				Warnings: []provider.PlanWarning{
					{
						GroupID:    "ManagedFile/myfiles",
						ItemID:     "zshrc",
						Severity:   "warning",
						Message:    "Destination file already exists at ~/.zshrc",
						Suggestion: "nim state import ManagedFile myfiles ~/.zshrc",
					},
				},
			},
		},
		TotalAdditions: 0,
	}

	// Capture stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	if err := DisplayPlanResult(pr, output.FormatJSON, false); err != nil {
		t.Fatalf("display failed: %v", err)
	}

	_ = w.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	os.Stdout = old

	var out PlanOutput
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("invalid json output: %v; raw: %s", err, buf.String())
	}

	// top-level warnings should be present
	if len(out.Warnings) == 0 {
		t.Fatalf("expected warnings array in json output, got none")
	}

	// check first warning fields
	first := out.Warnings[0]
	if first.Provider != "file" {
		t.Fatalf("expected provider 'file', got: %v", first.Provider)
	}
	if first.GroupID != "ManagedFile/myfiles" {
		t.Fatalf("expected group_id, got: %v", first.GroupID)
	}
	if first.ItemID != "zshrc" {
		t.Fatalf("expected item_id zshrc, got: %v", first.ItemID)
	}
	if first.Message == "" {
		t.Fatalf("expected message to be present")
	}
	if first.Suggestion == "" {
		t.Fatalf("expected suggestion to be present")
	}
}

// Test that tree output includes provider warnings
func TestDisplayPlanResult_TreeIncludesWarnings(t *testing.T) {
	pr := &engine.PlanResult{
		ProviderPlans: map[string]provider.GroupPlan{
			"file": {
				Warnings: []provider.PlanWarning{
					{
						GroupID:    "ManagedFile/myfiles",
						ItemID:     "zshrc",
						Severity:   "warning",
						Message:    "Destination file already exists at ~/.zshrc",
						Suggestion: "nim state import ManagedFile myfiles ~/.zshrc",
					},
				},
			},
		},
		TotalAdditions: 0,
	}

	// Capture stdout
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	if err := DisplayPlanResult(pr, output.FormatTree, false); err != nil {
		t.Fatalf("display failed: %v", err)
	}

	_ = w.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	os.Stdout = old

	out := buf.String()
	// The output may include ANSI styling. Check for unstyled substrings to be
	// tolerant to terminal colouring.
	if !bytes.Contains([]byte(out), []byte("ManagedFile/myfiles")) {
		t.Fatalf("expected tree output to contain group id, got:\n%s", out)
	}
}

// A group in a module shows its module address in the plan table and in warnings.
func TestDisplayPlanResult_ModuleAddress(t *testing.T) {
	pr := &engine.PlanResult{
		HasChanges:     true,
		TotalAdditions: 1,
		ProviderPlans: map[string]provider.GroupPlan{
			"homebrew": {
				Additions: []provider.GroupAddition{{Kind: "HomeBrewPackages", Group: "c::t", Items: []resource.ResourceItem{{Name: "fd"}}}},
				Warnings:  []provider.PlanWarning{{GroupID: "HomeBrewPackages/c::t", ItemID: "fd", Severity: "warning", Message: "careful"}},
			},
		},
	}

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	err := DisplayPlanResult(pr, output.FormatPlain, false)
	_ = w.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(r)
	os.Stdout = old
	if err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	if !bytes.Contains([]byte(out), []byte("module.c.HomeBrewPackages/t[fd]")) {
		t.Errorf("plan table does not show the module address:\n%s", out)
	}
	if !bytes.Contains([]byte(out), []byte("module.c.HomeBrewPackages/t/fd")) {
		t.Errorf("warning does not show the module address:\n%s", out)
	}
}

func TestDisplayPlanResult_RootNote(t *testing.T) {
	render := func(note string) string {
		pr := &engine.PlanResult{
			HasChanges: true, TotalAdditions: 1, Root: "/work/nim-wt", RootNote: note,
			ProviderPlans: map[string]provider.GroupPlan{"homebrew": {
				Additions: []provider.GroupAddition{{Kind: "HomeBrewPackages", Group: "t", Items: []resource.ResourceItem{{Name: "fd"}}}},
			}},
		}
		old := os.Stdout
		r, w, _ := os.Pipe()
		os.Stdout = w
		err := DisplayPlanResult(pr, output.FormatPlain, false)
		_ = w.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r)
		os.Stdout = old
		if err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	if out := render("branch feature-x, dirty"); !bytes.Contains([]byte(out), []byte("Root: /work/nim-wt (branch feature-x, dirty)")) {
		t.Errorf("header does not show the root note:\n%s", out)
	}
	if out := render(""); bytes.Contains([]byte(out), []byte("Root:")) {
		t.Errorf("header shows a root line for a default clean root:\n%s", out)
	}
}
