package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const resumePrompt = "Read your files (plan.md, notes.md, next-steps.md, and spec.md or intent.md), then continue where you left off."

func TestAC14_OpenInHerdr(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")

	w.ok(checkout, "project", "P14", "add discounts").expect(t, 0, "Opened P14/lead", "")
	lead := filepath.Join(w.root, "P14")
	assertCalls(t, w.fake.Calls(t), openCalls("w1", checkout, lead+"/worktree", "P14/lead", "p14-lead",
		"--model", "claude-opus-5-5", "--effort", "medium", "--session-id", w.session("P14"),
		"--add-dir", lead, "--", "/project-start P14 add discounts"))

	w.ok(checkout, "add", "P14", "api")
	w.fake.ClearCalls(t)
	w.ok(lead, "open", "P14", "api").expect(t, 0, "Opened P14/api", "")
	worker := filepath.Join(lead, "agent-api")
	assertCalls(t, w.fake.Calls(t), openCalls("w2", checkout, worker+"/worktree", "P14/api", "p14-api",
		"--model", "claude-sonnet-5-5", "--session-id", w.session("P14/agent-api"),
		"--add-dir", worker, "--add-dir", lead, "--", "/agent-start"))

	w.fake.ClearCalls(t)
	w.ok(lead, "open", "P14", "api").expect(t, 0, "P14/api is already open", "")
	assertCalls(t, w.fake.Calls(t), [][]string{
		{"worktree", "open", "--cwd", checkout, "--path", worker + "/worktree", "--label", "P14/api", "--no-focus"},
		{"agent", "get", "p14-api"},
	})
}

func TestFailedOpenNamesTheWorkspaceLeft(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	w.inHerdr = false
	w.ok(checkout, "project", "PH")
	w.inHerdr = true
	lead := filepath.Join(w.root, "PH")

	w.fake.Fail(t, "tab create", "workspace_not_found")
	w.hagent(lead, "open", "PH").expect(t, 1, "",
		"the workspace PH/lead (w1) was left open without its agent: close it with 'herdr workspace close w1', then open PH/lead again")
	w.fake.ClearFailures(t)
	// Retrying without closing it doesn't pass for "already open".
	w.hagent(lead, "open", "PH").expect(t, 1, "",
		"the workspace PH/lead (w1) is open but its agent isn't running: close it with 'herdr workspace close w1'")
}

func TestAC15_StartingPrompts(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	w.inHerdr = false
	w.ok(checkout, "project", "P15", "--model", "claude-sonnet-5-5", "--effort", "high", "ship", "it")
	w.ok(checkout, "add", "P15", "api", "--model", "claude-opus-5-5", "--effort", "low")
	w.ok(checkout, "add", "P15", "ui")
	w.ok(filepath.Join(w.root, "P15", "agent-ui", "worktree"), "status", "in", "progress")
	w.inHerdr = true

	lead := filepath.Join(w.root, "P15")
	cases := []struct {
		args []string
		rel  string
		want []string
	}{
		{[]string{"open", "P15"}, "P15", []string{"--model", "claude-sonnet-5-5", "--effort", "high", "--add-dir", lead, "--", "/project-start P15 ship it"}},
		{[]string{"open", "P15", "api"}, "P15/agent-api", []string{"--model", "claude-opus-5-5", "--effort", "low", "--add-dir", lead + "/agent-api", "--add-dir", lead, "--", "/agent-start"}},
		{[]string{"open", "P15", "ui"}, "P15/agent-ui", []string{"--model", "claude-sonnet-5-5", "--add-dir", lead + "/agent-ui", "--add-dir", lead, "--", resumePrompt}},
	}
	for _, c := range cases {
		w.fake.ClearCalls(t)
		w.ok(lead, c.args...)
		calls := w.fake.Calls(t)
		start := calls[len(calls)-1]
		args := start[slices.Index(start, "--")+1:]
		// The session ID sits between the model options and --add-dir; check it, then drop it.
		i := slices.Index(args, "--session-id")
		if i < 0 || args[i+1] != w.session(c.rel) {
			t.Fatalf("%v: no matching --session-id in %v", c.args, args)
		}
		args = append(args[:i:i], args[i+2:]...)
		if strings.Join(args, "\x00") != strings.Join(c.want, "\x00") {
			t.Errorf("%v: claude args = %q\nwant %q", c.args, args, c.want)
		}
	}
}

