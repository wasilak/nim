package cmd

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
)

// zshFzfHook makes TAB after -t/--target open fzf when fzf is installed.
// Without fzf (or with NIM_FZF_TAB=0) the standard completion runs.
// fzf is used as an external command: candidates go in on stdin, the
// selection comes back on stdout.
const zshFzfHook = `
# nim: TAB after -t/--target opens fzf (built into nim, nothing to install):
# a compact list below the prompt, TAB selects several, "?" shows the diff.
# A single match is inserted at once. NIM_FZF_TAB=0 keeps the standard completion.
_nim_fzf_targets() {
  local out
  out=$(nim __pick-targets --query "$PREFIX" 2>/dev/null) || return 1
  local -a ids
  ids=(${(f)out})
  (( ${#ids} )) || return 1
  # Several picks become: 'A' -t 'B' -t 'C'
  compadd -Q -U -S ' ' -- "${(pj: -t :)${(@qq)ids}}"
  return 0
}

_nim_with_fzf() {
  if [[ ${NIM_FZF_TAB:-1} != 0 ]]; then
    case ${words[CURRENT-1]} in
      -t|--target) _nim_fzf_targets; return 0 ;;  # ESC cancels; no fallback menu
    esac
  fi
  _nim "$@"
}

compdef _nim_with_fzf nim
`

var completionCmd = &cobra.Command{
	Use:   "completion [bash|zsh|fish|powershell]",
	Short: "Generate the shell completion script",
	Long: `Generate the shell completion script.

zsh: TAB after -t/--target opens fzf (built into nim) below the prompt with
every resource ID and its status; TAB in fzf selects several, "?" shows the
plan diff. NIM_FZF_TAB=0 keeps the standard completion.

  # ~/.zshrc (after compinit)
  source <(nim completion zsh)`,
	Example: `  source <(nim completion zsh)
  nim completion bash > /etc/bash_completion.d/nim
  nim completion fish | source`,
	Args:      cobra.ExactArgs(1),
	ValidArgs: []string{"bash", "zsh", "fish", "powershell"},
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeCompletion(os.Stdout, args[0])
	},
}

// writeCompletion writes the completion script for shell to w.
func writeCompletion(w io.Writer, shell string) error {
	switch shell {
	case "zsh":
		if err := rootCmd.GenZshCompletion(w); err != nil {
			return err
		}
		_, err := io.WriteString(w, zshFzfHook)
		return err
	case "bash":
		return rootCmd.GenBashCompletionV2(w, true)
	case "fish":
		return rootCmd.GenFishCompletion(w, true)
	case "powershell":
		return rootCmd.GenPowerShellCompletionWithDesc(w)
	}
	return fmt.Errorf("unknown shell %q (bash, zsh, fish, powershell)", shell)
}

func init() {
	rootCmd.AddCommand(completionCmd)
}
