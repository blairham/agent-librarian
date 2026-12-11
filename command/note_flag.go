// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"strings"
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// NoteFlagCommand adds a visible warning line to a note.
type NoteFlagCommand struct{ Meta }

func (c *NoteFlagCommand) Name() string     { return "note flag" }
func (c *NoteFlagCommand) Synopsis() string { return "Add a visible warning line to a note" }

func (c *NoteFlagCommand) Help() string {
	return helpText(`
Usage: librarian note flag [options] <file> <stale|contradiction|unverified> <text>

  Add a line '> [librarian:<kind> <date>] <text>' at the top of a note. A flag
  warns the next reader; it never changes the claim, and the note keeps the
  age it had. Search shows flags first among a hit's cautions.

{{general}}
`)
}

func (c *NoteFlagCommand) Run(args []string) int {
	rest, ok := c.Parse(c.Name(), nil, args)
	if !ok {
		return 1
	}
	if len(rest) < 3 {
		return c.usage(c, "This command takes three arguments: <file> <kind> <text>")
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	p, err := c.Project()
	if err != nil {
		return c.fail(err)
	}
	added, line, err := librarian.FlagNote(cfg, p, rest[0], rest[1], strings.Join(rest[2:], " "), time.Time{})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(map[string]any{"added": added, "line": line})
	}
	if added {
		c.out("Flag added: %s", styles.warn.Render(line))
	} else {
		c.out("That flag is already there.")
	}
	return 0
}
