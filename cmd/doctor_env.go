package cmd

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/style"
)

var doctorCheckEnvFlag bool

// envRefRe matches .Env.NAME and (index .Env "NAME") in templates.
var envRefRe = regexp.MustCompile(`\.Env\.([A-Za-z_][A-Za-z0-9_]*)|index\s+\.Env\s+"([^"]+)"`)

// envUsage is one template reference to an environment variable.
type envUsage struct {
	File string
	Line int
	Var  string
}

// scanEnvUsage finds .Env references under root (values.yaml, profiles.yaml
// and everything under resources/) whose variable lookup reports unset.
func scanEnvUsage(root string, lookup func(string) (string, bool)) ([]envUsage, error) {
	var out []envUsage
	scan := func(path string) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("reading %s: %w", path, err)
		}
		if len(data) > 1<<20 || bytes.IndexByte(data[:min(len(data), 8192)], 0) >= 0 {
			return nil // large or binary: not a template
		}
		for i, line := range strings.Split(string(data), "\n") {
			for _, m := range envRefRe.FindAllStringSubmatch(line, -1) {
				name := m[1] + m[2]
				if _, set := lookup(name); !set {
					out = append(out, envUsage{File: path, Line: i + 1, Var: name})
				}
			}
		}
		return nil
	}
	for _, f := range []string{"values.yaml", "profiles.yaml"} {
		if _, err := os.Stat(filepath.Join(root, f)); err == nil {
			if err := scan(filepath.Join(root, f)); err != nil {
				return nil, err
			}
		}
	}
	res := filepath.Join(root, "resources")
	err := filepath.WalkDir(res, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && path == res {
				return filepath.SkipDir
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		return scan(path)
	})
	if err != nil {
		return nil, fmt.Errorf("scanning %s: %w", res, err)
	}
	return out, nil
}

// runCheckEnvUsage lists templates that read environment variables which
// are not set now: the usual sign of running nim from a shell that did not
// load ~/.env. It returns an error when any are found.
func runCheckEnvUsage() error {
	cfg, err := config.LoadConfigFromDefaultPath()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	usages, err := scanEnvUsage(cfg.DotfilesRoot, os.LookupEnv)
	if err != nil {
		return err
	}
	if len(usages) == 0 {
		fmt.Println(style.Iconf(style.StyledIconSuccess, style.Success, "Every .Env variable used by templates is set."))
		return nil
	}
	byVar := map[string][]envUsage{}
	for _, u := range usages {
		byVar[u.Var] = append(byVar[u.Var], u)
	}
	vars := make([]string, 0, len(byVar))
	for v := range byVar {
		vars = append(vars, v)
	}
	slices.Sort(vars)
	fmt.Println(style.Warning.Render("Templates read environment variables that are not set in this shell:"))
	for _, v := range vars {
		fmt.Printf("\n  %s (%d references)\n", style.Bold.Render(v), len(byVar[v]))
		for _, u := range byVar[v] {
			rel, relErr := filepath.Rel(cfg.DotfilesRoot, u.File)
			if relErr != nil {
				rel = u.File
			}
			fmt.Printf("    %s:%d\n", rel, u.Line)
		}
	}
	fmt.Println()
	fmt.Println("Load them before running nim, or replace them with facts and profiles (see docs/profiles.md).")
	return fmt.Errorf("%d unset environment variable(s) used by templates", len(vars))
}
