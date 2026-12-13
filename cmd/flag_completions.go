package cmd

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/profiles"
	"github.com/wasilak/nim/pkg/resource"
)

// fixed returns a completion function for a fixed list of "value\tdescription".
func fixed(values ...string) cobra.CompletionFunc {
	return func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return values, cobra.ShellCompDirectiveNoFileComp
	}
}

// outputFormats lists the --output values of each command (by command path).
var outputFormats = map[string][]string{
	"nim plan":          {"plain\ttable (default)", "tree\ttree view", "json\tmachine-readable"},
	"nim apply":         {"plain\ttable (default)", "tree\ttree view", "json\tmachine-readable"},
	"nim diff":          {"plain\ttable (default)", "tree\ttree view", "json\tmachine-readable"},
	"nim state list":    {"plain\ttable (default)", "tree\ttree view", "json\tmachine-readable"},
	"nim discover":      {"table\tgrouped list (default)", "yaml\tready-to-use manifests", "json\tmachine-readable"},
	"nim doctor":        {"text\thuman-readable (default)", "json\tmachine-readable"},
	"nim stats":         {"plain\ttable (default)", "json\tmachine-readable"},
	"nim why":           {"plain\thuman-readable (default)", "json\tmachine-readable"},
	"nim whoami":        {"plain\thuman-readable (default)", "json\tmachine-readable"},
	"nim handlers list": {"plain\thuman-readable (default)", "json\tmachine-readable"},
	"nim lock verify":   {"plain\thuman-readable (default)", "json\tmachine-readable"},
}

// completeNamespaces offers "default", every namespace used in manifests
// and every profile name (profiles become namespaces).
func completeNamespaces(cmd *cobra.Command, _ []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	seen := map[string]string{"default": "resources without a namespace"}
	for _, ns := range manifestNamespaces() {
		seen[ns] = "used in manifests"
	}
	for _, p := range profileNames() {
		if _, ok := seen[p]; !ok {
			seen[p] = "profile"
		}
	}
	return describedSorted(seen), cobra.ShellCompDirectiveNoFileComp
}

// namespaceLineRe matches a metadata.namespace line in a raw manifest.
var namespaceLineRe = regexp.MustCompile(`(?m)^\s+namespace:\s*["']?([A-Za-z0-9_.-]+)["']?\s*(#.*)?$`)

// manifestNamespaces scans every manifest (all namespaces, unrendered) for
// literal namespace values. Regex and templated namespaces are skipped.
func manifestNamespaces() []string {
	cfg, err := config.LoadConfigFromDefaultPath()
	if err != nil {
		return nil
	}
	var out []string
	_ = filepath.WalkDir(filepath.Join(cfg.DotfilesRoot, "resources"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(path, ".yaml") || strings.HasSuffix(path, ".yml")) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		for _, m := range namespaceLineRe.FindAllSubmatch(data, -1) {
			if ns := string(m[1]); !slices.Contains(out, ns) {
				out = append(out, ns)
			}
		}
		return nil
	})
	return out
}

// completeProfiles offers the profiles from profiles.yaml.
func completeProfiles(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
	names := map[string]string{}
	for _, p := range profileNames() {
		names[p] = "profiles.yaml"
	}
	return describedSorted(names), cobra.ShellCompDirectiveNoFileComp
}

// profileNames reads the profile names from profiles.yaml (nil when absent).
func profileNames() []string {
	cfg, err := config.LoadConfigFromDefaultPath()
	if err != nil {
		return nil
	}
	f, err := profiles.Load(cfg.DotfilesRoot)
	if err != nil || f == nil {
		return nil
	}
	var out []string
	for _, p := range f.Profiles {
		out = append(out, p.Name)
	}
	return out
}

// describedSorted renders a value→description map as sorted completions.
func describedSorted(m map[string]string) []cobra.Completion {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]cobra.Completion, 0, len(keys))
	for _, k := range keys {
		out = append(out, cobra.CompletionWithDesc(k, m[k]))
	}
	return out
}

// completeKinds offers every resource kind.
func completeKinds(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
	return resource.ValidResourceKinds(), cobra.ShellCompDirectiveNoFileComp
}

// completeDefaultsDomains lists macOS defaults domains (`defaults domains`).
func completeDefaultsDomains(cmd *cobra.Command, _ []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	out, err := exec.CommandContext(ctx, "defaults", "domains").Output()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	domains := []string{"NSGlobalDomain"}
	for d := range strings.SplitSeq(strings.TrimSpace(string(out)), ", ") {
		if d != "" {
			domains = append(domains, d)
		}
	}
	return domains, cobra.ShellCompDirectiveNoFileComp
}

// completeIDOrPath completes resource IDs, or files when the word looks
// like a path (why and capture accept both).
func completeIDOrPath(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if strings.HasPrefix(toComplete, "/") || strings.HasPrefix(toComplete, "~") || strings.HasPrefix(toComplete, ".") {
		return nil, cobra.ShellCompDirectiveDefault
	}
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return completeResourceID(cmd, args, toComplete)
}

// registerFlagCompletions wires value completion for every flag that takes
// a value. It runs once, after all commands are defined.
func registerFlagCompletions() {
	register := func(cmd *cobra.Command, flag string, fn cobra.CompletionFunc) {
		if cmd.Flags().Lookup(flag) == nil && cmd.PersistentFlags().Lookup(flag) == nil {
			return
		}
		if _, exists := cmd.GetFlagCompletionFunc(flag); exists {
			return
		}
		_ = cmd.RegisterFlagCompletionFunc(flag, fn)
	}
	register(rootCmd, "profile", completeProfiles)
	register(rootCmd, "log-level", fixed("debug", "info", "warn", "error"))

	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		register(c, "namespace", completeNamespaces)
		if formats, ok := outputFormats[c.CommandPath()]; ok {
			flag := "output"
			if c.Flags().Lookup(flag) == nil {
				flag = "format"
			}
			register(c, flag, fixed(formats...))
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(rootCmd)

	register(discoverCmd, "kind", completeKinds)
	register(discoverCmd, "domain", completeDefaultsDomains)
	register(discoverCmd, "write", func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return nil, cobra.ShellCompDirectiveFilterDirs
	})
	register(discoverCmd, "since", fixed("1d\tlast day", "7d\tlast week", "30d\tlast month", "90d\tlast quarter"))
	register(doctorCmd, "severity", fixed("error", "warning", "info"))
	register(captureCmd, "message", func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return nil, cobra.ShellCompDirectiveNoFileComp
	})

	// why and capture take a path or an ID.
	whyCmd.ValidArgsFunction = completeIDOrPath
	captureCmd.ValidArgsFunction = completeIDOrPath
}
