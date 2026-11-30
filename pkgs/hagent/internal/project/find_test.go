package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAC11_AgentsFromDisk(t *testing.T) {
	checkout := newCheckout(t, "myapp")
	s := newStore(t)
	mustProject(t, s, "P11", checkout)
	for _, name := range []string{"ui", "api"} {
		if _, err := s.AddWorker(context.Background(), WorkerOptions{ID: "P11", Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	api, _ := s.Load("P11", "api")
	if err := api.SetStatus("in progress"); err != nil {
		t.Fatal(err)
	}
	// An agent- directory without a record, and one with someone else's agent.json, are skipped.
	if err := os.Mkdir(filepath.Join(s.Root(), "P11", "agent-stray"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(s.Root(), "P11", "agent-foreign", "agent.json"), `{"tool": "x"}`)
	onlyGitOnPath(t)

	recs, err := s.Agents("P11")
	if err != nil {
		t.Fatal(err)
	}
	var got [][4]string
	for _, r := range recs {
		got = append(got, [4]string{r.Name, r.Model, r.Branch, r.Status})
	}
	want := [][4]string{
		{"lead", DefaultLeadModel, "feat/P11", "not started"},
		{"api", DefaultWorkerModel, "feat/P11-api", "in progress"},
		{"ui", DefaultWorkerModel, "feat/P11-ui", "not started"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("agents = %v\nwant     %v", got, want)
	}
	if _, err := s.Agents("nope"); !errors.Is(err, ErrNoAgent) {
		t.Errorf("unknown project err = %v", err)
	}
}

func TestFindByDir(t *testing.T) {
	checkout := newCheckout(t, "myapp")
	s := newStore(t)
	mustProject(t, s, "PF", checkout)
	worker, err := s.AddWorker(context.Background(), WorkerOptions{ID: "PF", Name: "api"})
	if err != nil {
		t.Fatal(err)
	}
	// The repo has its own agent.json, which isn't hagent's.
	writeFile(t, filepath.Join(worker.Worktree, "agent.json"), `{"name": "the app's own", "model": {"id": 7}, "status": 3}`)
	deep := filepath.Join(worker.Worktree, "src", "pkg")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}

	cases := map[string]string{
		deep:                                    "api",
		worker.Worktree:                         "api",
		worker.Dir():                            "api",
		filepath.Join(worker.Dir(), "evidence"): "api",
		s.ProjectDir("PF"):                      "lead",
		filepath.Join(s.ProjectDir("PF"), "worktree"): "lead",
		filepath.Join(s.ProjectDir("PF"), "repos"):    "lead",
	}
	for dir, want := range cases {
		rec, err := s.FindByDir(dir)
		if err != nil {
			t.Errorf("FindByDir(%s): %v", dir, err)
			continue
		}
		if rec.Name != want || rec.Project != "PF" {
			t.Errorf("FindByDir(%s) = %s/%s; want PF/%s", dir, rec.Project, rec.Name, want)
		}
	}
	for _, dir := range []string{s.Root(), filepath.Dir(s.Root()), checkout} {
		if _, err := s.FindByDir(dir); !errors.Is(err, ErrNotAgentDir) {
			t.Errorf("FindByDir(%s) = %v; want ErrNotAgentDir", dir, err)
		}
	}
}

func TestResolveTarget(t *testing.T) {
	isolateGit(t)
	s := newStore(t)
	for _, id := range []string{"A", "B"} {
		if _, err := s.CreateProject(context.Background(), ProjectOptions{ID: id, NoRepo: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AddWorker(context.Background(), WorkerOptions{ID: id, Name: "api"}); err != nil {
			t.Fatal(err)
		}
	}
	inA := s.AgentDir("A", "api")
	if rec, err := s.ResolveTarget(inA, "A/lead"); err != nil || rec.Name != "lead" {
		t.Errorf("A/lead from A: %v, %v", rec, err)
	}
	if _, err := s.ResolveTarget(inA, "B/api"); err == nil {
		t.Error("B/api from A should be refused")
	}
	if rec, err := s.ResolveTarget(t.TempDir(), "B/api"); err != nil || rec.Project != "B" {
		t.Errorf("B/api from outside the root: %v, %v", rec, err)
	}
	for _, bad := range []string{"A", "A/Bad", "/api", "A/"} {
		if _, err := s.ResolveTarget(inA, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("ResolveTarget(%q) = %v; want ErrInvalid", bad, err)
		}
	}
	if _, err := s.ResolveTarget(inA, "A/nope"); !errors.Is(err, ErrNoAgent) {
		t.Errorf("A/nope err = %v; want ErrNoAgent", err)
	}
}

func TestUnfinished(t *testing.T) {
	checkout := newCheckout(t, "myapp")
	other := newCheckout(t, "other")
	s := newStore(t)
	mustProject(t, s, "U1", checkout)
	mustProject(t, s, "U2", checkout)
	mustProject(t, s, "U3", other)
	for _, name := range []string{"api", "ui"} {
		if _, err := s.AddWorker(context.Background(), WorkerOptions{ID: "U1", Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	ui, _ := s.Load("U1", "ui")
	if err := ui.SetStatus("done"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(s.Root(), "not-a-project"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Any path in the repo works, including an agent's linked worktree.
	recs, err := s.Unfinished(context.Background(), filepath.Join(s.ProjectDir("U2"), "worktree"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range recs {
		got = append(got, r.Ref().String())
	}
	if want := []string{"U1/lead", "U1/api", "U2/lead"}; !slices.Equal(got, want) {
		t.Errorf("unfinished = %v; want %v", got, want)
	}
	if _, err := s.Unfinished(context.Background(), t.TempDir()); !errors.Is(err, ErrNotRepo) {
		t.Errorf("outside a repo err = %v; want ErrNotRepo", err)
	}
}

func TestIDAndNameRules(t *testing.T) {
	for _, id := range []string{"PROJ-123", "a", "9x", "my.proj_1"} {
		if err := ValidateID(id); err != nil {
			t.Errorf("ValidateID(%q) = %v", id, err)
		}
	}
	for _, id := range []string{"", "-x", ".x", "a/b", "a b", "../x", "ü", "a..b", "x.lock", "trail."} {
		if err := ValidateID(id); !errors.Is(err, ErrInvalid) {
			t.Errorf("ValidateID(%q) = %v; want ErrInvalid", id, err)
		}
	}
	for _, name := range []string{"api", "a1", "web-ui"} {
		if err := ValidateName(name); err != nil {
			t.Errorf("ValidateName(%q) = %v", name, err)
		}
	}
	for _, name := range []string{"", "lead", "Api", "1a", "-a", "a_b", "a.b", "a/b"} {
		if err := ValidateName(name); !errors.Is(err, ErrInvalid) {
			t.Errorf("ValidateName(%q) = %v; want ErrInvalid", name, err)
		}
	}
	isolateGit(t)
	s := newStore(t)
	if _, err := s.CreateProject(context.Background(), ProjectOptions{ID: "../escape", NoRepo: true}); !errors.Is(err, ErrInvalid) {
		t.Errorf("CreateProject(../escape) = %v", err)
	}
	if _, err := s.AddWorker(context.Background(), WorkerOptions{ID: "x", Name: "lead"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("AddWorker(lead) = %v", err)
	}
	if _, err := s.AddWorker(context.Background(), WorkerOptions{ID: "x", Name: "api"}); !errors.Is(err, ErrNoAgent) {
		t.Errorf("AddWorker to a missing project = %v; want ErrNoAgent", err)
	}
}
