package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/wasilak/nim/pkg/execx"
	"github.com/wasilak/nim/pkg/handlers"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

func TestApply_Handlers(t *testing.T) {
	tests := []struct {
		name       string
		failGroups map[string]bool
		noHandlers bool
		handlerErr bool
		wantRuns   []string
		wantErr    bool
	}{
		{name: "two changed items run handler once", wantRuns: []string{"reload"}},
		{name: "failed item does not count", failGroups: map[string]bool{"HomeBrewPackages/tools": true, "HomeBrewPackages/fonts": true}, wantErr: true},
		{name: "no-handlers skips", noHandlers: true},
		{name: "handler failure fails apply", handlerErr: true, wantRuns: []string{"reload"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var runs []string
			orig := execx.RunFn
			t.Cleanup(func() { execx.RunFn = orig })
			execx.RunFn = func(_ context.Context, spec execx.Spec) (execx.Result, error) {
				runs = append(runs, spec.Env["NIM_HANDLER"])
				if tt.handlerErr {
					return execx.Result{ExitCode: 1, Stderr: "boom"}, errors.New("exit status 1")
				}
				return execx.Result{}, nil
			}

			fake := newFakeProvider("brew")
			for k, v := range tt.failGroups {
				fake.failGroups[k] = v
			}
			provider.Register("brew", fake, "HomeBrewPackages")
			eng := &Engine{Providers: map[string]provider.Provider{"brew": fake}, StateBackend: &noopStateBackend{}}

			result := buildTestPlanResult(t, "brew")
			result.Handlers = &handlers.Set{
				Handlers:    map[string]handlers.Handler{"reload": {Name: "reload", Exec: execx.Spec{Shell: "true"}, Enabled: true}},
				GroupNotify: map[string][]string{"HomeBrewPackages/tools": {"reload"}, "HomeBrewPackages/fonts": {"reload"}},
				ItemNotify:  map[string][]string{},
			}
			err := eng.Apply(t.Context(), result, ApplyOptions{Confirm: true, NoHandlers: tt.noHandlers})
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if len(runs) != len(tt.wantRuns) || (len(runs) > 0 && runs[0] != tt.wantRuns[0]) {
				t.Fatalf("runs = %v, want %v", runs, tt.wantRuns)
			}
		})
	}
}

func TestPlannedChangesFeedPendingHandlers(t *testing.T) {
	plans := map[string]provider.GroupPlan{"p": {
		Additions:     []provider.GroupAddition{{Kind: "K", Group: "g", Items: []resource.ResourceItem{{Name: "a"}}}},
		Modifications: []provider.GroupModification{{Kind: "K", Group: "g", Changes: []provider.ItemChange{{ItemName: "b"}}}},
		InSync:        []provider.GroupState{{Kind: "K", Group: "g", Items: []resource.ItemState{{Name: "c"}}}},
	}}
	got := plannedChanges(plans)
	if len(got) != 2 {
		t.Fatalf("changes = %+v (in-sync items must not count)", got)
	}
}
