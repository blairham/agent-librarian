// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import "github.com/hashicorp/cli"

// ProposalCommand is the parent of the reflection-pass verbs.
type ProposalCommand struct{ Meta }

func (c *ProposalCommand) Name() string     { return "proposal" }
func (c *ProposalCommand) Synopsis() string { return "Turn what sessions left unsaved into notes" }

func (c *ProposalCommand) Help() string {
	return helpText(`
Usage: librarian proposal <subcommand> [options] [args]

  The reflection pass, the half of memory upkeep that adds:

    candidates  ->  stage (into the data folder)  ->  accept (into memory)  |  reject

  Nothing reaches memory until a proposal is accepted.
`)
}

func (c *ProposalCommand) Run([]string) int { return cli.RunResultHelp }
