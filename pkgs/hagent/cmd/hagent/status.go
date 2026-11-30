package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/project"
)

// runStatus sets the status of the agent whose directory or worktree holds the current directory.
// Its words are joined, so "hagent status in progress" works unquoted.
func runStatus(_ context.Context, a *app, args []string) error {
	status := strings.Join(args, " ")
	if err := project.ValidateStatus(status); err != nil {
		return err
	}
	rec, err := a.store.FindByDir(a.cfg.Cwd)
	if errors.Is(err, project.ErrNotAgentDir) {
		return errors.New("run this from inside an agent's directory or worktree")
	}
	if err != nil {
		return err
	}
	if err := rec.SetStatus(status); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "%s is now %s\n", rec.Ref(), status)
	return nil
}
