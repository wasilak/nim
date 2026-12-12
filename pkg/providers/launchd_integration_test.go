//go:build integration && darwin

package providers

import (
	"os/exec"
	"testing"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// TestLaunchdReal loads a /usr/bin/true agent from a temp dir and unloads it.
func TestLaunchdReal(t *testing.T) {
	p := NewLaunchdProvider()
	p.Dir = t.TempDir()
	const label = "com.wasilak.nim.test.agent"
	t.Cleanup(func() { _ = exec.Command("launchctl", "bootout", p.Domain+"/"+label).Run() })
	r, err := resource.UnmarshalYAML([]byte("apiVersion: github.com/wasilak/nim/v1\nkind: LaunchAgents\nmetadata:\n  name: t\nspec:\n  agents:\n    - label: " + label + "\n      program: [/usr/bin/true]\n"))
	if err != nil {
		t.Fatal(err)
	}
	g := r.ToGroup()
	res, err := p.Apply(t.Context(), p.Reconcile(t.Context(), []resource.ResourceGroup[any]{g}, nil))
	if err != nil || len(res) != 1 || res[0].Err != nil {
		t.Fatalf("apply: %+v %v", res, err)
	}
	state := []provider.ResourceState{{Kind: g.Kind, Group: g.Name, Items: []resource.ItemState{{Name: label}}}}
	if plan := p.Reconcile(t.Context(), []resource.ResourceGroup[any]{g}, state); len(plan.InSync) != 1 {
		t.Fatalf("loaded agent must be in sync: %+v", plan)
	}
	if res, _ := p.Apply(t.Context(), p.Reconcile(t.Context(), nil, state)); res[0].Err != nil {
		t.Fatal(res[0].Err)
	}
	if loaded, _ := p.agentStatus(t.Context(), label); loaded {
		t.Fatal("agent still loaded after removal")
	}
}
