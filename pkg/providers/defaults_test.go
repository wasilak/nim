package providers

import (
	"context"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/plist"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

func defaultsGroup(t *testing.T, settings string) resource.ResourceGroup[any] {
	t.Helper()
	r, err := resource.UnmarshalYAML([]byte("apiVersion: github.com/wasilak/nim/v1\nkind: MacOSDefaults\nmetadata:\n  name: dock\nspec:\n  domain: com.apple.dock\n  settings:\n" + settings))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	return r.ToGroup()
}

func TestNormalizeDefaultsValue(t *testing.T) {
	for _, bad := range []any{map[string]any{"a": 1}, map[string]any{"type": "array", "value": "x"}, map[string]any{"type": "data", "value": "!!"}, map[string]any{"type": "nope", "value": 1}, nil} {
		if _, err := resource.NormalizeDefaultsValue(bad); err == nil {
			t.Errorf("%v must be rejected", bad)
		}
	}
	v, err := resource.NormalizeDefaultsValue(map[string]any{"type": "dict", "value": map[string]any{"n": 1, "l": []any{"a"}}})
	if err != nil || v.(map[string]any)["n"] != int64(1) {
		t.Fatalf("dict = %#v %v", v, err)
	}
	if v, _ := resource.NormalizeDefaultsValue(map[string]any{"type": "float", "value": 48}); v != float64(48) {
		t.Fatalf("float = %#v", v)
	}
	if !sameDefaults(int64(48), float64(48)) || sameDefaults("48", int64(48)) {
		t.Fatal("sameDefaults")
	}
	if d, h, k := resource.ParseDefaultsItem(resource.DefaultsItemName("NSGlobalDomain", true, "a:b")); d != "NSGlobalDomain" || !h || k != "a:b" {
		t.Fatal("item name round trip")
	}
}

func TestDefaultsProvider(t *testing.T) {
	export, _ := plist.Encode(map[string]any{"autohide": false, "tilesize": int64(48), "other": "x"})
	var calls []string
	orig := cmdutil.RunSimpleFn
	t.Cleanup(func() { cmdutil.RunSimpleFn = orig })
	cmdutil.RunSimpleFn = func(_ context.Context, name string, args ...string) (string, string, error) {
		cmd := strings.Join(append([]string{name}, args...), " ")
		calls = append(calls, cmd)
		if strings.HasPrefix(cmd, "defaults export") {
			return string(export), "", nil
		}
		return "", "", nil
	}
	g := defaultsGroup(t, "    autohide: true\n    tilesize: 48\n    orientation: left\n    persistent-apps: {type: array, value: []}\n")
	state := []provider.ResourceState{{Kind: "MacOSDefaults", Group: "dock", Items: []resource.ItemState{{Name: "com.apple.dock:autohide"}, {Name: "com.apple.dock:gone"}}}}
	p := NewDefaultsProvider()
	plan := p.Reconcile(t.Context(), []resource.ResourceGroup[any]{g}, state)

	if len(plan.Modifications) != 1 || plan.Modifications[0].Changes[0].Diff != "com.apple.dock autohide: false → true" {
		t.Fatalf("modifications = %+v", plan.Modifications)
	}
	if len(plan.Additions) != 1 || len(plan.Additions[0].Items) != 2 {
		t.Fatalf("additions = %+v", plan.Additions)
	}
	if len(plan.Removals) != 1 || plan.Removals[0].Items[0].Name != "com.apple.dock:gone" {
		t.Fatalf("removals = %+v (other keys must never be removed)", plan.Removals)
	}
	calls = nil
	if _, err := p.Apply(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(calls, "\n")
	for _, want := range []string{
		"defaults write com.apple.dock orientation -string left",
		"defaults write com.apple.dock autohide -bool true",
		"defaults delete com.apple.dock gone",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in\n%s", want, joined)
		}
	}
	if !strings.Contains(joined, "defaults import com.apple.dock ") {
		t.Errorf("arrays must go through defaults import:\n%s", joined)
	}

	g = defaultsGroup(t, "    autohide: false\n")
	g.RawSpec = func() resource.MacOSDefaultsSpec {
		s := g.RawSpec.(resource.MacOSDefaultsSpec)
		s.RemoveUnmanaged = true
		return s
	}()
	plan = p.Reconcile(t.Context(), []resource.ResourceGroup[any]{g}, nil)
	if len(plan.Removals) != 1 || len(plan.Removals[0].Items) != 2 {
		t.Fatalf("removeUnmanaged removals = %+v", plan.Removals)
	}
}
