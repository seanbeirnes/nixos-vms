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

	t.Run("only definitions count, not mentions", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "spec.md"), `# Spec

Read the project spec (AC-1..25; AC-1..18 are hagent's).

- **AC-1:** spec AC-1..13 each have a test.
- **AC-2:** spec AC-14, 15 and 17 have CLI tests.
* AC-3: a plain bullet still defines one.
  - **AC-4:** so does a nested one.
- **AC-8**: and one with the colon after the bold.
- AC-9: and a plain one.

AC-5: a line that isn't a list item only mentions it.
### AC-6: neither does a heading.
- See AC-7 for more, which is a mention after the dash.
`)
		writeFile(t, filepath.Join(dir, "notes.md"), "- AC-1: pass — a\n- AC-2: pass — b\n")
		var notDone *NotDoneError
		if err := DoneGate(dir); !errors.As(err, &notDone) || !slices.Equal(notDone.Missing, []string{"AC-3", "AC-4", "AC-8", "AC-9"}) {
			t.Fatalf("DoneGate = %v; want only AC-3, AC-4, AC-8 and AC-9 missing", err)
		}
		writeFile(t, filepath.Join(dir, "notes.md"), "- AC-1: pass — a\n- AC-2: pass — b\n- AC-3: pass — c\n- AC-4: pass — d\n- AC-8: pass — e\n- AC-9: pass — f\n")
		if err := DoneGate(dir); err != nil {
			t.Errorf("DoneGate = %v; mentions of AC-5..25 shouldn't be required", err)
		}
	})

	t.Run("a spec with no definitions is refused", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "spec.md"), "# Spec: P/api\n\nSee the project's AC-3.\n")
		writeFile(t, filepath.Join(dir, "notes.md"), "- AC-3: pass — x\n")
		err := DoneGate(dir)
		if !errors.Is(err, ErrNoCriteria) || err.Error() != "spec.md defines no criteria; add at least one '- **AC-1:** …'" {
			t.Errorf("DoneGate = %v; want ErrNoCriteria", err)
		}
	})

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
