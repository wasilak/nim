package resource

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// Metadata keys of GitRepositories items.
const (
	MetaGitURL        = "url"
	MetaGitBranch     = "branch"
	MetaGitUpdate     = "update"
	MetaGitSubmodules = "submodules"
	// MetaNoLock marks an item that nim.lock must not pin.
	MetaNoLock = "nolock"
)

// Git update policies.
const (
	GitUpdateNever  = "never"
	GitUpdateFetch  = "fetch"
	GitUpdateFFOnly = "ff-only"
)

// GitRepositories clones and optionally updates git repositories.
type GitRepositories struct {
	BaseResource `yaml:",inline"`
	Spec         GitRepositoriesSpec `yaml:"spec" validate:"required"`
}

// GitRepositoriesSpec contains the repositories.
type GitRepositoriesSpec struct {
	// Root is the base directory for relative repo paths (~ expanded).
	Root string `yaml:"root,omitempty"`
	// Prune deletes a repository removed from this list, but only when its
	// worktree is clean and it has no unpushed commits. Default: stop
	// managing it and leave it on disk.
	Prune bool `yaml:"prune,omitempty"`
	// Repos are the repositories to clone.
	Repos []GitRepo `yaml:"repos" validate:"required,dive"`
}

// GitRepo is one repository.
type GitRepo struct {
	// URL is the clone URL (https or ssh).
	URL string `yaml:"url" validate:"required"`
	// Path is relative to Root, or absolute. Default: the repo name from URL.
	Path string `yaml:"path,omitempty"`
	// Branch is checked out on clone and is the branch ff-only updates.
	Branch string `yaml:"branch,omitempty"`
	// Update is never (default), fetch or ff-only.
	Update string `yaml:"update,omitempty" validate:"omitempty,oneof=never fetch ff-only"`
	// Lock pins the repository to the commit recorded in nim.lock (nim lock
	// records HEAD; apply checks that commit out).
	Lock bool `yaml:"lock,omitempty"`
	// Submodules clones with --recurse-submodules.
	Submodules bool `yaml:"submodules,omitempty"`
	// Notify lists Handler names to run when this repository changes.
	Notify []string `yaml:"notify,omitempty"`
}

// Validate implements Resource.Validate.
func (r GitRepositories) Validate() error {
	if err := ValidateStruct(r); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, repo := range r.Spec.Repos {
		p := r.repoPath(repo)
		if !filepath.IsAbs(p) {
			return fmt.Errorf("GitRepositories %q: repo %s: path must be absolute or under spec.root", r.Metadata.Name, repo.URL)
		}
		if seen[p] {
			return fmt.Errorf("GitRepositories %q: path %s used twice", r.Metadata.Name, p)
		}
		seen[p] = true
	}
	return validateDependsOnAddresses(r.Metadata.DependsOn)
}

// repoPath returns the absolute checkout path of repo.
func (r GitRepositories) repoPath(repo GitRepo) string {
	p := repo.Path
	if p == "" {
		p = repoNameFromURL(repo.URL)
	}
	p = expandTilde(p)
	if !filepath.IsAbs(p) && r.Spec.Root != "" {
		p = filepath.Join(expandTilde(r.Spec.Root), p)
	}
	return filepath.Clean(p)
}

// repoNameFromURL returns "nim" for git@github.com:wasilak/nim.git.
func repoNameFromURL(url string) string {
	base := url
	for _, sep := range []string{"/", ":"} {
		if i := strings.LastIndex(base, sep); i >= 0 {
			base = base[i+1:]
		}
	}
	return strings.TrimSuffix(base, ".git")
}

// ToGroup implements Resource.ToGroup. Items are named by checkout path.
func (r GitRepositories) ToGroup() ResourceGroup[any] {
	items := make([]ResourceItem, 0, len(r.Spec.Repos))
	for _, repo := range r.Spec.Repos {
		update := repo.Update
		if update == "" {
			update = GitUpdateNever
		}
		meta := map[string]string{
			MetaGitURL:        repo.URL,
			MetaGitBranch:     repo.Branch,
			MetaGitUpdate:     update,
			MetaGitSubmodules: strconv.FormatBool(repo.Submodules),
		}
		if !repo.Lock {
			meta[MetaNoLock] = "true"
		}
		items = append(items, ResourceItem{Name: r.repoPath(repo), Metadata: meta, Notify: repo.Notify})
	}
	return ResourceGroup[any]{Kind: r.Kind, Name: r.Metadata.Name, Items: items, RawSpec: r.Spec}
}
