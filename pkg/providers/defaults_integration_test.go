//go:build integration && darwin

package providers

import (
	"os/exec"
	"testing"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// TestDefaultsReal writes to the dedicated domain com.wasilak.nim.test and
// deletes it afterwards.
func TestDefaultsReal(t *testing.T) {
	const domain = "com.wasilak.nim.test"
	t.Cleanup(func() { _ = exec.Command("defaults", "delete", domain).Run() })
	y := "apiVersion: github.com/wasilak/nim/v1\nkind: MacOSDefaults\nmetadata:\n  name: t\nspec:\n  domain: " + domain + "\n  settings:\n" +
		"    flag: true\n    size: 48\n    delay: 0.25\n    name: nim\n    list: [a, 1]\n    nested: {type: dict, value: {k: v}}\n"
	r, err := resource.UnmarshalYAML([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	g := r.ToGroup()
	p := NewDefaultsProvider()
	plan := p.Reconcile(t.Context(), []resource.ResourceGroup[any]{g}, nil)
	if len(plan.Additions) != 1 || len(plan.Additions[0].Items) != 6 {
		t.Fatalf("plan = %+v", plan)
	}
	res, err := p.Apply(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	var items []resource.ItemState
	for _, it := range g.Items {
		items = append(items, resource.ItemState{Name: it.Name})
	}
	state := []provider.ResourceState{{Kind: g.Kind, Group: g.Name, Items: items}}
	plan = p.Reconcile(t.Context(), []resource.ResourceGroup[any]{g}, state)
	if len(plan.InSync) != 1 || len(plan.Additions)+len(plan.Modifications) != 0 {
		t.Fatalf("after apply the domain must be in sync: %+v", plan)
	}
}
