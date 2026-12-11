// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"strings"

	"github.com/blairham/agent-librarian/librarian"
)

// NoteSearchCommand searches notes.
type NoteSearchCommand struct{ Meta }

// NoteSearchOptions are note search's own options.
type NoteSearchOptions struct {
	K        int  `long:"k"        default:"8"`
	Sessions bool `long:"sessions"`
}

func (c *NoteSearchCommand) Name() string { return "note search" }
func (c *NoteSearchCommand) Synopsis() string {
	return "Search notes; hits carry age, grade and cautions"
}

func (c *NoteSearchCommand) Help() string {
	return helpText(`
Usage: librarian note search [options] <query>

  Search the notes. Every hit carries its age, its provenance grade (A: origin,
  evidence and a date; D: nothing to trace) and the cautions known against it:
  stale references, possible contradictions, flags. Treat a hit with cautions
  as a lead to verify, not as a fact. Notes other harnesses hold are searched
  too and marked with their store.

{{general}}

Search Options:

  -k=<n>
    How many hits. Defaults to 8.

  -sessions
    Search what the user asked in past sessions instead. Same as
    'librarian session search'.
`)
}

func (c *NoteSearchCommand) Run(args []string) int {
	var opts NoteSearchOptions
	rest, ok := c.Parse(c.Name(), &opts, args)
	if !ok {
		return 1
	}
	q := strings.Join(rest, " ")
	if q == "" {
		return c.usage(c, "This command takes a query")
	}
	if opts.Sessions {
		return (&SessionSearchCommand{Meta: c.Meta}).search(q, opts.K)
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	p, err := c.ProjectIfGiven()
	if err != nil {
		return c.fail(err)
	}
	hits, err := librarian.Recall(cfg, q, librarian.RecallOptions{Project: p, K: opts.K})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(hits)
	}
	for _, h := range hits {
		if h.Source != "" {
			c.out(
				"%s %s  %s",
				styles.accent.Render("["+h.Source+"]"),
				styles.bold.Render(h.File),
				styles.muted.Render("("+itoa(h.AgeDays)+"d old, held by another harness)"),
			)
		} else {
			c.out(
				"%s  %s%s%s",
				styles.bold.Render(h.File),
				styles.muted.Render("("+orDefault(deref(h.Type), "untyped")+", "+itoa(h.AgeDays)+"d old, grade "),
				grade(h.Grade),
				styles.muted.Render(")"),
			)
		}
		c.out("    %s", orDefault(deref(h.Description), h.Snippet))
		for _, x := range h.Cautions {
			c.out("    %s %s", styles.warn.Render("!"), x)
		}
	}
	if len(hits) == 0 {
		c.out("No note matches.")
	}
	return 0
}
