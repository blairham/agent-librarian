// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// NoteUnflagCommand removes flags from a note.
type NoteUnflagCommand struct{ Meta }

// NoteUnflagOptions are note unflag's own options.
type NoteUnflagOptions struct {
	Text string `long:"text"`
}

func (c *NoteUnflagCommand) Name() string     { return "note unflag" }
func (c *NoteUnflagCommand) Synopsis() string { return "Remove flags from a note" }

func (c *NoteUnflagCommand) Help() string {
	return helpText(`
Usage: librarian note unflag [options] <file> [kind]

  Remove the flags on a note: all of them, or those of one kind.

{{general}}

Unflag Options:

  -text=<part>
    Only the flags whose text contains this.
`)
}

func (c *NoteUnflagCommand) Run(args []string) int {
	var opts NoteUnflagOptions
	rest, ok := c.Parse(c.Name(), &opts, args)
	if !ok {
		return 1
	}
	if len(rest) < 1 || len(rest) > 2 {
		return c.usage(c, "This command takes one or two arguments: <file> [kind]")
	}
	kind := ""
	if len(rest) == 2 {
		kind = rest[1]
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	p, err := c.Project()
	if err != nil {
		return c.fail(err)
	}
	n, err := librarian.UnflagNote(cfg, p, rest[0], kind, opts.Text, time.Time{})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(map[string]any{"removed": n})
	}
	if n == 0 && opts.Text != "" {
		c.out("No flag on %s contains %q. 'librarian note show %s' shows the flags it has.", rest[0], opts.Text, rest[0])
		return 0
	}
	c.out("Removed %d flag(s).", n)
	return 0
}
