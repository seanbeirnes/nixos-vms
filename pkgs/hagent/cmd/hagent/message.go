package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/project"
)

// runTell sends a message to another agent of the same project.
func runTell(ctx context.Context, a *app, args []string) error {
	if len(args) != 2 {
		return usagef("tell needs an <id>/<name> and one quoted <message>")
	}
	rec, err := a.target(args[0])
	if err != nil {
		return err
	}
	return a.relayed(a.relay.Tell(ctx, rec.Ref(), args[1]))
}

// runRead prints the recent output of another agent of the same project.
func runRead(ctx context.Context, a *app, args []string) error {
	p, err := parseArgs(args, options{"--lines": true})
	if err != nil {
		return err
	}
	if len(p.words) != 1 {
		return usagef("read needs one <id>/<name>")
	}
	lines := 80
	if v, ok := p.opts["--lines"]; ok {
		if lines, err = strconv.Atoi(v); err != nil || lines < 1 {
			return usagef("--lines must be a positive number, not %q", v)
		}
	}
	rec, err := a.target(p.words[0])
	if err != nil {
		return err
	}
	return a.relayed(a.relay.Read(ctx, rec.Ref(), lines))
}

// runWait waits until another agent of the same project finishes its turn.
func runWait(ctx context.Context, a *app, args []string) error {
	p, err := parseArgs(args, options{"--timeout": true})
	if err != nil {
		return err
	}
	if len(p.words) != 1 {
		return usagef("wait needs one <id>/<name>")
	}
	var timeout time.Duration
	if v, ok := p.opts["--timeout"]; ok {
		ms, err := strconv.Atoi(v)
		if err != nil || ms < 1 {
			return usagef("--timeout must be a positive number of milliseconds, not %q", v)
		}
		timeout = time.Duration(ms) * time.Millisecond
	}
	rec, err := a.target(p.words[0])
	if err != nil {
		return err
	}
	return a.relayed(a.relay.Wait(ctx, rec.Ref(), timeout))
}

// target resolves "<id>/<name>" for a message, refusing another project's agents.
func (a *app) target(arg string) (*project.AgentRecord, error) {
	if err := a.requireHerdr("messaging an agent"); err != nil {
		return nil, err
	}
	return a.store.ResolveTarget(a.cfg.Cwd, arg)
}

// relayed prints the relay's output, and marks a failure so its exit code and output pass through.
func (a *app) relayed(output string, err error) error {
	if err != nil {
		return passThrough{err}
	}
	fmt.Fprint(a.stdout, output)
	return nil
}
