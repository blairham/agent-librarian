// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"strings"

	"github.com/blairham/agent-librarian/librarian"
)

// ProposalCandidatesCommand lists what sessions left unsaved.
type ProposalCandidatesCommand struct{ Meta }

// ProposalCandidatesOptions are proposal candidates' own options.
type ProposalCandidatesOptions struct {
	Days int `long:"days" default:"30"`
	Top  int `long:"top"  default:"40"`
}

func (c *ProposalCandidatesCommand) Name() string { return "proposal candidates" }
func (c *ProposalCandidatesCommand) Synopsis() string {
	return "What sessions left unsaved: candidates for a note"
}

func (c *ProposalCandidatesCommand) Help() string {
	return helpText(`
Usage: librarian proposal candidates [options]

  List what recent sessions left unsaved, each with the prompts around it:
  standing rules and corrections no memory write followed, and sessions that
  read a lot and wrote no note at all. A reader judges each, then stages a
  note with 'proposal stage' or drops it with 'proposal reject'.

{{general}}

Candidates Options:

  -days=<n>
    How far back to look. Defaults to 30.

  -top=<n>
    How many. Defaults to 40.
`)
}

func (c *ProposalCandidatesCommand) Run(args []string) int {
	var opts ProposalCandidatesOptions
	if _, ok := c.Parse(c.Name(), &opts, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	items, err := librarian.ReflectCandidates(
		cfg,
		librarian.ReflectOptions{SinceDays: opts.Days, K: opts.Top, Project: c.project},
	)
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(items)
	}
	if len(items) == 0 {
		c.out("No candidate: nothing the sessions of this window left unsaved is waiting for a reader.")
		return 0
	}
	for _, x := range items {
		line := fmt.Sprintf(
			"%s  %s %s  session %s",
			styles.muted.Render(x.ID),
			styles.accent.Render(pad(x.Kind, 13)),
			stamp(x.TS),
			cut(x.Session, 8),
		)
		if x.Title != "" {
			line += fmt.Sprintf("  %q", cut(x.Title, 60))
		}
		if x.Calls != nil {
			line += fmt.Sprintf("  (%d reading calls, %d edits)", x.Calls.Looked, x.Calls.Changed)
		}
		if len(x.Also) > 0 {
			var kinds []string
			for _, k := range x.Also {
				if k == "durable" {
					k = "standing rule"
				}
				kinds = append(kinds, k)
			}
			line += "  its last prompt also reads as a " + strings.Join(kinds, " and a ")
		}
		c.out("%s", line)
		for _, p := range x.Context {
			mark := " "
			if p.Here {
				mark = styles.accent.Render(">")
			}
			c.out("    %s %s", mark, cut(oneLine(p.Text), 150))
		}
		if x.Transcript != "" {
			c.out("      %s", styles.muted.Render("transcript: "+librarian.Tildify(x.Transcript)))
		} else {
			c.out("      %s", styles.muted.Render("transcript deleted: only these prompts are left"))
		}
	}
	c.out("\n%d candidate(s). Nothing here has been written to memory.", len(items))
	return 0
}
