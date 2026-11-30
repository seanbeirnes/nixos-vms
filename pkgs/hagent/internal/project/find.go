package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ErrNoAgent marks a lookup for an agent that has no record.
var ErrNoAgent = errors.New("no such agent")

// ErrNotAgentDir marks a directory that isn't inside any agent's directory.
var ErrNotAgentDir = errors.New("not inside an agent's directory or worktree")

// AgentRef names an agent within the agents root: its project ID and its name ("lead" for the lead).
type AgentRef struct {
	Project string
	Name    string
}

// String renders the ref as "<id>/<name>", the form Sean and agents type.
func (a AgentRef) String() string { return a.Project + "/" + a.Name }

// MaxRelayName is the longest agent name herdr accepts.
const MaxRelayName = 32

// RelayName returns the name a relay addresses the agent by, in the form herdr requires
// ([a-z][a-z0-9_-]{0,31}): "<id>-<name>" lowercased, other characters turned into '-', and an 'a' in
// front when it would start with a digit. It's never cut short; creating an agent refuses one that's
// too long or already taken, so every agent's name is its own.
func (a AgentRef) RelayName() string {
	var b strings.Builder
	for _, r := range strings.ToLower(a.Project + "-" + a.Name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	name := b.String()
	if name[0] < 'a' || name[0] > 'z' {
		name = "a" + name
	}
	return name
}

// ParseRef parses "<id>/<name>", checking both parts.
func ParseRef(s string) (AgentRef, error) {
	id, name, ok := strings.Cut(s, "/")
	if !ok {
		return AgentRef{}, fmt.Errorf("%w: name the agent as <id>/<name>, not %q", ErrInvalid, s)
	}
	if err := ValidateID(id); err != nil {
		return AgentRef{}, err
	}
	if name != LeadName {
		if err := ValidateName(name); err != nil {
			return AgentRef{}, err
		}
	}
	return AgentRef{Project: id, Name: name}, nil
}

// Load reads the record of a project's lead or named worker.
func (s *Store) Load(id, name string) (*AgentRecord, error) {
	path := s.RecordPath(id, name)
	rec, err := LoadRecord(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: no agent %q in project %q (%s)", ErrNoAgent, name, id, path)
	}
	return rec, err
}

// FindByDir returns the record of the agent whose directory holds dir, walking up to the agents root.
// An agent.json that isn't hagent's (a repo may have its own) is skipped.
func (s *Store) FindByDir(dir string) (*AgentRecord, error) {
	for here := filepath.Clean(dir); within(here, s.root); here = filepath.Dir(here) {
		rec, err := LoadRecord(filepath.Join(here, RecordFile))
		if err == nil {
			return rec, nil
		}
		if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, errNotRecord) {
			return nil, err
		}
	}
	return nil, ErrNotAgentDir
}

// CallerProject returns the project ID that dir is inside, if any.
func (s *Store) CallerProject(dir string) (string, bool) {
	dir = filepath.Clean(dir)
	if !within(dir, s.root) {
		return "", false
	}
	rel := strings.TrimPrefix(dir, s.root+string(filepath.Separator))
	id, _, _ := strings.Cut(rel, string(filepath.Separator))
	return id, true
}

// ResolveTarget returns the record behind "<id>/<name>", refusing an agent in another project than
// the one callerDir is in, since agents only message their own project's agents.
func (s *Store) ResolveTarget(callerDir, target string) (*AgentRecord, error) {
	ref, err := ParseRef(target)
	if err != nil {
		return nil, err
	}
	if caller, ok := s.CallerProject(callerDir); ok && caller != ref.Project {
		return nil, fmt.Errorf("%s belongs to another project; agents only message their own project's agents", target)
	}
	return s.Load(ref.Project, ref.Name)
}

// Agents returns a project's records: the lead first, then the workers by name.
func (s *Store) Agents(id string) ([]*AgentRecord, error) {
	lead, err := s.Load(id, LeadName)
	if err != nil {
		return nil, err
	}
	workers, err := filepath.Glob(filepath.Join(s.ProjectDir(id), "agent-*", RecordFile))
	if err != nil {
		return nil, err
	}
	sort.Strings(workers)
	recs := []*AgentRecord{lead}
	for _, path := range workers {
		rec, err := LoadRecord(path)
		if errors.Is(err, errNotRecord) {
			continue
		}
		if err != nil {
			return nil, err
		}
		recs = append(recs, rec)
	}
	return recs, nil
}

// Unfinished returns every agent, across all projects, whose repo is the one holding repoPath and whose
// status isn't done, ordered by project with each lead first. A project with a record that can't be read
// is left out and listed in unreadable, so one broken file doesn't stop the others being found.
func (s *Store) Unfinished(ctx context.Context, repoPath string) (recs []*AgentRecord, unreadable []error, err error) {
	repo, err := MainCheckout(ctx, repoPath)
	if err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return nil, nil, fmt.Errorf("reading agents root: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		agents, err := s.Agents(e.Name())
		if errors.Is(err, ErrNoAgent) || errors.Is(err, errNotRecord) {
			continue
		}
		if err != nil {
			unreadable = append(unreadable, fmt.Errorf("project %s: %w", e.Name(), err))
			continue
		}
		for _, rec := range agents {
			if rec.Repo == repo && rec.Status != StatusDone {
				recs = append(recs, rec)
			}
		}
	}
	return recs, unreadable, nil
}
