// Package project creates and finds coding-agent projects under the agents root: each project's
// directory, its agents' directories, their worktrees, and the agent.json record of each agent.
package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// LeadName is the name of every project's own agent, whose directory is the project root.
const LeadName = "lead"

// Agent roles stored in a record.
const (
	RoleLead   = "lead"
	RoleWorker = "worker"
)

// Agent kinds a record can name.
const (
	KindClaude   = "claude"
	KindOpenCode = "opencode"
)

// RecordFile is the name of an agent's record inside its directory.
const RecordFile = "agent.json"

// ErrInvalid marks an argument hagent rejects on its face (a bad ID, name, status or option value).
var ErrInvalid = errors.New("invalid argument")

var (
	idPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
)

// Store is the agents root, under which every project and agent lives.
type Store struct {
	root string
}

// NewStore creates the agents root if needed and returns a Store on its symlink-free path.
func NewStore(root string) (*Store, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("creating agents root: %w", err)
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolving agents root: %w", err)
	}
	abs, err := filepath.Abs(real)
	if err != nil {
		return nil, fmt.Errorf("resolving agents root: %w", err)
	}
	return &Store{root: abs}, nil
}

// Root returns the agents root's real path.
func (s *Store) Root() string { return s.root }

// ProjectDir returns the directory of a project, which is also its lead's directory.
func (s *Store) ProjectDir(id string) string { return filepath.Join(s.root, id) }

// AgentDir returns the directory of a project's lead or named worker.
func (s *Store) AgentDir(id, name string) string {
	if name == LeadName {
		return s.ProjectDir(id)
	}
	return filepath.Join(s.ProjectDir(id), "agent-"+name)
}

// RecordPath returns where the agent.json of a project's lead or named worker lives.
func (s *Store) RecordPath(id, name string) string {
	return filepath.Join(s.AgentDir(id, name), RecordFile)
}

// ValidateID checks that a project ID is safe to use in paths and branch names. Of git's branch name
// rules, the ones the allowed characters can still break are checked here; checkBranch asks git itself.
func ValidateID(id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("%w: project ID %q may only use letters, digits, '.', '_' and '-', starting with a letter or digit", ErrInvalid, id)
	}
	if strings.Contains(id, "..") || strings.HasSuffix(id, ".") || strings.HasSuffix(id, ".lock") {
		return fmt.Errorf("%w: project ID %q can't be used in a git branch name: no '..', and no '.' or '.lock' at the end", ErrInvalid, id)
	}
	return nil
}

// ValidateName checks that a worker name is lowercase, path-safe, and not the lead's.
func ValidateName(name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("%w: agent name %q may only use lowercase letters, digits and '-', starting with a letter", ErrInvalid, name)
	}
	if name == LeadName {
		return fmt.Errorf("%w: %q is the project's own agent; pick another name", ErrInvalid, name)
	}
	return nil
}

// within reports whether path is strictly inside dir; both must be clean absolute paths.
func within(path, dir string) bool {
	return strings.HasPrefix(path, dir+string(filepath.Separator))
}
