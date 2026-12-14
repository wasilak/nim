package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/facts"
	"github.com/wasilak/nim/pkg/graph"
	"github.com/wasilak/nim/pkg/handlers"
	"github.com/wasilak/nim/pkg/profiles"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/versionlock"
)

// WhyMatch explains one managed item.
type WhyMatch struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Group     string `json:"group"`
	Item      string `json:"item"`
	Namespace string `json:"namespace,omitempty"`
	Active    bool   `json:"active"`
	// Inactive explains why the item is not active on this machine.
	Inactive string `json:"inactive_reason,omitempty"`
	// When is the metadata.when condition the item needs (empty: none).
	When string `json:"when,omitempty"`
	// MachineFacts is what this machine has for each fact the condition
	// reads. A fact the machine does not have shows as NotSet.
	MachineFacts map[string]string `json:"machine_facts,omitempty"`

	DeclaredIn     string `json:"declared_in,omitempty"`
	GeneratedFrom  string `json:"generated_from,omitempty"`
	TemplateSource string `json:"template_source,omitempty"`
	SourceFile     string `json:"source_file,omitempty"`

	DependsOn  []string `json:"depends_on,omitempty"`
	Dependents []string `json:"dependents,omitempty"`
	Notifies   []string `json:"notifies,omitempty"`

	InState   bool      `json:"in_state"`
	Version   string    `json:"version,omitempty"`
	Checksum  string    `json:"checksum,omitempty"`
	AppliedAt time.Time `json:"applied_at,omitzero"`

	GitAdded   string `json:"git_added,omitempty"`
	GitLast    string `json:"git_last,omitempty"`
	LockEntry  string `json:"lock,omitempty"`
	OrphanOnly bool   `json:"orphan,omitempty"` // only in state, no manifest declares it
}

// NotSet is shown in place of a fact that this machine does not have.
const NotSet = "(not set)"

// WhyResult is the answer of Engine.Why.
type WhyResult struct {
	Query   string     `json:"query"`
	Matches []WhyMatch `json:"matches"`
	// Hint is set when nothing matched: the closest managed parent of a
	// path, or the next step to take.
	Hint string `json:"hint,omitempty"`
}

// whyCandidate is one item of a declared resource.
type whyCandidate struct {
	res  resource.Resource
	item resource.ResourceItem
}

// Why explains where a file, package or resource ID comes from. query is a
// path (~ expanded, symlinks resolved), an item name or a resource ID.
// activeNS is the namespace filter of this run.
func (e *Engine) Why(ctx context.Context, query, activeNS string) (*WhyResult, error) {
	all, err := e.loadResources(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading resources: %w", err)
	}
	st, err := e.StateBackend.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("loading state: %w", err)
	}

	var cands []whyCandidate
	for _, r := range all {
		if r.GetKind() == resource.KindHandler {
			continue
		}
		for _, it := range r.ToGroup().Items {
			cands = append(cands, whyCandidate{res: r, item: it})
		}
	}

	path, isPath := whyPath(query)
	matchesQuery := func(kind, group, item string) bool {
		if isPath {
			return kind == resource.KindManagedFile && samePath(item, path)
		}
		if rid, err := resource.ParseResourceID(query); err == nil && strings.Contains(query, "/") {
			if mp, _ := resource.SplitGroupKey(group); rid.Module != "" && mp != rid.Module {
				return false
			}
			return strings.EqualFold(rid.Kind, kind) && (rid.Group == "" || strings.EqualFold(rid.Group, group)) &&
				(rid.Item == "" || rid.Item == item)
		}
		return strings.EqualFold(item, query) || strings.EqualFold(item[strings.LastIndex(item, "/")+1:], query)
	}

	handlerSet, _ := handlers.Build(all, all) // notify lookup only; errors surface in plan
	out := &WhyResult{Query: query}
	seen := map[string]bool{}
	for _, c := range cands {
		g := c.res.ToGroup()
		if !matchesQuery(g.Kind, g.Name, c.item.Name) {
			continue
		}
		m := e.explain(ctx, c, all, handlerSet, activeNS)
		seen[m.ID] = true
		out.Matches = append(out.Matches, m)
	}
	for _, s := range st.Resources {
		for _, it := range s.Items {
			id := fmt.Sprintf("%s/%s[%s]", s.Kind, s.Group, it.Name)
			if seen[id] || !matchesQuery(s.Kind, s.Group, it.Name) {
				continue
			}
			out.Matches = append(out.Matches, WhyMatch{ID: id, Kind: s.Kind, Group: s.Group, Item: it.Name, OrphanOnly: true})
		}
	}

	lock, _, _ := versionlock.Load(e.lockPath())
	// State and lock details for every match.
	for i := range out.Matches {
		m := &out.Matches[i]
		if g, ok := st.GetResourceGroup(m.Kind, m.Group); ok {
			for _, it := range g.Items {
				if it.Name == m.Item {
					m.InState, m.Version, m.Checksum, m.AppliedAt = true, it.Version, it.Checksum, it.AppliedAt
				}
			}
		}
		if lock != nil {
			if entry, ok := lock.Entries[m.ID]; ok {
				m.LockEntry = entry.Version
				if entry.Mode != "" {
					m.LockEntry += " (" + entry.Mode + ")"
				}
			}
		}
	}
	slices.SortFunc(out.Matches, func(a, b WhyMatch) int { return strings.Compare(a.ID, b.ID) })

	if len(out.Matches) == 0 {
		out.Hint = whyHint(query, path, isPath, cands)
	}
	return out, nil
}

