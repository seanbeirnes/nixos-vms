package project

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// isolateGit keeps the user's git config out of the tests.
func isolateGit(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
}

// runGit runs git in dir and fails the test on error.
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// newCheckout makes a bare origin with one commit on main and returns a clone of it, named name.
func newCheckout(t *testing.T, name string) string {
	t.Helper()
	isolateGit(t)
	base := realPath(t, t.TempDir())
	origin := filepath.Join(base, name+".git")
	runGit(t, base, "init", "--quiet", "--bare", "--initial-branch=main", origin)
	seed := filepath.Join(base, "seed")
	runGit(t, base, "clone", "--quiet", origin, seed)
	writeFile(t, filepath.Join(seed, "README.md"), "# "+name+"\n")
	runGit(t, seed, "add", "README.md")
	runGit(t, seed, "commit", "--quiet", "-m", "init")
	runGit(t, seed, "push", "--quiet", "origin", "HEAD:main")
	checkout := filepath.Join(base, name)
	runGit(t, base, "clone", "--quiet", origin, checkout)
	return checkout
}

// newStore returns a Store on a fresh agents root.
func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := NewStore(filepath.Join(t.TempDir(), "agents"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// realPath resolves symlinks (t.TempDir can sit behind one).
func realPath(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// tree lists every path under dir, relative to it, skipping .git.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(dir, path)
		paths = append(paths, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(paths)
	return paths
}

// mustProject creates a project on checkout, failing the test on error.
func mustProject(t *testing.T, s *Store, id, checkout string) *AgentRecord {
	t.Helper()
	rec, err := s.CreateProject(context.Background(), ProjectOptions{ID: id, RepoPath: checkout})
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func assertExists(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err != nil {
		t.Errorf("expected %s to exist: %v", path, err)
	}
}

// lookGit returns the real path of the git binary on PATH.
func lookGit() (string, error) {
	path, err := exec.LookPath("git")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}

// sameFields reports whether two records have the same known field values.
func sameFields(a, b *AgentRecord) bool {
	for _, f := range recordFields {
		if *f.value(a) != *f.value(b) {
			return false
		}
	}
	return true
}

// meetSpec gives an agent's directory a spec with one criterion and notes that pass it, so its status
// can be set to done.
func meetSpec(t *testing.T, dir string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "spec.md"), "# Spec\n\n- **AC-1:** it works\n")
	writeFile(t, filepath.Join(dir, "notes.md"), "- AC-1: pass — ran it\n")
}