func TestAC16_TwoProjectsOneRepo(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	w.ok(checkout, "project", "P16a")
	w.ok(checkout, "project", "P16b")
	var opens [][]string
	for _, c := range w.fake.Calls(t) {
		if c[0] == "worktree" {
			opens = append(opens, c)
		}
	}
	assertCalls(t, opens, [][]string{
		{"worktree", "open", "--cwd", checkout, "--path", filepath.Join(w.root, "P16a", "worktree"), "--label", "P16a/lead", "--no-focus"},
		{"worktree", "open", "--cwd", checkout, "--path", filepath.Join(w.root, "P16b", "worktree"), "--label", "P16b/lead", "--no-focus"},
	})
}

func TestAC17_RestoreAfterReboot(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	other := newCheckout(t, "other")
	w.ok(checkout, "project", "P17")
	lead := filepath.Join(w.root, "P17")
	w.ok(lead, "add", "P17", "api")
	w.ok(lead, "add", "P17", "done-one")
	meetSpec(t, filepath.Join(lead, "agent-done-one"))
	w.ok(filepath.Join(lead, "agent-done-one"), "status", "done")
	w.ok(other, "project", "Q17")
	w.ok(lead, "open", "P17", "api")

	// Both were opened before the reboot, so both pick up from their files though neither set a status.
	const resume = "Read your files (plan.md, notes.md, next-steps.md, and spec.md or intent.md), then continue where you left off."
	w.fake.Reboot(t)
	w.fake.ClearCalls(t)
	w.ok(checkout, "restore", checkout).expect(t, 0, "Restored 2 agent(s) for "+checkout, "")
	want := [][]string{{"workspace", "list"}}
	want = append(want, openCalls("w1", checkout, lead+"/worktree", "P17/lead", "p17-lead",
		"--model", "claude-opus-5-5", "--effort", "medium", "--session-id", w.session("P17"),
		"--add-dir", lead, "--", resume)...)
	want = append(want, openCalls("w2", checkout, lead+"/agent-api/worktree", "P17/api", "p17-api",
		"--model", "claude-sonnet-5-5", "--session-id", w.session("P17/agent-api"),
		"--add-dir", lead+"/agent-api", "--add-dir", lead, "--", resume)...)
	assertCalls(t, w.fake.Calls(t), want)

	// Running it again, from inside a worktree of the repo, opens nothing twice.
	w.fake.ClearCalls(t)
	w.ok(lead+"/worktree", "restore", lead+"/worktree").expect(t, 0, "Restored 0 agent(s)", "")
	assertCalls(t, w.fake.Calls(t), [][]string{{"workspace", "list"}})

	// An agent Sean already opened by hand after a reboot isn't opened again.
	w.fake.Reboot(t)
	w.fake.AddWorkspace(t, "P17/lead")
	w.fake.ClearCalls(t)
	w.ok(checkout, "restore", checkout).expect(t, 0, "Restored 1 agent(s)", "")
	for _, c := range w.fake.Calls(t) {
		if strings.Contains(strings.Join(c, " "), "P17/lead") {
			t.Errorf("P17/lead reopened: %v", c)
		}
	}
}

