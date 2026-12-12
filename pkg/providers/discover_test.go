package providers

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/provider"
)

func fakeCommands(t *testing.T, outputs map[string]string) {
	t.Helper()
	orig := cmdutil.RunSimpleFn
	t.Cleanup(func() { cmdutil.RunSimpleFn = orig })
	cmdutil.RunSimpleFn = func(_ context.Context, name string, args ...string) (string, string, error) {
		key := strings.Join(append([]string{name}, args...), " ")
		out, ok := outputs[key]
		if !ok {
			return "", "", errors.New("unexpected command: " + key)
		}
		return out, "", nil
	}
}

func itemsString(items []provider.DiscoveredItem) string {
	var parts []string
	for _, it := range items {
		parts = append(parts, it.Kind+":"+it.Name+"@"+it.Version+"#"+it.Detail)
	}
	slices.Sort(parts)
	return strings.Join(parts, " ")
}

func TestDiscoverProviders(t *testing.T) {
	tests := []struct {
		name    string
		p       provider.Discoverer
		outputs map[string]string
		want    string
	}{
		{"brew", NewBrewProvider(), map[string]string{
			"brew leaves --installed-on-request": "ripgrep\nstigoleg/tap/tool\n",
			"brew list --formula --versions":     "ripgrep 15.1.0\ntool 1.0\npcre2 10.4\n",
			"brew list --cask --versions":        "firefox 140.0\n",
			"brew tap":                           "stigoleg/tap\n",
		}, "HomeBrewCasks:firefox@140.0# HomeBrewPackages:ripgrep@15.1.0# HomeBrewPackages:stigoleg/tap/tool@1.0# HomeBrewTaps:stigoleg/tap@#"},
		{"npm", NewNpmProvider(), map[string]string{
			"npm list -g --depth=0 --json": `{"dependencies":{"typescript":{"version":"5.9.3"},"@babel/core":{"version":"7.0.0"}}}`,
		}, "NpmPackages:@babel/core@7.0.0# NpmPackages:typescript@5.9.3#"},
		{"mas", NewAppStoreProvider(), map[string]string{
			"mas list": "497799835  Xcode  (16.0)\n",
		}, "AppStoreApps:497799835@16.0#Xcode"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakeCommands(t, tt.outputs)
			items, err := tt.p.Discover(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if got := itemsString(items); got != tt.want {
				t.Fatalf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}
