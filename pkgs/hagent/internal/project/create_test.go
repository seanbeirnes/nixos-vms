package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAC01_CreateProjectFromCheckout(t *testing.T) {
	checkout := newCheckout(t, "myapp")
	s := newStore(t)
	sub := filepath.Join(checkout, "src")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	rec, err := s.CreateProject(context.Background(), ProjectOptions{ID: "PROJ-1", RepoPath: sub, Description: "add discounts"})
	if err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(s.Root(), "PROJ-1")
	for _, name := range []string{"intent.md", "plan.md", "notes.md", "next-steps.md", "agent.json"} {
		assertExists(t, filepath.Join(dir, name))
	}
	if got := readFile(t, filepath.Join(dir, "plan.md")); got != "# Plan: PROJ-1\n" {
		t.Errorf("plan.md = %q", got)
	}
	if target, err := os.Readlink(filepath.Join(dir, "repos", "myapp")); err != nil || target != checkout {
		t.Errorf("repos/myapp -> %q, %v; want %s", target, err, checkout)
	}
	worktree := filepath.Join(dir, "worktree")
	if branch := runGit(t, worktree, "branch", "--show-current"); branch != "feat/PROJ-1" {
		t.Errorf("worktree branch = %q", branch)
	}
	if head, want := runGit(t, worktree, "rev-parse", "HEAD"), runGit(t, checkout, "rev-parse", "origin/main"); head != want {
		t.Errorf("worktree HEAD %s, want origin/main %s", head, want)
	}
	if upstream, err := git(context.Background(), worktree, "rev-parse", "--abbrev-ref", "@{upstream}"); err == nil {
		t.Errorf("branch tracks %s; want no upstream", upstream)
	}
	want := AgentRecord{
		Project: "PROJ-1", Name: "lead", Role: "lead", Agent: "claude", Model: DefaultLeadModel,
		Effort: DefaultLeadEffort, Repo: checkout, Branch: "feat/PROJ-1", Worktree: worktree,
		Description: "add discounts", Status: "not started",
	}
	loaded, err := LoadRecord(filepath.Join(dir, "agent.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range []*AgentRecord{rec, loaded} {
		if !sameFields(got, &want) {
			t.Errorf("record = %+v\nwant     %+v", *got, want)
		}
	}
}

func TestAC02_CheckoutUnchanged(t *testing.T) {
	checkout := newCheckout(t, "myapp")
	s := newStore(t)
	branch := runGit(t, checkout, "branch", "--show-current")
	status := runGit(t, checkout, "status", "--porcelain", "--ignored")
	files := tree(t, checkout)

	mustProject(t, s, "PROJ-2", checkout)
	if _, err := s.AddWorker(context.Background(), WorkerOptions{ID: "PROJ-2", Name: "api"}); err != nil {
		t.Fatal(err)
	}

	if got := runGit(t, checkout, "branch", "--show-current"); got != branch {
		t.Errorf("branch changed: %s -> %s", branch, got)
	}
	if got := runGit(t, checkout, "status", "--porcelain", "--ignored"); got != status {
		t.Errorf("status changed:\n%s\n->\n%s", status, got)
	}
	if got := tree(t, checkout); !slices.Equal(got, files) {
		t.Errorf("files changed: %v -> %v", files, got)
	}
}

func TestAC03_ExistingProjectRefused(t *testing.T) {
	checkout := newCheckout(t, "myapp")
	s := newStore(t)
	dir := filepath.Join(s.Root(), "PROJ-3")
	writeFile(t, filepath.Join(dir, "plan.md"), "Sean's plan\n")
	before := tree(t, s.Root())

	_, err := s.CreateProject(context.Background(), ProjectOptions{ID: "PROJ-3", RepoPath: checkout})
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("err = %v; want 'already exists'", err)
	}
	if got := tree(t, s.Root()); !slices.Equal(got, before) {
		t.Errorf("agents root changed: %v -> %v", before, got)
	}
	if got := readFile(t, filepath.Join(dir, "plan.md")); got != "Sean's plan\n" {
		t.Errorf("plan.md changed to %q", got)
	}
	if BranchExists(context.Background(), checkout, "feat/PROJ-3") {
		t.Error("branch feat/PROJ-3 was created")
	}

	_, err = s.CreateProject(context.Background(), ProjectOptions{ID: "proj-3", RepoPath: checkout})
	if err == nil || !strings.Contains(err.Error(), "only by case") {
		t.Errorf("case collision err = %v", err)
	}

	runGit(t, checkout, "branch", "feat/PROJ-4")
	_, err = s.CreateProject(context.Background(), ProjectOptions{ID: "PROJ-4", RepoPath: checkout})
	if err == nil || !strings.Contains(err.Error(), "branch feat/PROJ-4 already exists") {
		t.Errorf("existing branch err = %v", err)
	}
	assertMissing(t, filepath.Join(s.Root(), "PROJ-4"))
}

