// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import "github.com/hashicorp/cli"

// DecisionCommand is the parent of the decision verbs.
type DecisionCommand struct{ Meta }

func (c *DecisionCommand) Name() string { return "decision" }
func (c *DecisionCommand) Synopsis() string {
	return "Log a reader's rulings on notes and carry them out"
}

func (c *DecisionCommand) Help() string {
	return helpText(`
Usage: librarian decision <subcommand> [options] [args]

  A reader rules on a note (keep, refresh, merge, distill, demote, archive,
  contradiction) with a reason; the ruling goes into an append-only log.
  archive, demote, merge and distill wait for 'decision apply', which backs up
  the memory folder first. Every change can be traced and undone.
`)
}

func (c *DecisionCommand) Run([]string) int { return cli.RunResultHelp }
