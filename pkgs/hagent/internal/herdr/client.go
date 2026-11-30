// Package herdr drives the herdr terminal workspace manager through its CLI. Client implements
// project.Relay, so the rest of hagent never sees herdr's workspaces, tabs or panes.
package herdr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/project"
)

// DefaultBinary is the herdr executable looked up on PATH when no other is given.
const DefaultBinary = "herdr"

// herdr's error codes that hagent acts on.
const (
	codeNotReady      = "agent_not_ready" // the agent started but stopped at a prompt (a folder trust prompt)
	codeAgentNotFound = "agent_not_found"
)

// Client implements project.Relay over the herdr CLI. herdr picks the session from the environment
// (HERDR_SESSION or the pane's socket), so the client never names one.
type Client struct {
	bin          string
	newSessionID func() (string, error)
}

var _ project.Relay = (*Client)(nil)

// New returns a Client that runs bin, or DefaultBinary when bin is empty.
func New(bin string) *Client {
	if bin == "" {
		bin = DefaultBinary
	}
	return &Client{bin: bin, newSessionID: newUUID}
}

// CommandError is a herdr command that exited non-zero. It keeps herdr's exit code and output so a
// caller can pass them on unchanged.
type CommandError struct {
	Args     []string
	Code     int    // herdr's exit code
	ErrCode  string // herdr's error code from its JSON reply, if any
	Message  string // herdr's error message, or its raw stderr
	Stdout   string
	Stderr   string
	startErr error
}

func (e *CommandError) Error() string {
	if e.startErr != nil {
		return fmt.Sprintf("running herdr: %v", e.startErr)
	}
	sub := strings.Join(firstWords(e.Args, 2), " ")
	if e.ErrCode != "" {
		return fmt.Sprintf("herdr %s: %s (%s)", sub, e.Message, e.ErrCode)
	}
	return fmt.Sprintf("herdr %s: %s", sub, e.Message)
}

func (e *CommandError) Unwrap() error { return e.startErr }

// ExitCode returns herdr's exit code, or 1 when herdr couldn't be run at all.
func (e *CommandError) ExitCode() int {
	if e.Code == 0 {
		return 1
	}
	return e.Code
}

// Output returns what herdr printed, stdout then stderr.
func (e *CommandError) Output() string { return e.Stdout + e.Stderr }

// run runs one herdr command and returns its stdout.
func (c *Client) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, c.bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), nil
	}
	cerr := &CommandError{Args: args, Stdout: stdout.String(), Stderr: stderr.String()}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		cerr.startErr = err
		return "", cerr
	}
	cerr.Code = exitErr.ExitCode()
	cerr.ErrCode, cerr.Message = parseError(cerr.Stderr + cerr.Stdout)
	return "", cerr
}

// errorReply is herdr's JSON error reply.
type errorReply struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// parseError pulls herdr's error code and message out of its output, falling back to the raw text.
func parseError(output string) (string, string) {
	for _, line := range strings.Split(output, "\n") {
		var reply errorReply
		if json.Unmarshal([]byte(line), &reply) == nil && reply.Error.Code != "" {
			return reply.Error.Code, reply.Error.Message
		}
	}
	msg := strings.TrimSpace(output)
	if msg == "" {
		msg = "failed with no output"
	}
	return "", msg
}

// created is the part of herdr's workspace, worktree and tab replies that hagent uses.
type created struct {
	Result struct {
		AlreadyOpen bool `json:"already_open"`
		Workspace   struct {
			ID    string `json:"workspace_id"`
			Label string `json:"label"`
		} `json:"workspace"`
		Tab struct {
			ID string `json:"tab_id"`
		} `json:"tab"`
		RootPane struct {
			ID string `json:"pane_id"`
		} `json:"root_pane"`
	} `json:"result"`
}

