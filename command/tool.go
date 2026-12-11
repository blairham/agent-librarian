// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import "github.com/hashicorp/cli"

// ToolCommand is the parent of the tool-catalog verbs.
type ToolCommand struct{ Meta }

func (c *ToolCommand) Name() string     { return "tool" }
func (c *ToolCommand) Synopsis() string { return "The tool catalog: which tool for this job" }

func (c *ToolCommand) Help() string {
	return helpText(`
Usage: librarian tool <subcommand> [options] [args]

  The skills, MCP servers, command-line tools, scripts, hooks, rules and
  instruction files on this machine, sorted by what they are for, with
  measured usage and status (unused, duplicate, diverged, error-prone, hot).
`)
}

func (c *ToolCommand) Run([]string) int { return cli.RunResultHelp }
