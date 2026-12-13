package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/wasilak/nim/cmd"
)

// command is one documented CLI command.
type command struct {
	Path     string // "nim state list"
	Slug     string // "state-list"
	Short    string
	Long     string
	Example  string
	Usage    string
	Runnable bool
	Flags    []flagDoc
	Subs     []string // slugs of direct subcommands
}

type flagDoc struct {
	Name, Short, Type, Default, Usage string
}

func buildCommands() []command {
	var out []command
	var visit func(c *cobra.Command)
	visit = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.Name() == "help" {
				continue
			}
			out = append(out, toCommand(sub))
			visit(sub)
		}
	}
	visit(cmd.Root())
	return out
}

func slugOf(c *cobra.Command) string {
	return strings.ReplaceAll(strings.TrimPrefix(c.CommandPath(), c.Root().Name()+" "), " ", "-")
}

func toCommand(c *cobra.Command) command {
	// Cobra adds --help lazily; without it UseLine drops "[flags]" and the
	// output would depend on what ran before.
	c.InitDefaultHelpFlag()
	out := command{
		Path:     c.CommandPath(),
		Slug:     slugOf(c),
		Short:    c.Short,
		Long:     strings.TrimSpace(c.Long),
		Example:  strings.TrimRight(c.Example, "\n "),
		Usage:    c.UseLine(),
		Runnable: c.Runnable(),
		Flags:    flagsOf(c.NonInheritedFlags()),
	}
	for _, sub := range c.Commands() {
		if !sub.Hidden && sub.Name() != "help" {
			out.Subs = append(out.Subs, slugOf(sub))
		}
	}
	return out
}

func flagsOf(fs *pflag.FlagSet) []flagDoc {
	var out []flagDoc
	fs.VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" {
			return
		}
		out = append(out, flagDoc{Name: f.Name, Short: f.Shorthand, Type: f.Value.Type(), Default: f.DefValue, Usage: f.Usage})
	})
	return out
}

// globalFlags are the root's persistent flags.
func globalFlags() []flagDoc {
	return flagsOf(cmd.Root().PersistentFlags())
}

func lintCommands(cmds []command) []string {
	var out []string
	for _, c := range cmds {
		if c.Short == "" {
			out = append(out, fmt.Sprintf("%s: Short", c.Path))
		}
		if c.Runnable && c.Example == "" {
			out = append(out, fmt.Sprintf("%s: Example", c.Path))
		}
		for _, f := range c.Flags {
			if f.Usage == "" {
				out = append(out, fmt.Sprintf("%s: flag --%s usage", c.Path, f.Name))
			}
		}
	}
	return out
}
