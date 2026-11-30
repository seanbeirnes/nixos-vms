# Runs hnew against stand-ins for herdr and hagent that log how they're called, and checks those calls.
# The stand-ins take the real packages' place in hnew's runtimeInputs.
{ pkgs }:
let
  fakeHerdr = pkgs.writeShellScriptBin "herdr" ''
    # hnew starts the server in the background, so its line would land out of order.
    [[ " $* " == *" server "* ]] && exit 0
    echo "herdr $*" >> "$HNEW_TEST_LOG"
    case " $* " in
      *" session list "*) echo '{"sessions":[]}' ;;
      *" workspace create "*)
        echo '{"result":{"workspace":{"workspace_id":"w1"},"tab":{"tab_id":"w1:t1"},"root_pane":{"pane_id":"w1:p1"}}}'
        ;;
      *" tab create "*)
        n=$(($(grep -c ' tab create ' "$HNEW_TEST_LOG") + 1))
        echo "{\"result\":{\"tab\":{\"tab_id\":\"w1:t$n\"},\"root_pane\":{\"pane_id\":\"w1:p$n\"}}}"
        ;;
    esac
  '';
  fakeHagent = pkgs.writeShellScriptBin "hagent" ''
    echo "hagent $*" >> "$HNEW_TEST_LOG"
    if [[ "$1" == "''${HNEW_TEST_FAIL:-}" ]]; then
      echo "hagent: fake failure" >&2
      exit 1
    fi
  '';
  hnew = import ./hnew.nix {
    pkgs = pkgs // {
      hagent = fakeHagent;
      unstable = pkgs.unstable // {
        herdr = fakeHerdr;
      };
    };
  };
in
pkgs.runCommand "hnew-test" { nativeBuildInputs = [ hnew ]; } ''
  set -euo pipefail
  export HNEW_TEST_LOG=$PWD/log
  touch "$HNEW_TEST_LOG"
  mkdir myrepo
  cd myrepo
  repo=$PWD
  unset HERDR_ENV HERDR_SESSION

  # expect compares the calls logged since the last check with its arguments, one call each.
  expect() {
    if ! diff -u <(if (($#)); then printf '%s\n' "$@"; fi) "$HNEW_TEST_LOG"; then
      echo "FAIL: $case_name" >&2
      exit 1
    fi
    : > "$HNEW_TEST_LOG"
  }
  # The calls that start the repo's session and its own workspace.
  session=(
    "herdr --session myrepo session list --json"
    "herdr --session myrepo workspace list"
    "herdr --session myrepo workspace create --cwd $repo --label myrepo --focus"
    "herdr --session myrepo tab rename w1:t1 opencode"
    "herdr --session myrepo pane run w1:p1 opencode"
    "herdr --session myrepo tab create --workspace w1 --cwd $repo --label neovim --no-focus"
    "herdr --session myrepo pane run w1:p2 nvim ."
    "herdr --session myrepo tab create --workspace w1 --cwd $repo --label shell --no-focus"
    "herdr --session myrepo tab create --workspace w1 --cwd $repo --label lazygit --no-focus"
    "herdr --session myrepo pane run w1:p4 lazygit"
  )

  case_name="plain hnew starts the session, restores, and attaches"
  hnew
  expect "''${session[@]}" "hagent restore $repo" "herdr session attach myrepo"

  case_name="a description that looks like an option is passed after --"
  hnew P1 "--no-repo please"
  expect "''${session[@]}" "hagent restore $repo" "hagent project P1 -- --no-repo please" "herdr session attach myrepo"

  case_name="a failed project still attaches"
  HNEW_TEST_FAIL=project hnew P2 2> err
  grep -q "hnew: couldn't start project 'P2'; see above. Attaching anyway." err
  expect "''${session[@]}" "hagent restore $repo" "hagent project P2 --" "herdr session attach myrepo"

  case_name="a failed restore still attaches"
  HNEW_TEST_FAIL=restore hnew 2> err
  grep -q "couldn't reopen this repo's unfinished agents" err
  expect "''${session[@]}" "hagent restore $repo" "herdr session attach myrepo"

  case_name="inside herdr, hnew <id> only starts the project"
  HERDR_ENV=1 hnew P3 "-x marks the spot"
  expect "hagent project P3 -- -x marks the spot"

  case_name="inside herdr, plain hnew is refused"
  if HERDR_ENV=1 hnew 2> err; then
    echo "FAIL: $case_name" >&2
    exit 1
  fi
  expect

  touch "$out"
''
