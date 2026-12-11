// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"strings"
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// DecisionBackfillCommand completes older rulings with the checks that had fired.
type DecisionBackfillCommand struct{ Meta }

// DecisionBackfillOptions are decision backfill's own options.
type DecisionBackfillOptions struct {
	DryRun bool `long:"dry-run"`
}

func (c *DecisionBackfillCommand) Name() string { return "decision backfill" }
func (c *DecisionBackfillCommand) Synopsis() string {
	return "Complete older rulings with the checks that had fired"
}

func (c *DecisionBackfillCommand) Help() string {
	return helpText(`
Usage: librarian decision backfill [options]

  For rulings logged before the checks that fired were recorded, take them
  from the reading list of the latest report on or before the ruling's day.
  The ruling's own line is never rewritten: a backfill line is added.

{{general}}

Backfill Options:

  -dry-run
    Say what would be recorded and record nothing.
`)
}

func (c *DecisionBackfillCommand) Run(args []string) int {
	var opts DecisionBackfillOptions
	if _, ok := c.Parse(c.Name(), &opts, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	res, err := librarian.BackfillChecks(cfg, opts.DryRun, time.Time{})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(res)
	}
	would := "Recorded"
	if opts.DryRun {
		would = "Would record"
	}
	from := ""
	if len(res.Recorded) > 0 {
		sources := librarian.CountBy(res.Recorded, func(x librarian.BackfillRecord) string { return x.Source })
		var parts []string
		for _, k := range sources.Keys() {
			parts = append(parts, fmt.Sprintf("%d from %s", sources.Get(k), k))
		}
		from = ": " + strings.Join(parts, ", ")
	}
	c.out("%s the checks for %d decision(s)%s.", would, len(res.Recorded), from)
	if n := len(res.Unresolved); n > 0 {
		var parts []string
		for i, u := range res.Unresolved {
			if i >= 8 {
				parts = append(parts, "…")
				break
			}
			parts = append(parts, fmt.Sprintf("%s (%s)", u.File, u.Date))
		}
		c.out("%d decision(s) have no report on or before their day and stay as they are: %s", n, strings.Join(parts, ", "))
	}
	if len(res.Recorded) > 0 {
		c.out("'librarian decision precision' shows the table.")
	}
	return 0
}
