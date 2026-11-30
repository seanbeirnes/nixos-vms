package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Model defaults (plan-go's Models rule). Whatever is used is written into the record.
const (
	DefaultLeadModel   = "claude-opus-5-5"
	DefaultLeadEffort  = "medium"
	DefaultWorkerModel = "claude-sonnet-5-5"
)

// ProjectOptions describes a new project. RepoPath is any path inside the primary repo; it's ignored
// when NoRepo is set. Empty Model and Effort take the lead's defaults.
type ProjectOptions struct {
	ID          string
	RepoPath    string
	NoRepo      bool
	Model       string
	Effort      string
	Description string
}

// WorkerOptions describes a new worker. Repo is a name under the project's repos/ or a path to a
// checkout; empty means the lead's repo. Empty Agent means Claude Code.
type WorkerOptions struct {
	ID     string
	Name   string
	Agent  string
	Model  string
	Effort string
	Repo   string
}

// CreateProject creates a project: its root files, repos/ link, the lead's worktree on feat/<id>, and
// the lead's record. Every check runs before anything is created, so a refusal changes nothing, and a
// failure after that removes what this run created.
func (s *Store) CreateProject(ctx context.Context, opts ProjectOptions) (_ *AgentRecord, err error) {
	if err := ValidateID(opts.ID); err != nil {
		return nil, err
	}
	model, effort := opts.Model, opts.Effort
	if model == "" {
		model = DefaultLeadModel
	}
	if effort == "" {
		effort = DefaultLeadEffort
	}
	dir := s.ProjectDir(opts.ID)
	if err := s.checkNewProject(opts.ID); err != nil {
		return nil, err
	}
	if err := s.checkRelayName(AgentRef{Project: opts.ID, Name: LeadName}); err != nil {
		return nil, err
	}
	var repo, branch, base string
	if !opts.NoRepo {
		if repo, err = MainCheckout(ctx, opts.RepoPath); err != nil {
			return nil, err
		}
		branch = "feat/" + opts.ID
		if base, err = s.checkBranch(ctx, repo, branch); err != nil {
			return nil, err
		}
	}

	if err := os.Mkdir(dir, 0o755); err != nil {
		return nil, fmt.Errorf("creating project: %w", err)
	}
	var made madePaths
	made.add(dir)
	defer made.removeIf(&err)
	if err := writeDocs(dir, opts.ID, "intent.md", "plan.md", "notes.md", "next-steps.md"); err != nil {
		return nil, err
	}
	rec := &AgentRecord{
		Project: opts.ID, Name: LeadName, Role: RoleLead, Agent: KindClaude,
		Model: model, Effort: effort, Description: opts.Description, Status: Statuses[0],
		path: filepath.Join(dir, RecordFile),
	}
	if repo != "" {
		if err := linkRepo(dir, repo, &made); err != nil {
			return nil, err
		}
		rec.Repo, rec.Branch, rec.Worktree = repo, branch, filepath.Join(dir, "worktree")
		if err := AddWorktree(ctx, repo, rec.Worktree, branch, base); err != nil {
			return nil, err
		}
	}
	if err := rec.Save(); err != nil {
		return nil, err
	}
	return rec, nil
}

// AddWorker adds a worker to a project: its directory, files, evidence/, record, and its worktree on
// feat/<id>-<name>. It needs no relay. Every check runs before anything is created, and a failure after
// that removes what this run created.
func (s *Store) AddWorker(ctx context.Context, opts WorkerOptions) (_ *AgentRecord, err error) {
	if err := ValidateID(opts.ID); err != nil {
		return nil, err
	}
	if err := ValidateName(opts.Name); err != nil {
		return nil, err
	}
	agent, model, err := workerModel(opts)
	if err != nil {
		return nil, err
	}
	lead, err := s.Load(opts.ID, LeadName)
	if err != nil {
		return nil, err
	}
	dir := s.AgentDir(opts.ID, opts.Name)
	if _, err := os.Lstat(dir); err == nil {
		return nil, fmt.Errorf("agent %s already exists in project %s (%s)", opts.Name, opts.ID, dir)
	}
	if err := s.checkRelayName(AgentRef{Project: opts.ID, Name: opts.Name}); err != nil {
		return nil, err
	}
	repo := lead.Repo
	linkNeeded := false
	if opts.Repo != "" {
		if repo, linkNeeded, err = s.workerRepo(ctx, opts.ID, opts.Repo); err != nil {
			return nil, err
		}
	}
	var branch, base string
	if repo != "" {
		branch = "feat/" + opts.ID + "-" + opts.Name
		if base, err = s.checkBranch(ctx, repo, branch); err != nil {
			return nil, err
		}
	}

	if err := os.MkdirAll(filepath.Join(dir, "evidence"), 0o755); err != nil {
		return nil, fmt.Errorf("creating agent: %w", err)
	}
	var made madePaths
	made.add(dir)
	defer made.removeIf(&err)
	if err := writeDocs(dir, opts.ID+"/"+opts.Name, "spec.md", "plan.md", "notes.md", "next-steps.md"); err != nil {
		return nil, err
	}
	if linkNeeded {
		if err := linkRepo(s.ProjectDir(opts.ID), repo, &made); err != nil {
			return nil, err
		}
	}
	rec := &AgentRecord{
		Project: opts.ID, Name: opts.Name, Role: RoleWorker, Agent: agent,
		Model: model, Effort: opts.Effort, Status: Statuses[0],
		path: filepath.Join(dir, RecordFile),
	}
	if repo != "" {
		rec.Repo, rec.Branch, rec.Worktree = repo, branch, filepath.Join(dir, "worktree")
		if err := AddWorktree(ctx, repo, rec.Worktree, branch, base); err != nil {
			return nil, err
		}
	}
	if err := rec.Save(); err != nil {
		return nil, err
	}
	return rec, nil
}

// workerModel applies the worker defaults and OpenCode's rules, returning the agent kind and model.
func workerModel(opts WorkerOptions) (string, string, error) {
	switch opts.Agent {
	case "", KindClaude:
		if opts.Model == "" {
			return KindClaude, DefaultWorkerModel, nil
		}
		return KindClaude, opts.Model, nil
	case KindOpenCode:
		if !strings.Contains(opts.Model, "/") {
			return "", "", fmt.Errorf("%w: OpenCode needs --model provider/model", ErrInvalid)
		}
		if opts.Effort != "" {
			return "", "", fmt.Errorf("%w: --effort is only for Claude Code", ErrInvalid)
		}
		return KindOpenCode, opts.Model, nil
	default:
		return "", "", fmt.Errorf("%w: unknown agent %q (claude or opencode)", ErrInvalid, opts.Agent)
	}
}

// checkNewProject refuses an ID whose directory exists, or that matches an existing project's apart
// from case (herdr names are lowercase, so they'd collide).
func (s *Store) checkNewProject(id string) error {
	if _, err := os.Lstat(s.ProjectDir(id)); err == nil {
		return fmt.Errorf("project %s already exists at %s", id, s.ProjectDir(id))
	}
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return fmt.Errorf("reading agents root: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() && strings.EqualFold(e.Name(), id) {
			return fmt.Errorf("project %s differs from existing project %s only by case", id, e.Name())
		}
	}
	return nil
}

