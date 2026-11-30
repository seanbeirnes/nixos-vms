// Package herdrtest is a fake herdr CLI for tests. A test binary calls Main from TestMain; when the
// binary is run with HAGENT_FAKE_HERDR set it acts as herdr instead of running tests, so the test
// binary itself can stand in for herdr. The fake keeps its session state and a log of every command
// it received in that directory. Only test binaries link this package.
package herdrtest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// EnvDir names the environment variable that turns a test binary into the fake herdr; its value is
// the directory holding the fake's state.
const EnvDir = "HAGENT_FAKE_HERDR"

const (
	stateFile    = "state.json"
	logFile      = "log.jsonl"
	failuresFile = "failures.json"
)

// state is the fake session: its workspaces and named agents.
type state struct {
	Workspaces []workspace `json:"workspaces"`
	Agents     []string    `json:"agents"`
}

type workspace struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Path  string `json:"path,omitempty"`
	Tabs  int    `json:"tabs"`
}

// Main runs the fake herdr and exits when EnvDir is set; otherwise it returns at once.
func Main() {
	dir := os.Getenv(EnvDir)
	if dir == "" {
		return
	}
	os.Exit(run(dir, os.Args[1:]))
}

// Fake is a test's handle on one fake herdr session.
type Fake struct {
	Dir string
}

// New makes an empty fake session and points EnvDir at it for the rest of the test.
func New(t testing.TB) *Fake {
	t.Helper()
	f := &Fake{Dir: t.TempDir()}
	t.Setenv(EnvDir, f.Dir)
	return f
}

// Calls returns every command the fake received, in order, without the "herdr" itself.
func (f *Fake) Calls(t testing.TB) [][]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.Dir, logFile))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var call []string
		if err := json.Unmarshal([]byte(line), &call); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, call)
	}
	return calls
}

