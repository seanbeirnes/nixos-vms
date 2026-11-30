package herdr

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/project"
)

// launch is how an agent is started in its pane: an optional shell command run first, the arguments
// herdr passes to the agent, and the handle to record.
type launch struct {
	setup  string
	args   []string
	handle string
}

// launch builds the start of a Claude Code or OpenCode agent from a request.
func (c *Client) launch(req project.OpenRequest) (launch, error) {
	switch req.Kind {
	case project.KindClaude:
		session, err := c.newSessionID()
		if err != nil {
			return launch{}, err
		}
		return launch{args: claudeArgs(req, session), handle: session}, nil
	case project.KindOpenCode:
		return launch{setup: openCodeSetup(req.Model), args: []string{"--prompt", req.Prompt}}, nil
	default:
		return launch{}, fmt.Errorf("unknown agent %q for %s", req.Kind, req.Agent)
	}
}

// claudeArgs returns Claude Code's arguments: model, effort, a session ID hagent chose, access to the
// agent's directory and the project root, and the starting prompt.
func claudeArgs(req project.OpenRequest, session string) []string {
	args := []string{"--model", req.Model}
	if req.Effort != "" {
		args = append(args, "--effort", req.Effort)
	}
	args = append(args, "--session-id", session, "--add-dir", req.Dir)
	if req.ProjectDir != req.Dir {
		args = append(args, "--add-dir", req.ProjectDir)
	}
	// --add-dir takes several values, so without "--" Claude reads the prompt as another directory.
	return append(args, "--", req.Prompt)
}

// openCodeSetup returns the shell command that sets OpenCode's model in the pane before it starts,
// since OpenCode's TUI has no model flag but reads inline config from OPENCODE_CONFIG_CONTENT.
func openCodeSetup(model string) string {
	config, _ := json.Marshal(map[string]string{"model": model})
	return "export OPENCODE_CONFIG_CONTENT=" + shellQuote(string(config))
}

// shellQuote quotes s as one POSIX shell word.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// newUUID returns a random version 4 UUID, the form Claude Code's --session-id takes.
func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("making a session ID: %w", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