func TestAC04_ProjectWithoutRepo(t *testing.T) {
	isolateGit(t)
	s := newStore(t)
	rec, err := s.CreateProject(context.Background(), ProjectOptions{ID: "video", NoRepo: true})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Repo != "" || rec.Branch != "" || rec.Worktree != "" {
		t.Errorf("record has repo fields: %+v", rec)
	}
	dir := filepath.Join(s.Root(), "video")
	assertMissing(t, filepath.Join(dir, "worktree"))
	assertMissing(t, filepath.Join(dir, "repos"))
	data := readFile(t, filepath.Join(dir, "agent.json"))
	for _, key := range []string{"repo", "branch", "worktree", "description", "session_id"} {
		if !strings.Contains(data, `"`+key+`": null`) {
			t.Errorf("agent.json lacks %q: null:\n%s", key, data)
		}
	}

	worker, err := s.AddWorker(context.Background(), WorkerOptions{ID: "video", Name: "cut"})
	if err != nil {
		t.Fatal(err)
	}
	if worker.Worktree != "" {
		t.Errorf("worker of a no-repo project got a worktree: %s", worker.Worktree)
	}
}

func TestAC05_AddWorker(t *testing.T) {
	checkout := newCheckout(t, "myapp")
	s := newStore(t)
	mustProject(t, s, "PROJ-5", checkout)

	rec, err := s.AddWorker(context.Background(), WorkerOptions{ID: "PROJ-5", Name: "api"})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.Root(), "PROJ-5", "agent-api")
	for _, name := range []string{"spec.md", "plan.md", "notes.md", "next-steps.md", "evidence", "agent.json"} {
		assertExists(t, filepath.Join(dir, name))
	}
	if got := readFile(t, filepath.Join(dir, "spec.md")); got != "# Spec: PROJ-5/api\n" {
		t.Errorf("spec.md = %q", got)
	}
	worktree := filepath.Join(dir, "worktree")
	if branch := runGit(t, worktree, "branch", "--show-current"); branch != "feat/PROJ-5-api" {
		t.Errorf("worktree branch = %q", branch)
	}
	if head, want := runGit(t, worktree, "rev-parse", "HEAD"), runGit(t, checkout, "rev-parse", "origin/main"); head != want {
		t.Errorf("worktree HEAD %s, want origin/main %s", head, want)
	}
	if rec.Role != RoleWorker || rec.Repo != checkout || rec.Branch != "feat/PROJ-5-api" || rec.Worktree != worktree || rec.Status != "not started" {
		t.Errorf("record = %+v", rec)
	}
}

