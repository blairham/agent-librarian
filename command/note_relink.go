// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"sort"
	"strings"
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// NoteRelinkCommand points links to an archived note at another note.
type NoteRelinkCommand struct{ Meta }

// NoteRelinkOptions are note relink's own options.
type NoteRelinkOptions struct {
	DryRun bool `long:"dry-run"`
}

func (c *NoteRelinkCommand) Name() string { return "note relink" }
func (c *NoteRelinkCommand) Synopsis() string {
	return "Point links that lead to an archived note at another note"
}

func (c *NoteRelinkCommand) Help() string {
	return helpText(`
Usage: librarian note relink [options] <archived.md> <target.md>

  Point the links that still lead to a note which has left memory at another
  note, once a reader has said where they should go. Only the link target
  changes, so the notes keep their age.

{{general}}

Relink Options:

  -dry-run
    Say what would change and change nothing.
`)
}

func (c *NoteRelinkCommand) Run(args []string) int {
	var opts NoteRelinkOptions
	rest, ok := c.Parse(c.Name(), &opts, args)
	if !ok {
		return 1
	}
	if len(rest) != 2 {
		return c.usage(c, "This command takes two arguments: <archived.md> <target.md>")
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	p, err := c.Project()
	if err != nil {
		return c.fail(err)
	}
	touched, err := librarian.RelinkNotes(cfg, p, rest[0], rest[1], opts.DryRun, time.Time{})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(touched)
	}
	if len(touched) == 0 {
		c.out("No note links to %s.", rest[0])
		return 0
	}
	verb := "Pointed"
	if opts.DryRun {
		verb = "Would point"
	}
	c.out("%s links to %s at %s in: %s", verb, rest[0], rest[1], joinCounts(touched))
	return 0
}

func joinCounts(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + " (" + itoa(m[k]) + ")"
	}
	return strings.Join(parts, ", ")
}
