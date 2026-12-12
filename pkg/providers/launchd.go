package providers

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/discover"
	"github.com/wasilak/nim/pkg/plist"
	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/textregion"
)

// LaunchdProvider manages LaunchAgents with launchctl.
type LaunchdProvider struct {
	// Dir is the LaunchAgents directory (default ~/Library/LaunchAgents).
	Dir string
	// Domain is the launchd domain (default gui/<uid>).
	Domain string
}

// NewLaunchdProvider creates a LaunchdProvider for the current user.
func NewLaunchdProvider() *LaunchdProvider {
	return &LaunchdProvider{Dir: expandPath("~/Library/LaunchAgents"), Domain: fmt.Sprintf("gui/%d", os.Getuid())}
}

// Name returns the provider name.
func (p *LaunchdProvider) Name() string { return "launchd" }

// Available checks for launchctl (macOS).
func (p *LaunchdProvider) Available() (bool, string) {
	if cmdutil.CheckExecutable("launchctl") == "" {
		return false, "launchctl not found (macOS only)"
	}
	return true, "launchctl found"
}

func (p *LaunchdProvider) plistPath(label string) string {
	return filepath.Join(p.Dir, label+".plist")
}

// agentPlist renders the plist content of an agent.
func agentPlist(a resource.LaunchAgent) ([]byte, error) {
	if a.Plist != "" {
		data, err := os.ReadFile(a.Plist)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", a.Plist, err)
		}
		return data, nil
	}
	args := make([]any, len(a.Program))
	for i, s := range a.Program {
		args[i] = expandPath(s)
	}
	m := map[string]any{"Label": a.Label, "ProgramArguments": args}
	if a.StartInterval > 0 {
		m["StartInterval"] = int64(a.StartInterval)
	}
	if len(a.StartCalendarInterval) > 0 {
		cal := map[string]any{}
		for k, v := range a.StartCalendarInterval {
			cal[k] = int64(v)
		}
		m["StartCalendarInterval"] = cal
	}
	if a.RunAtLoad {
		m["RunAtLoad"] = true
	}
	if a.KeepAlive {
		m["KeepAlive"] = true
	}
	if len(a.Environment) > 0 {
		env := map[string]any{}
		for k, v := range a.Environment {
			env[k] = v
		}
		m["EnvironmentVariables"] = env
	}
	if a.Stdout != "" {
		m["StandardOutPath"] = expandPath(a.Stdout)
	}
	if a.Stderr != "" {
		m["StandardErrorPath"] = expandPath(a.Stderr)
	}
	return plist.Encode(m)
}

// agentStatus returns whether the agent is loaded and its last exit code.
func (p *LaunchdProvider) agentStatus(ctx context.Context, label string) (loaded bool, lastExit string) {
	out, _, err := cmdutil.RunSimpleFn(ctx, "launchctl", "print", p.Domain+"/"+label)
	if err != nil {
		return false, ""
	}
	for line := range strings.SplitSeq(out, "\n") {
		if strings.HasPrefix(line, "\tlast exit code = ") {
			return true, strings.TrimPrefix(line, "\tlast exit code = ")
		}
	}
	return true, ""
}