func TestAC17_RestoreSkipsRemovedWorktree(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	w.ok(checkout, "project", "PR")
	lead := filepath.Join(w.root, "PR")
	w.ok(lead, "add", "PR", "api")
	w.ok(lead, "add", "PR", "ui")
	// Sean removed api's worktree in herdr; its files stay.
	runGit(t, checkout, "worktree", "remove", filepath.Join(lead, "agent-api", "worktree"))
	w.fake.Reboot(t)
	w.fake.ClearCalls(t)

	r := w.ok(checkout, "restore", checkout)
	r.expect(t, 0, "Restored 2 agent(s) for "+checkout, "skipped PR/api: its worktree was removed\n")
	for _, c := range w.fake.Calls(t) {
		if strings.Contains(strings.Join(c, " "), "agent-api") || strings.Contains(strings.Join(c, " "), "PR/api") {
			t.Errorf("api was opened: %v", c)
		}
	}
	if _, err := os.Stat(filepath.Join(lead, "agent-api", "notes.md")); err != nil {
		t.Errorf("api's files: %v", err)
	}

	// Opening it by name is refused the same way, with nothing sent to herdr.
	w.fake.ClearCalls(t)
	w.hagent(lead, "open", "PR", "api").expect(t, 1, "", "hagent: PR/api: its worktree was removed ("+filepath.Join(lead, "agent-api", "worktree")+")")
	if calls := w.fake.Calls(t); len(calls) != 0 {
		t.Errorf("herdr was called: %v", calls)
	}

	// A skip doesn't hide a real failure.
	w.fake.Reboot(t)
	w.fake.Fail(t, "agent start", "timeout")
	w.hagent(checkout, "restore", checkout).expect(t, 1, "Restored 0 agent(s)", "skipped PR/api: its worktree was removed")
}

func TestRestoreSkipsUnreadableProject(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	w.ok(checkout, "project", "PA")
	w.ok(checkout, "project", "PB")
	writeFile(t, filepath.Join(w.root, "PB", "agent.json"), "{broken")
	w.fake.Reboot(t)

	r := w.ok(checkout, "restore", checkout)
	r.expect(t, 0, "Restored 1 agent(s) for "+checkout, "skipped project PB: reading "+filepath.Join(w.root, "PB", "agent.json"))
	if !strings.Contains(r.stdout, "Opened PA/lead") {
		t.Errorf("PA/lead wasn't restored: %q", r.stdout)
	}
}

func TestAC07_AddInPlainShell(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	w.inHerdr = false
	w.ok(checkout, "project", "P7").expect(t, 0, "Open its lead in herdr with: hagent open P7", "")
	w.extra = []string{"HAGENT_HERDR=/nonexistent/herdr"}
	w.ok(checkout, "add", "P7", "api").expect(t, 0, "Added api to P7 at "+filepath.Join(w.root, "P7", "agent-api"), "")
	if calls := w.fake.Calls(t); len(calls) != 0 {
		t.Errorf("herdr was called: %v", calls)
	}
}

func TestAC06_RunThroughReposSymlink(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	w.ok(checkout, "project", "P6")
	viaLink := filepath.Join(w.root, "P6", "repos", "myapp")
	w.ok(viaLink, "add", "P6", "api").expect(t, 0, "Added api", "")
	wt := filepath.Join(w.root, "P6", "agent-api", "worktree")
	if _, err := os.Stat(filepath.Join(wt, "README.md")); err != nil {
		t.Errorf("worktree not at %s: %v", wt, err)
	}
	if _, err := os.Stat(filepath.Join(checkout, "P6")); err == nil {
		t.Error("worktree landed in the checkout")
	}
	// A shell whose PWD goes through a symlinked agents root finds the same record.
	link := filepath.Join(t.TempDir(), "agents-link")
	if err := os.Symlink(w.root, link); err != nil {
		t.Fatal(err)
	}
	w.ok(filepath.Join(link, "P6", "agent-api", "worktree"), "status", "blocked").expect(t, 0, "P6/api is now blocked", "")
	if got := w.record("P6/agent-api")["status"]; got != "blocked" {
		t.Errorf("status = %v", got)
	}
}

