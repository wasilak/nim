package providers

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/discover"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

func agentGroup(t *testing.T, extra string) resource.ResourceGroup[any] {
	t.Helper()
	y := "apiVersion: github.com/wasilak/nim/v1\nkind: LaunchAgents\nmetadata:\n  name: backups\nspec:\n  agents:\n" +
		"    - label: com.example.restic\n      program: [/opt/homebrew/bin/restic, backup, ~/Documents]\n      startCalendarInterval: {Hour: 2, Minute: 0}\n      runAtLoad: true\n      environment: {RESTIC_REPOSITORY: /r}\n      stdout: ~/Library/Logs/restic.log\n" + extra
	r, err := resource.UnmarshalYAML([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	return r.ToGroup()
}

func TestLaunchdProvider(t *testing.T) {
	t.Setenv("HOME", "/Users/me")
	dir := t.TempDir()
	loaded := false
	var calls []string
	orig := cmdutil.RunSimpleFn
	t.Cleanup(func() { cmdutil.RunSimpleFn = orig })
	cmdutil.RunSimpleFn = func(_ context.Context, name string, args ...string) (string, string, error) {
		cmd := strings.Join(append([]string{name}, args...), " ")
		calls = append(calls, cmd)
		switch {
		case strings.HasPrefix(cmd, "launchctl print"):
			if !loaded {
				return "", "not found", os.ErrNotExist
			}
			return "gui/501/com.example.restic = {\n\tstate = not running\n\tlast exit code = 1\n}", "", nil
		case strings.HasPrefix(cmd, "launchctl bootstrap"):
			loaded = true
		}
		return "", "", nil
	}
	p := &LaunchdProvider{Dir: dir, Domain: "gui/501"}
	g := agentGroup(t, "")
	state := func() []provider.ResourceState {
		return []provider.ResourceState{{Kind: "LaunchAgents", Group: "backups", Items: []resource.ItemState{{Name: "com.example.restic"}}}}
	}
	apply := func(plan provider.GroupPlan) {
		t.Helper()
		res, err := p.Apply(t.Context(), plan)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range res {
			if r.Err != nil {
				t.Fatal(r.Err)
			}
		}
	}

	plan := p.Reconcile(t.Context(), []resource.ResourceGroup[any]{g}, nil)
	if len(plan.Additions) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	calls = nil
	apply(plan)
	path := filepath.Join(dir, "com.example.restic.plist")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<string>/Users/me/Documents</string>", "<key>Hour</key>", "<key>RunAtLoad</key>", "/Users/me/Library/Logs/restic.log"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("plist misses %q:\n%s", want, data)
		}
	}
	if got := strings.Join(calls, "\n"); got != "launchctl bootout gui/501/com.example.restic\nlaunchctl bootstrap gui/501 "+path {
		t.Fatalf("add calls:\n%s", got)
	}

	// In sync; a failing last exit code is reported as info.
	plan = p.Reconcile(t.Context(), []resource.ResourceGroup[any]{g}, state())
	if len(plan.InSync) != 1 || len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0].Message, "last exit code 1") {
		t.Fatalf("in sync plan = %+v", plan)
	}

	// Changed agent: rewritten, reloaded and restarted.
	g2 := agentGroup(t, "      keepAlive: true\n")
	plan = p.Reconcile(t.Context(), []resource.ResourceGroup[any]{g2}, state())
	if len(plan.Modifications) != 1 || plan.Modifications[0].Changes[0].Diff != "plist changed" {
		t.Fatalf("modify plan = %+v", plan)
	}
	calls = nil
	apply(plan)
	if !strings.Contains(strings.Join(calls, "\n"), "launchctl kickstart -k gui/501/com.example.restic") {
		t.Fatalf("modify must restart: %v", calls)
	}
	g3 := agentGroup(t, "      keepAlive: true\n      startInterval: 60\n      restartOnChange: false\n")
	calls = nil
	apply(p.Reconcile(t.Context(), []resource.ResourceGroup[any]{g3}, state()))
	if strings.Contains(strings.Join(calls, "\n"), "kickstart") {
		t.Fatalf("restartOnChange false must not restart: %v", calls)
	}

	// Not loaded is drift.
	loaded = false
	if plan := p.Reconcile(t.Context(), []resource.ResourceGroup[any]{g3}, state()); len(plan.Modifications) != 1 || plan.Modifications[0].Changes[0].Diff != "not loaded" {
		t.Fatalf("not loaded plan = %+v", plan)
	}

	// Discover and YAML round trip.
	found, err := p.Discover(t.Context())
	if err != nil || len(found) != 1 {
		t.Fatalf("discover = %+v %v", found, err)
	}
	y, err := discover.Manifest(resource.KindLaunchAgents, found, "/Users/me", discover.Header{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := resource.UnmarshalYAML(y)
	if err != nil || r.Validate() != nil {
		t.Fatalf("round trip: %v\n%s", err, y)
	}
	if !strings.Contains(string(y), "- ~/Documents") || !strings.Contains(string(y), "startInterval: 60") {
		t.Fatalf("manifest:\n%s", y)
	}

	// Removal: unload and delete.
	calls = nil
	apply(p.Reconcile(t.Context(), nil, state()))
	if _, err := os.Stat(path); !os.IsNotExist(err) || !strings.Contains(strings.Join(calls, "\n"), "launchctl bootout") {
		t.Fatalf("removal: %v %v", err, calls)
	}
}