// checkRelayName refuses an agent whose relay name is too long, or is already another agent's, since
// herdr finds agents by that name alone.
func (s *Store) checkRelayName(ref AgentRef) error {
	name := ref.RelayName()
	if len(name) > MaxRelayName {
		return fmt.Errorf("%w: %s would be %q in herdr, which is %d characters; herdr allows at most %d, so shorten the project ID or agent name",
			ErrInvalid, ref, name, len(name), MaxRelayName)
	}
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return fmt.Errorf("reading agents root: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		agents, err := s.Agents(e.Name())
		if err != nil {
			continue // not a project, or one hagent can't read; neither has a herdr name to take
		}
		for _, rec := range agents {
			if rec.Ref().RelayName() == name {
				return fmt.Errorf("%s would share the herdr name %q with %s; pick another project ID or agent name", ref, name, rec.Ref())
			}
		}
	}
	return nil
}

// checkBranch refuses a branch git can't use or that already exists, then fetches and returns the ref
// to branch from.
func (s *Store) checkBranch(ctx context.Context, repo, branch string) (string, error) {
	if err := ValidBranch(ctx, repo, branch); err != nil {
		return "", err
	}
	if BranchExists(ctx, repo, branch) {
		return "", fmt.Errorf("branch %s already exists in %s", branch, repo)
	}
	return BaseRef(ctx, repo)
}

// workerRepo resolves a worker's --repo: a name under the project's repos/, or a path to a checkout
// that still needs linking there.
func (s *Store) workerRepo(ctx context.Context, id, arg string) (string, bool, error) {
	linked := filepath.Join(s.ProjectDir(id), "repos", arg)
	if !strings.ContainsRune(arg, filepath.Separator) {
		if _, err := os.Stat(linked); err == nil {
			repo, err := MainCheckout(ctx, linked)
			return repo, false, err
		}
	}
	info, err := os.Stat(arg)
	if err != nil || !info.IsDir() {
		return "", false, fmt.Errorf("no repo %q in %s, and no directory by that name", arg, filepath.Dir(linked))
	}
	repo, err := MainCheckout(ctx, arg)
	if err != nil {
		return "", false, err
	}
	link := filepath.Join(s.ProjectDir(id), "repos", filepath.Base(repo))
	if target, err := os.Readlink(link); err == nil {
		if target != repo {
			return "", false, fmt.Errorf("%s already links to %s, not %s", link, target, repo)
		}
		return repo, false, nil
	}
	return repo, true, nil
}

// linkRepo links a checkout into a project's repos/ under its own directory name, adding what it creates
// to made.
func linkRepo(projectDir, repo string, made *madePaths) error {
	repos := filepath.Join(projectDir, "repos")
	if err := os.Mkdir(repos, 0o755); err == nil {
		made.add(repos)
	} else if !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("creating repos/: %w", err)
	}
	link := filepath.Join(repos, filepath.Base(repo))
	if err := os.Symlink(repo, link); err == nil {
		made.add(link)
	} else if !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("linking %s: %w", repo, err)
	}
	return nil
}

// madePaths are the paths one create made, so a failure can remove exactly those and a retry starts
// clean. A symlink among them is removed, never what it points to.
type madePaths []string

func (m *madePaths) add(path string) { *m = append(*m, path) }

// removeIf removes the paths, newest first, when *err is set.
func (m *madePaths) removeIf(err *error) {
	if *err == nil {
		return
	}
	for i := len(*m) - 1; i >= 0; i-- {
		_ = os.RemoveAll((*m)[i])
	}
}

// writeDocs creates each doc with only a title line; AGENTS.md and the skills say what goes in it.
func writeDocs(dir, title string, names ...string) error {
	for _, name := range names {
		heading := strings.TrimSuffix(name, ".md")
		heading = strings.ToUpper(heading[:1]) + strings.ReplaceAll(heading[1:], "-", " ")
		content := fmt.Sprintf("# %s: %s\n", heading, title)
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("creating %s: %w", name, err)
		}
		_, werr := f.WriteString(content)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return fmt.Errorf("writing %s: %w", name, werr)
		}
	}
	return nil
}
