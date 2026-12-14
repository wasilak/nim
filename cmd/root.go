package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/wasilak/nim/pkg/config"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/cmd/middleware"
)

// Version is set at build time via -ldflags "-X github.com/wasilak/nim/cmd.Version=vX.Y.Z".
var Version = "dev"

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:     "nim",
	Version: Version,
	Short:   "Declarative dotfiles management CLI",
	Long: `nim is a declarative dotfiles management CLI tool written in Go.

It treats a local developer environment like Terraform treats cloud infrastructure:
declare desired state in version-controlled config files, compute a diff against
current state, and apply changes — including removals.

Unlike chezmoi which applies changes forward but never cleans up, nim tracks
managed resources explicitly and handles removals as first-class operations.`,
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("Welcome to nim!")
		fmt.Println("Run 'nim --help' to see available commands.")
	},
}

// rootCtx is a process-global context that is cancelled on SIGINT/SIGTERM.
// It is initialized in Execute and used by subcommands to derive cancellable
// contexts for long-running operations.
var rootCtx context.Context

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
// Root returns the root command, for tools that walk the command tree
// (tools/docgen).
func Root() *cobra.Command {
	return rootCmd
}

func Execute() {
	// Create a root context that is cancelled on SIGINT/SIGTERM and set it on
	// the root command so subcommands can derive from it.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	rootCtx = ctx
	rootCmd.SetContext(rootCtx)
	registerFlagCompletions()
	// No global app context anymore; callers should pass context explicitly.

	// Errors are printed here (not by cobra) so intended exit codes such as
	// `plan --detailed-exitcode` (2) do not print "Error:".
	rootCmd.SilenceErrors = true
	err := rootCmd.Execute()
	if ee, ok := errors.AsType[*exitError](err); ok {
		if ee.msg != "" {
			fmt.Fprintln(os.Stderr, ee.msg)
		}
		os.Exit(ee.code)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func init() {
	// Resolve version from build info when ldflags were not injected (e.g. go install).
	if Version == "dev" {
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
			Version = info.Main.Version
		}
	}
	rootCmd.Version = Version

	// Add persistent flag for log level which overrides config
	rootCmd.PersistentFlags().String("log-level", "", "Log level (debug, info, warn, error)")
	rootCmd.PersistentFlags().String("profile", "", "Active profile (overrides NIM_PROFILE and profiles.yaml rules)")
	rootCmd.PersistentFlags().String("root", "", "Dotfiles root for this run, for example a git worktree (overrides NIM_ROOT and dotfiles_root)")

	// Register plan command (restored)
	rootCmd.AddCommand(planCmd)

	// PersistentPreRun: initialize global slog logger using precedence: flag > config > default(info)
	rootCmd.PersistentPreRun = func(cmd *cobra.Command, args []string) {
		// Determine log level from flag
		lvlFlag, _ := cmd.Flags().GetString("log-level")

		// --profile beats NIM_PROFILE and profiles.yaml rules.
		if p, _ := cmd.Flags().GetString("profile"); p != "" {
			config.SetProfileFlag(p)
		}

		// --root beats NIM_ROOT and dotfiles_root.
		if r, _ := cmd.Flags().GetString("root"); r != "" {
			config.SetRootFlag(r)
		}

		// Load config to read configured log_level (if present)
		cfg, cfgErr := config.LoadConfigFromDefaultPath()
		if cfgErr != nil && !errors.Is(cfgErr, fs.ErrNotExist) {
			slog.Warn("failed to load config", "err", cfgErr)
		}

		// Install spinner middleware so commands can opt-in to publish helpers
		// via the command context. This keeps wiring minimal and non-invasive.
		rootCmd.PersistentPreRunE = middleware.SpinnerMiddleware()

		chosen := "info"
		if strings.TrimSpace(lvlFlag) != "" {
			chosen = strings.ToLower(strings.TrimSpace(lvlFlag))
		} else if cfg != nil && strings.TrimSpace(cfg.LogLevel) != "" {
			chosen = strings.ToLower(strings.TrimSpace(cfg.LogLevel))
		}

		var level slog.Level
		switch chosen {
		case "debug":
			level = slog.LevelDebug
		case "info":
			level = slog.LevelInfo
		case "warn", "warning":
			level = slog.LevelWarn
		case "error":
			level = slog.LevelError
		default:
			level = slog.LevelInfo
		}

		// Choose handler format according to application output setting.
		// If config requests JSON output, use a JSON handler for logs as well.
		var h slog.Handler
		if cfg != nil && strings.ToLower(strings.TrimSpace(cfg.UI.Output)) == "json" {
			h = slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level})
		} else {
			h = slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})
		}
		slog.SetDefault(slog.New(h))
	}
}
