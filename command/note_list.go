// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/blairham/agent-librarian/librarian"
)

// NoteListCommand prints the reading list.
type NoteListCommand struct{ Meta }

// NoteListOptions are note list's own options.
type NoteListOptions struct {
	Top    int    `long:"top"    default:"20"`
	Action string `long:"action"`
	Check  string `long:"check"`
	Min    string `long:"min"`
}

func (c *NoteListCommand) Name() string     { return "note list" }
func (c *NoteListCommand) Synopsis() string { return "The reading list, most suspect first" }

func (c *NoteListCommand) Help() string {
	return helpText(`
Usage: librarian note list [options]

  List the notes most likely to be stale, duplicated or contradicted, highest
  score first, each with the action to consider and the findings behind it.
  A note a reader has ruled on stays off the list until someone edits it.

{{general}}

List Options:

  -top=<n>
    How many notes. Defaults to 20.

  -action=<action>
    Only notes with this suggested action: merge, distill-or-archive,
    verify-against-code, compare, link-or-archive, refresh, split, relabel.

  -check=<check>
    Every note one check (or a check prefix such as 'stale.') names, whatever
    its score. This is how a check on trial is sampled.

  -min=<score>
    Lowest score to list. Defaults to 1, or 0 with -check.
`)
}

func (c *NoteListCommand) Run(args []string) int {
	var opts NoteListOptions
	if _, ok := c.Parse(c.Name(), &opts, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	p, err := c.Project()
	if err != nil {
		return c.fail(err)
	}
	var minScore *float64
	if opts.Min != "" {
		v, err := strconv.ParseFloat(opts.Min, 64)
		if err != nil {
			return c.fail(fmt.Errorf("-min: %w", err))
		}
		minScore = &v
	}
	items, err := librarian.Queue(
		cfg,
		librarian.QueueOptions{Project: p, Top: opts.Top, Action: opts.Action, Check: opts.Check, MinScore: minScore},
	)
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		type row struct {
			librarian.QueueItem
			Grade  string            `json:"grade"`
			Origin *librarian.Origin `json:"origin,omitempty"`
		}
		out := make([]row, len(items))
		for i, it := range items {
			out[i] = row{it, it.Provenance.Grade, it.Provenance.Origin}
		}
		return c.emit(out)
	}
	if len(items) == 0 && opts.Check != "" {
		c.out("No note has a %q finding.", opts.Check)
		return 0
	}
	for _, i := range items {
		c.out(
			"%s %s %s  %s%s%s",
			score(i.Score, 4),
			styles.accent.Render(pad(i.Action, 20)),
			styles.bold.Render(i.File),
			styles.muted.Render(
				fmt.Sprintf("(%s, %dd, grade ", orDefault(deref(i.Type), "untyped"), i.AgeDays),
			),
			grade(i.Provenance.Grade),
			styles.muted.Render(")"),
		)
		for _, f := range i.Findings {
			if f.Severity != "info" || (opts.Check != "" && strings.HasPrefix(f.Check, opts.Check)) {
				c.out("       - %s: %s", severity(f.Severity, 0)+" "+f.Check, f.Detail)
			}
		}
	}
	return 0
}
