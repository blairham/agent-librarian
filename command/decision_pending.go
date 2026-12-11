// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// DecisionPendingCommand shows what apply would do.
type DecisionPendingCommand struct{ Meta }

func (c *DecisionPendingCommand) Name() string     { return "decision pending" }
func (c *DecisionPendingCommand) Synopsis() string { return "What apply would do, in full" }

func (c *DecisionPendingCommand) Help() string {
	return helpText(`
Usage: librarian decision pending [options]

  Show every ruling 'decision apply' has yet to carry out, with its reason,
  its evidence, who links to the note, and for a distill the exact text the
  note would be reduced to. The same text is pending.md in each report.

{{general}}
`)
}

func (c *DecisionPendingCommand) Run(args []string) int {
	if _, ok := c.Parse(c.Name(), nil, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		p, err := c.ProjectIfGiven()
		if err != nil {
			return c.fail(err)
		}
		pending := librarian.PendingDecisions(cfg, p)
		if pending == nil {
			pending = []librarian.LedgerEvent{}
		}
		return c.emit(pending)
	}
	c.out("%s", librarian.PendingMarkdown(cfg, time.Now()))
	return 0
}
