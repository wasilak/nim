package picker

import (
	"strings"
	"testing"
)

func TestArgs(t *testing.T) {
	a := strings.Join(args(Options{Query: "zsh", Preview: "nim plan -t {1}", SelectOne: true}), " ")
	for _, want := range []string{"--height=40%", "--layout=reverse", "--query=zsh", "--select-1", "--exit-0", "--preview=nim plan -t {1}", "hidden", "--bind=?:toggle-preview"} {
		if !strings.Contains(a, want) {
			t.Errorf("args miss %q: %s", want, a)
		}
	}
	if strings.Contains(strings.Join(args(Options{}), " "), "--select-1") {
		t.Error("--select-1 only for completion")
	}
}

// TestPickFilterMode runs the embedded fzf without a terminal (--filter),
// which checks input feeding and output parsing.
func TestPickFilterMode(t *testing.T) {
	t.Setenv("FZF_DEFAULT_OPTS", "") // the user's defaults must not change the test
	items := []Item{{ID: "HomeBrewPackages/cli[ripgrep]", Status: "in-sync"}, {ID: "ManagedFile/zsh[/Users/me/.zshrc]", Status: "drifted", Origin: "/d/zsh.yaml:4"}}
	got, err := pickWithArgs(items, []string{"--filter=zshrc", "--delimiter=\t"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "ManagedFile/zsh[/Users/me/.zshrc]" {
		t.Fatalf("got %v", got)
	}
	if _, err := pickWithArgs(items, []string{"--filter=nothing-matches"}); err != ErrCancelled {
		t.Fatalf("no match must cancel, got %v", err)
	}
}
