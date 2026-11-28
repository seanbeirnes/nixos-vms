package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/project"
)

// runProject creates a project from the current repo (or --repo, or none), then opens its lead when
// inside herdr.
func runProject(ctx context.Context, a *app, args []string) error {
	p, err := parseArgs(args, options{"--repo": true, "--no-repo": false, "--model": true, "--effort": true})
	if err != nil {
		return err
	}
	if len(p.words) == 0 {
		return usagef("project needs an <id>")
	}
	if p.has("--repo") && p.has("--no-repo") {
		return usagef("--repo and --no-repo can't be used together")
	}
	opts := project.ProjectOptions{
		ID:          p.words[0],
		RepoPath:    a.cfg.Cwd,
		NoRepo:      p.has("--no-repo"),
		Model:       p.opts["--model"],
		Effort:      p.opts["--effort"],
		Description: strings.Join(p.words[1:], " "),
	}
	if repo, ok := p.opts["--repo"]; ok {
		if opts.RepoPath, err = realPath(repo); err != nil {
			return fmt.Errorf("--repo %s: %w", repo, err)
		}
	}
	rec, err := a.store.CreateProject(ctx, opts)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "Created project %s at %s\n", rec.Project, rec.Dir())
	if !a.cfg.InHerdr {
		fmt.Fprintf(a.stdout, "Open its lead in herdr with: hagent open %s\n", rec.Project)
		return nil
	}
	_, err = a.open(ctx, rec)
	return err
}
