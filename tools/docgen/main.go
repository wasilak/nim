// Command docgen generates the reference part of the docs site from the code:
// one page per manifest kind, one page per CLI command, a JSON Schema for
// manifests and the "no changes" kudos cards. It exits non-zero when a manifest field or a command is not
// documented, so new features cannot ship without docs.
//
//	go run ./tools/docgen            # write into site/
//	go run ./tools/docgen -lint      # only report missing docs
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/wasilak/nim/pkg/ui"
)

func main() {
	site := flag.String("site", "site", "docs site root")
	src := flag.String("src", "pkg/resource", "package with the manifest types")
	lint := flag.Bool("lint", false, "only check that everything is documented")
	flag.Parse()

	if err := run(*site, *src, *lint); err != nil {
		fmt.Fprintln(os.Stderr, "docgen:", err)
		os.Exit(1)
	}
}

func run(site, src string, lintOnly bool) error {
	docs, err := parseDocs(src)
	if err != nil {
		return err
	}
	kinds, err := buildKinds(docs)
	if err != nil {
		return err
	}
	meta := metadataFields(docs)
	cmds := buildCommands()

	var problems []string
	problems = append(problems, lintKinds(kinds, meta)...)
	problems = append(problems, lintCommands(cmds)...)
	sort.Strings(problems)

	if !lintOnly {
		files := map[string][]byte{}
		writeKindPages(files, kinds, meta)
		writeCommandPages(files, cmds)
		schema, err := manifestSchema(docs, kinds)
		if err != nil {
			return err
		}
		files["static/schema/manifest.schema.json"] = schema
		kudos, err := json.MarshalIndent(ui.NoChangesKudos(), "", "  ")
		if err != nil {
			return fmt.Errorf("encoding kudos: %w", err)
		}
		files["src/data/kudos.json"] = append(kudos, '\n')
		if err := writeTree(site, files); err != nil {
			return err
		}
	}

	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(os.Stderr, "missing docs:", p)
		}
		return fmt.Errorf("%d undocumented items", len(problems))
	}
	return nil
}

// generatedDirs are owned by docgen: they are emptied before each run so a
// removed kind or command does not leave a stale page behind.
var generatedDirs = []string{
	"docs/reference/kinds",
	"docs/reference/cli",
}

func writeTree(root string, files map[string][]byte) error {
	for _, d := range generatedDirs {
		if err := os.RemoveAll(filepath.Join(root, d)); err != nil {
			return fmt.Errorf("cleaning %s: %w", d, err)
		}
	}
	for rel, data := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return fmt.Errorf("creating %s: %w", filepath.Dir(p), err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return fmt.Errorf("writing %s: %w", p, err)
		}
	}
	return nil
}
