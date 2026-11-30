{ pkgs }:
pkgs.writeShellApplication {
  name = "hnew";
  # The Herdr server inherits this PATH, with these inputs in front, and passes it to every pane. So list
  # only what the script itself runs, which are the same packages as on the user's PATH. Pane commands
  # (opencode, nvim, lazygit) then resolve to the user's own.
  runtimeInputs = [
    pkgs.unstable.herdr
    pkgs.hagent
    pkgs.coreutils
    pkgs.jq
  ];
  text = ''
    set -euo pipefail

    usage() {
      echo "Usage: hnew                  start or attach this repo's Herdr session, reopening its unfinished agents" >&2
      echo "       hnew <id> [\"what\"]    also start project <id> and open its lead (works inside Herdr too)" >&2
    }

    if [[ "''${1:-}" == -* ]]; then
      usage
      [[ "$1" == "-h" || "$1" == "--help" ]] && exit 0
      exit 2
    fi
    if [[ $# -gt 2 ]]; then
      usage
      exit 2
    fi

    # Inside a pane, the session is already running, so only the project needs starting.
    if [[ -n "''${HERDR_ENV:-}" ]]; then
      if [[ $# -eq 0 ]]; then
        echo "Detach from Herdr before running hnew, or give a project ID to start one here." >&2
        exit 1
      fi
      # After --, a description starting with "-" isn't read as an option.
      exec hagent project "$1" -- "''${@:2}"
    fi

    session_name="$(basename -- "$PWD")"

    # start_session starts the repo's session with its own workspace, unless it's already running.
    start_session() {
      local sessions created workspace tab pane ready=false
      sessions="$(herdr --session "$session_name" session list --json)"
      if jq -e --arg name "$session_name" 'any(.sessions[]; .name == $name and .running)' <<< "$sessions" >/dev/null; then
        return
      fi
      if jq -e --arg name "$session_name" 'any(.sessions[]; .name == $name)' <<< "$sessions" >/dev/null; then
        # Recreate stopped sessions so their programs are relaunched after reboot.
        herdr session delete "$session_name" --json >/dev/null
      fi

      # CLI layout commands require a running server. Start without a seed workspace.
      nohup env -u HERDR_STARTUP_CWD herdr --session "$session_name" server </dev/null >/dev/null 2>&1 &
      for ((attempt = 0; attempt < 150; attempt++)); do
        if herdr --session "$session_name" workspace list >/dev/null 2>&1; then
          ready=true
          break
        fi
        sleep 0.1
      done
      if [[ "$ready" != true ]]; then
        echo "Herdr session '$session_name' did not become ready within 15 seconds." >&2
        exit 1
      fi

      created="$(herdr --session "$session_name" workspace create --cwd "$PWD" --label "$session_name" --focus)"
      workspace="$(jq -er '.result.workspace.workspace_id' <<< "$created")"
      tab="$(jq -er '.result.tab.tab_id' <<< "$created")"
      pane="$(jq -er '.result.root_pane.pane_id' <<< "$created")"
      herdr --session "$session_name" tab rename "$tab" opencode >/dev/null
      herdr --session "$session_name" pane run "$pane" "opencode" >/dev/null
      created="$(herdr --session "$session_name" tab create --workspace "$workspace" --cwd "$PWD" --label neovim --no-focus)"
      pane="$(jq -er '.result.root_pane.pane_id' <<< "$created")"
      herdr --session "$session_name" pane run "$pane" "nvim ." >/dev/null
      herdr --session "$session_name" tab create --workspace "$workspace" --cwd "$PWD" --label shell --no-focus >/dev/null
      created="$(herdr --session "$session_name" tab create --workspace "$workspace" --cwd "$PWD" --label lazygit --no-focus)"
      pane="$(jq -er '.result.root_pane.pane_id' <<< "$created")"
      herdr --session "$session_name" pane run "$pane" "lazygit" >/dev/null
    }

    start_session

    # hagent reaches the session through HERDR_SESSION. A failed restore shouldn't keep Sean out of it.
    if ! HERDR_SESSION="$session_name" hagent restore "$PWD"; then
      echo "hnew: couldn't reopen this repo's unfinished agents; see above. Attaching anyway." >&2
    fi
    if [[ $# -gt 0 ]] && ! HERDR_SESSION="$session_name" hagent project "$1" -- "''${@:2}"; then
      echo "hnew: couldn't start project '$1'; see above. Attaching anyway." >&2
    fi

    exec herdr session attach "$session_name"
  '';
}
