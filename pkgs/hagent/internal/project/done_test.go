package project

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func TestAC13_DoneGate(t *testing.T) {
	const spec = "## Acceptance criteria\n\n- **AC-1:** one\n- **AC-2:** two\n- **AC-10:** ten, which builds on AC-2\n"
	cases := []struct {
		name    string
		notes   string // "" means no notes.md
		missing []string
	}{
		{name: "no notes.md", missing: []string{"AC-1", "AC-2", "AC-10"}},
		{name: "title only", notes: "# Notes\n", missing: []string{"AC-1", "AC-2", "AC-10"}},
		{
			name:  "every dash variant",
			notes: "- AC-1: pass — go test output\n* AC-2: pass - evidence/shot.png\nAC-10: pass: ran it\n",
		},
		{name: "en dash and colon", notes: "  - AC-1: pass – x\n- AC-2:pass:y\n- AC-10: pass — z\n"},
		{
			name:    "pass without evidence",
			notes:   "- AC-1: pass\n- AC-2: pass — \n- AC-10: pass —\n",
			missing: []string{"AC-1", "AC-2", "AC-10"},
		},
		{
			name:    "not a pass",
			notes:   "- AC-1: fail — broken\n- AC-2: passing — x\n- see AC-10: pass — x\n",
			missing: []string{"AC-1", "AC-2", "AC-10"},
		},
		{
			name:    "AC-1 is not AC-10",
			notes:   "- AC-10: pass — x\n- AC-2: pass — y\n",
			missing: []string{"AC-1"},
		},
		{
			name:    "evidence on the next line doesn't count",
			notes:   "- AC-1: pass —\n  output.txt\n- AC-2: pass — y\n- AC-10: pass — z\n",
			missing: []string{"AC-1"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "spec.md"), spec)
			if c.notes != "" {
				writeFile(t, filepath.Join(dir, "notes.md"), c.notes)
			}
			err := DoneGate(dir)
			if c.missing == nil {
				if err != nil {
					t.Errorf("DoneGate = %v; want pass", err)
				}
				return
			}
			var notDone *NotDoneError
			if !errors.As(err, &notDone) {
				t.Fatalf("DoneGate = %v; want NotDoneError", err)
			}
			if !slices.Equal(notDone.Missing, c.missing) {
				t.Errorf("missing = %v; want %v", notDone.Missing, c.missing)
			}
		})
	}

	t.Run("no spec.md", func(t *testing.T) {
		if err := DoneGate(t.TempDir()); err != nil {
			t.Errorf("DoneGate = %v; want nil", err)
		}
	})

	t.Run("status done is gated", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "spec.md"), spec)
		writeFile(t, filepath.Join(dir, "notes.md"), "- AC-1: pass — x\n")
		rec := &AgentRecord{Project: "P", Name: "api", Role: "worker", Agent: "claude", Model: "m", Status: "in progress", path: filepath.Join(dir, "agent.json")}
		if err := rec.Save(); err != nil {
			t.Fatal(err)
		}
		var notDone *NotDoneError
		if err := rec.SetStatus("done"); !errors.As(err, &notDone) {
			t.Fatalf("SetStatus(done) = %v", err)
		}
		if loaded, _ := LoadRecord(rec.Path()); loaded.Status != "in progress" {
			t.Errorf("status changed to %q", loaded.Status)
		}
		writeFile(t, filepath.Join(dir, "notes.md"), "- AC-1: pass — x\n- AC-2: pass — y\n- AC-10: pass — z\n")
		if err := rec.SetStatus("done"); err != nil {
			t.Errorf("SetStatus(done) with evidence = %v", err)
		}
	})
}