// runCreated runs a command that creates a workspace or tab and parses its reply.
func (c *Client) runCreated(ctx context.Context, args ...string) (created, error) {
	var reply created
	out, err := c.run(ctx, args...)
	if err != nil {
		return reply, err
	}
	if err := json.Unmarshal([]byte(out), &reply); err != nil {
		return reply, fmt.Errorf("herdr %s: unexpected reply: %w", strings.Join(firstWords(args, 2), " "), err)
	}
	if !reply.Result.AlreadyOpen && (reply.Result.Tab.ID == "" || reply.Result.RootPane.ID == "") {
		return reply, fmt.Errorf("herdr %s: reply has no tab or pane", strings.Join(firstWords(args, 2), " "))
	}
	return reply, nil
}

// Open opens an agent as a workspace labelled "<id>/<name>": a worktree workspace in its repo's
// group when it has a worktree, a plain one otherwise. Its tabs are agent, neovim, shell and (with a
// worktree) lazygit, and the agent tab runs the agent with its model and starting prompt.
func (c *Client) Open(ctx context.Context, req project.OpenRequest) (project.Opened, error) {
	label := req.Agent.String()
	workDir := req.Dir
	var ws created
	var err error
	if req.Worktree != "" {
		workDir = req.Worktree
		ws, err = c.runCreated(ctx, "worktree", "open", "--cwd", req.Repo, "--path", req.Worktree, "--label", label, "--no-focus")
		if err != nil {
			return project.Opened{}, err
		}
		if ws.Result.AlreadyOpen {
			return c.alreadyOpen(ctx, req.Agent, ws.Result.Workspace.ID)
		}
	} else {
		open, err := c.workspaces(ctx)
		if err != nil {
			return project.Opened{}, err
		}
		if workspace, ok := open[req.Agent]; ok {
			return c.alreadyOpen(ctx, req.Agent, workspace)
		}
		ws, err = c.runCreated(ctx, "workspace", "create", "--cwd", req.Dir, "--label", label, "--no-focus")
		if err != nil {
			return project.Opened{}, err
		}
	}
	// The workspace exists from here on, so a failure leaves it without its agent, and Sean must close it
	// before the agent can be opened again.
	opened, err := c.setUp(ctx, req, ws, workDir)
	if err != nil {
		return project.Opened{}, fmt.Errorf("%w; %s", err, closeFirst(req.Agent, ws.Result.Workspace.ID, "was left open without its agent"))
	}
	return opened, nil
}

// alreadyOpen reports an agent whose workspace is open, unless its agent isn't running there, as after
// an open that failed partway.
func (c *Client) alreadyOpen(ctx context.Context, agent project.AgentRef, workspace string) (project.Opened, error) {
	_, err := c.run(ctx, "agent", "get", agent.RelayName())
	var cerr *CommandError
	if errors.As(err, &cerr) && cerr.ErrCode == codeAgentNotFound {
		return project.Opened{}, errors.New(closeFirst(agent, workspace, "is open but its agent isn't running"))
	}
	if err != nil {
		return project.Opened{}, err
	}
	return project.Opened{AlreadyOpen: true}, nil
}

// closeFirst tells Sean that an agent's workspace is in a state hagent won't build on, and how to retry.
func closeFirst(agent project.AgentRef, workspace, state string) string {
	return fmt.Sprintf("the workspace %s (%s) %s: close it with 'herdr workspace close %s', then open %s again",
		agent, workspace, state, workspace, agent)
}

// setUp names a new workspace's first tab for the agent, adds the other tabs, and starts the agent.
func (c *Client) setUp(ctx context.Context, req project.OpenRequest, ws created, workDir string) (project.Opened, error) {
	workspace, agentPane := ws.Result.Workspace.ID, ws.Result.RootPane.ID
	if _, err := c.run(ctx, "tab", "rename", ws.Result.Tab.ID, "agent"); err != nil {
		return project.Opened{}, err
	}
	tabs := []struct{ label, command string }{{"neovim", "nvim ."}, {"shell", ""}}
	if req.Worktree != "" {
		tabs = append(tabs, struct{ label, command string }{"lazygit", "lazygit"})
	}
	for _, tab := range tabs {
		if err := c.newTab(ctx, workspace, workDir, tab.label, tab.command); err != nil {
			return project.Opened{}, err
		}
	}
	return c.startAgent(ctx, req, agentPane)
}

