// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import "github.com/hashicorp/cli"

// MemoryCommand is the parent of the verbs on a whole memory folder.
type MemoryCommand struct{ Meta }

func (c *MemoryCommand) Name() string     { return "memory" }
func (c *MemoryCommand) Synopsis() string { return "Work on a project's whole memory folder" }

func (c *MemoryCommand) Help() string {
	return helpText(`
Usage: librarian memory <subcommand> [options] [args]

  Work on a project's whole memory folder.
`)
}

func (c *MemoryCommand) Run([]string) int { return cli.RunResultHelp }
