// Command hagent creates coding-agent projects under ~/agents, with each agent's files next to its
// own git worktree, and opens those agents in herdr.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/herdr"
	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/project"
)

// Config is everything hagent takes from its environment.
type Config struct {
	Root    string // the agents root: HAGENT_ROOT, or ~/agents
	Herdr   string // the herdr binary: HAGENT_HERDR, or herdr on PATH
	InHerdr bool   // inside a herdr pane, or HERDR_SESSION names a session
	Cwd     string // the working directory, symlinks resolved
}

// loadConfig reads the environment; it's the only place hagent does.
func loadConfig() (Config, error) {
	cfg := Config{
		Root:    os.Getenv("HAGENT_ROOT"),
		Herdr:   os.Getenv("HAGENT_HERDR"),
		InHerdr: os.Getenv("HERDR_ENV") != "" || os.Getenv("HERDR_SESSION") != "",
	}
	if cfg.Root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return cfg, err
		}
		cfg.Root = filepath.Join(home, "agents")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return cfg, err
	}
	if cfg.Cwd, err = realPath(cwd); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// realPath returns the absolute, symlink-free form of a path.
func realPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// app is what every command runs with.
type app struct {
	cfg    Config
	store  *project.Store
	relay  project.Relay
	stdout io.Writer
	stderr io.Writer
}

// command is one hagent subcommand.
type command struct {
	name  string
	usage string
	run   func(ctx context.Context, a *app, args []string) error
}

var commands = []command{
	{"project", `hagent project <id> [--repo PATH | --no-repo] [--model M] [--effort E] ["description"]`, runProject},
	{"add", "hagent add <id> <name> [--model M] [--effort E] [--agent claude|opencode] [--repo NAME|PATH]", runAdd},
	{"open", "hagent open <id> [<name>]", runOpen},
	{"tell", "hagent tell <id>/<name> <message>", runTell},
	{"read", "hagent read <id>/<name> [--lines N]", runRead},
	{"wait", "hagent wait <id>/<name> [--timeout MS]", runWait},
	{"list", "hagent list [<id>]", runList},
	{"status", "hagent status <not started|in progress|blocked|done>", runStatus},
	{"restore", "hagent restore <repo-path>", runRestore},
}

const about = `
A project lives in ~/agents/<id> (HAGENT_ROOT overrides ~/agents). Its root is the
lead's directory; each worker gets agent-<name>/. An agent with a repo gets its own
worktree/ next to its files, on feat/<id> (lead) or feat/<id>-<name> (worker).
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run runs hagent with its arguments and returns the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	}
	var cmd *command
	for i := range commands {
		if commands[i].name == args[0] {
			cmd = &commands[i]
		}
	}
	if cmd == nil {
		fmt.Fprintf(stderr, "hagent: unknown command %q\n", args[0])
		printUsage(stderr)
		return 2
	}
	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintf(stderr, "hagent: %v\n", err)
		return 1
	}
	store, err := project.NewStore(cfg.Root)
	if err != nil {
		fmt.Fprintf(stderr, "hagent: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	a := &app{cfg: cfg, store: store, relay: herdr.New(cfg.Herdr), stdout: stdout, stderr: stderr}
	return exitCode(cmd.run(ctx, a, args[1:]), cmd.usage, stderr)
}

// relayFailure is a relay command that failed with its own exit code and output, which
// tell, read and wait pass on unchanged.
type relayFailure interface {
	ExitCode() int
	Output() string
}

// passThrough marks an error from tell, read or wait, whose relay output and exit code go to Sean as is.
type passThrough struct{ err error }

func (p passThrough) Error() string { return p.err.Error() }
func (p passThrough) Unwrap() error { return p.err }

// exitCode prints an error and maps it to hagent's exit codes: 2 for usage errors, the relay's own
// code for tell/read/wait, and 1 otherwise.
func exitCode(err error, usage string, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	var usageErr usageError
	if errors.As(err, &usageErr) || errors.Is(err, project.ErrInvalid) {
		fmt.Fprintf(stderr, "hagent: %s\nusage: %s\n", strings.TrimPrefix(err.Error(), project.ErrInvalid.Error()+": "), usage)
		return 2
	}
	var pass passThrough
	var failure relayFailure
	if errors.As(err, &pass) && errors.As(err, &failure) {
		if output := failure.Output(); output != "" {
			fmt.Fprint(stderr, output)
		} else {
			fmt.Fprintf(stderr, "hagent: %v\n", err) // herdr couldn't be run, or said nothing
		}
		return failure.ExitCode()
	}
	fmt.Fprintf(stderr, "hagent: %v\n", err)
	return 1
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	for _, c := range commands {
		fmt.Fprintln(w, "  "+c.usage)
	}
	fmt.Fprint(w, about)
}

// requireHerdr refuses commands that need a herdr session when there's none.
func (a *app) requireHerdr(what string) error {
	if !a.cfg.InHerdr {
		return fmt.Errorf("%s needs herdr: run this inside herdr, or set HERDR_SESSION", what)
	}
	return nil
}

// open opens an agent in the relay, reports the outcome, and returns whether it was newly opened.
func (a *app) open(ctx context.Context, rec *project.AgentRecord) (bool, error) {
	opened, err := a.store.Open(ctx, rec, a.relay)
	if err != nil {
		return false, err
	}
	if opened.AlreadyOpen {
		fmt.Fprintf(a.stdout, "%s is already open\n", rec.Ref())
		return false, nil
	}
	if opened.Warning != "" {
		fmt.Fprintf(a.stderr, "hagent: %s\n", opened.Warning)
	}
	fmt.Fprintf(a.stdout, "Opened %s\n", rec.Ref())
	return true, nil
}
