// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import "github.com/blairham/agent-librarian/librarian"

// DecisionPrecisionCommand shows how often a reader agreed with each check.
type DecisionPrecisionCommand struct{ Meta }

func (c *DecisionPrecisionCommand) Name() string { return "decision precision" }
func (c *DecisionPrecisionCommand) Synopsis() string {
	return "How often a reader agreed with each check"
}

func (c *DecisionPrecisionCommand) Help() string {
	return helpText(`
Usage: librarian decision precision [options]

  Of the notes each check nominated and a reader then ruled on, the share
  ruled anything other than keep. From 20 rulings on, a check's weight in the
  score is half its fixed weight and half this share.

{{general}}
`)
}

func (c *DecisionPrecisionCommand) Run(args []string) int {
	if _, ok := c.Parse(c.Name(), nil, args); !ok {
		return 1
	}
	return c.run()
}

func (c *DecisionPrecisionCommand) run() int {
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	rows := librarian.CheckPrecisionTable(cfg)
	if c.json {
		if rows == nil {
			rows = []librarian.CheckPrecision{}
		}
		return c.emit(rows)
	}
	if len(rows) == 0 {
		c.out(
			"No ruling on record names the checks that had fired. New rulings do; 'librarian decision backfill' completes older ones from the report of their day.",
		)
		return 0
	}
	c.out("%s", librarian.PrecisionTable(rows))
	return 0
}
