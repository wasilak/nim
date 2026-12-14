// Package handlers collects onChange handlers from manifests, works out
// which ones an apply triggers, orders them and runs them once each.
//
// A resource notifies handlers with metadata.notify (any item change) or
// item-level notify; metadata.onChange is a shorthand that creates an
// anonymous handler named "<Kind>/<name>#onChange".
package handlers

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/wasilak/nim/pkg/execx"
	"github.com/wasilak/nim/pkg/graph"
	"github.com/wasilak/nim/pkg/resource"
)

// Handler is one runnable handler.
type Handler struct {
	Name      string
	Exec      execx.Spec
	Enabled   bool
	DependsOn []string
	Origin    string
}

// Set is the handler configuration of one plan.
type Set struct {
	// Handlers are the active handlers by name.
	Handlers map[string]Handler
	// GroupNotify maps "Kind/Group" to the handlers notified by any item change.
	GroupNotify map[string][]string
	// ItemNotify maps "Kind/Group[Item]" to item-level handlers.
	ItemNotify map[string][]string
	// Warnings are non-fatal problems (handler filtered out by namespace).
	Warnings []string
}

// Trigger is a handler that will run and the IDs that triggered it.
type Trigger struct {
	Name string   `json:"name"`
	IDs  []string `json:"triggered_by"`
}

// Change is one successfully changed item.
type Change struct {
	Kind, Group, Item string
}

// ID returns "Kind/Group[Item]".
func (c Change) ID() string { return fmt.Sprintf("%s/%s[%s]", c.Kind, c.Group, c.Item) }

// OnChangeName returns the anonymous handler name for a resource's onChange.
func OnChangeName(kind, name string) string { return kind + "/" + name + "#onChange" }

// Build creates the handler set. all is every loaded resource (all
// namespaces) and is used to tell an unknown handler name (error) from one
// filtered out by namespace (warning); active is the filtered set.
func Build(all, active []resource.Resource) (*Set, error) {
	known := map[string]bool{}
	for _, r := range all {
		if h, ok := r.(*resource.Handler); ok {
			known[h.Metadata.Name] = true
		}
	}
	s := &Set{Handlers: map[string]Handler{}, GroupNotify: map[string][]string{}, ItemNotify: map[string][]string{}}
	for _, r := range active {
		h, ok := r.(*resource.Handler)
		if !ok {
			continue
		}
		if _, dup := s.Handlers[h.Metadata.Name]; dup {
			return nil, fmt.Errorf("handler %q declared twice (%s)", h.Metadata.Name, h.GetOrigin())
		}
		timeout, err := h.TimeoutDuration()
		if err != nil {
			return nil, err
		}
		s.Handlers[h.Metadata.Name] = Handler{
			Name:      h.Metadata.Name,
			Exec:      execx.Spec{Shell: h.Spec.Run, Argv: h.Spec.Command, Env: h.Spec.Env, Timeout: timeout},
			Enabled:   h.Enabled(),
			DependsOn: h.Spec.DependsOn,
			Origin:    h.GetOrigin().String(),
		}
	}

	check := func(r resource.Resource, names []string, where string) []string {
		var ok []string
		for _, n := range names {
			switch {
			case s.Handlers[n].Name != "":
				ok = append(ok, n)
			case known[n]:
				s.Warnings = append(s.Warnings, fmt.Sprintf("%s notifies handler %q, which is not active in this namespace; it will not run",
					resource.FormatAddress(r.GetKind(), r.GetMetadata().Name, ""), n))
			default:
				return nil
			}
		}
		return ok
	}
	for _, r := range active {
		if _, isHandler := r.(*resource.Handler); isHandler {
			continue
		}
		meta := r.GetMetadata()
		groupID := r.GetKind() + "/" + meta.Name
		names := meta.Notify
		if unknown := firstUnknown(names, s.Handlers, known); unknown != "" {
			return nil, fmt.Errorf("%s (%s): notify: unknown handler %q", resource.FormatAddress(r.GetKind(), meta.Name, ""), r.GetOrigin(), unknown)
		}
		notified := check(r, names, groupID)
		if meta.OnChange != "" {
			name := OnChangeName(r.GetKind(), meta.Name)
			s.Handlers[name] = Handler{Name: name, Exec: execx.Spec{Shell: meta.OnChange}, Enabled: true, Origin: r.GetOrigin().String()}
			notified = append(notified, name)
		}
		if len(notified) > 0 {
			s.GroupNotify[groupID] = notified
		}
		g := r.ToGroup()
		for _, it := range g.Items {
			if len(it.Notify) == 0 {
				continue
			}
			if unknown := firstUnknown(it.Notify, s.Handlers, known); unknown != "" {
				return nil, fmt.Errorf("%s (%s): notify: unknown handler %q", resource.FormatAddress(r.GetKind(), meta.Name, it.Name), r.GetOrigin(), unknown)
			}
			if itemNames := check(r, it.Notify, groupID); len(itemNames) > 0 {
				s.ItemNotify[fmt.Sprintf("%s/%s[%s]", g.Kind, g.Name, it.Name)] = itemNames
			}
		}
	}

	for _, h := range s.Handlers {
		for _, dep := range h.DependsOn {
			if _, ok := s.Handlers[dep]; !ok && !known[dep] {
				return nil, fmt.Errorf("handler %q (%s): dependsOn: unknown handler %q", h.Name, h.Origin, dep)
			}
		}
	}
	if err := s.validateCycles(); err != nil {
		return nil, err
	}
	return s, nil
}

