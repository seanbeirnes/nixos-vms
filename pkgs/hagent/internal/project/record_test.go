package project

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecordRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.json")
	rec := &AgentRecord{
		Project: "P", Name: "api", Role: "worker", Agent: "claude", Model: "claude-sonnet-5-5",
		Description: "a <b> & c", Status: "not started", path: path,
	}
	if err := rec.Save(); err != nil {
		t.Fatal(err)
	}
	want := `{
  "project": "P",
  "name": "api",
  "role": "worker",
  "agent": "claude",
  "model": "claude-sonnet-5-5",
  "effort": null,
  "repo": null,
  "branch": null,
  "worktree": null,
  "description": "a <b> & c",
  "status": "not started",
  "session_id": null
}
`
	if got := readFile(t, path); got != want {
		t.Errorf("agent.json =\n%s\nwant\n%s", got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v; want 0644", info.Mode().Perm())
	}
	loaded, err := LoadRecord(path)
	if err != nil {
		t.Fatal(err)
	}
	if !sameFields(loaded, rec) {
		t.Errorf("loaded %+v\nwant   %+v", *loaded, *rec)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("temp files left behind: %v", entries)
	}
}

func TestRecordKeepsUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.json")
	writeFile(t, path, `{"zeta": [1, {"b": 2}], "project": "P", "role": "lead", "name": "lead",
	  "alpha": "x", "thread_id": null, "status": "blocked", "model": "m", "agent": "claude"}`)
	rec, err := LoadRecord(path)
	if err != nil {
		t.Fatal(err)
	}
	rec.Status = "in progress"
	if err := rec.Save(); err != nil {
		t.Fatal(err)
	}
	want := `{
  "project": "P",
  "name": "lead",
  "role": "lead",
  "agent": "claude",
  "model": "m",
  "effort": null,
  "repo": null,
  "branch": null,
  "worktree": null,
  "description": null,
  "status": "in progress",
  "session_id": null,
  "alpha": "x",
  "thread_id": null,
  "zeta": [
    1,
    {
      "b": 2
    }
  ]
}
`
	if got := readFile(t, path); got != want {
		t.Errorf("agent.json =\n%s\nwant\n%s", got, want)
	}
}

func TestLoadRecordRefusesForeignFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.json")
	writeFile(t, path, `{"name": "some tool's config"}`)
	if _, err := LoadRecord(path); !errors.Is(err, errNotRecord) {
		t.Errorf("err = %v; want errNotRecord", err)
	}
	for _, foreign := range []string{
		`{"project": 3, "role": "lead"}`,
		`{"project": "", "role": "lead"}`,
		`{"project": "P", "role": null}`,
		`{"name": {"first": "x"}, "model": 5, "status": ["odd"]}`,
		`["an", "array"]`,
	} {
		writeFile(t, path, foreign)
		if _, err := LoadRecord(path); !errors.Is(err, errNotRecord) {
			t.Errorf("LoadRecord(%s) = %v; want errNotRecord", foreign, err)
		}
	}
	// Once it's hagent's, a field of the wrong type is an error, not a reason to skip it.
	writeFile(t, path, `{"project": "P", "role": "lead", "model": 5}`)
	if _, err := LoadRecord(path); err == nil || errors.Is(err, errNotRecord) || !strings.Contains(err.Error(), `"model" must be a string`) {
		t.Errorf("err = %v", err)
	}
	writeFile(t, path, `not json`)
	if _, err := LoadRecord(path); err == nil {
		t.Error("want an error for invalid JSON")
	}
}

func TestAC12_StatusValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.json")
	rec := &AgentRecord{Project: "P", Name: "api", Role: "worker", Agent: "claude", Model: "m", Status: "not started", path: path}
	if err := rec.Save(); err != nil {
		t.Fatal(err)
	}
	for _, status := range Statuses {
		if err := rec.SetStatus(status); err != nil {
			t.Errorf("SetStatus(%q): %v", status, err)
		}
		loaded, err := LoadRecord(path)
		if err != nil {
			t.Fatal(err)
		}
		if loaded.Status != status {
			t.Errorf("saved status = %q; want %q", loaded.Status, status)
		}
	}
	for _, bad := range []string{"", "Done", "finished", "in-progress", "done "} {
		err := rec.SetStatus(bad)
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("SetStatus(%q) = %v; want ErrInvalid", bad, err)
		}
	}
	if loaded, _ := LoadRecord(path); loaded.Status != "done" {
		t.Errorf("a refused status changed the record to %q", loaded.Status)
	}
}
