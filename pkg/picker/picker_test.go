package picker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

var testItems = []Item{
	{ID: "HomeBrewPackages/cli[fd]", Status: "in-sync"},
	{ID: "HomeBrewPackages/cli[ripgrep]", Status: "drifted"},
	{ID: "ManagedFile/zsh[/Users/me/.zshrc]", Status: "pending"},
}

func press(code rune, text string) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Code: code, Text: text})
}

func typeText(s string) []tea.Msg {
	var out []tea.Msg
	for _, r := range s {
		out = append(out, press(r, string(r)))
	}
	return out
}

func TestBuiltinModelScripted(t *testing.T) {
	tests := []struct {
		name    string
		keys    []tea.Msg
		want    []string
		wantErr error
	}{
		{"enter picks cursor", []tea.Msg{press(tea.KeyEnter, "")}, []string{"HomeBrewPackages/cli[fd]"}, nil},
		{"down and enter", []tea.Msg{press(tea.KeyDown, ""), press(tea.KeyEnter, "")}, []string{"HomeBrewPackages/cli[ripgrep]"}, nil},
		{"multi select keeps list order", []tea.Msg{
			press(tea.KeyDown, ""), press(tea.KeyDown, ""), press(tea.KeySpace, " "),
			press(tea.KeyUp, ""), press(tea.KeyUp, ""), press(tea.KeySpace, " "),
			press(tea.KeyEnter, ""),
		}, []string{"HomeBrewPackages/cli[fd]", "ManagedFile/zsh[/Users/me/.zshrc]"}, nil},
		{"fuzzy filter", append(typeText("zrc"), press(tea.KeyEnter, "")), []string{"ManagedFile/zsh[/Users/me/.zshrc]"}, nil},
		{"backspace widens filter", append(append(typeText("ripx"), press(tea.KeyBackspace, "")), press(tea.KeyEnter, "")), []string{"HomeBrewPackages/cli[ripgrep]"}, nil},
		{"no match then enter", append(typeText("qqq"), press(tea.KeyEnter, "")), nil, ErrCancelled},
		{"escape cancels", []tea.Msg{press(tea.KeySpace, " "), press(tea.KeyEscape, "")}, nil, ErrCancelled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var m tea.Model = newModel(t.Context(), testItems, nil)
			for _, k := range tt.keys {
				m, _ = m.Update(k)
			}
			_ = m.View() // rendering must not panic
			got, err := m.(*model).result()
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBuiltinPreview(t *testing.T) {
	calls := 0
	preview := func(_ context.Context, id string) (string, error) {
		calls++
		return "diff of " + id, nil
	}
	m := newModel(t.Context(), testItems, preview)
	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init must load the first preview")
	}
	m.Update(cmd())
	if !strings.Contains(m.View().Content, "diff of HomeBrewPackages/cli[fd]") {
		t.Fatalf("preview not shown:\n%s", m.View().Content)
	}
	if m.previewCmd() != nil {
		t.Fatal("preview must be cached")
	}
	if calls != 1 {
		t.Fatalf("preview calls = %d", calls)
	}
}

func TestFzfWithFakeBinary(t *testing.T) {
	dir := t.TempDir()
	// The fake fzf records its stdin and prints the second line as the selection.
	script := "#!/bin/sh\ncat > \"" + filepath.Join(dir, "stdin") + "\"\nsed -n 2p \"" + filepath.Join(dir, "stdin") + "\"\n"
	fake := filepath.Join(dir, "fzf")
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	t.Setenv("NIM_PICKER", "")

	p, err := New(ResolveMode(""), []string{"/bin/nim", "plan", "--diff", "-t"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.(*Fzf); !ok {
		t.Fatalf("auto mode with fzf on PATH = %T", p)
	}
	got, err := p.Pick(t.Context(), testItems)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "HomeBrewPackages/cli[ripgrep]" {
		t.Fatalf("got %v", got)
	}
	in, _ := os.ReadFile(filepath.Join(dir, "stdin"))
	if !strings.HasPrefix(string(in), "HomeBrewPackages/cli[fd]\tin-sync\t\n") {
		t.Fatalf("fzf stdin = %q", in)
	}

	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 130\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Pick(t.Context(), testItems); !errors.Is(err, ErrCancelled) {
		t.Fatalf("exit 130 must cancel, got %v", err)
	}
}

func TestNewModes(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no fzf
	if p, err := New(ModeAuto, nil); err != nil || p == nil {
		t.Fatalf("auto without fzf: %T %v", p, err)
	} else if _, ok := p.(*Builtin); !ok {
		t.Fatalf("auto without fzf = %T", p)
	}
	if _, err := New(ModeFzf, nil); err == nil {
		t.Fatal("fzf mode without fzf must fail")
	}
	if _, err := New("bogus", nil); err == nil {
		t.Fatal("unknown mode must fail")
	}
	t.Setenv("NIM_PICKER", "builtin")
	if got := ResolveMode("fzf"); got != "builtin" {
		t.Fatalf("env must override config, got %q", got)
	}
}

func TestHelpers(t *testing.T) {
	if got := parseFzfOutput("a\tx\tz\nb\ty\t\n"); strings.Join(got, ",") != "a,b" {
		t.Fatalf("parseFzfOutput = %v", got)
	}
	if got := shellJoin([]string{"/bin/nim", "it's"}); got != `'/bin/nim' 'it'\''s'` {
		t.Fatalf("shellJoin = %s", got)
	}
	for _, tt := range []struct {
		s, p string
		want bool
	}{{"ManagedFile/zsh", "mfz", true}, {"abc", "acb", false}, {"ABC", "abc", true}, {"x", "", true}} {
		if got := fuzzyMatch(tt.s, tt.p); got != tt.want {
			t.Errorf("fuzzyMatch(%q,%q) = %v", tt.s, tt.p, got)
		}
	}
}
