package cmd

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
)

// zshFzfHook makes TAB open the built-in fzf picker (nim __pick-targets):
// after -t/--target it completes the value; on an empty word or -i of
// plan/apply/diff it inserts -t 'ID'. NIM_FZF_TAB=0 keeps the standard
// completion.
const zshFzfHook = `
# nim: every TAB opens fzf, built into nim (nothing to install), below the
# prompt like Ctrl-R. Resource IDs show status and manifest; TAB in fzf picks
# several, "?" shows the plan diff. A single match is inserted at once; file
# paths keep the normal completion. NIM_FZF_TAB=0 restores standard completion.

# Resource IDs. $1: value (value of -t, typed word is the query), flag
# (insert -t 'ID'), arg (positional IDs); $2=single allows one pick.
_nim_fzf_targets() {
  local out query=$PREFIX prefix="" joiner=" -t "
  case $1 in
    flag) query="" prefix="-t " ;;
    arg)  joiner=" " ;;
  esac
  local -a extra
  [[ $1 == arg ]] && extra=(--ids-only)
  [[ $2 == single ]] && extra+=(--single)
  out=$(nim __pick-targets --query "$query" $extra 2>/dev/null) || return 1
  local -a ids
  ids=(${(f)out})
  (( ${#ids} )) || return 1
  compadd -Q -U -S ' ' -- "${prefix}${(pj:$joiner:)${(@qq)ids}}"
  return 0
}

# Anything else (commands, flags, flag values): cobra's candidates in fzf.
_nim_fzf_generic() {
  local out directive pick
  local -a lines
  out=$(nim __complete "${(@Q)words[2,CURRENT-1]}" "$PREFIX" 2>/dev/null) || return 1
  lines=(${(f)out})
  (( ${#lines} )) || return 1
  directive=${lines[-1]#:}
  lines=(${${lines[1,-2]}:#_activeHelp_*})
  [[ $directive == <-> ]] || return 1
  # Errors, files and directories keep the standard completion.
  (( directive & 1 || directive & 8 || directive & 16 )) && return 1
  if (( ! ${#lines} )); then
    (( directive & 4 )) && return 0  # nothing to offer, and no files
    return 1
  fi
  if (( ${#lines} == 1 )); then
    pick=${lines[1]%%$'\t'*}
  else
    pick=$(print -rl -- $lines | nim __fzf --query "$PREFIX" 2>/dev/null) || return 0
  fi
  [[ -n $pick ]] || return 0
  local suffix=' '
  (( directive & 2 )) && suffix=''
  compadd -Q -U -S "$suffix" -- "${(q-)pick}"
  return 0
}

_nim_with_fzf() {
  if [[ ${NIM_FZF_TAB:-1} == 0 ]]; then
    _nim "$@"; return
  fi
  local prev=${words[CURRENT-1]} cmd=${words[2]} sub=${words[3]}
  local pathlike=0
  [[ $PREFIX == [/~.]* ]] && pathlike=1
  if [[ $prev == (-t|--target) ]]; then
    _nim_fzf_targets value; return 0   # ESC cancels; no fallback menu
  fi
  if [[ $prev != -* || $prev == (-i|--interactive|-d|--diff|--confirm|--no-handlers|--frozen-lock|--detailed-exitcode|-y|--yes|--dry-run|--git-add|--commit) ]]; then
    case "$cmd $PREFIX" in
      "plan "|"apply "|"diff "|"plan -i"|"apply -i"|"diff -i"|"plan --interactive"|"apply --interactive"|"diff --interactive")
        _nim_fzf_targets flag; return 0 ;;
    esac
    if [[ $PREFIX != -* ]] && (( ! pathlike )) && (( CURRENT > 2 )); then
      case "$cmd $sub" in
        "why "*|"capture "*)                        _nim_fzf_targets arg single; return 0 ;;
        "state remove"|"state rm"|"state move"|"state mv")
          (( CURRENT > 3 )) && { _nim_fzf_targets arg single; return 0 } ;;
        "state import")
          (( CURRENT == 4 )) && { _nim_fzf_targets arg single; return 0 } ;;  # 2nd arg: file
        "lock update")
          (( CURRENT > 3 )) && { _nim_fzf_targets arg; return 0 } ;;
      esac
    fi
  fi
  _nim_fzf_generic && return 0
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