func TestAC06_WorktreeThroughReposSymlink(t *testing.T) {
	checkout := newCheckout(t, "myapp")
	// The agents root itself sits behind a symlink, as ~/agents might.
	realRoot := filepath.Join(realPath(t, t.TempDir()), "agents")
	link := filepath.Join(realPath(t, t.TempDir()), "agents-link")
	if err := os.Mkdir(realRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realRoot, link); err != nil {
		t.Fatal(err)
	}
	s, err := NewStore(link)
	if err != nil {
		t.Fatal(err)
	}
	if s.Root() != realRoot {
		t.Fatalf("root = %s; want %s", s.Root(), realRoot)
	}
	mustProject(t, s, "PROJ-6", checkout)

	reposLink := filepath.Join(link, "PROJ-6", "repos", "myapp")
	t.Chdir(reposLink)
	rec, err := s.AddWorker(context.Background(), WorkerOptions{ID: "PROJ-6", Name: "api", Repo: "myapp"})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(realRoot, "PROJ-6", "agent-api", "worktree")
	if rec.Worktree != want {
		t.Errorf("record worktree = %s; want %s", rec.Worktree, want)
	}
	assertExists(t, filepath.Join(want, "README.md"))
	if list := runGit(t, checkout, "worktree", "list", "--porcelain"); !strings.Contains(list, "worktree "+want+"\n") {
		t.Errorf("git worktree list lacks %s:\n%s", want, list)
	}
	assertMissing(t, filepath.Join(checkout, "agent-api"))
	assertMissing(t, filepath.Join(realPath(t, reposLink), "PROJ-6"))
}

func TestAC07_AddWorkerWithoutRelay(t *testing.T) {
	checkout := newCheckout(t, "myapp")
	s := newStore(t)
	mustProject(t, s, "PROJ-7", checkout)
	gitPath := onlyGitOnPath(t)
	t.Setenv("HERDR_ENV", "")
	t.Setenv("HERDR_SESSION", "")

	if _, err := s.AddWorker(context.Background(), WorkerOptions{ID: "PROJ-7", Name: "api"}); err != nil {
		t.Fatalf("AddWorker with only %s on PATH: %v", gitPath, err)
	}
	assertExists(t, filepath.Join(s.Root(), "PROJ-7", "agent-api", "worktree", "README.md"))
}

func TestAC08_ExistingWorkerRefused(t *testing.T) {
	checkout := newCheckout(t, "myapp")
	s := newStore(t)
	mustProject(t, s, "PROJ-8", checkout)
	if _, err := s.AddWorker(context.Background(), WorkerOptions{ID: "PROJ-8", Name: "api"}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(s.Root(), "PROJ-8", "agent-api", "notes.md"), "my notes\n")
	before := tree(t, s.Root())
	branches := runGit(t, checkout, "branch", "--list")

	_, err := s.AddWorker(context.Background(), WorkerOptions{ID: "PROJ-8", Name: "api", Model: "claude-opus-5-5"})
	if err == nil || !strings.Contains(err.Error(), "agent api already exists in project PROJ-8") {
		t.Fatalf("err = %v", err)
	}
	if got := tree(t, s.Root()); !slices.Equal(got, before) {
		t.Errorf("agents root changed: %v -> %v", before, got)
	}
	if got := readFile(t, filepath.Join(s.Root(), "PROJ-8", "agent-api", "notes.md")); got != "my notes\n" {
		t.Errorf("notes.md changed to %q", got)
	}
	rec, err := s.Load("PROJ-8", "api")
	if err != nil || rec.Model != DefaultWorkerModel {
		t.Errorf("record changed: %+v, %v", rec, err)
	}
	if got := runGit(t, checkout, "branch", "--list"); got != branches {
		t.Errorf("branches changed: %s -> %s", branches, got)
	}

	runGit(t, checkout, "branch", "feat/PROJ-8-ui")
	_, err = s.AddWorker(context.Background(), WorkerOptions{ID: "PROJ-8", Name: "ui"})
	if err == nil || !strings.Contains(err.Error(), "branch feat/PROJ-8-ui already exists") {
		t.Errorf("existing branch err = %v", err)
	}
	assertMissing(t, filepath.Join(s.Root(), "PROJ-8", "agent-ui"))
}

