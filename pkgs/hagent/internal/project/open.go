package project

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrWorktreeRemoved marks an agent whose worktree is on record but gone, as after Sean removes it in
// herdr; there's nothing to open it in.
var ErrWorktreeRemoved = errors.New("its worktree was removed")

// Relay is the app agents run in and Sean watches them through: herdr now, T3 later.
// It speaks in hagent's terms (an agent, a model, a prompt), never in the app's own.
type Relay interface {
	// Open starts an agent in the app, or reports that it's already open.
	Open(ctx context.Context, req OpenRequest) (Opened, error)
	// Tell sends a message to an open agent and returns the app's output.
	Tell(ctx context.Context, agent AgentRef, message string) (string, error)
	// Read returns an open agent's recent output, up to lines lines.
	Read(ctx context.Context, agent AgentRef, lines int) (string, error)
	// Wait blocks until an open agent finishes its turn; a zero timeout uses the app's default.
	Wait(ctx context.Context, agent AgentRef, timeout time.Duration) (string, error)
	// OpenAgents returns the agents currently open in the app.
	OpenAgents(ctx context.Context) (map[AgentRef]bool, error)
}

// OpenRequest is everything a relay needs to start an agent.
type OpenRequest struct {
	Agent      AgentRef
	Kind       string // KindClaude or KindOpenCode
	Model      string
	Effort     string // empty for none
	Prompt     string // the starting prompt
	Dir        string // the agent's directory
	ProjectDir string // the project root (the lead's directory)
	Repo       string // the main checkout, empty when the agent has no worktree
	Worktree   string // empty when the agent has none
}

// Opened is the result of opening an agent. A Warning means the agent started but needs Sean, for
// example at a folder trust prompt; it isn't an error.
type Opened struct {
	AlreadyOpen bool
	Handle      string // what the relay identifies the conversation by (Claude's session ID in herdr)
	Warning     string
}

// StartingPrompt returns what an agent is told when it opens: start its job, or pick up from its files.
// An agent with a session on record has been opened before, so it picks up even if its status was never
// moved off "not started".
func StartingPrompt(rec *AgentRecord) string {
	switch {
	case rec.Status != Statuses[0] || rec.SessionID != "":
		return "Read your files (plan.md, notes.md, next-steps.md, and spec.md or intent.md), then continue where you left off."
	case rec.Role == RoleLead:
		return strings.TrimSpace("/project-start " + rec.Project + " " + rec.Description)
	default:
		return "/agent-start"
	}
}

// Open opens an agent in the relay with its starting prompt, and saves the handle the relay returns.
// An agent whose worktree was removed is refused.
func (s *Store) Open(ctx context.Context, rec *AgentRecord, relay Relay) (Opened, error) {
	if rec.WorktreeMissing() {
		return Opened{}, fmt.Errorf("%s: %w (%s)", rec.Ref(), ErrWorktreeRemoved, rec.Worktree)
	}
	opened, err := relay.Open(ctx, OpenRequest{
		Agent:      rec.Ref(),
		Kind:       rec.Agent,
		Model:      rec.Model,
		Effort:     rec.Effort,
		Prompt:     StartingPrompt(rec),
		Dir:        rec.Dir(),
		ProjectDir: s.ProjectDir(rec.Project),
		Repo:       rec.Repo,
		Worktree:   rec.Worktree,
	})
	if err != nil {
		return Opened{}, err
	}
	if opened.Handle != "" {
		rec.SessionID = opened.Handle
		if err := rec.Save(); err != nil {
			return opened, err
		}
	}
	return opened, nil
}
