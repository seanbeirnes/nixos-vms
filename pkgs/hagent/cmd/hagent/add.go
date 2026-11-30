package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/project"
)

// runAdd adds a worker to a project. It needs no relay, so it works in a plain shell.
func runAdd(ctx context.Context, a *app, args []string) error {
	p, err := parseArgs(args, options{"--model": true, "--effort": true, "--agent": true, "--repo": true})
	if err != nil {
		return err
	}
	if len(p.words) < 2 {
		return usagef("add needs an <id> and a <name>")
	}
	if len(p.words) > 2 {
		return usagef("unexpected words after the name: %s", strings.Join(p.words[2:], " "))
	}
	opts := project.WorkerOptions{
		ID:     p.words[0],
		Name:   p.words[1],
		Agent:  p.opts["--agent"],
		Model:  p.opts["--model"],
		Effort: p.opts["--effort"],
		Repo:   p.opts["--repo"],
	}
	if strings.ContainsRune(opts.Repo, filepath.Separator) || opts.Repo == "." || opts.Repo == ".." {
		if opts.Repo, err = realPath(opts.Repo); err != nil {
			return fmt.Errorf("--repo %s: %w", p.opts["--repo"], err)
		}
	}
	rec, err := a.store.AddWorker(ctx, opts)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "Added %s to %s at %s\n", rec.Name, rec.Project, rec.Dir())
	return nil
}
