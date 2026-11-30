package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
)

// Statuses are the task statuses an agent can have, in board order.
var Statuses = []string{"not started", "in progress", "blocked", "done"}

// StatusDone is the status that the done gate guards.
const StatusDone = "done"

// errNotRecord marks an agent.json that isn't hagent's: not an object, or without a project and role
// that are non-empty strings.
var errNotRecord = errors.New("not an agent record")

// AgentRecord is one agent's agent.json: what it runs, where it works, and its task status.
// Empty optional fields are written as null, and fields hagent doesn't know survive a load and save.
type AgentRecord struct {
	Project     string
	Name        string
	Role        string
	Agent       string
	Model       string
	Effort      string
	Repo        string
	Branch      string
	Worktree    string
	Description string
	Status      string
	SessionID   string

	path  string
	extra map[string]json.RawMessage
}

// recordField ties a JSON key to its struct field and whether it's written as null when empty.
type recordField struct {
	key      string
	optional bool
	value    func(r *AgentRecord) *string
}

// recordFields lists the known fields in the order they're written.
var recordFields = []recordField{
	{"project", false, func(r *AgentRecord) *string { return &r.Project }},
	{"name", false, func(r *AgentRecord) *string { return &r.Name }},
	{"role", false, func(r *AgentRecord) *string { return &r.Role }},
	{"agent", false, func(r *AgentRecord) *string { return &r.Agent }},
	{"model", false, func(r *AgentRecord) *string { return &r.Model }},
	{"effort", true, func(r *AgentRecord) *string { return &r.Effort }},
	{"repo", true, func(r *AgentRecord) *string { return &r.Repo }},
	{"branch", true, func(r *AgentRecord) *string { return &r.Branch }},
	{"worktree", true, func(r *AgentRecord) *string { return &r.Worktree }},
	{"description", true, func(r *AgentRecord) *string { return &r.Description }},
	{"status", false, func(r *AgentRecord) *string { return &r.Status }},
	{"session_id", true, func(r *AgentRecord) *string { return &r.SessionID }},
}

// Path returns the file the record was loaded from or will be saved to.
func (r *AgentRecord) Path() string { return r.path }

// Dir returns the agent's directory.
func (r *AgentRecord) Dir() string { return filepath.Dir(r.path) }

// Ref returns the agent's project-qualified name.
func (r *AgentRecord) Ref() AgentRef { return AgentRef{Project: r.Project, Name: r.Name} }

// WorkDir returns where the agent works: its worktree, or its directory when it has none.
func (r *AgentRecord) WorkDir() string {
	if r.Worktree != "" {
		return r.Worktree
	}
	return r.Dir()
}

// WorktreeMissing reports whether the agent has a worktree on record whose directory is gone, as after
// Sean removes it in herdr.
func (r *AgentRecord) WorktreeMissing() bool {
	if r.Worktree == "" {
		return false
	}
	_, err := os.Stat(r.Worktree)
	return errors.Is(err, os.ErrNotExist)
}

// LoadRecord reads an agent.json, keeping any fields hagent doesn't know.
func LoadRecord(path string) (*AgentRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		var notObject *json.UnmarshalTypeError
		if errors.As(err, &notObject) {
			return nil, fmt.Errorf("%s: %w", path, errNotRecord)
		}
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	// Whether this is hagent's file at all is decided first, so another tool's agent.json is skipped
	// however its other fields look.
	for _, key := range []string{"project", "role"} {
		var s string
		if json.Unmarshal(raw[key], &s) != nil || s == "" {
			return nil, fmt.Errorf("%s: %w", path, errNotRecord)
		}
	}
	r := &AgentRecord{path: path, extra: map[string]json.RawMessage{}}
	for _, f := range recordFields {
		value, ok := raw[f.key]
		if !ok {
			continue
		}
		delete(raw, f.key)
		var s *string
		if err := json.Unmarshal(value, &s); err != nil {
			return nil, fmt.Errorf("reading %s: %q must be a string or null", path, f.key)
		}
		if s != nil {
			*f.value(r) = *s
		}
	}
	for key, value := range raw {
		r.extra[key] = value
	}
	return r, nil
}

// Save writes the record atomically: to a temp file in the same directory, then renamed into place.
func (r *AgentRecord) Save() error {
	data, err := r.marshal()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(r.path), ".agent.json-*")
	if err != nil {
		return fmt.Errorf("saving %s: %w", r.path, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("saving %s: %w", r.path, err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return fmt.Errorf("saving %s: %w", r.path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("saving %s: %w", r.path, err)
	}
	if err := os.Rename(tmp.Name(), r.path); err != nil {
		return fmt.Errorf("saving %s: %w", r.path, err)
	}
	return nil
}

// marshal renders the known fields in their fixed order, then unknown fields sorted by key.
func (r *AgentRecord) marshal() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("{\n")
	first := true
	writeMember := func(key string, value []byte) {
		if !first {
			buf.WriteString(",\n")
		}
		first = false
		buf.WriteString("  ")
		buf.Write(encodeJSON(key))
		buf.WriteString(": ")
		buf.Write(value)
	}
	for _, f := range recordFields {
		value := *f.value(r)
		if value == "" && f.optional {
			writeMember(f.key, []byte("null"))
			continue
		}
		writeMember(f.key, encodeJSON(value))
	}
	keys := make([]string, 0, len(r.extra))
	for key := range r.extra {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		var indented bytes.Buffer
		if err := json.Indent(&indented, r.extra[key], "  ", "  "); err != nil {
			return nil, fmt.Errorf("saving %s: field %q: %w", r.path, key, err)
		}
		writeMember(key, indented.Bytes())
	}
	buf.WriteString("\n}\n")
	return buf.Bytes(), nil
}

// encodeJSON encodes a string as JSON without HTML escaping.
func encodeJSON(s string) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // encoding a string can't fail
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}

// ValidateStatus checks that a status is one of Statuses.
func ValidateStatus(status string) error {
	if !slices.Contains(Statuses, status) {
		return fmt.Errorf("%w: status must be one of: not started, in progress, blocked, done", ErrInvalid)
	}
	return nil
}

// SetStatus sets and saves an agent's status; done is refused until the done gate passes.
func (r *AgentRecord) SetStatus(status string) error {
	if err := ValidateStatus(status); err != nil {
		return err
	}
	if status == StatusDone {
		if err := DoneGate(r.Dir()); err != nil {
			return err
		}
	}
	r.Status = status
	return r.Save()
}
