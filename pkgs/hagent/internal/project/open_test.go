package project

import (
	"context"
	"errors"
	"testing"
	"time"
)

// fakeRelay records the requests it gets and answers with a fixed result.
type fakeRelay struct {
	requests []OpenRequest
	result   Opened
	err      error
}

func (f *fakeRelay) Open(_ context.Context, req OpenRequest) (Opened, error) {
	f.requests = append(f.requests, req)
	return f.result, f.err
}

func (f *fakeRelay) Tell(context.Context, AgentRef, string) (string, error) { return "", nil }

func (f *fakeRelay) Read(context.Context, AgentRef, int) (string, error) { return "", nil }

func (f *fakeRelay) Wait(context.Context, AgentRef, time.Duration) (string, error) { return "", nil }

func (f *fakeRelay) OpenAgents(context.Context) (map[AgentRef]bool, error) { return nil, nil }

func TestOpenSendsRequestAndSavesHandle(t *testing.T) {
	checkout := newCheckout(t, "myapp")
	s := newStore(t)
	lead, err := s.CreateProject(context.Background(), ProjectOptions{ID: "PO", RepoPath: checkout, Description: "add discounts"})
	if err != nil {
		t.Fatal(err)
	}
	worker, err := s.AddWorker(context.Background(), WorkerOptions{ID: "PO", Name: "api", Effort: "low"})
	if err != nil {
		t.Fatal(err)
	}

	relay := &fakeRelay{result: Opened{Handle: "sess-1", Warning: "trust prompt"}}
	opened, err := s.Open(context.Background(), lead, relay)
	if err != nil {
		t.Fatal(err)
	}
	if opened.Warning != "trust prompt" {
		t.Errorf("warning = %q", opened.Warning)
	}
	want := OpenRequest{
		Agent: AgentRef{"PO", "lead"}, Kind: "claude", Model: DefaultLeadModel, Effort: DefaultLeadEffort,
		Prompt: "/project-start PO add discounts", Dir: s.ProjectDir("PO"), ProjectDir: s.ProjectDir("PO"),
		Repo: checkout, Worktree: lead.Worktree,
	}
	if relay.requests[0] != want {
		t.Errorf("request = %+v\nwant      %+v", relay.requests[0], want)
	}
	if saved, _ := s.Load("PO", "lead"); saved.SessionID != "sess-1" {
		t.Errorf("saved session_id = %q; want sess-1 (saved despite the warning)", saved.SessionID)
	}

	relay.result = Opened{}
	if _, err := s.Open(context.Background(), worker, relay); err != nil {
		t.Fatal(err)
	}
	got := relay.requests[1]
	if got.Prompt != "/agent-start" || got.Dir != worker.Dir() || got.ProjectDir != s.ProjectDir("PO") || got.Effort != "low" {
		t.Errorf("worker request = %+v", got)
	}
	if saved, _ := s.Load("PO", "api"); saved.SessionID != "" {
		t.Errorf("no handle should leave session_id null, got %q", saved.SessionID)
	}

	relay.err = errors.New("boom")
	if _, err := s.Open(context.Background(), worker, relay); err == nil {
		t.Error("want the relay's error")
	}

	runGit(t, checkout, "worktree", "remove", worker.Worktree)
	relay.err = nil
	_, err = s.Open(context.Background(), worker, relay)
	if !errors.Is(err, ErrWorktreeRemoved) || err.Error() != "PO/api: its worktree was removed ("+worker.Worktree+")" {
		t.Errorf("open with its worktree removed = %v", err)
	}
	if len(relay.requests) != 3 {
		t.Errorf("the relay was asked to open it: %+v", relay.requests[3:])
	}
}

func TestStartingPrompt(t *testing.T) {
	cases := []struct {
		rec  AgentRecord
		want string
	}{
		{AgentRecord{Project: "P", Role: RoleLead, Status: "not started", Description: "do it"}, "/project-start P do it"},
		{AgentRecord{Project: "P", Role: RoleLead, Status: "not started"}, "/project-start P"},
		{AgentRecord{Project: "P", Role: RoleWorker, Status: "not started"}, "/agent-start"},
	}
	for _, c := range cases {
		if got := StartingPrompt(&c.rec); got != c.want {
			t.Errorf("StartingPrompt(%+v) = %q; want %q", c.rec, got, c.want)
		}
	}
	resumes := []AgentRecord{
		{Status: "in progress"},
		{Status: "blocked"},
		{Status: "not started", SessionID: "a-session"}, // opened before, status never moved
	}
	for _, rec := range resumes {
		for _, role := range []string{RoleLead, RoleWorker} {
			rec.Project, rec.Role, rec.Description = "P", role, "do it"
			got := StartingPrompt(&rec)
			if got != "Read your files (plan.md, notes.md, next-steps.md, and spec.md or intent.md), then continue where you left off." {
				t.Errorf("%s %q with session %q: %q", role, rec.Status, rec.SessionID, got)
			}
		}
	}
}
