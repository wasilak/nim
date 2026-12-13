package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/discover"
	"github.com/wasilak/nim/pkg/engine"
	"github.com/wasilak/nim/pkg/providers"
	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/style"
	"gopkg.in/yaml.v3"
)

var (
	discoverKindFlags []string
	discoverFormat    string
	discoverWriteDir  string
	discoverForce     bool
	discoverSince     string
	discoverDomain    string
)

var discoverCmd = &cobra.Command{
	ValidArgsFunction: cobra.NoFileCompletions,
	Use:               "discover",
	Short:             "Find installed but unmanaged packages and files",
	SilenceUsage:      true,
	Long: `discover lists what is installed on this machine but not managed by nim
(not in state and not declared in any manifest, in any namespace), and can
write ready-to-use manifests for it.

Files that look like secrets (names such as *token*, id_*, .netrc; private
keys or access keys in the content) are listed with a warning and never copied.`,
	Example: `  nim discover
  nim discover --kind HomeBrewPackages --kind HomeBrewCasks
  nim discover --kind ManagedFile --since 30d
  nim discover --format yaml
  nim discover --write resources/90-discovered
  nim discover --kind MacOSDefaults --domain com.apple.dock`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if discoverDomain != "" {
			return dumpDefaultsDomain(cmd.Context(), discoverDomain)
		}
		since, err := parseSince(discoverSince)
		if err != nil {
			return err
		}
		eng, err := engine.NewEngine(cmd.Context())
		if err != nil {
			return fmt.Errorf("failed to initialize: %w", err)
		}
		res, err := eng.Discover(cmd.Context(), engine.DiscoverOptions{Kinds: discoverKindFlags, Since: since})
		if err != nil {
			return err
		}
		header := discover.Header{Time: time.Now().UTC(), Profile: eng.TemplateContext.Profile}
		if h, ok := eng.TemplateContext.Facts.Get("hostname"); ok {
			header.Hostname = fmt.Sprint(h)
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("resolving home: %w", err)
		}
		if discoverWriteDir != "" {
			return writeDiscovered(res, discoverWriteDir, home, header, discoverForce)
		}
		switch discoverFormat {
		case "json":
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(res)
		case "yaml":
			return printDiscoveredYAML(res, home, header)
		case "", "table", "plain":
			printDiscovered(res, header)
			return nil
		default:
			return fmt.Errorf("unknown format %q (table, yaml, json)", discoverFormat)
		}
	},
}

func init() {
	discoverCmd.Flags().StringArrayVar(&discoverKindFlags, "kind", nil, "Only discover this kind (repeatable)")
	discoverCmd.Flags().StringVarP(&discoverFormat, "format", "o", "table", "Output format: table, yaml or json")
	discoverCmd.Flags().StringVar(&discoverWriteDir, "write", "", "Write discovered-<kind>.yaml manifests (and copied files) into this directory")
	discoverCmd.Flags().BoolVar(&discoverForce, "force", false, "Overwrite existing files with --write")
	discoverCmd.Flags().StringVar(&discoverSince, "since", "", "Only files modified within this period (e.g. 30d, 12h)")
	discoverCmd.Flags().StringVar(&discoverDomain, "domain", "", "Print a MacOSDefaults manifest with the current values of this defaults domain")
	_ = discoverCmd.RegisterFlagCompletionFunc("kind", func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return resource.ValidResourceKinds(), cobra.ShellCompDirectiveNoFileComp
	})
	rootCmd.AddCommand(discoverCmd)
}

// parseSince accepts Go durations plus a "d" (days) suffix.
func parseSince(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("invalid --since %q", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid --since %q (use e.g. 30d or 12h)", s)
	}
	return d, nil
}

