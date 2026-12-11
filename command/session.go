// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import "github.com/hashicorp/cli"

// SessionCommand is the parent of the verbs on past sessions.
type SessionCommand struct{ Meta }

func (c *SessionCommand) Name() string     { return "session" }
func (c *SessionCommand) Synopsis() string { return "Search what was asked in past sessions" }

func (c *SessionCommand) Help() string {
	return helpText(`
Usage: librarian session <subcommand> [options] [args]

  The event log under the notes: every prompt on record, from the harness's
  prompt history and from the digests kept of deleted transcripts.
`)
}

func (c *SessionCommand) Run([]string) int { return cli.RunResultHelp }
