package main

import (
	"context"
	"fmt"
	"text/tabwriter"

	"github.com/seanbeirnes/nixos-vms/pkgs/hagent/internal/project"
)

// runList prints a project's agents with their model, branch, status, and whether they're open in
// herdr. Everything but OPEN comes from disk; OPEN is "?" when herdr can't say.
func runList(ctx context.Context, a *app, args []string) error {
	if len(args) > 1 {
		return usagef("list takes at most one <id>")
	}
	var id string
	if len(args) == 1 {
		id = args[0]
		if err := project.ValidateID(id); err != nil {
			return err
		}
	} else if caller, ok := a.store.CallerProject(a.cfg.Cwd); ok {
		id = caller
	} else {
		return usagef("name a project, or run list from inside one")
	}
	recs, err := a.store.Agents(id)
	if err != nil {
		return err
	}
	var open map[string]bool
	if a.cfg.InHerdr {
		if refs, err := a.relay.OpenAgents(ctx); err == nil {
			open = map[string]bool{}
			for ref := range refs {
				open[ref.String()] = true
			}
		}
	}
	w := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tROLE\tMODEL\tBRANCH\tSTATUS\tOPEN")
	for _, rec := range recs {
		branch := rec.Branch
		if branch == "" {
			branch = "-"
		}
		state := "?"
		if open != nil {
			state = "no"
			if open[rec.Ref().String()] {
				state = "yes"
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", rec.Name, rec.Role, rec.Model, branch, rec.Status, state)
	}
	return w.Flush()
}