func TestAC11_List(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	w.inHerdr = false
	w.ok(checkout, "project", "P11")
	w.ok(checkout, "add", "P11", "api")
	w.ok(checkout, "add", "P11", "notes-only", "--model", "claude-opus-5-5")
	w.ok(filepath.Join(w.root, "P11", "agent-api"), "status", "in progress")

	want := "" +
		"NAME        ROLE    MODEL              BRANCH               STATUS       OPEN\n" +
		"lead        lead    claude-opus-5-5    feat/P11             not started  ?\n" +
		"api         worker  claude-sonnet-5-5  feat/P11-api         in progress  ?\n" +
		"notes-only  worker  claude-opus-5-5    feat/P11-notes-only  not started  ?\n"
	if got := w.ok(checkout, "list", "P11").stdout; got != want {
		t.Errorf("list outside herdr:\n%s\nwant\n%s", got, want)
	}
	if got := w.ok(filepath.Join(w.root, "P11", "agent-api", "worktree"), "list").stdout; got != want {
		t.Errorf("list from inside the project:\n%s", got)
	}

	w.inHerdr = true
	w.fake.AddWorkspace(t, "P11/api")
	got := w.ok(checkout, "list", "P11").stdout
	for _, line := range []string{"lead        lead    claude-opus-5-5    feat/P11             not started  no", "api         worker  claude-sonnet-5-5  feat/P11-api         in progress  yes"} {
		if !strings.Contains(got, line) {
			t.Errorf("list in herdr lacks %q:\n%s", line, got)
		}
	}

	w.fake.Fail(t, "", "server_not_running")
	if got := w.ok(checkout, "list", "P11").stdout; got != want {
		t.Errorf("list with herdr down:\n%s", got)
	}

	w.hagent(checkout, "list").expect(t, 2, "", "name a project, or run list from inside one")
	w.hagent(checkout, "list", "nope").expect(t, 1, "", `no agent "lead" in project "nope"`)
	for _, id := range []string{"..", "../P11", "a/b"} {
		w.hagent(checkout, "list", id).expect(t, 2, "", "usage: hagent list")
	}
}

func TestAC12_Status(t *testing.T) {
	w := newWorld(t)
	w.inHerdr = false
	w.ok(w.home, "project", "P12", "--no-repo")
	w.ok(w.home, "add", "P12", "api")
	dir := filepath.Join(w.root, "P12", "agent-api")
	meetSpec(t, dir)
	for _, status := range []string{"in progress", "blocked", "not started", "done"} {
		args := append([]string{"status"}, strings.Fields(status)...)
		w.ok(dir, args...).expect(t, 0, "P12/api is now "+status, "")
		if got := w.record("P12/agent-api")["status"]; got != status {
			t.Errorf("status = %v; want %s", got, status)
		}
	}
	w.ok(filepath.Join(w.root, "P12"), "status", "blocked").expect(t, 0, "P12/lead is now blocked", "")
	w.hagent(dir, "status", "finished").expect(t, 2, "", "status must be one of: not started, in progress, blocked, done\nusage: hagent status")
	w.hagent(dir, "status").expect(t, 2, "", "status must be one of")
	w.hagent(w.home, "status", "done").expect(t, 1, "", "run this from inside an agent's directory or worktree")
	if got := w.record("P12/agent-api")["status"]; got != "done" {
		t.Errorf("a refused status changed the record to %v", got)
	}
}

func TestAC13_DoneRefusedWithoutEvidence(t *testing.T) {
	w := newWorld(t)
	w.inHerdr = false
	w.ok(w.home, "project", "P13", "--no-repo")
	w.ok(w.home, "add", "P13", "api")
	dir := filepath.Join(w.root, "P13", "agent-api")
	writeFile(t, filepath.Join(dir, "spec.md"), "- **AC-1:** a\n- **AC-2:** b\n- **AC-3:** c\n")
	writeFile(t, filepath.Join(dir, "notes.md"), "- AC-2: pass — evidence/run.txt\n")
	w.hagent(dir, "status", "done").expect(t, 1, "", "not done: notes.md has no '<AC>: pass — <evidence>' line for AC-1, AC-3")
	if got := w.record("P13/agent-api")["status"]; got != "not started" {
		t.Errorf("status = %v", got)
	}
	writeFile(t, filepath.Join(dir, "notes.md"), "- AC-1: pass — a\n- AC-2: pass — b\n- AC-3: pass — c\n")
	w.ok(dir, "status", "done").expect(t, 0, "P13/api is now done", "")
}

