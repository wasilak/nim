// Package facts collects machine facts (hostname, OS, hardware, MDM
// enrollment, ...) once per nim invocation. Templates read them as .Facts and
// profile rules match on them.
//
// Every collector has a timeout and fails soft: a fact that cannot be read is
// left out. Private facts (serial number, Wi-Fi SSID) are collected only when
// enabled in config (facts.collect).
package facts

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/user"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wasilak/nim/pkg/execx"
)

// DefaultTimeout is the per-collector timeout.
const DefaultTimeout = 2 * time.Second

// Opt-in fact names for Options.Collect.
const (
	OptSerial = "serial"
	OptSSID   = "ssid"
)

// Facts is a nested map: {"os": {"name": "darwin"}, "hostname": "x"}.
type Facts map[string]any

// Get returns the value at a dot path such as "os.name".
func (f Facts) Get(path string) (any, bool) {
	var cur any = map[string]any(f)
	for part := range strings.SplitSeq(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[part]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// Set stores v at a dot path, creating intermediate maps.
func (f Facts) Set(path string, v any) {
	parts := strings.Split(path, ".")
	m := map[string]any(f)
	for _, p := range parts[:len(parts)-1] {
		next, ok := m[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[p] = next
		}
		m = next
	}
	m[parts[len(parts)-1]] = v
}

// Flatten returns every leaf as "a.b" → value, sorted by key on iteration
// by the caller.
func (f Facts) Flatten() map[string]any {
	out := map[string]any{}
	var walk func(prefix string, m map[string]any)
	walk = func(prefix string, m map[string]any) {
		for k, v := range m {
			key := k
			if prefix != "" {
				key = prefix + "." + k
			}
			if sub, ok := v.(map[string]any); ok {
				walk(key, sub)
				continue
			}
			out[key] = v
		}
	}
	walk("", f)
	return out
}

// Keys returns the flattened keys, sorted.
func (f Facts) Keys() []string {
	return slices.Sorted(maps.Keys(f.Flatten()))
}

// Custom defines a user fact from a command or a file.
type Custom struct {
	Name string `yaml:"name"`
	// Command is a shell snippet. For type bool the fact is true when it
	// exits 0; otherwise it is the trimmed stdout.
	Command string `yaml:"command,omitempty"`
	// File is a path (~ expanded). For type bool the fact is true when the
	// file exists; otherwise it is the trimmed content.
	File string `yaml:"file,omitempty"`
	// Type is bool, string (default) or int.
	Type string `yaml:"type,omitempty"`
}

// Validate checks a custom fact definition.
func (c Custom) Validate() error {
	if c.Name == "" || strings.ContainsAny(c.Name, ". ") {
		return fmt.Errorf("custom fact: invalid name %q", c.Name)
	}
	if (c.Command == "") == (c.File == "") {
		return fmt.Errorf("custom fact %q: set exactly one of command or file", c.Name)
	}
	switch c.Type {
	case "", "string", "bool", "int":
	default:
		return fmt.Errorf("custom fact %q: unknown type %q (bool, string, int)", c.Name, c.Type)
	}
	return nil
}

// Runner runs a command and returns its trimmed stdout.
type Runner func(ctx context.Context, argv ...string) (string, error)

// Options controls collection.
type Options struct {
	// Collect enables opt-in facts (OptSerial, OptSSID).
	Collect []string
	// Custom are user-defined facts, stored under custom.<name>.
	Custom []Custom
	// Set are static facts, stored under custom.<name>. They override a
	// Custom fact with the same name.
	Set map[string]any
	// Timeout per collector (0 = DefaultTimeout).
	Timeout time.Duration
	// Run executes built-in collector commands (nil = real commands).
	Run Runner
	// GOOS overrides runtime.GOOS (tests).
	GOOS string
}

// defaultRunner runs argv through the execx executor.
func defaultRunner(ctx context.Context, argv ...string) (string, error) {
	res, err := execx.RunFn(ctx, execx.Spec{Argv: argv})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(res.Stdout), nil
}

// Collect gathers all facts. Collectors run in parallel.
func Collect(ctx context.Context, opts Options) Facts {
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	if opts.Run == nil {
		opts.Run = defaultRunner
	}
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}

	f := Facts{}
	var mu sync.Mutex
	set := func(path string, v any) {
		mu.Lock()
		defer mu.Unlock()
		f.Set(path, v)
	}

	// Cheap, local facts.
	if h, err := os.Hostname(); err == nil {
		set("hostname", h)
		short, _, _ := strings.Cut(h, ".")
		set("shortHostname", short)
	}
	if u, err := user.Current(); err == nil {
		set("user", u.Username)
		set("home", u.HomeDir)
		set("uid", u.Uid)
	}
	set("os.name", goos)
	set("arch", runtime.GOARCH)

	var wg sync.WaitGroup
	run := func(fn func(ctx context.Context)) {
		wg.Go(func() {
			cctx, cancel := context.WithTimeout(ctx, opts.Timeout)
			defer cancel()
			fn(cctx)
		})
	}
	try := func(ctx context.Context, argv ...string) (string, bool) {
		out, err := opts.Run(ctx, argv...)
		if err != nil {
			slog.Debug("fact collector failed", "cmd", strings.Join(argv, " "), "err", err)
			return "", false
		}
		return out, true
	}

	if goos == "darwin" {
		run(func(ctx context.Context) {
			if v, ok := try(ctx, "sw_vers", "-productVersion"); ok {
				set("os.version", v)
			}
			if v, ok := try(ctx, "sw_vers", "-buildVersion"); ok {
				set("os.build", v)
			}
		})
		run(func(ctx context.Context) {
			if v, ok := try(ctx, "sysctl", "-n", "hw.model"); ok {
				set("hardware.model", v)
			}
		})
		run(func(ctx context.Context) {
			if v, ok := try(ctx, "pmset", "-g", "batt"); ok {
				if strings.Contains(v, "InternalBattery") {
					set("hardware.chassis", "laptop")
				} else {
					set("hardware.chassis", "desktop")
				}
			}
		})
		run(func(ctx context.Context) {
			if v, ok := try(ctx, "profiles", "status", "-type", "enrollment"); ok {
				enrolled, server := parseEnrollment(v)
				set("mdm.enrolled", enrolled)
				if server != "" {
					set("mdm.server", server)
				}
			}
		})
		if slices.Contains(opts.Collect, OptSerial) {
			run(func(ctx context.Context) {
				if v, ok := try(ctx, "ioreg", "-c", "IOPlatformExpertDevice", "-d", "2"); ok {
					if s := parseIORegString(v, "IOPlatformSerialNumber"); s != "" {
						set("hardware.serial", s)
					}
				}
			})
		}
		if slices.Contains(opts.Collect, OptSSID) {
			run(func(ctx context.Context) {
				if v, ok := try(ctx, "ipconfig", "getsummary", "en0"); ok {
					if s := parseSSID(v); s != "" {
						set("network.ssid", s)
					}
				}
			})
		}
	} else if v, err := os.ReadFile("/etc/os-release"); err == nil {
		if id := parseOSRelease(string(v), "VERSION_ID"); id != "" {
			set("os.version", id)
		}
	}
	run(func(ctx context.Context) {
		if v, ok := try(ctx, "brew", "--prefix"); ok {
			set("brew.prefix", v)
		}
	})
	for _, c := range opts.Custom {
		run(func(ctx context.Context) {
			if v, ok := collectCustom(ctx, c); ok {
				set("custom."+c.Name, v)
			}
		})
	}
	wg.Wait()
	for name, v := range opts.Set {
		f.Set("custom."+name, v)
	}
	return f
}

// ValidateSet checks the names of static facts (facts.set).
func ValidateSet(set map[string]any) error {
	for name := range set {
		if name == "" || strings.ContainsAny(name, ". ") {
			return fmt.Errorf("facts.set: invalid name %q", name)
		}
	}
	return nil
}

// collectCustom evaluates one custom fact.
func collectCustom(ctx context.Context, c Custom) (any, bool) {
	if c.Command != "" {
		res, err := execx.RunFn(ctx, execx.Spec{Shell: c.Command})
		if c.Type == "bool" {
			return err == nil, true
		}
		if err != nil {
			slog.Debug("custom fact failed", "fact", c.Name, "err", err)
			return nil, false
		}
		return typed(strings.TrimSpace(res.Stdout), c.Type)
	}
	path := c.File
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = home + path[1:]
		}
	}
	data, err := os.ReadFile(path)
	if c.Type == "bool" {
		return err == nil, true
	}
	if err != nil {
		slog.Debug("custom fact file unreadable", "fact", c.Name, "err", err)
		return nil, false
	}
	return typed(strings.TrimSpace(string(data)), c.Type)
}

