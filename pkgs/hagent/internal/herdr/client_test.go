package herdr

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/herdr/herdrtest"
	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/project"
)

func TestMain(m *testing.M) {
	herdrtest.Main()
	os.Exit(m.Run())
}

// fakeClient returns a Client that runs this test binary as a fake herdr, with a fixed session ID.
func fakeClient(t *testing.T) (*Client, *herdrtest.Fake) {
	t.Helper()
	fake := herdrtest.New(t)
	c := New(os.Args[0])
	c.newSessionID = func() (string, error) { return "sess-1", nil }
	return c, fake
}

func workerRequest() project.OpenRequest {
	return project.OpenRequest{
		Agent: project.AgentRef{Project: "P1", Name: "api"}, Kind: "claude", Model: "claude-sonnet-5-5",
		Prompt: "/agent-start", Dir: "/a/P1/agent-api", ProjectDir: "/a/P1",
		Repo: "/r/myapp", Worktree: "/a/P1/agent-api/worktree",
	}
}

func TestOpenWorktreeAgent(t *testing.T) {
	c, fake := fakeClient(t)
	opened, err := c.Open(context.Background(), workerRequest())
	if err != nil {
		t.Fatal(err)
	}
	if opened != (project.Opened{Handle: "sess-1"}) {
		t.Errorf("opened = %+v", opened)
	}
	wt := "/a/P1/agent-api/worktree"
	want := [][]string{
		{"worktree", "open", "--cwd", "/r/myapp", "--path", wt, "--label", "P1/api", "--no-focus"},
		{"tab", "rename", "w1:t1", "agent"},
		{"tab", "create", "--workspace", "w1", "--cwd", wt, "--label", "neovim", "--no-focus"},
		{"pane", "run", "w1:p2", "nvim ."},
		{"tab", "create", "--workspace", "w1", "--cwd", wt, "--label", "shell", "--no-focus"},
		{"tab", "create", "--workspace", "w1", "--cwd", wt, "--label", "lazygit", "--no-focus"},
		{"pane", "run", "w1:p4", "lazygit"},
		{"agent", "start", "p1-api", "--kind", "claude", "--pane", "w1:p1", "--",
			"--model", "claude-sonnet-5-5", "--session-id", "sess-1",
			"--add-dir", "/a/P1/agent-api", "--add-dir", "/a/P1", "--", "/agent-start"},
	}
	assertCalls(t, fake.Calls(t), want)

	fake.ClearCalls(t)
	opened, err = c.Open(context.Background(), workerRequest())
	if err != nil || !opened.AlreadyOpen || opened.Handle != "" {
		t.Errorf("second open = %+v, %v; want already open, no handle", opened, err)
	}
	assertCalls(t, fake.Calls(t), [][]string{want[0], {"agent", "get", "p1-api"}})
}

func TestOpenLeftWithoutItsAgent(t *testing.T) {
	for _, step := range []string{"tab rename", "tab create", "pane run", "agent start"} {
		t.Run(step, func(t *testing.T) {
			c, fake := fakeClient(t)
			fake.Fail(t, step, "fake_failure")
			_, err := c.Open(context.Background(), workerRequest())
			var cerr *CommandError
			if !errors.As(err, &cerr) || !strings.Contains(err.Error(), "the workspace P1/api (w1) was left open without its agent: close it with 'herdr workspace close w1', then open P1/api again") {
				t.Fatalf("err = %v", err)
			}
			fake.ClearFailures(t)
			_, err = c.Open(context.Background(), workerRequest())
			if err == nil || !strings.Contains(err.Error(), "the workspace P1/api (w1) is open but its agent isn't running") {
				t.Errorf("retry err = %v", err)
			}
		})
	}
	// Before the workspace exists there's nothing to close.
	c, fake := fakeClient(t)
	fake.Fail(t, "worktree open", "fake_failure")
	if _, err := c.Open(context.Background(), workerRequest()); err == nil || strings.Contains(err.Error(), "workspace close") {
		t.Errorf("err = %v", err)
	}
}

func TestOpenAgentWithoutWorktree(t *testing.T) {
	c, fake := fakeClient(t)
	fake.AddWorkspace(t, "myapp")
	req := project.OpenRequest{
		Agent: project.AgentRef{Project: "video", Name: "lead"}, Kind: "claude", Model: "claude-opus-5-5",
		Effort: "medium", Prompt: "/project-start video", Dir: "/a/video", ProjectDir: "/a/video",
	}
	if _, err := c.Open(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"workspace", "list"},
		{"workspace", "create", "--cwd", "/a/video", "--label", "video/lead", "--no-focus"},
		{"tab", "rename", "w2:t1", "agent"},
		{"tab", "create", "--workspace", "w2", "--cwd", "/a/video", "--label", "neovim", "--no-focus"},
		{"pane", "run", "w2:p2", "nvim ."},
		{"tab", "create", "--workspace", "w2", "--cwd", "/a/video", "--label", "shell", "--no-focus"},
		{"agent", "start", "video-lead", "--kind", "claude", "--pane", "w2:p1", "--",
			"--model", "claude-opus-5-5", "--effort", "medium", "--session-id", "sess-1",
			"--add-dir", "/a/video", "--", "/project-start video"},
	}
	assertCalls(t, fake.Calls(t), want)

	fake.ClearCalls(t)
	opened, err := c.Open(context.Background(), req)
	if err != nil || !opened.AlreadyOpen {
		t.Errorf("second open = %+v, %v", opened, err)
	}
	assertCalls(t, fake.Calls(t), [][]string{{"workspace", "list"}, {"agent", "get", "video-lead"}})
}

