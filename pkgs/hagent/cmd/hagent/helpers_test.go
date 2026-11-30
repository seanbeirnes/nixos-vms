package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/herdr/herdrtest"
)

// envCLI makes the test binary run as hagent; the fake herdr is the same binary with
// herdrtest.EnvDir set instead.
const envCLI = "HAGENT_CLI_UNDER_TEST"

func TestMain(m *testing.M) {
	if os.Getenv(envCLI) != "" {
		os.Unsetenv(envCLI) // so the herdr it runs is the fake, not hagent again
		os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
	}
	herdrtest.Main()
	os.Exit(m.Run())
}

// world is one test's machine: an agents root, a home, and a fake herdr session.
type world struct {
	t       *testing.T
	root    string
	home    string
	fake    *herdrtest.Fake
	inHerdr bool
	extra   []string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	base := resolve(t, t.TempDir())
	w := &world{t: t, root: filepath.Join(base, "agents"), home: filepath.Join(base, "home"), fake: herdrtest.New(t), inHerdr: true}
	if err := os.MkdirAll(w.home, 0o755); err != nil {
		t.Fatal(err)
	}
	return w
}

// result is one hagent run.
type result struct {
	code           int
	stdout, stderr string
}

// hagent runs hagent in dir (which may be a path through a symlink, as a shell's PWD can be).
func (w *world) hagent(dir string, args ...string) result {
	w.t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Dir = dir
	cmd.Env = []string{
		envCLI + "=1",
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + w.home,
		"PWD=" + dir,
		"HAGENT_ROOT=" + w.root,
		"HAGENT_HERDR=" + os.Args[0],
		herdrtest.EnvDir + "=" + w.fake.Dir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
	}
	if w.inHerdr {
		cmd.Env = append(cmd.Env, "HERDR_SESSION=myapp")
	}
	cmd.Env = append(cmd.Env, w.extra...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	r := result{stdout: stdout.String(), stderr: stderr.String()}
	if exitErr, ok := err.(*exec.ExitError); ok {
		r.code = exitErr.ExitCode()
	} else if err != nil {
		w.t.Fatal(err)
	}
	return r
}

// ok runs hagent and fails the test unless it exits 0.
func (w *world) ok(dir string, args ...string) result {
	w.t.Helper()
	r := w.hagent(dir, args...)
	if r.code != 0 {
		w.t.Fatalf("hagent %s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), r.code, r.stdout, r.stderr)
	}
	return r
}

// expect checks a run's exit code and that stdout and stderr contain the given text.
func (r result) expect(t *testing.T, code int, stdout, stderr string) {
	t.Helper()
	if r.code != code || !strings.Contains(r.stdout, stdout) || !strings.Contains(r.stderr, stderr) {
		t.Errorf("exit %d (want %d)\nstdout: %q (want %q)\nstderr: %q (want %q)", r.code, code, r.stdout, stdout, r.stderr, stderr)
	}
}

// record reads an agent.json under the root as a map.
func (w *world) record(rel string) map[string]any {
	w.t.Helper()
	data, err := os.ReadFile(filepath.Join(w.root, rel, "agent.json"))
	if err != nil {
		w.t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		w.t.Fatal(err)
	}
	return m
}

// session returns the session ID saved in an agent's record.
func (w *world) session(rel string) string {
	w.t.Helper()
	s, _ := w.record(rel)["session_id"].(string)
	if s == "" {
		w.t.Fatalf("%s has no session_id", rel)
	}
	return s
}

// openCalls is the herdr commands that open a worktree agent in workspace ws, ending with agentArgs.
func openCalls(ws, repo, worktree, label, name string, agentArgs ...string) [][]string {
	return [][]string{
		{"worktree", "open", "--cwd", repo, "--path", worktree, "--label", label, "--no-focus"},
		{"tab", "rename", ws + ":t1", "agent"},
		{"tab", "create", "--workspace", ws, "--cwd", worktree, "--label", "neovim", "--no-focus"},
		{"pane", "run", ws + ":p2", "nvim ."},
		{"tab", "create", "--workspace", ws, "--cwd", worktree, "--label", "shell", "--no-focus"},
		{"tab", "create", "--workspace", ws, "--cwd", worktree, "--label", "lazygit", "--no-focus"},
		{"pane", "run", ws + ":p4", "lazygit"},
		append([]string{"agent", "start", name, "--kind", "claude", "--pane", ws + ":p1", "--"}, agentArgs...),
	}
}

func assertCalls(t *testing.T, got, want [][]string) {
	t.Helper()
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("herdr calls:\n%s\nwant:\n%s", render(got), render(want))
	}
}

func render(calls [][]string) string {
	var b strings.Builder
	for _, c := range calls {
		b.WriteString("  " + strings.Join(c, " ") + "\n")
	}
	return b.String()
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@example.com"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// newCheckout makes a bare origin with one commit on main and returns a clone of it, named name.
func newCheckout(t *testing.T, name string) string {
	t.Helper()
	base := resolve(t, t.TempDir())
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

func resolve(t *testing.T, path string) string {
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

// meetSpec gives an agent's directory a spec with one criterion and notes that pass it, so its status
// can be set to done.
func meetSpec(t *testing.T, dir string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "spec.md"), "# Spec\n\n- **AC-1:** it works\n")
	writeFile(t, filepath.Join(dir, "notes.md"), "- AC-1: pass — ran it\n")
}
