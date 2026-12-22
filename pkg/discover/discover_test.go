package discover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

func TestFiles(t *testing.T) {
	home := t.TempDir()
	write := func(rel, content string) string {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write(".zshrc", "export A=1\n")
	managed := write(".bashrc", "x\n")
	write(".config/app/config.toml", "a = 1\n")
	write(".config/app/sub/deep.toml", "b = 2\n")
	write(".config/app/sub/deeper/too-deep.toml", "c\n")
	write(".config/app/.cache/skip", "x\n")
	write(".config/app/bin", "\x00\x01")
	write(".config/app/big", strings.Repeat("x", MaxFileSize+1))
	write(".netrc", "machine x\n")
	write(".config/gh/hosts.yml", "oauth_token: ghp_abcdefghijklmnopqrstuvwxyz\n")
	write(".config/aws/config", "aws_access_key_id = AKIAABCDEFGHIJKLMNOP\n")
	write(".config/ssh/id_ed25519", "-----BEGIN OPENSSH PRIVATE KEY-----\n")
	old := write(".config/old/config", "old\n")
	past := time.Now().Add(-90 * 24 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}

	files, secrets, err := Files(t.Context(), FileOptions{
		Home:     home,
		Patterns: append(DefaultFilePatterns, ".netrc"),
		Managed:  func(p string) bool { return p == managed },
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range files {
		got = append(got, RelativeToHome(f.Name, home))
	}
	want := ".config/app/config.toml .config/app/sub/deep.toml .config/old/config .zshrc"
	if strings.Join(got, " ") != want {
		t.Fatalf("files = %v\nwant  %s", got, want)
	}
	var secretNames []string
	for _, s := range secrets {
		secretNames = append(secretNames, RelativeToHome(s.Name, home))
	}
	if strings.Join(secretNames, " ") != ".config/aws/config .config/gh/hosts.yml .config/ssh/id_ed25519 .netrc" {
		t.Fatalf("secrets = %v", secretNames)
	}

	recent, _, err := Files(t.Context(), FileOptions{Home: home, Since: 30 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range recent {
		if f.Name == old {
			t.Fatal("--since must skip old files")
		}
	}
}

func TestManifestRoundTrip(t *testing.T) {
	home := "/Users/me"
	cases := map[string][]provider.DiscoveredItem{
		resource.KindHomeBrewPackages:  {{Name: "ripgrep"}, {Name: "fd"}},
		resource.KindHomeBrewCasks:     {{Name: "firefox"}},
		resource.KindHomeBrewTaps:      {{Name: "tapowner/tap"}},
		resource.KindNpmPackages:       {{Name: "@babel/core"}},
		resource.KindCargoPackages:     {{Name: "cargo-sweep"}},
		resource.KindGoPackages:        {{Name: "golang.org/x/tools/gopls"}},
		resource.KindAppStoreApps:      {{Name: "497799835", Detail: "Xcode"}},
		resource.KindManagedFile:       {{Name: "/Users/me/.zshrc"}},
		resource.KindGitRepositories:   {{Name: "/Users/me/git/nim", Detail: "git@github.com:wasilak/nim.git"}},
		resource.KindUvTools:           {{Name: "ruff"}},
		resource.KindHerdrPlugins:      {{Name: "owner/herdr-plugin"}},
		resource.KindHerdrIntegrations: {{Name: "claude"}},
		resource.KindEditorExtensions:  {{Name: "code:golang.go"}},
	}
	for kind, items := range cases {
		t.Run(kind, func(t *testing.T) {
			data, err := Manifest(kind, items, home, Header{Hostname: "mbp", Profile: "private", Time: time.Unix(0, 0)})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(data), "# Discovered by nim discover on mbp") || !strings.Contains(string(data), "profile: private") {
				t.Fatalf("header missing:\n%s", data)
			}
			r, err := resource.UnmarshalYAML(data)
			if err != nil {
				t.Fatalf("%v\n%s", err, data)
			}
			if err := r.Validate(); err != nil {
				t.Fatalf("%v\n%s", err, data)
			}
			if got := len(r.ToGroup().Items); got != len(items) {
				t.Fatalf("items = %d, want %d\n%s", got, len(items), data)
			}
			if r.GetMetadata().Name != ManifestName(kind) {
				t.Fatalf("name = %s", r.GetMetadata().Name)
			}
		})
	}
	data, _ := Manifest(resource.KindManagedFile, cases[resource.KindManagedFile], home, Header{})
	if !strings.Contains(string(data), "destination: ~/.zshrc") || !strings.Contains(string(data), "sourceFile: files/.zshrc") {
		t.Fatalf("file manifest:\n%s", data)
	}
	if _, err := Manifest(resource.KindAISkillPackages, nil, home, Header{}); err == nil {
		t.Fatal("unsupported kind must fail")
	}
}

func TestIgnored(t *testing.T) {
	if !Ignored("python@3.13", []string{"python@*"}) || Ignored("ripgrep", []string{"python@*"}) {
		t.Fatal("Ignored")
	}
}