func TestOpenOpenCode(t *testing.T) {
	c, fake := fakeClient(t)
	req := workerRequest()
	req.Kind, req.Model = "opencode", "anthropic/claude-sonnet-5-5"
	opened, err := c.Open(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if opened.Handle != "" {
		t.Errorf("OpenCode has no handle to save, got %q", opened.Handle)
	}
	calls := fake.Calls(t)
	tail := calls[len(calls)-2:]
	want := [][]string{
		{"pane", "run", "w1:p1", `export OPENCODE_CONFIG_CONTENT='{"model":"anthropic/claude-sonnet-5-5"}'`},
		{"agent", "start", "p1-api", "--kind", "opencode", "--pane", "w1:p1", "--", "--prompt", "/agent-start"},
	}
	assertCalls(t, tail, want)
}

func TestOpenNotReadyIsAWarning(t *testing.T) {
	c, fake := fakeClient(t)
	fake.Fail(t, "agent start", "agent_not_ready")
	opened, err := c.Open(context.Background(), workerRequest())
	if err != nil {
		t.Fatal(err)
	}
	if opened.Handle != "sess-1" || !strings.Contains(opened.Warning, "P1/api is waiting for input") {
		t.Errorf("opened = %+v", opened)
	}
}

func TestOpenFailures(t *testing.T) {
	c, fake := fakeClient(t)
	fake.Fail(t, "agent start", "timeout")
	_, err := c.Open(context.Background(), workerRequest())
	var cerr *CommandError
	if !errors.As(err, &cerr) || cerr.ErrCode != "timeout" || !strings.Contains(err.Error(), "couldn't start claude for P1/api") {
		t.Errorf("err = %v", err)
	}

	c, fake = fakeClient(t)
	fake.Fail(t, "", "server_not_running")
	if _, err := c.Open(context.Background(), workerRequest()); !errors.As(err, &cerr) || cerr.ErrCode != "server_not_running" {
		t.Errorf("err = %v", err)
	}

	missing := New("/nonexistent/herdr")
	_, err = missing.OpenAgents(context.Background())
	if !errors.As(err, &cerr) || cerr.ExitCode() != 1 || !strings.Contains(err.Error(), "running herdr") {
		t.Errorf("missing binary err = %v", err)
	}
}

func TestMessages(t *testing.T) {
	c, fake := fakeClient(t)
	if _, err := c.Open(context.Background(), workerRequest()); err != nil {
		t.Fatal(err)
	}
	fake.ClearCalls(t)
	ref := project.AgentRef{Project: "P1", Name: "api"}
	if _, err := c.Tell(context.Background(), ref, "hello there"); err != nil {
		t.Error(err)
	}
	out, err := c.Read(context.Background(), ref, 40)
	if err != nil || out != "recent output of p1-api\n" {
		t.Errorf("read = %q, %v", out, err)
	}
	if _, err := c.Wait(context.Background(), ref, 0); err != nil {
		t.Error(err)
	}
	if _, err := c.Wait(context.Background(), ref, 90*time.Second); err != nil {
		t.Error(err)
	}
	assertCalls(t, fake.Calls(t), [][]string{
		{"agent", "prompt", "p1-api", "hello there"},
		{"agent", "read", "p1-api", "--source", "recent", "--lines", "40"},
		{"agent", "wait", "p1-api"},
		{"agent", "wait", "p1-api", "--timeout", "90000"},
	})

	_, err = c.Tell(context.Background(), project.AgentRef{Project: "P1", Name: "ui"}, "hi")
	var cerr *CommandError
	if !errors.As(err, &cerr) || cerr.ExitCode() != 1 || cerr.ErrCode != "agent_not_found" || !strings.Contains(cerr.Output(), `"agent_not_found"`) {
		t.Errorf("tell to a closed agent = %v", err)
	}
}

func TestOpenAgents(t *testing.T) {
	c, fake := fakeClient(t)
	for _, label := range []string{"myapp", "P1/lead", "P1/api", "Bad/Label", "x/y/z"} {
		fake.AddWorkspace(t, label)
	}
	open, err := c.OpenAgents(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[project.AgentRef]bool{{Project: "P1", Name: "lead"}: true, {Project: "P1", Name: "api"}: true}
	if len(open) != len(want) || !open[project.AgentRef{Project: "P1", Name: "lead"}] || !open[project.AgentRef{Project: "P1", Name: "api"}] {
		t.Errorf("open = %v; want %v", open, want)
	}
}

func TestClaudeArgs(t *testing.T) {
	req := workerRequest()
	req.Effort = "high"
	got := claudeArgs(req, "s")
	want := []string{"--model", "claude-sonnet-5-5", "--effort", "high", "--session-id", "s",
		"--add-dir", "/a/P1/agent-api", "--add-dir", "/a/P1", "--", "/agent-start"}
	if !slices.Equal(got, want) {
		t.Errorf("args = %q", got)
	}
	req.Effort, req.Dir = "", req.ProjectDir
	got = claudeArgs(req, "s")
	want = []string{"--model", "claude-sonnet-5-5", "--session-id", "s", "--add-dir", "/a/P1", "--", "/agent-start"}
	if !slices.Equal(got, want) {
		t.Errorf("lead args = %q", got)
	}
}

// Claude's --add-dir takes several values, so a prompt not set off by "--" is read as a directory.
func TestClaudePromptFollowsEndOfOptions(t *testing.T) {
	worker := workerRequest()
	lead := workerRequest()
	lead.Dir, lead.Prompt = lead.ProjectDir, "/project-start P1"
	for _, req := range []project.OpenRequest{worker, lead} {
		args := claudeArgs(req, "s")
		n := len(args)
		if n < 2 || args[n-2] != "--" || args[n-1] != req.Prompt {
			t.Errorf("args = %q; want them to end with \"--\", %q", args, req.Prompt)
		}
	}
}

func TestOpenCodeSetupQuotes(t *testing.T) {
	got := openCodeSetup("x/it's")
	want := `export OPENCODE_CONFIG_CONTENT='{"model":"x/it'\''s"}'`
	if got != want {
		t.Errorf("setup = %s; want %s", got, want)
	}
}

func TestNewUUID(t *testing.T) {
	v4 := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	a, _ := newUUID()
	b, _ := newUUID()
	if !v4.MatchString(a) || a == b {
		t.Errorf("uuids %q, %q", a, b)
	}
}

func TestParseError(t *testing.T) {
	code, msg := parseError(`{"error":{"code":"agent_not_ready","message":"blocked"},"id":"cli:agent:start"}` + "\n")
	if code != "agent_not_ready" || msg != "blocked" {
		t.Errorf("parsed %q, %q", code, msg)
	}
	code, msg = parseError("usage: herdr worktree open …\n")
	if code != "" || msg != "usage: herdr worktree open …" {
		t.Errorf("parsed %q, %q", code, msg)
	}
}

func assertCalls(t *testing.T, got, want [][]string) {
	t.Helper()
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("herdr calls:\n%s\nwant:\n%s", render(got), render(want))
	}
}

func render(calls [][]string) string {
	var b strings.Builder
	for _, c := range calls {
		b.WriteString("  " + strings.Join(c, " ") + "\n")
	}
	return b.String()
}

// TestRealReplies parses replies captured from herdr 0.9.5, so the fake's shape can't drift from it.
func TestRealReplies(t *testing.T) {
	cases := []struct {
		file             string
		alreadyOpen      bool
		workspace, label string
		tab, pane        string
	}{
		{"worktree_open.json", false, "w2", "P/lead", "w2:t1", "w2:p1"},
		{"worktree_open_again.json", true, "w2", "P/lead", "w2:t1", "w2:p1"},
		{"workspace_create.json", false, "w1", "myapp", "w1:t1", "w1:p1"},
		{"tab_create.json", false, "", "", "w2:t2", "w2:p2"},
	}
	for _, c := range cases {
		data, err := os.ReadFile("testdata/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		var reply created
		if err := json.Unmarshal(data, &reply); err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		r := reply.Result
		if r.AlreadyOpen != c.alreadyOpen || r.Workspace.ID != c.workspace || r.Workspace.Label != c.label || r.Tab.ID != c.tab || r.RootPane.ID != c.pane {
			t.Errorf("%s parsed as %+v", c.file, r)
		}
	}

	c, _ := fakeClient(t)
	c.bin = writeScript(t, "cat testdata/workspace_list.json")
	open, err := c.OpenAgents(context.Background())
	if err != nil || !open[project.AgentRef{Project: "P", Name: "lead"}] || len(open) != 1 {
		t.Errorf("open agents from the real list = %v, %v", open, err)
	}

	stderr, err := os.ReadFile("testdata/agent_start_not_ready.stderr")
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := parseError(string(stderr)); code != codeNotReady {
		t.Errorf("real agent_not_ready parsed as %q", code)
	}
}

// writeScript writes an executable shell script and returns its path.
func writeScript(t *testing.T, body string) string {
	t.Helper()
	path := t.TempDir() + "/herdr"
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}
