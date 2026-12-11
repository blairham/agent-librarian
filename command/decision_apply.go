// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"strings"

	"github.com/blairham/agent-librarian/librarian"
)

// DecisionApplyCommand carries out pending rulings.
type DecisionApplyCommand struct{ Meta }

// DecisionApplyOptions are decision apply's own options.
type DecisionApplyOptions struct {
	DryRun bool `long:"dry-run"`
}

func (c *DecisionApplyCommand) Name() string { return "decision apply" }
func (c *DecisionApplyCommand) Synopsis() string {
	return "Carry out pending archive, demote, merge and distill rulings"
}

func (c *DecisionApplyCommand) Help() string {
	return helpText(`
Usage: librarian decision apply [options] [file...]

  Carry out the pending archive, demote, merge and distill rulings, after a
  backup of the memory folder. Name files to carry out only theirs. A note
  edited after it was ruled on is skipped: read it again and rule again.
  'librarian note restore <file>' undoes one.

{{general}}

Apply Options:

  -dry-run
    Say what would be done and change nothing.
`)
}

func (c *DecisionApplyCommand) Run(args []string) int {
	var opts DecisionApplyOptions
	rest, ok := c.Parse(c.Name(), &opts, args)
	if !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	p, err := c.Project()
	if err != nil {
		return c.fail(err)
	}
	res, err := librarian.ApplyDecisions(cfg, p, librarian.ApplyOptions{DryRun: opts.DryRun, Only: rest})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(res)
	}
	if len(res.Applied) == 0 {
		c.out("Nothing pending.")
		return 0
	}
	if res.Backup != "" {
		c.out("Backup: %s", librarian.Tildify(res.Backup))
	}
	would := ""
	if opts.DryRun {
		would = "would "
	}
	for _, a := range res.Applied {
		c.out("%s", appliedLine(a, would))
		if a.Relinked != nil {
			wb := ""
			if opts.DryRun {
				wb = "would be "
			}
			c.out("    links %spointed at %s in: %s", wb, a.Decision.Other, joinCounts(a.Relinked))
		}
		if a.LinkedFrom != nil {
			c.out("    still linked from: %s (left as they are; the audit marks them)", strings.Join(a.LinkedFrom, ", "))
		}
	}
	if !opts.DryRun {
		c.out(
			"Undo any of these with 'librarian note restore <file>'. A rewritten note keeps its index line, and its description unless the ruling gave a new one: reword what no longer fits.",
		)
	}
	return 0
}

func appliedLine(a librarian.Applied, would string) string {
	d := a.Decision
	edits := map[string]int{}
	for f, links := range a.Indexes {
		edits[f] = len(links)
	}
	kept := 0
	for _, l := range d.Lessons {
		if l.AlreadyIn == "" {
			kept++
		}
	}
	var what string
	switch {
	case a.Skipped != "":
		what = styles.warn.Render("skipped, " + a.Skipped)
	case d.Action == "distill" && d.Other == "":
		what = fmt.Sprintf("rewritten in place with %d lesson(s); full text archived", kept)
	case d.Other != "" && d.Action != "archive":
		what = fmt.Sprintf("%d lesson(s) carried into %s; note archived", kept, d.Other)
	case d.Action == "archive" && d.Other != "":
		what = "archived; what lasts is in " + d.Other
	case d.Action == "demote":
		what = "left in place, taken out of the indexes"
	case d.Action == "relabel":
		what = "index line now reads: " + d.IndexLine
		edits = nil
	default:
		what = "archived"
	}
	idx := ""
	if len(edits) > 0 {
		idx = " · index entries removed from " + joinCounts(edits)
	}
	if d.Action == "relabel" && a.Wrote != "" {
		idx = " · in " + a.Wrote
	}
	return fmt.Sprintf("%s%s %s: %s%s", would, styles.accent.Render(d.Action), styles.bold.Render(d.File), what, idx)
}