// newTab adds a tab to a workspace and, when given a command, runs it there.
func (c *Client) newTab(ctx context.Context, workspace, cwd, label, command string) error {
	tab, err := c.runCreated(ctx, "tab", "create", "--workspace", workspace, "--cwd", cwd, "--label", label, "--no-focus")
	if err != nil || command == "" {
		return err
	}
	_, err = c.run(ctx, "pane", "run", tab.Result.RootPane.ID, command)
	return err
}

// startAgent launches the agent in its pane. A start that stops at a prompt is a warning, not an error.
func (c *Client) startAgent(ctx context.Context, req project.OpenRequest, pane string) (project.Opened, error) {
	l, err := c.launch(req)
	if err != nil {
		return project.Opened{}, err
	}
	if l.setup != "" {
		if _, err := c.run(ctx, "pane", "run", pane, l.setup); err != nil {
			return project.Opened{}, err
		}
	}
	args := append([]string{"agent", "start", req.Agent.RelayName(), "--kind", req.Kind, "--pane", pane, "--"}, l.args...)
	opened := project.Opened{Handle: l.handle}
	if _, err := c.run(ctx, args...); err != nil {
		var cerr *CommandError
		if !errors.As(err, &cerr) || cerr.ErrCode != codeNotReady {
			return project.Opened{}, fmt.Errorf("couldn't start %s for %s: %w", req.Kind, req.Agent, err)
		}
		opened.Warning = fmt.Sprintf("%s is waiting for input in its agent tab (for example a folder trust prompt)", req.Agent)
	}
	return opened, nil
}

// Tell sends a message to an agent as its next prompt.
func (c *Client) Tell(ctx context.Context, agent project.AgentRef, message string) (string, error) {
	return c.run(ctx, "agent", "prompt", agent.RelayName(), message)
}

// Read returns an agent's recent output.
func (c *Client) Read(ctx context.Context, agent project.AgentRef, lines int) (string, error) {
	return c.run(ctx, "agent", "read", agent.RelayName(), "--source", "recent", "--lines", strconv.Itoa(lines))
}

// Wait waits for an agent's turn to end, up to timeout (herdr's default when zero).
func (c *Client) Wait(ctx context.Context, agent project.AgentRef, timeout time.Duration) (string, error) {
	args := []string{"agent", "wait", agent.RelayName()}
	if timeout > 0 {
		args = append(args, "--timeout", strconv.FormatInt(timeout.Milliseconds(), 10))
	}
	return c.run(ctx, args...)
}

// OpenAgents returns the agents whose "<id>/<name>" workspaces are open in the session.
func (c *Client) OpenAgents(ctx context.Context) (map[project.AgentRef]bool, error) {
	workspaces, err := c.workspaces(ctx)
	if err != nil {
		return nil, err
	}
	open := map[project.AgentRef]bool{}
	for ref := range workspaces {
		open[ref] = true
	}
	return open, nil
}

// workspaces returns the ID of each "<id>/<name>" workspace open in the session, by agent.
func (c *Client) workspaces(ctx context.Context) (map[project.AgentRef]string, error) {
	out, err := c.run(ctx, "workspace", "list")
	if err != nil {
		return nil, err
	}
	var reply struct {
		Result struct {
			Workspaces []struct {
				ID    string `json:"workspace_id"`
				Label string `json:"label"`
			} `json:"workspaces"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &reply); err != nil {
		return nil, fmt.Errorf("herdr workspace list: unexpected reply: %w", err)
	}
	open := map[project.AgentRef]string{}
	for _, w := range reply.Result.Workspaces {
		if ref, err := project.ParseRef(w.Label); err == nil {
			open[ref] = w.ID
		}
	}
	return open, nil
}

func firstWords(args []string, n int) []string {
	if len(args) < n {
		return args
	}
	return args[:n]
}