func TestAC09_WorkerFromSecondaryRepo(t *testing.T) {
	primary := newCheckout(t, "myapp")
	secondary := newCheckout(t, "other")
	s := newStore(t)
	mustProject(t, s, "PROJ-9", primary)

	byPath, err := s.AddWorker(context.Background(), WorkerOptions{ID: "PROJ-9", Name: "sdk", Repo: secondary})
	if err != nil {
		t.Fatal(err)
	}
	if byPath.Repo != secondary {
		t.Errorf("repo = %s; want %s", byPath.Repo, secondary)
	}
	if target, err := os.Readlink(filepath.Join(s.Root(), "PROJ-9", "repos", "other")); err != nil || target != secondary {
		t.Errorf("repos/other -> %q, %v", target, err)
	}
	if got := runGit(t, byPath.Worktree, "remote", "get-url", "origin"); !strings.HasSuffix(got, "other.git") {
		t.Errorf("worktree's origin = %s; want the secondary repo", got)
	}
	if !BranchExists(context.Background(), secondary, "feat/PROJ-9-sdk") || BranchExists(context.Background(), primary, "feat/PROJ-9-sdk") {
		t.Error("branch should be in the secondary repo only")
	}

	byName, err := s.AddWorker(context.Background(), WorkerOptions{ID: "PROJ-9", Name: "docs", Repo: "other"})
	if err != nil {
		t.Fatal(err)
	}
	if byName.Repo != secondary {
		t.Errorf("by name: repo = %s; want %s", byName.Repo, secondary)
	}

	_, err = s.AddWorker(context.Background(), WorkerOptions{ID: "PROJ-9", Name: "nope", Repo: "missing"})
	if err == nil || !strings.Contains(err.Error(), `no repo "missing"`) {
		t.Errorf("missing repo err = %v", err)
	}
}

func TestAC10_ModelStored(t *testing.T) {
	isolateGit(t)
	s := newStore(t)
	lead, err := s.CreateProject(context.Background(), ProjectOptions{ID: "m", NoRepo: true, Model: "claude-sonnet-5-5", Effort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if lead.Model != "claude-sonnet-5-5" || lead.Effort != "high" {
		t.Errorf("lead model/effort = %s/%s", lead.Model, lead.Effort)
	}
	cases := []struct {
		opts             WorkerOptions
		agent, model, ef string
		err              string
	}{
		{opts: WorkerOptions{Name: "a"}, agent: "claude", model: DefaultWorkerModel},
		{opts: WorkerOptions{Name: "b", Model: "claude-opus-5-5", Effort: "low"}, agent: "claude", model: "claude-opus-5-5", ef: "low"},
		{opts: WorkerOptions{Name: "c", Agent: "opencode", Model: "anthropic/claude-sonnet-5-5"}, agent: "opencode", model: "anthropic/claude-sonnet-5-5"},
		{opts: WorkerOptions{Name: "d", Agent: "opencode"}, err: "OpenCode needs --model provider/model"},
		{opts: WorkerOptions{Name: "e", Agent: "opencode", Model: "a/b", Effort: "low"}, err: "--effort is only for Claude Code"},
		{opts: WorkerOptions{Name: "f", Agent: "codex"}, err: `unknown agent "codex"`},
	}
	for _, c := range cases {
		c.opts.ID = "m"
		rec, err := s.AddWorker(context.Background(), c.opts)
		if c.err != "" {
			if err == nil || !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%s: err = %v; want %q", c.opts.Name, err, c.err)
			}
			assertMissing(t, s.AgentDir("m", c.opts.Name))
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", c.opts.Name, err)
		}
		loaded, err := s.Load("m", c.opts.Name)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range []*AgentRecord{rec, loaded} {
			if r.Agent != c.agent || r.Model != c.model || r.Effort != c.ef {
				t.Errorf("%s: agent/model/effort = %s/%s/%s", c.opts.Name, r.Agent, r.Model, r.Effort)
			}
		}
	}
}

func assertMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err == nil {
		t.Errorf("%s should not exist", path)
	}
}

