// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"strings"

	"github.com/hashicorp/cli"
)

// NoteCommand is the parent of the note verbs. With an argument it shows that note, as the original
// kit's 'librarian note <file>' did.
type NoteCommand struct{ Meta }

// Name is the command's name.
func (c *NoteCommand) Name() string     { return nounNote }
func (c *NoteCommand) Synopsis() string { return "Read, search, check and flag memory notes" }

func (c *NoteCommand) Help() string {
	return helpText(`
Usage: librarian note <subcommand> [options] [args]

  Work with the notes in a project's memory folder: the reading list, one
  note with everything known about it, search, the check to run before
  writing a note, and the warning flags a reader leaves on one.

  'librarian note <file>' is the same as 'librarian note show <file>'.
`)
}

func (c *NoteCommand) Run(args []string) int {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") && args[0] != "-json" && args[0] != "--json" {
		return cli.RunResultHelp
	}
	return (&NoteShowCommand{Meta: c.Meta}).Run(args)
}
