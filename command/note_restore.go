// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"sort"
	"strings"
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// NoteRestoreCommand brings an archived note back.
type NoteRestoreCommand struct{ Meta }

func (c *NoteRestoreCommand) Name() string { return "note restore" }
func (c *NoteRestoreCommand) Synopsis() string {
	return "Bring an archived note back, or undo a distill"
}

func (c *NoteRestoreCommand) Help() string {
	return helpText(`
Usage: librarian note restore [options] <file>

  Put a note that 'decision apply' archived back in the memory folder. A note
  that was distilled in place is swapped: the short version goes to the
  archive and the full one returns. The index lines it had are printed, not
  re-inserted: where they go is a judgment.

{{general}}
`)
}

func (c *NoteRestoreCommand) Run(args []string) int {
	rest, ok := c.Parse(c.Name(), nil, args)
	if !ok {
		return 1
	}
	if len(rest) != 1 {
		return c.usage(c, "This command takes one argument: <file>")
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	p, err := c.Project()
	if err != nil {
		return c.fail(err)
	}
	res, err := librarian.RestoreNote(cfg, p, rest[0], time.Time{})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(res)
	}
	kept := ""
	if res.Replaced != "" {
		kept = " The distilled version was kept at " + librarian.Tildify(res.Replaced) + "."
	}
	c.out("Restored to %s.%s", librarian.Tildify(res.RestoredTo), kept)
	if len(res.FormerIndexEntries) > 0 {
		var parts []string
		for f, l := range res.FormerIndexEntries {
			parts = append(parts, f+": "+strings.Join(l, " "))
		}
		sort.Strings(parts)
		c.out("It was linked from: %s\nRe-add the link where it belongs.", strings.Join(parts, " | "))
	}
	return 0
}