// onlyGitOnPath points PATH at a directory holding nothing but git, so nothing else can be run.
func onlyGitOnPath(t *testing.T) string {
	t.Helper()
	gitPath, err := lookGit()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.Symlink(gitPath, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return gitPath
}

func TestBranchNameRefusedBeforeCreating(t *testing.T) {
	checkout := newCheckout(t, "myapp")
	s := newStore(t)
	before := tree(t, s.Root())
	for _, id := range []string{"a..b", "x.lock", "trail."} {
		if _, err := s.CreateProject(context.Background(), ProjectOptions{ID: id, RepoPath: checkout}); !errors.Is(err, ErrInvalid) {
			t.Errorf("CreateProject(%q) = %v; want ErrInvalid", id, err)
		}
	}
	if got := tree(t, s.Root()); !slices.Equal(got, before) {
		t.Errorf("agents root changed: %v -> %v", before, got)
	}
	if got := runGit(t, checkout, "branch", "--list", "feat/*"); got != "" {
		t.Errorf("branches were created: %s", got)
	}
	// git is still asked, for anything the ID and name rules don't cover.
	if err := ValidBranch(context.Background(), checkout, "feat/a..b"); !errors.Is(err, ErrInvalid) {
		t.Errorf("ValidBranch(feat/a..b) = %v; want ErrInvalid", err)
	}
	if err := ValidBranch(context.Background(), checkout, "feat/x.lock-api"); err != nil {
		t.Errorf("ValidBranch(feat/x.lock-api) = %v", err)
	}
}

// failCheckouts makes git worktree add fail after it has made the worktree and branch, as a failing
// post-checkout hook does; the returned func lets checkouts succeed again.
func failCheckouts(t *testing.T, checkout string) func() {
	t.Helper()
	hook := filepath.Join(checkout, ".git", "hooks", "post-checkout")
	writeFile(t, hook, "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Remove(hook); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFailedCreateRemovesWhatItMade(t *testing.T) {
	ctx := context.Background()
	primary := newCheckout(t, "myapp")
	secondary := newCheckout(t, "other")
	s := newStore(t)
	assertClean := func(repo, branch string) {
		t.Helper()
		if BranchExists(ctx, repo, branch) {
			t.Errorf("branch %s was left in %s", branch, repo)
		}
		if got := runGit(t, repo, "worktree", "list", "--porcelain"); strings.Count(got, "worktree ") != 1 {
			t.Errorf("a worktree was left registered in %s:\n%s", repo, got)
		}
	}

	t.Run("project", func(t *testing.T) {
		allow := failCheckouts(t, primary)
		before := tree(t, s.Root())
		if _, err := s.CreateProject(ctx, ProjectOptions{ID: "PF", RepoPath: primary}); err == nil {
			t.Fatal("CreateProject succeeded with a failing checkout")
		}
		if got := tree(t, s.Root()); !slices.Equal(got, before) {
			t.Errorf("agents root changed: %v -> %v", before, got)
		}
		assertClean(primary, "feat/PF")
		allow()
		mustProject(t, s, "PF", primary)
	})

	t.Run("worker on another repo", func(t *testing.T) {
		before := tree(t, s.Root())
		allow := failCheckouts(t, secondary)
		if _, err := s.AddWorker(ctx, WorkerOptions{ID: "PF", Name: "sdk", Repo: secondary}); err == nil {
			t.Fatal("AddWorker succeeded with a failing checkout")
		}
		if got := tree(t, s.Root()); !slices.Equal(got, before) {
			t.Errorf("agents root changed: %v -> %v", before, got)
		}
		assertExists(t, filepath.Join(s.ProjectDir("PF"), "repos", "myapp"))
		assertClean(secondary, "feat/PF-sdk")
		allow()
		if _, err := s.AddWorker(ctx, WorkerOptions{ID: "PF", Name: "sdk", Repo: secondary}); err != nil {
			t.Fatalf("retry: %v", err)
		}
	})
}