// Reconcile compares plist content and loaded state.
func (p *LaunchdProvider) Reconcile(ctx context.Context, desired []resource.ResourceGroup[any], state []provider.ResourceState) provider.GroupPlan {
	var plan provider.GroupPlan
	stateIndex := provider.IndexStateByGroup(state, resource.KindLaunchAgents)
	for _, g := range desired {
		if g.Kind != resource.KindLaunchAgents {
			continue
		}
		spec, _ := g.RawSpec.(resource.LaunchAgentsSpec)
		groupID := g.Kind + "/" + g.Name
		inState := map[string]bool{}
		for _, it := range stateIndex[g.Name].Items {
			inState[it.Name] = true
		}
		var adds []resource.ResourceItem
		var mods []provider.ItemChange
		var sync []resource.ItemState
		declared := map[string]bool{}
		for _, a := range spec.Agents {
			declared[a.Label] = true
			want, err := agentPlist(a)
			if err != nil {
				plan.Warnings = append(plan.Warnings, provider.PlanWarning{GroupID: groupID, ItemID: a.Label, Severity: "error", Message: err.Error()})
				continue
			}
			have, readErr := os.ReadFile(p.plistPath(a.Label))
			loaded, lastExit := p.agentStatus(ctx, a.Label)
			item := resource.ResourceItem{Name: a.Label, Checksum: ContentChecksum(want, plistMarkersOff)}
			switch {
			case readErr != nil && !inState[a.Label]:
				adds = append(adds, item)
			case readErr != nil || !bytes.Equal(have, want) || !loaded:
				reason := "plist changed"
				if readErr != nil {
					reason = "plist missing"
				} else if bytes.Equal(have, want) {
					reason = "not loaded"
				}
				if !inState[a.Label] {
					adds = append(adds, item)
					continue
				}
				mods = append(mods, provider.ItemChange{ItemName: a.Label, NewState: resource.ItemState{Name: a.Label, Checksum: item.Checksum, Status: "present"}, Diff: reason})
			default:
				if lastExit != "" && lastExit != "0" && !strings.HasPrefix(lastExit, "(never") {
					plan.Warnings = append(plan.Warnings, provider.PlanWarning{GroupID: groupID, ItemID: a.Label, Severity: "info", Message: "last exit code " + lastExit})
				}
				sync = append(sync, resource.ItemState{Name: a.Label, Checksum: item.Checksum, Status: "present"})
			}
		}
		var removals []resource.ResourceItem
		for name := range inState {
			if !declared[name] {
				removals = append(removals, resource.ResourceItem{Name: name})
			}
		}
		if len(adds) > 0 {
			plan.Additions = append(plan.Additions, provider.GroupAddition{Kind: g.Kind, Group: g.Name, Items: adds, RawSpec: spec})
		}
		if len(mods) > 0 {
			plan.Modifications = append(plan.Modifications, provider.GroupModification{Kind: g.Kind, Group: g.Name, Changes: mods, RawSpec: spec})
		}
		if len(removals) > 0 {
			plan.Removals = append(plan.Removals, provider.GroupRemoval{Kind: g.Kind, Group: g.Name, Items: removals})
		}
		if len(sync) > 0 && len(adds)+len(mods)+len(removals) == 0 {
			plan.InSync = append(plan.InSync, provider.GroupState{Kind: g.Kind, Group: g.Name, Items: sync})
		}
	}
	for _, s := range statesNotIn(state, desired, resource.KindLaunchAgents) {
		var items []resource.ResourceItem
		for _, it := range s.Items {
			items = append(items, resource.ResourceItem{Name: it.Name})
		}
		plan.Removals = append(plan.Removals, provider.GroupRemoval{Kind: s.Kind, Group: s.Group, Items: items})
	}
	return plan
}

// plistMarkersOff disables ignore markers for plist checksums.
var plistMarkersOff = textregion.Markers{Disabled: true}

// findAgent returns the spec of label.
func findAgent(spec resource.LaunchAgentsSpec, label string) (resource.LaunchAgent, bool) {
	for _, a := range spec.Agents {
		if a.Label == label {
			return a, true
		}
	}
	return resource.LaunchAgent{}, false
}

// Apply writes plists and (re)loads or removes agents.
func (p *LaunchdProvider) Apply(ctx context.Context, plan provider.GroupPlan) ([]provider.ApplyItemResult, error) {
	var results []provider.ApplyItemResult
	for _, a := range plan.Additions {
		spec, _ := a.RawSpec.(resource.LaunchAgentsSpec)
		for _, it := range a.Items {
			agent, _ := findAgent(spec, it.Name)
			results = append(results, provider.ApplyItemResult{Kind: a.Kind, Group: a.Group, Item: it.Name, Op: "add", Err: p.install(ctx, agent, false)})
		}
	}
	for _, m := range plan.Modifications {
		spec, _ := m.RawSpec.(resource.LaunchAgentsSpec)
		for _, c := range m.Changes {
			agent, _ := findAgent(spec, c.ItemName)
			results = append(results, provider.ApplyItemResult{Kind: m.Kind, Group: m.Group, Item: c.ItemName, Op: "modify", Err: p.install(ctx, agent, agent.Restart())})
		}
	}
	for _, r := range plan.Removals {
		for _, it := range r.Items {
			_, _, _ = cmdutil.RunSimpleFn(ctx, "launchctl", "bootout", p.Domain+"/"+it.Name) // not loaded is fine
			err := os.Remove(p.plistPath(it.Name))
			if os.IsNotExist(err) {
				err = nil
			}
			results = append(results, provider.ApplyItemResult{Kind: r.Kind, Group: r.Group, Item: it.Name, Op: "remove", Err: err})
		}
	}
	return results, nil
}

