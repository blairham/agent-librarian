// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"strings"

	"github.com/blairham/agent-librarian/librarian"
)

// NoteCheckCommand checks a draft against the notes on file.
type NoteCheckCommand struct{ Meta }

func (c *NoteCheckCommand) Name() string { return "note check" }
func (c *NoteCheckCommand) Synopsis() string {
	return "Before writing a note: what on file overlaps or may collide"
}

func (c *NoteCheckCommand) Help() string {
	return helpText(`
Usage: librarian note check [options] <draft-file | ->

  Check a draft note against the notes on file before writing it. The verdict
  is clear (write it), update-existing (a note on file covers the subject:
  update that one) or read-first (notes on file may collide). New information
  that collides with old must update the old note or be flagged against it.
  "-" reads the draft from standard input.

{{general}}
`)
}

func (c *NoteCheckCommand) Run(args []string) int {
	rest, ok := c.Parse(c.Name(), nil, args)
	if !ok {
		return 1
	}
	if len(rest) != 1 {
		return c.usage(c, "This command takes one argument: <draft-file | ->")
	}
	draft, err := c.readInput(rest[0])
	if err != nil {
		return c.fail(err)
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	p, err := c.Project()
	if err != nil {
		return c.fail(err)
	}
	res, err := librarian.CheckDraft(cfg, draft, librarian.DraftOptions{Project: p})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(res)
	}
	for _, x := range res.Related {
		c.out(
			"%s  %s%s%s",
			styles.bold.Render(x.File),
			styles.muted.Render("("+itoa(x.AgeDays)+"d old, grade "),
			grade(x.Grade),
			styles.muted.Render(")"),
		)
		c.out("    %s\n    %s", deref(x.Description), styles.muted.Render(strings.Join(x.Why, "; ")))
		for _, f := range x.Flags {
			c.out("    %s flagged %s", styles.warn.Render("!"), f)
		}
	}
	c.out("\n%s %s", verdict(res.Verdict, 0)+":", res.Advice)
	return 0
}
