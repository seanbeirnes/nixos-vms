package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/project"
)

// runRestore opens every unfinished agent on a repo whose worktree still exists and that isn't open in
// the herdr session yet, as hnew does after a reboot. Outside a git repo there's nothing to restore,
// which isn't an error.
func runRestore(ctx context.Context, a *app, args []string) error {
	if len(args) != 1 {
		return usagef("restore needs one <repo-path>")
	}
	path, err := realPath(args[0])
	if err != nil {
		fmt.Fprintf(a.stdout, "%s isn't a git repository; no agents to restore\n", args[0])
		return nil
	}
	recs, unreadable, err := a.store.Unfinished(ctx, path)
	if errors.Is(err, project.ErrNotRepo) {
		fmt.Fprintf(a.stdout, "%s isn't a git repository; no agents to restore\n", args[0])
		return nil
	}
	if err != nil {
		return err
	}
	if err := a.requireHerdr("restoring agents"); err != nil {
		return err
	}
	for _, err := range unreadable {
		fmt.Fprintf(a.stderr, "skipped %v\n", err)
	}
	open, err := a.relay.OpenAgents(ctx)
	if err != nil {
		return err
	}
	restored := 0
	var failed []error
	for _, rec := range recs {
		if open[rec.Ref()] {
			continue
		}
		// Removing a worktree in herdr is Sean's way of putting an agent away, so it's not a failure.
		if rec.WorktreeMissing() {
			fmt.Fprintf(a.stderr, "skipped %s: %v\n", rec.Ref(), project.ErrWorktreeRemoved)
			continue
		}
		opened, err := a.open(ctx, rec)
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", rec.Ref(), err))
			continue
		}
		if opened {
			restored++
		}
	}
	fmt.Fprintf(a.stdout, "Restored %d agent(s) for %s\n", restored, path)
	return errors.Join(failed...)
}
