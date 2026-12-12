// Package discover finds unmanaged files, filters discovered items and turns
// them into ready-to-use manifests for `nim discover`.
package discover

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/wasilak/nim/pkg/provider"
	"github.com/wasilak/nim/pkg/resource"
)

// DefaultFilePatterns are scanned when config sets no discover.paths.
// Patterns are globs relative to the home directory; a trailing "/" means
// "files in this directory, up to two levels deep".
var DefaultFilePatterns = []string{".config/*/", ".*rc", ".*profile", ".gitconfig"}

// MaxFileSize is the largest file reported.
const MaxFileSize = 256 * 1024

// FileOptions controls file discovery.
type FileOptions struct {
	Home     string
	Patterns []string
	// Since limits results to files modified within this duration (0 = any).
	Since time.Duration
	// Managed reports whether an absolute path is already managed.
	Managed func(path string) bool
	Now     time.Time
}

// Files returns unmanaged text files. Files that look like secrets are
// returned separately, so callers can warn and never copy them.
func Files(ctx context.Context, opts FileOptions) (files, secrets []provider.DiscoveredItem, err error) {
	if len(opts.Patterns) == 0 {
		opts.Patterns = DefaultFilePatterns
	}
	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	seen := map[string]bool{}
	consider := func(path string) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if seen[path] || (opts.Managed != nil && opts.Managed(path)) {
			return nil
		}
		seen[path] = true
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > MaxFileSize {
			return nil
		}
		if opts.Since > 0 && opts.Now.Sub(info.ModTime()) > opts.Since {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil || isBinary(data) {
			return nil
		}
		item := provider.DiscoveredItem{Kind: resource.KindManagedFile, Name: path, Detail: info.ModTime().Format("2006-01-02")}
		if reason := secretReason(path, data); reason != "" {
			item.Detail = reason
			secrets = append(secrets, item)
			return nil
		}
		files = append(files, item)
		return nil
	}

	for _, pattern := range opts.Patterns {
		dirMode := strings.HasSuffix(pattern, "/")
		matches, err := filepath.Glob(filepath.Join(opts.Home, strings.TrimSuffix(pattern, "/")))
		if err != nil {
			return nil, nil, fmt.Errorf("discover pattern %q: %w", pattern, err)
		}
		for _, m := range matches {
			if !dirMode {
				if err := consider(m); err != nil {
					return nil, nil, err
				}
				continue
			}
			base := strings.Count(m, string(os.PathSeparator))
			err := filepath.WalkDir(m, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil // unreadable entry: skip
				}
				if d.IsDir() {
					if strings.Count(path, string(os.PathSeparator))-base >= 2 || (path != m && strings.HasPrefix(d.Name(), ".")) {
						return filepath.SkipDir
					}
					return nil
				}
				return consider(path)
			})
			if err != nil {
				return nil, nil, err
			}
		}
	}
	slices.SortFunc(files, func(a, b provider.DiscoveredItem) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(secrets, func(a, b provider.DiscoveredItem) int { return strings.Compare(a.Name, b.Name) })
	return files, secrets, nil
}

var (
	secretNameRe    = regexp.MustCompile(`(?i)(token|secret|credential|password|\.pem$|\.key$|^id_[a-z0-9]+(\.pub)?$|^\.netrc$)`)
	privateKeyRe    = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)
	awsAccessKeyRe  = regexp.MustCompile(`AKIA[0-9A-Z]{16}`)
	genericSecretRe = regexp.MustCompile(`(?i)(api[_-]?key|secret|token|password)\s*[:=]\s*['"]?[A-Za-z0-9/+_\-]{16,}`)
)

// secretReason returns why a file looks like it holds a secret ("" if not).
func secretReason(path string, data []byte) string {
	switch {
	case secretNameRe.MatchString(filepath.Base(path)):
		return "file name looks secret"
	case privateKeyRe.Match(data):
		return "contains a private key"
	case awsAccessKeyRe.Match(data):
		return "contains an AWS access key"
	case genericSecretRe.Match(data):
		return "contains a token or password assignment"
	}
	return ""
}

// isBinary reports a NUL byte in the first 8 KiB.
func isBinary(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), 8192)], 0) >= 0
}

// Ignored reports whether name matches any glob in patterns.
func Ignored(name string, patterns []string) bool {
	for _, p := range patterns {
		if ok, _ := filepath.Match(p, name); ok {
			return true
		}
	}
	return false
}