func sortedKinds(res *engine.DiscoverResult) []string {
	kinds := make([]string, 0, len(res.Items))
	for k := range res.Items {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	return kinds
}

func printDiscovered(res *engine.DiscoverResult, h discover.Header) {
	if h.Profile != "" {
		fmt.Println(style.DimStyle.Render("profile: " + h.Profile))
	}
	total := 0
	for _, kind := range sortedKinds(res) {
		items := res.Items[kind]
		total += len(items)
		fmt.Printf("\n%s %s\n", style.Bold.Render(kind), style.DimStyle.Render(fmt.Sprintf("(%d unmanaged)", len(items))))
		for _, it := range items {
			line := "  " + it.Name
			if it.Version != "" {
				line += " " + style.DimStyle.Render(it.Version)
			}
			if it.Detail != "" {
				line += " " + style.DimStyle.Render("· "+it.Detail)
			}
			fmt.Println(line)
		}
	}
	printDiscoverNotes(res)
	if total == 0 {
		fmt.Println(style.Iconf(style.StyledIconSuccess, style.Success, "Nothing unmanaged found."))
	}
}

func printDiscoverNotes(res *engine.DiscoverResult) {
	if len(res.Secrets) > 0 {
		fmt.Printf("\n%s\n", style.Warning.Render("Possible secrets (never copied, not in generated manifests):"))
		for _, s := range res.Secrets {
			fmt.Printf("  %s %s\n", s.Name, style.DimStyle.Render("· "+s.Detail))
		}
	}
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for k := range res.Errors {
			if !yield(k) {
				return
			}
		}
	}) {
		fmt.Fprintf(os.Stderr, "%s %s: %s\n", style.Error.Render("✖"), k, res.Errors[k])
	}
	if len(res.Unsupported) > 0 {
		fmt.Printf("\n%s %s\n", style.DimStyle.Render("Not supported:"), strings.Join(res.Unsupported, ", "))
	}
}

func printDiscoveredYAML(res *engine.DiscoverResult, home string, h discover.Header) error {
	first := true
	for _, kind := range sortedKinds(res) {
		if !discover.CanWrite(kind) {
			continue
		}
		data, err := discover.Manifest(kind, res.Items[kind], home, h)
		if err != nil {
			return err
		}
		if !first {
			fmt.Println("---")
		}
		first = false
		fmt.Print(string(data))
	}
	return nil
}

// writeDiscovered writes one manifest per kind into dir and copies
// discovered files into dir/files. Existing files are kept unless force.
func writeDiscovered(res *engine.DiscoverResult, dir, home string, h discover.Header, force bool) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	writeFile := func(path string, data []byte, mode fs.FileMode) error {
		if _, err := os.Stat(path); err == nil && !force {
			return fmt.Errorf("%s exists (use --force to overwrite)", path)
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("checking %s: %w", path, err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("creating %s: %w", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, data, mode); err != nil {
			return fmt.Errorf("writing %s: %w", path, err)
		}
		return nil
	}
	for _, kind := range sortedKinds(res) {
		if !discover.CanWrite(kind) {
			fmt.Printf("%s %s: writing manifests is not supported\n", style.Warning.Render("⚠"), kind)
			continue
		}
		items := res.Items[kind]
		if kind == resource.KindManagedFile {
			for _, it := range items {
				data, err := os.ReadFile(it.Name)
				if err != nil {
					return fmt.Errorf("reading %s: %w", it.Name, err)
				}
				info, err := os.Stat(it.Name)
				if err != nil {
					return fmt.Errorf("stat %s: %w", it.Name, err)
				}
				if err := writeFile(filepath.Join(dir, "files", discover.RelativeToHome(it.Name, home)), data, info.Mode().Perm()); err != nil {
					return err
				}
			}
		}
		data, err := discover.Manifest(kind, items, home, h)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, discover.ManifestName(kind)+".yaml")
		if err := writeFile(path, data, 0o644); err != nil {
			return err
		}
		fmt.Println(style.Iconf(style.StyledIconSuccess, style.Success, "%s (%d items)", path, len(items)))
	}
	printDiscoverNotes(res)
	return nil
}

// dumpDefaultsDomain prints a MacOSDefaults manifest holding every current
// key of domain. Defaults cannot be compared with factory values, so this
// is a starting point to trim, not a list of changes.
func dumpDefaultsDomain(ctx context.Context, domain string) error {
	current, err := providers.ExportDomain(ctx, domain, false)
	if err != nil {
		return err
	}
	doc := map[string]any{
		"apiVersion": resource.SupportedAPIVersion,
		"kind":       resource.KindMacOSDefaults,
		"metadata":   map[string]any{"name": discover.ManifestName(resource.KindMacOSDefaults)},
		"spec":       map[string]any{"domain": domain, "settings": providers.DefaultsSettings(current)},
	}
	enc := yaml.NewEncoder(os.Stdout)
	enc.SetIndent(2)
	fmt.Printf("# Current values of %s; keep only the keys you want to manage.\n", domain)
	if err := enc.Encode(doc); err != nil {
		return fmt.Errorf("encoding manifest: %w", err)
	}
	return enc.Close()
}