// TestRecordEditKeepsExtraField is this piece's own AC-7: a hand-written record with an extra field
// keeps it, and the edit changes only the status line.
func TestRecordEditKeepsExtraField(t *testing.T) {
	w := newWorld(t)
	dir := filepath.Join(w.root, "P7x", "agent-api")
	before := `{
  "project": "P7x",
  "name": "api",
  "role": "worker",
  "agent": "claude",
  "model": "claude-sonnet-5-5",
  "effort": null,
  "repo": null,
  "branch": null,
  "worktree": null,
  "description": null,
  "status": "not started",
  "session_id": null,
  "thread_id": "t3-thread-<1> & more"
}
`
	writeFile(t, filepath.Join(dir, "agent.json"), before)
	w.ok(dir, "status", "in", "progress")
	after := readFile(t, filepath.Join(dir, "agent.json"))
	want := strings.Replace(before, `"status": "not started"`, `"status": "in progress"`, 1)
	if after != want {
		t.Errorf("agent.json after status:\n%s\nwant\n%s", after, want)
	}
}

func TestUsageAndExitCodes(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	w.inHerdr = false
	w.ok(checkout, "project", "PX")
	cases := []struct {
		args   []string
		code   int
		stderr string
	}{
		{nil, 2, "Usage:\n  hagent project"},
		{[]string{"frobnicate"}, 2, "hagent: unknown command \"frobnicate\"\nUsage:"},
		{[]string{"project"}, 2, "hagent: project needs an <id>\nusage: hagent project <id>"},
		{[]string{"project", "PY", "--bogus"}, 2, "hagent: unknown option --bogus\nusage: hagent project"},
		{[]string{"project", "PY", "--model"}, 2, "hagent: --model needs a value"},
		{[]string{"project", "PY", "--model="}, 2, "hagent: --model needs a value"},
		{[]string{"project", "PY", "--no-repo=yes"}, 2, "--no-repo takes no value"},
		{[]string{"project", "PY", "--repo", checkout, "--no-repo"}, 2, "can't be used together"},
		{[]string{"project", "bad/id"}, 2, "hagent: project ID \"bad/id\" may only use"},
		{[]string{"project", "-x"}, 2, "project ID \"-x\" may only use"},
		{[]string{"project", "PX"}, 1, "hagent: project PX already exists at " + filepath.Join(w.root, "PX")},
		{[]string{"project", "px"}, 1, "differs from existing project PX only by case"},
		{[]string{"add", "PX"}, 2, "add needs an <id> and a <name>\nusage: hagent add"},
		{[]string{"add", "PX", "api", "extra", "words"}, 2, "unexpected words after the name: extra words"},
		{[]string{"add", "PX", "Api"}, 2, "agent name \"Api\" may only use"},
		{[]string{"add", "PX", "lead"}, 2, "\"lead\" is the project's own agent"},
		{[]string{"add", "PX", "api", "--agent", "codex"}, 2, "unknown agent \"codex\""},
		{[]string{"add", "PX", "api", "--agent", "opencode"}, 2, "OpenCode needs --model provider/model"},
		{[]string{"add", "PX", "api", "--agent", "opencode", "--model", "a/b", "--effort", "low"}, 2, "--effort is only for Claude Code"},
		{[]string{"add", "NOPE", "api"}, 1, "no agent \"lead\" in project \"NOPE\""},
		{[]string{"open"}, 2, "usage: hagent open"},
		{[]string{"open", "PX"}, 1, "opening an agent needs herdr: run this inside herdr, or set HERDR_SESSION"},
		{[]string{"tell", "PX/lead"}, 2, "usage: hagent tell"},
		{[]string{"tell", "PX/lead", "hi"}, 1, "messaging an agent needs herdr"},
		{[]string{"read", "PX/lead", "--lines", "x"}, 2, "--lines must be a positive number"},
		{[]string{"wait", "PX/lead", "--timeout", "0"}, 2, "--timeout must be a positive number of milliseconds"},
		{[]string{"list", "a", "b"}, 2, "usage: hagent list"},
		{[]string{"restore"}, 2, "usage: hagent restore"},
		{[]string{"restore", checkout}, 1, "restoring agents needs herdr"},
	}
	for _, c := range cases {
		r := w.hagent(checkout, c.args...)
		if r.code != c.code || !strings.Contains(r.stderr, c.stderr) {
			t.Errorf("hagent %q: exit %d, stderr %q\nwant exit %d, stderr containing %q", c.args, r.code, r.stderr, c.code, c.stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(w.root, "PY")); err == nil {
		t.Error("a refused project was created")
	}
	runGit(t, checkout, "branch", "feat/PZ")
	w.hagent(checkout, "project", "PZ").expect(t, 1, "", "branch feat/PZ already exists in "+checkout)
	runGit(t, checkout, "branch", "feat/PX-ui")
	w.hagent(checkout, "add", "PX", "ui").expect(t, 1, "", "branch feat/PX-ui already exists")
	w.ok(checkout, "add", "PX", "api")
	w.hagent(checkout, "add", "PX", "api").expect(t, 1, "", "agent api already exists in project PX")
}

func TestHelpDoesNotTouchRoot(t *testing.T) {
	w := newWorld(t)
	for _, arg := range []string{"help", "-h", "--help"} {
		r := w.hagent(w.home, arg)
		r.expect(t, 0, "Usage:\n  hagent project <id>", "")
		if r.stderr != "" {
			t.Errorf("%s wrote to stderr: %q", arg, r.stderr)
		}
	}
	if _, err := os.Stat(w.root); err == nil {
		t.Error("help created the agents root")
	}
}

func TestOpenCodeLaunch(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	w.ok(checkout, "project", "PO")
	w.ok(checkout, "add", "PO", "fe", "--agent", "opencode", "--model", "anthropic/claude-sonnet-5-5")
	w.fake.ClearCalls(t)
	w.ok(checkout, "open", "PO", "fe")
	calls := w.fake.Calls(t)
	assertCalls(t, calls[len(calls)-2:], [][]string{
		{"pane", "run", "w2:p1", `export OPENCODE_CONFIG_CONTENT='{"model":"anthropic/claude-sonnet-5-5"}'`},
		{"agent", "start", "po-fe", "--kind", "opencode", "--pane", "w2:p1", "--", "--prompt", "/agent-start"},
	})
	rec := w.record("PO/agent-fe")
	if rec["agent"] != "opencode" || rec["model"] != "anthropic/claude-sonnet-5-5" || rec["session_id"] != nil {
		t.Errorf("record = %v", rec)
	}
}

func TestOpenWithoutRepo(t *testing.T) {
	w := newWorld(t)
	w.ok(w.home, "project", "video", "--no-repo", "cut", "the", "trailer").expect(t, 0, "Opened video/lead", "")
	dir := filepath.Join(w.root, "video")
	assertCalls(t, w.fake.Calls(t), [][]string{
		{"workspace", "list"},
		{"workspace", "create", "--cwd", dir, "--label", "video/lead", "--no-focus"},
		{"tab", "rename", "w1:t1", "agent"},
		{"tab", "create", "--workspace", "w1", "--cwd", dir, "--label", "neovim", "--no-focus"},
		{"pane", "run", "w1:p2", "nvim ."},
		{"tab", "create", "--workspace", "w1", "--cwd", dir, "--label", "shell", "--no-focus"},
		{"agent", "start", "video-lead", "--kind", "claude", "--pane", "w1:p1", "--",
			"--model", "claude-opus-5-5", "--effort", "medium", "--session-id", w.session("video"),
			"--add-dir", dir, "--", "/project-start video cut the trailer"},
	})
	if rec := w.record("video"); rec["description"] != "cut the trailer" || rec["repo"] != nil {
		t.Errorf("record = %v", rec)
	}
	w.ok(w.home, "open", "video").expect(t, 0, "video/lead is already open", "")
}

func TestEmptyDescriptionIsNull(t *testing.T) {
	w := newWorld(t)
	w.inHerdr = false
	w.ok(w.home, "project", "PE", "--no-repo", "")
	if rec := w.record("PE"); rec["description"] != nil {
		t.Errorf("description = %q; want null", rec["description"])
	}
}

func TestMessages(t *testing.T) {
	w := newWorld(t)
	w.ok(w.home, "project", "PM", "--no-repo")
	w.ok(w.home, "project", "QM", "--no-repo")
	w.ok(w.home, "add", "PM", "api")
	lead := filepath.Join(w.root, "PM")
	w.ok(lead, "open", "PM", "api")
	w.fake.ClearCalls(t)

	w.ok(lead, "tell", "PM/api", "start on --the plan").expect(t, 0, `"type":"agent_info"`, "")
	w.ok(lead, "read", "PM/api").expect(t, 0, "recent output of pm-api\n", "")
	w.ok(lead, "read", "--lines", "5", "PM/api")
	w.ok(lead, "wait", "PM/api", "--timeout=1500")
	w.ok(lead, "wait", "PM/api")
	assertCalls(t, w.fake.Calls(t), [][]string{
		{"agent", "prompt", "pm-api", "start on --the plan"},
		{"agent", "read", "pm-api", "--source", "recent", "--lines", "80"},
		{"agent", "read", "pm-api", "--source", "recent", "--lines", "5"},
		{"agent", "wait", "pm-api", "--timeout", "1500"},
		{"agent", "wait", "pm-api"},
	})

	w.hagent(lead, "tell", "QM/lead", "hi").expect(t, 1, "", "QM/lead belongs to another project")
	w.hagent(lead, "tell", "PM/nope", "hi").expect(t, 1, "", `no agent "nope" in project "PM"`)
	w.hagent(lead, "tell", "PM", "hi").expect(t, 2, "", "name the agent as <id>/<name>")

	// herdr's own failures come through with its output and exit code, so a timeout is visible.
	w.fake.Fail(t, "agent wait", "timeout")
	r := w.hagent(lead, "wait", "PM/api", "--timeout", "10")
	r.expect(t, 1, "", `"code":"timeout"`)
	if strings.Contains(r.stderr, "hagent:") {
		t.Errorf("herdr's output should pass through as is, got %q", r.stderr)
	}
	w.ok(w.home, "add", "PM", "closed")
	w.hagent(lead, "tell", "PM/closed", "hi").expect(t, 1, "", `"code":"agent_not_found"`)

	// When herdr can't be run there's no output to pass on, so hagent says why.
	w.extra = []string{"HAGENT_HERDR=/nonexistent/herdr"}
	for _, args := range [][]string{{"tell", "PM/api", "hi"}, {"read", "PM/api"}, {"wait", "PM/api"}} {
		w.hagent(lead, args...).expect(t, 1, "", "hagent: running herdr: ")
	}
}

func TestRelayWarningStillSucceeds(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	w.fake.Fail(t, "agent start", "agent_not_ready")
	w.ok(checkout, "project", "PW").expect(t, 0, "Opened PW/lead", "hagent: PW/lead is waiting for input in its agent tab")
	w.session("PW")
}

func TestOpenFailureExitsOne(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	w.fake.Fail(t, "agent start", "timeout")
	w.hagent(checkout, "project", "PF").expect(t, 1, "Created project PF", "hagent: couldn't start claude for PF/lead: herdr agent start: fake failure (timeout)")
}

func TestRestoreOutsideRepo(t *testing.T) {
	w := newWorld(t)
	w.inHerdr = false
	w.ok(w.home, "restore", w.home).expect(t, 0, w.home+" isn't a git repository; no agents to restore", "")
	w.ok(w.home, "restore", filepath.Join(w.home, "missing")).expect(t, 0, "no agents to restore", "")
	if calls := w.fake.Calls(t); len(calls) != 0 {
		t.Errorf("herdr was called: %v", calls)
	}
}

func TestSecondaryRepoByPath(t *testing.T) {
	w := newWorld(t)
	checkout := newCheckout(t, "myapp")
	other := newCheckout(t, "other")
	w.inHerdr = false
	w.ok(checkout, "project", "PS")
	w.ok(filepath.Dir(other), "add", "PS", "sdk", "--repo", "./other")
	if rec := w.record("PS/agent-sdk"); rec["repo"] != other || rec["branch"] != "feat/PS-sdk" {
		t.Errorf("record = %v", rec)
	}
	w.ok(checkout, "add", "PS", "docs", "--repo", "other")
	if rec := w.record("PS/agent-docs"); rec["repo"] != other {
		t.Errorf("by name: record = %v", rec)
	}
}
