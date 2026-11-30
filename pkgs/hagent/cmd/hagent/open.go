package main

import (
	"context"

	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/project"
)

// runOpen opens a project's lead, or a named worker, in the current herdr session.
func runOpen(ctx context.Context, a *app, args []string) error {
	if len(args) < 1 || len(args) > 2 {
		return usagef("open needs an <id> and optionally a <name>")
	}
	ref := project.AgentRef{Project: args[0], Name: project.LeadName}
	if len(args) == 2 {
		ref.Name = args[1]
	}
	if err := project.ValidateID(ref.Project); err != nil {
		return err
	}
	if ref.Name != project.LeadName {
		if err := project.ValidateName(ref.Name); err != nil {
			return err
		}
	}
	if err := a.requireHerdr("opening an agent"); err != nil {
		return err
	}
	rec, err := a.store.Load(ref.Project, ref.Name)
	if err != nil {
		return err
	}
	_, err = a.open(ctx, rec)
	return err
}
