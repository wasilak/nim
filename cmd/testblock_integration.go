//go:build integration
// +build integration

package cmd

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/wasilak/nim/pkg/style"
	"github.com/wasilak/nim/pkg/ui"
)

// test-block is an integration-only command that starts a spinner and blocks
// until the root context is cancelled. It is built only with the 'integration'
// build tag so it does not ship in normal CLI builds.
var testBlockCmd = &cobra.Command{
	Use:    "test-block",
	Hidden: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		sp := ui.NewSpinner()
		// Use a descriptive cancel message so tests can assert on it.
		stop, join := sp.StartWithContext(cmd.Context(), style.Info, "Running test block...", "test cancelled")

		// Block until context cancelled (signal from test).
		select {
		case <-cmd.Context().Done():
			// join, not stop: stop would race the watcher and could suppress the cancel message.
			join()
		case <-time.After(10 * time.Second):
			// safety: should not happen in tests but avoid hanging forever
			stop()
			fmt.Println("timeout waiting for cancellation")
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(testBlockCmd)
}