// install writes the plist, reloads the agent and optionally restarts it.
func (p *LaunchdProvider) install(ctx context.Context, a resource.LaunchAgent, restart bool) error {
	if a.Label == "" {
		return fmt.Errorf("agent spec not found")
	}
	data, err := agentPlist(a)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p.Dir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", p.Dir, err)
	}
	path := p.plistPath(a.Label)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	_, _, _ = cmdutil.RunSimpleFn(ctx, "launchctl", "bootout", p.Domain+"/"+a.Label) // not loaded is fine
	if _, stderr, err := cmdutil.RunSimpleFn(ctx, "launchctl", "bootstrap", p.Domain, path); err != nil {
		return fmt.Errorf("launchctl bootstrap %s: %s: %w", a.Label, strings.TrimSpace(stderr), err)
	}
	if restart {
		if _, stderr, err := cmdutil.RunSimpleFn(ctx, "launchctl", "kickstart", "-k", p.Domain+"/"+a.Label); err != nil {
			return fmt.Errorf("launchctl kickstart %s: %s: %w", a.Label, strings.TrimSpace(stderr), err)
		}
	}
	return nil
}

// Import is not supported.
func (p *LaunchdProvider) Import(_ context.Context, _ string) (provider.ResourceState, error) {
	return provider.ResourceState{}, fmt.Errorf("import not supported for launch agents")
}

// Discover implements provider.Discoverer: plists in the LaunchAgents dir.
// Detail is the plist path.
func (p *LaunchdProvider) Discover(_ context.Context) ([]provider.DiscoveredItem, error) {
	entries, err := os.ReadDir(p.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading %s: %w", p.Dir, err)
	}
	var out []provider.DiscoveredItem
	for _, e := range entries {
		if label, ok := strings.CutSuffix(e.Name(), ".plist"); ok && !e.IsDir() {
			out = append(out, provider.DiscoveredItem{Kind: resource.KindLaunchAgents, Name: label, Detail: filepath.Join(p.Dir, e.Name())})
		}
	}
	return out, nil
}

func init() {
	discover.RegisterSpecBuilder(resource.KindLaunchAgents, launchAgentsSpec)
}

// launchAgentsSpec rebuilds agent fields from discovered plists.
func launchAgentsSpec(items []provider.DiscoveredItem, home string) map[string]any {
	var agents []map[string]any
	for _, it := range items {
		agent := map[string]any{"label": it.Name}
		data, err := os.ReadFile(it.Detail)
		if err == nil {
			if v, err := plist.Decode(data); err == nil {
				if m, ok := v.(map[string]any); ok {
					fillAgent(agent, m, home)
				}
			}
		}
		if _, ok := agent["program"]; !ok {
			continue // unreadable or binary plist: cannot describe it
		}
		agents = append(agents, agent)
	}
	return map[string]any{"agents": agents}
}

// fillAgent maps plist keys to LaunchAgent fields.
func fillAgent(agent, m map[string]any, home string) {
	var program []string
	if args, ok := m["ProgramArguments"].([]any); ok {
		for _, a := range args {
			program = append(program, discover.TildePath(fmt.Sprint(a), home))
		}
	} else if prog, ok := m["Program"].(string); ok {
		program = []string{discover.TildePath(prog, home)}
	}
	if len(program) > 0 {
		agent["program"] = program
	}
	if v, ok := m["StartInterval"].(int64); ok {
		agent["startInterval"] = v
	}
	if cal, ok := m["StartCalendarInterval"].(map[string]any); ok {
		out := map[string]any{}
		for k, v := range cal {
			if n, ok := v.(int64); ok {
				out[k] = n
			}
		}
		agent["startCalendarInterval"] = out
	}
	for plistKey, field := range map[string]string{"RunAtLoad": "runAtLoad", "KeepAlive": "keepAlive"} {
		if v, ok := m[plistKey].(bool); ok && v {
			agent[field] = true
		}
	}
	if env, ok := m["EnvironmentVariables"].(map[string]any); ok {
		out := map[string]any{}
		for k, v := range env {
			out[k] = fmt.Sprint(v)
		}
		agent["environment"] = out
	}
	for plistKey, field := range map[string]string{"StandardOutPath": "stdout", "StandardErrorPath": "stderr"} {
		if v, ok := m[plistKey].(string); ok {
			agent[field] = discover.TildePath(v, home)
		}
	}
}