// explain fills the declaration, dependency and git details of a candidate.
func (e *Engine) explain(ctx context.Context, c whyCandidate, all []resource.Resource, hs *handlers.Set, activeNS string) WhyMatch {
	g := c.res.ToGroup()
	meta := c.res.GetMetadata()
	m := WhyMatch{
		ID: fmt.Sprintf("%s/%s[%s]", g.Kind, g.Name, c.item.Name), Kind: g.Kind, Group: g.Name, Item: c.item.Name,
		Namespace:  meta.Namespace,
		DeclaredIn: c.res.GetOrigin().String(),
	}
	if meta.When != nil {
		m.When = profiles.Describe(meta.When)
		m.MachineFacts = map[string]string{}
		var fs facts.Facts
		if e.TemplateContext != nil {
			fs = e.TemplateContext.Facts
		}
		for _, path := range profiles.Paths(meta.When) {
			if v, ok := fs.Get(path); ok {
				m.MachineFacts[path] = fmt.Sprint(v)
			} else {
				m.MachineFacts[path] = NotSet
			}
		}
	}
	m.Active = e.isActive(c.res, activeNS)
	if !m.Active {
		switch {
		case !resource.MatchesNamespaceFilter(c.res, activeNS):
			m.Inactive = fmt.Sprintf("namespace %s does not match the active %s", meta.GetNamespace(), activeNS)
		default:
			m.Inactive = fmt.Sprintf("metadata.when needs %s, this machine has %s", m.When, describeMachineFacts(m.MachineFacts))
		}
	}
	if fe := c.item.FileExtra; fe != nil {
		m.TemplateSource = fe.TemplateSource
		if fe.Source != "" && fe.Source != "(inline)" {
			m.SourceFile = fe.Source
		}
		if fe.GeneratorKey != "" {
			m.GeneratedFrom = fmt.Sprintf("values.yaml: %s[%d]", fe.GeneratorKey, fe.GeneratorIndex)
			if fe.GeneratedFrom != "" {
				m.GeneratedFrom += " via " + fe.GeneratedFrom
			}
		}
	}

	self := graph.ResourceNodeID(g.Kind, g.Name)
	m.DependsOn = slices.Clone(meta.DependsOn)
	for _, r := range all {
		for _, d := range r.GetMetadata().DependsOn {
			if id, err := graph.ResolveAddress(d); err == nil && id == self {
				m.Dependents = append(m.Dependents, r.GetKind()+"/"+r.GetMetadata().Name)
			}
		}
	}
	if hs != nil {
		m.Notifies = append(slices.Clone(hs.GroupNotify[g.Kind+"/"+g.Name]), hs.ItemNotify[m.ID]...)
	}
	m.GitAdded, m.GitLast = e.gitHistory(ctx, c.res.GetOrigin().File, c.item.Name)
	return m
}