// typed converts s to the requested fact type.
func typed(s, typ string) (any, bool) {
	if typ == "int" {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil, false
		}
		return n, true
	}
	return s, true
}

// parseEnrollment reads `profiles status -type enrollment` output.
func parseEnrollment(out string) (enrolled bool, server string) {
	for line := range strings.SplitSeq(out, "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		switch {
		case strings.EqualFold(key, "MDM enrollment"):
			enrolled = strings.HasPrefix(strings.ToLower(val), "yes")
		case strings.EqualFold(key, "MDM server"):
			server = val
		}
	}
	return enrolled, server
}

// parseIORegString extracts "key" = "value" from ioreg output.
func parseIORegString(out, key string) string {
	for line := range strings.SplitSeq(out, "\n") {
		if !strings.Contains(line, `"`+key+`"`) {
			continue
		}
		_, val, ok := strings.Cut(line, "=")
		if ok {
			return strings.Trim(strings.TrimSpace(val), `"`)
		}
	}
	return ""
}

// parseSSID extracts the SSID from `ipconfig getsummary` output.
func parseSSID(out string) string {
	for line := range strings.SplitSeq(out, "\n") {
		key, val, ok := strings.Cut(line, " : ")
		if ok && strings.TrimSpace(key) == "SSID" {
			return strings.TrimSpace(val)
		}
	}
	return ""
}

// parseOSRelease reads KEY=value from /etc/os-release content.
func parseOSRelease(content, key string) string {
	for line := range strings.SplitSeq(content, "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok && k == key {
			return strings.Trim(v, `"`)
		}
	}
	return ""
}
