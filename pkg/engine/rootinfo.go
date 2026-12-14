package engine

import (
	"context"
	"strings"
	"time"

	"github.com/wasilak/nim/pkg/execx"
)

// RootNote describes the git state of the dotfiles root for the plan header.
// It returns "" when the root is on its default branch and clean, so the
// header stays quiet in the normal case. defaultBranch may be empty when it is
// unknown; main and master count as default then.
func RootNote(branch, defaultBranch string, dirty bool) string {
	if branch == "" {
		return ""
	}
	isDefault := branch == defaultBranch || (defaultBranch == "" && (branch == "main" || branch == "master"))
	if isDefault && !dirty {
		return ""
	}
	note := "branch " + branch
	if branch == "HEAD" {
		note = "detached HEAD"
	}
	if dirty {
		note += ", dirty"
	}
	return note
}

// rootNote reads the git state of the dotfiles root. Any git problem (not a
// repository, no commits, git missing) gives "".
func (e *Engine) rootNote(ctx context.Context) string {
	if e.Config == nil || e.Config.DotfilesRoot == "" {
		return ""
	}
	git := func(args ...string) (string, bool) {
		res, err := execx.Run(ctx, execx.Spec{Argv: append([]string{"git"}, args...), Dir: e.Config.DotfilesRoot, Timeout: 5 * time.Second})
		return strings.TrimSpace(res.Stdout), err == nil
	}
	branch, ok := git("rev-parse", "--abbrev-ref", "HEAD")
	if !ok {
		return ""
	}
	def, _ := git("symbolic-ref", "--short", "refs/remotes/origin/HEAD")
	def = strings.TrimPrefix(def, "origin/")
	status, ok := git("status", "--porcelain")
	if !ok {
		return ""
	}
	return RootNote(branch, def, status != "")
}
