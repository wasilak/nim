package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/config"
	"github.com/wasilak/nim/pkg/engine"
	"github.com/wasilak/nim/pkg/handlers"
	"github.com/wasilak/nim/pkg/style"
)

var (
	handlersNamespaceFlag string
	handlersOutputFlag    string
)

var handlersCmd = &cobra.Command{
	Use:   "handlers",
	Short: "List or run onChange handlers",
	Long: `Handlers are commands that run once after 'nim apply' when a resource that
notifies them changed (metadata.notify, item notify, or metadata.onChange).`,
}

var handlersListCmd = &cobra.Command{
	Use:          "list",
	Short:        "List handlers and the resources that notify them",
	SilenceUsage: true,
	Example: `  nim handlers list
  nim handlers list --output json`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runHandlersList(cmd.Context(), config.ExplicitNamespace(handlersNamespaceFlag), handlersOutputFlag)
	},
}

var handlersRunCmd = &cobra.Command{
	Use:          "run NAME",
	Short:        "Run one handler now",
	SilenceUsage: true,
	Example:      `  nim handlers run reload-skhd`,
	Args:         cobra.ExactArgs(1),
	ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		set, _, err := loadHandlerSet(cmd.Context(), config.ExplicitNamespace(handlersNamespaceFlag))
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		var out []cobra.Completion
		for _, h := range set.List() {
			if strings.HasPrefix(h.Name, toComplete) {
				out = append(out, cobra.CompletionWithDesc(h.Name, handlerCommand(h)))
			}
		}
		return out, cobra.ShellCompDirectiveNoFileComp
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		return runHandlerNow(cmd.Context(), config.ExplicitNamespace(handlersNamespaceFlag), args[0])
	},
}

func init() {
	handlersCmd.PersistentFlags().StringVarP(&handlersNamespaceFlag, "namespace", "n", "", "Active namespace (overrides NIM_NAMESPACE)")
	handlersListCmd.Flags().StringVarP(&handlersOutputFlag, "output", "o", "", "Output format (plain, json)")
	handlersCmd.AddCommand(handlersListCmd, handlersRunCmd)
	rootCmd.AddCommand(handlersCmd)
}

// loadHandlerSet loads manifests and builds the handler set. explicitNS is
// the --namespace/NIM_NAMESPACE value ("" lets profiles decide).
func loadHandlerSet(ctx context.Context, explicitNS string) (*handlers.Set, handlers.RunOptions, error) {
	eng, err := engine.NewEngine(ctx)
	if err != nil {
		return nil, handlers.RunOptions{}, fmt.Errorf("failed to initialize: %w", err)
	}
	eng.TemplateContext.Namespace = eng.TemplateNamespace(explicitNS)
	ns := eng.ActiveNamespace(explicitNS)
	set, err := eng.LoadHandlers(ctx, ns)
	return set, handlers.RunOptions{Namespace: ns, Profile: eng.TemplateContext.Profile}, err
}

// handlerCommand renders a handler's command for display.
func handlerCommand(h handlers.Handler) string {
	if h.Exec.Shell != "" {
		return h.Exec.Shell
	}
	return strings.Join(h.Exec.Argv, " ")
}

// handlerListEntry is the JSON shape of one handler.
type handlerListEntry struct {
	Name       string   `json:"name"`
	Command    string   `json:"command"`
	Enabled    bool     `json:"enabled"`
	Origin     string   `json:"origin,omitempty"`
	DependsOn  []string `json:"depends_on,omitempty"`
	NotifiedBy []string `json:"notified_by,omitempty"`
}

func runHandlersList(ctx context.Context, namespace, format string) error {
	set, _, err := loadHandlerSet(ctx, namespace)
	if err != nil {
		return err
	}
	notifiers := map[string][]string{}
	for id, names := range set.GroupNotify {
		for _, n := range names {
			notifiers[n] = append(notifiers[n], id)
		}
	}
	for id, names := range set.ItemNotify {
		for _, n := range names {
			notifiers[n] = append(notifiers[n], id)
		}
	}
	var entries []handlerListEntry
	for _, h := range set.List() {
		by := notifiers[h.Name]
		slices.Sort(by)
		entries = append(entries, handlerListEntry{Name: h.Name, Command: handlerCommand(h), Enabled: h.Enabled, Origin: h.Origin, DependsOn: h.DependsOn, NotifiedBy: by})
	}
	if format == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(entries)
	}
	if len(entries) == 0 {
		fmt.Println("No handlers defined.")
		return nil
	}
	for _, e := range entries {
		state := ""
		if !e.Enabled {
			state = style.Warning.Render(" (disabled by when)")
		}
		fmt.Printf("%s %s%s\n", style.Info.Render("↻"), style.Bold.Render(e.Name), state)
		fmt.Printf("    run: %s\n", e.Command)
		if e.Origin != "" {
			fmt.Printf("    declared in: %s\n", style.DimStyle.Render(e.Origin))
		}
		if len(e.DependsOn) > 0 {
			fmt.Printf("    depends on: %s\n", strings.Join(e.DependsOn, ", "))
		}
		if len(e.NotifiedBy) > 0 {
			fmt.Printf("    notified by: %s\n", strings.Join(e.NotifiedBy, ", "))
		}
	}
	for _, w := range set.Warnings {
		fmt.Printf("%s %s\n", style.Warning.Render("⚠"), w)
	}
	return nil
}

func runHandlerNow(ctx context.Context, namespace, name string) error {
	set, runOpts, err := loadHandlerSet(ctx, namespace)
	if err != nil {
		return err
	}
	if _, ok := set.Handlers[name]; !ok {
		return fmt.Errorf("unknown handler %q (see 'nim handlers list')", name)
	}
	res := set.Run(ctx, []handlers.Trigger{{Name: name}}, runOpts)[0]
	if res.Exec.Stdout != "" {
		fmt.Print(res.Exec.Stdout)
	}
	if res.Err != nil {
		fmt.Fprint(os.Stderr, res.Exec.Stderr)
		return fmt.Errorf("handler %s failed: %w", name, res.Err)
	}
	fmt.Println(style.Iconf(style.StyledIconSuccess, style.Success, "%s done (%s)", name, res.Duration.Round(time.Millisecond)))
	return nil
}
