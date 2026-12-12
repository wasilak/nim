package providers

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/wasilak/nim/pkg/cmdutil"
	"github.com/wasilak/nim/pkg/resource"
)

// InstalledVersions implements provider.Versioner: package path → module
// version, read with `go version -m` over the Go bin directory.
func (p *GoProvider) InstalledVersions(ctx context.Context, kind string) (map[string]string, error) {
	if kind != resource.KindGoPackages {
		return nil, nil
	}
	goBin := p.goBin
	if goBin == "" {
		goBin = "go"
	}
	dir, _, err := cmdutil.RunSimpleFn(ctx, goBin, "env", "GOBIN")
	if err != nil {
		return nil, fmt.Errorf("go env GOBIN: %w", err)
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		gopath, _, err := cmdutil.RunSimpleFn(ctx, goBin, "env", "GOPATH")
		if err != nil {
			return nil, fmt.Errorf("go env GOPATH: %w", err)
		}
		// GOPATH may list several entries; binaries go to the first.
		dir = filepath.Join(strings.Split(strings.TrimSpace(gopath), string(filepath.ListSeparator))[0], "bin")
	}
	out, _, err := cmdutil.RunSimpleFn(ctx, goBin, "version", "-m", dir)
	if err != nil {
		return nil, fmt.Errorf("go version -m %s: %w", dir, err)
	}
	return parseGoVersionM(out), nil
}

// parseGoVersionM maps the "path" of each binary to the version of its
// main module ("mod" line).
func parseGoVersionM(out string) map[string]string {
	res := map[string]string{}
	path := ""
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) >= 2 && f[0] == "path":
			path = f[1]
		case len(f) >= 3 && f[0] == "mod" && path != "":
			res[path] = f[2]
			path = ""
		case !strings.HasPrefix(line, "\t") && line != "":
			path = "" // next binary
		}
	}
	return res
}