// firstUnknown returns the first name that is neither active nor known.
func firstUnknown(names []string, active map[string]Handler, known map[string]bool) string {
	for _, n := range names {
		if _, ok := active[n]; !ok && !known[n] {
			return n
		}
	}
	return ""
}

// validateCycles reports a dependsOn cycle between active handlers.
func (s *Set) validateCycles() error {
	d := graph.New()
	for _, h := range s.Handlers {
		var deps []graph.NodeID
		for _, dep := range h.DependsOn {
			if _, ok := s.Handlers[dep]; ok {
				deps = append(deps, graph.NodeID(dep))
			}
		}
		if err := d.AddNode(&graph.Node{ID: graph.NodeID(h.Name), Kind: resource.KindHandler, DependsOn: deps}); err != nil {
			return fmt.Errorf("handler graph: %w", err)
		}
	}
	if err := d.Validate(); err != nil {
		return fmt.Errorf("handlers: %w", err)
	}
	return nil
}

// Triggers returns the handlers that changes trigger, in run order. Disabled
// handlers (when guard) are left out.
func (s *Set) Triggers(changes []Change) []Trigger {
	if s == nil {
		return nil
	}
	ids := map[string][]string{}
	for _, c := range changes {
		names := append(slices.Clone(s.GroupNotify[c.Kind+"/"+c.Group]), s.ItemNotify[c.ID()]...)
		for _, n := range names {
			if h, ok := s.Handlers[n]; ok && h.Enabled && !slices.Contains(ids[n], c.ID()) {
				ids[n] = append(ids[n], c.ID())
			}
		}
	}
	var names []string
	for n := range ids {
		names = append(names, n)
	}
	var out []Trigger
	for _, n := range s.Order(names) {
		slices.Sort(ids[n])
		out = append(out, Trigger{Name: n, IDs: ids[n]})
	}
	return out
}

// Order sorts names so each handler runs after the handlers it depends on
// (when both run), with ties broken by name. Cycles are rejected by Build.
func (s *Set) Order(names []string) []string {
	pending := map[string]bool{}
	for _, n := range names {
		pending[n] = true
	}
	var out []string
	for len(pending) > 0 {
		var ready []string
		for n := range pending {
			blocked := false
			for _, dep := range s.Handlers[n].DependsOn {
				if pending[dep] {
					blocked = true
					break
				}
			}
			if !blocked {
				ready = append(ready, n)
			}
		}
		if len(ready) == 0 { // unreachable after Build; never loop forever
			for n := range pending {
				ready = append(ready, n)
			}
		}
		slices.Sort(ready)
		out = append(out, ready[0])
		delete(pending, ready[0])
	}
	return out
}

// Result is the outcome of one handler run.
type Result struct {
	Name     string
	IDs      []string
	Duration time.Duration
	Exec     execx.Result
	Err      error
}

// RunOptions holds values passed to every handler's environment.
type RunOptions struct {
	Namespace string
	Profile   string
	// OnStart is called before each handler runs (may be nil).
	OnStart func(name string)
}

// Run executes triggers in order. Every handler runs even if an earlier one
// failed; failures are returned in the results.
func (s *Set) Run(ctx context.Context, triggers []Trigger, opts RunOptions) []Result {
	results := make([]Result, 0, len(triggers))
	for _, t := range triggers {
		if ctx.Err() != nil {
			results = append(results, Result{Name: t.Name, IDs: t.IDs, Err: ctx.Err()})
			continue
		}
		h := s.Handlers[t.Name]
		if opts.OnStart != nil {
			opts.OnStart(t.Name)
		}
		spec := h.Exec
		env := map[string]string{
			"NIM_HANDLER":     t.Name,
			"NIM_CHANGED_IDS": strings.Join(t.IDs, "\n"),
			"NIM_NAMESPACE":   opts.Namespace,
			"NIM_PROFILE":     opts.Profile,
		}
		for k, v := range h.Exec.Env {
			env[k] = v
		}
		spec.Env = env
		res, err := execx.RunFn(ctx, spec)
		results = append(results, Result{Name: t.Name, IDs: t.IDs, Duration: res.Duration, Exec: res, Err: err})
	}
	return results
}

// List returns the active handlers sorted by name.
func (s *Set) List() []Handler {
	out := make([]Handler, 0, len(s.Handlers))
	for _, h := range s.Handlers {
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b Handler) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

// LastLines returns the last n lines of s.
func LastLines(s string, n int) []string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}