// describeMachineFacts renders machine facts as "path=value, ...". A fact that
// is not set comes with the way to set one.
func describeMachineFacts(mf map[string]string) string {
	paths := make([]string, 0, len(mf))
	for p := range mf {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	var parts []string
	hint := false
	for _, p := range paths {
		parts = append(parts, p+"="+mf[p])
		if mf[p] == NotSet && strings.HasPrefix(p, "custom.") {
			hint = true
		}
	}
	out := strings.Join(parts, ", ")
	if hint {
		out += "; set it with facts.set in ~/.nim/config.yaml"
	}
	return out
}

// gitHistory returns the oldest commit that changed the occurrences of name
// in manifest (falling back to values.yaml for templated lists) and the last
// commit touching manifest. Both are empty outside a git repository.
func (e *Engine) gitHistory(ctx context.Context, manifest, name string) (added, last string) {
	if manifest == "" {
		return "", ""
	}
	dir := filepath.Dir(manifest)
	if _, _, err := cmdutil.RunSimpleFn(ctx, "git", "-C", dir, "rev-parse", "--is-inside-work-tree"); err != nil {
		return "", ""
	}
	const format = "--format=%h %ad %s"
	oldest := func(file string) string {
		out, _, err := cmdutil.RunSimpleFn(ctx, "git", "-C", dir, "log", "-S"+name, format, "--date=short", "--", file)
		if err != nil || strings.TrimSpace(out) == "" {
			return ""
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		return lines[len(lines)-1]
	}
	added = oldest(manifest)
	if added == "" && e.Config != nil {
		if a := oldest(filepath.Join(e.Config.DotfilesRoot, "values.yaml")); a != "" {
			added = a + " (values.yaml)"
		}
	}
	if out, _, err := cmdutil.RunSimpleFn(ctx, "git", "-C", dir, "log", "-1", format, "--date=short", "--", manifest); err == nil {
		last = strings.TrimSpace(out)
	}
	return added, last
}

// whyPath interprets query as a path when it looks like one.
func whyPath(query string) (string, bool) {
	if !strings.HasPrefix(query, "/") && !strings.HasPrefix(query, "~") && !strings.HasPrefix(query, ".") {
		return "", false
	}
	p := query
	if strings.HasPrefix(p, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			p = home + p[1:]
		}
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return p, true
}

// samePath compares two paths after resolving symlinks.
func samePath(a, b string) bool {
	if a == b {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// whyHint suggests a next step when nothing matched.
func whyHint(query, path string, isPath bool, cands []whyCandidate) string {
	if !isPath {
		return fmt.Sprintf("%q is not managed; run 'nim discover' to see unmanaged packages", query)
	}
	best := ""
	bestID := ""
	home, _ := os.UserHomeDir()
	for _, c := range cands {
		if c.res.GetKind() != resource.KindManagedFile {
			continue
		}
		dir := filepath.Dir(c.item.Name)
		if dir == home || dir == "/" { // dotfiles in ~ say nothing about a subdirectory
			continue
		}
		if (strings.HasPrefix(path, dir+"/") || path == dir) && len(dir) > len(best) {
			best = dir
			bestID = c.res.GetKind() + "/" + c.res.GetMetadata().Name
		}
	}
	if best != "" {
		return fmt.Sprintf("not managed; closest managed directory: %s (by %s)", best, bestID)
	}
	return "not managed; run 'nim discover --kind ManagedFile' or add it to a ManagedFile"
}