// ClearCalls forgets the commands received so far.
func (f *Fake) ClearCalls(t testing.TB) {
	t.Helper()
	if err := os.Remove(filepath.Join(f.Dir, logFile)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

// Reboot forgets every workspace and agent, as a fresh herdr session would.
func (f *Fake) Reboot(t testing.TB) {
	t.Helper()
	if err := os.Remove(filepath.Join(f.Dir, stateFile)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

// Fail makes every later command starting with prefix (for example "agent start") fail with herdr's
// error code; "server_not_running" as the prefix "" makes the whole session unreachable.
func (f *Fake) Fail(t testing.TB, prefix, code string) {
	t.Helper()
	failures := map[string]string{}
	if data, err := os.ReadFile(filepath.Join(f.Dir, failuresFile)); err == nil {
		_ = json.Unmarshal(data, &failures)
	}
	failures[prefix] = code
	data, _ := json.Marshal(failures)
	if err := os.WriteFile(filepath.Join(f.Dir, failuresFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// ClearFailures makes every command succeed again.
func (f *Fake) ClearFailures(t testing.TB) {
	t.Helper()
	if err := os.Remove(filepath.Join(f.Dir, failuresFile)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

// AddWorkspace adds a plain workspace with a label, as if Sean had opened it.
func (f *Fake) AddWorkspace(t testing.TB, label string) {
	t.Helper()
	st := load(f.Dir)
	st.Workspaces = append(st.Workspaces, workspace{ID: fmt.Sprintf("w%d", len(st.Workspaces)+1), Label: label, Tabs: 1})
	if err := save(f.Dir, st); err != nil {
		t.Fatal(err)
	}
}

func load(dir string) state {
	var st state
	if data, err := os.ReadFile(filepath.Join(dir, stateFile)); err == nil {
		_ = json.Unmarshal(data, &st)
	}
	return st
}

func save(dir string, st state) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, stateFile), data, 0o644)
}

// run answers one herdr command and returns its exit code.
func run(dir string, args []string) int {
	if err := appendLog(dir, args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 99
	}
	command := strings.Join(firstWords(args, 2), " ")
	if code := failureFor(dir, command); code != "" {
		return fail(command, code, "fake failure")
	}
	st := load(dir)
	reply, code := answer(&st, command, args)
	if err := save(dir, st); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 99
	}
	if code != 0 {
		return code
	}
	if reply != nil {
		data, _ := json.Marshal(map[string]any{"id": "cli:" + strings.ReplaceAll(command, " ", ":"), "result": reply})
		fmt.Println(string(data))
	}
	return 0
}

func answer(st *state, command string, args []string) (any, int) {
	switch command {
	case "workspace list":
		var list []map[string]any
		for _, w := range st.Workspaces {
			list = append(list, map[string]any{"workspace_id": w.ID, "label": w.Label})
		}
		return map[string]any{"type": "workspace_list", "workspaces": list}, 0
	case "workspace create":
		w := st.addWorkspace(option(args, "--label"), "")
		return created("workspace_created", w, false), 0
	case "worktree open":
		path := option(args, "--path")
		for _, w := range st.Workspaces {
			if w.Path == path {
				return created("worktree_opened", w, true), 0
			}
		}
		w := st.addWorkspace(option(args, "--label"), path)
		return created("worktree_opened", w, false), 0
	case "tab create":
		id := option(args, "--workspace")
		for i := range st.Workspaces {
			if st.Workspaces[i].ID == id {
				st.Workspaces[i].Tabs++
				return created("tab_created", st.Workspaces[i], false), 0
			}
		}
		return nil, fail(command, "workspace_not_found", "workspace "+id+" not found")
	case "tab rename":
		return map[string]any{"type": "tab_info"}, 0
	case "pane run":
		return nil, 0
	case "agent start":
		name := args[2]
		if slices.Contains(st.Agents, name) {
			return nil, fail(command, "agent_name_taken", "agent "+name+" already exists")
		}
		st.Agents = append(st.Agents, name)
		return map[string]any{"type": "agent_started", "agent": map[string]any{"name": name}}, 0
	case "agent get", "agent prompt", "agent read", "agent wait":
		name := args[2]
		if !slices.Contains(st.Agents, name) {
			return nil, fail(command, "agent_not_found", "agent target "+name+" not found")
		}
		if command == "agent read" {
			fmt.Printf("recent output of %s\n", name)
			return nil, 0
		}
		return map[string]any{"type": "agent_info", "agent": map[string]any{"name": name, "agent_status": "idle"}}, 0
	}
	return nil, fail(command, "unknown_command", "the fake herdr doesn't know "+command)
}

func (st *state) addWorkspace(label, path string) workspace {
	w := workspace{ID: fmt.Sprintf("w%d", len(st.Workspaces)+1), Label: label, Path: path, Tabs: 1}
	st.Workspaces = append(st.Workspaces, w)
	return w
}

// created renders herdr's workspace/tab/root_pane response for the workspace's newest tab.
func created(kind string, w workspace, alreadyOpen bool) map[string]any {
	tab := fmt.Sprintf("%s:t%d", w.ID, w.Tabs)
	pane := fmt.Sprintf("%s:p%d", w.ID, w.Tabs)
	if alreadyOpen {
		tab, pane = w.ID+":t1", w.ID+":p1"
	}
	reply := map[string]any{
		"type":      kind,
		"workspace": map[string]any{"workspace_id": w.ID, "label": w.Label},
		"tab":       map[string]any{"tab_id": tab, "workspace_id": w.ID},
		"root_pane": map[string]any{"pane_id": pane, "tab_id": tab, "workspace_id": w.ID},
	}
	if kind == "worktree_opened" {
		reply["already_open"] = alreadyOpen
	}
	if kind == "tab_created" {
		delete(reply, "workspace") // herdr's tab reply has none
	}
	return reply
}

func fail(command, code, message string) int {
	data, _ := json.Marshal(map[string]any{
		"id":    "cli:" + strings.ReplaceAll(command, " ", ":"),
		"error": map[string]string{"code": code, "message": message},
	})
	fmt.Fprintln(os.Stderr, string(data))
	return 1
}

func failureFor(dir, command string) string {
	data, err := os.ReadFile(filepath.Join(dir, failuresFile))
	if err != nil {
		return ""
	}
	failures := map[string]string{}
	_ = json.Unmarshal(data, &failures)
	for prefix, code := range failures {
		if strings.HasPrefix(command, prefix) {
			return code
		}
	}
	return ""
}

func appendLog(dir string, args []string) error {
	f, err := os.OpenFile(filepath.Join(dir, logFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	data, _ := json.Marshal(args)
	_, err = f.Write(append(data, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func option(args []string, name string) string {
	for i, a := range args {
		if a == "--" {
			break
		}
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func firstWords(args []string, n int) []string {
	if len(args) < n {
		return args
	}
	return args[:n]
}
