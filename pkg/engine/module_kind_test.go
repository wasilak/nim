package engine

import "testing"

// A Module manifest has no provider and no state: on its own it plans nothing.
func TestPlanWithOnlyModuleManifest(t *testing.T) {
	y := "apiVersion: github.com/wasilak/nim/v1\nkind: Module\nmetadata:\n  name: git\nspec:\n  source: path:modules/git\n"
	e, _ := currentEngine(t, map[string]string{"module.yaml": y}, nil)

	result, err := e.Plan(t.Context(), PlanOptions{Namespace: "default"})
	if err != nil {
		t.Fatal(err)
	}
	if result.HasChanges {
		t.Errorf("HasChanges = true, want false")
	}
	if len(result.ProviderPlans) != 0 {
		t.Errorf("ProviderPlans = %v, want none", result.ProviderPlans)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("Warnings = %v, want none", result.Warnings)
	}
}
