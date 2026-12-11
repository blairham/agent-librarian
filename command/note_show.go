// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"strings"
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// NoteShowCommand prints one note with everything known about it.
type NoteShowCommand struct{ Meta }

// NoteShowOptions are note show's own options.
type NoteShowOptions struct {
	Body bool `long:"body"`
}

func (c *NoteShowCommand) Name() string { return "note show" }
func (c *NoteShowCommand) Synopsis() string {
	return "One note: provenance, findings, flags, decisions"
}

func (c *NoteShowCommand) Help() string {
	return helpText(`
Usage: librarian note show [options] <file-or-name>

  Show one note with everything known about it: which session wrote it and
  what the user had asked, the evidence it cites, the findings of the last
  scan, the flags a reader left on it, and the decisions logged about it.
  The note is found by file name, note name, or a distinctive part of either.

{{general}}

Show Options:

  -body
    Also print the note's text.
`)
}

func (c *NoteShowCommand) Run(args []string) int {
	var opts NoteShowOptions
	rest, ok := c.Parse(c.Name(), &opts, args)
	if !ok {
		return 1
	}
	if len(rest) != 1 {
		return c.usage(c, "This command takes one argument: <file-or-name>")
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	p, err := c.ProjectIfGiven()
	if err != nil {
		return c.fail(err)
	}
	n, err := librarian.GetNoteInfo(cfg, rest[0], p, time.Time{})
	if err != nil {
		return c.fail(err)
	}
	if n == nil {
		return c.fail(fmt.Errorf("no note matches %q", rest[0]))
	}
	if c.json {
		return c.emit(n)
	}
	c.out("%s", renderNote(n, opts.Body))
	return 0
}

// renderNote is a note with everything known about it, as note show and the TUI print it.
func renderNote(n *librarian.NoteInfo, withBody bool) string {
	var b strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	pv := n.Provenance
	line("%s  %s", styles.title.Render(n.File), styles.muted.Render("("+n.Project+")"))
	line(
		"  %s · %d bytes · last touched %s (%d days ago) · created %s",
		orDefault(deref(n.Type), "untyped"),
		n.Bytes,
		cut(n.Touched, 10),
		n.AgeDays,
		cut(n.Born, 10),
	)
	if d := deref(n.Description); d != "" {
		line("  %s", renderLines(styles.muted, d))
	}
	line("\n%s %s", styles.heading.Render("Provenance: grade"), grade(pv.Grade))
	origin := "unknown"
	if o := pv.Origin; o != nil {
		origin = fmt.Sprintf("session %s (%s, from %s)", o.Session, o.Confidence, o.Source)
		if pv.SessionTitle != "" {
			origin += fmt.Sprintf(" %q", pv.SessionTitle)
		}
	}
	line("  origin    %s", origin)
	if t := pv.Trigger; t != nil {
		line("  asked     %s  %q", stamp(t.TS), cut(oneLine(t.Text), 160))
	}
	ev := pv.Evidence
	why := ""
	if ev.Why {
		why = ", states why"
	}
	line(
		"  evidence  %d PRs, %d tickets, %d commits, %d paths, %d URLs%s · latest date stated %s",
		ev.PRs,
		ev.Tickets,
		ev.Commits,
		ev.Paths,
		ev.URLs,
		why,
		pv.LastDated,
	)
	if len(pv.Writes) > 0 {
		line("  writes    %d seen in transcripts, last %s", len(pv.Writes), cut(pv.Writes[len(pv.Writes)-1].TS, 10))
	}
	if len(n.Flags) > 0 {
		line("\n%s", styles.heading.Render("Flags:"))
		for _, f := range n.Flags {
			line("  %s %s", styles.warn.Render("["+f.Kind+" "+f.Date+"]"), f.Text)
		}
	}
	if len(n.Findings) > 0 {
		line("\n%s", styles.heading.Render(fmt.Sprintf("Findings (score %v, consider: %s):", n.Score, n.Action)))
		for _, f := range n.Findings {
			line("  %s %s: %s", severity(f.Severity, 5), f.Check, f.Detail)
		}
	}
	if len(n.Decisions) > 0 {
		line("\n%s", styles.heading.Render("Decisions:"))
		for _, d := range n.Decisions {
			what := ""
			if d.Event == "decide" {
				what = fmt.Sprintf(" %s: %s", d.Action, d.Reason)
			}
			line("  %s %s%s", cut(d.TS, 10), d.Event, what)
		}
	}
	if withBody {
		line("\n%s\n%s", styles.heading.Render("Text:"), strings.TrimSpace(n.Body))
	}
	line("\n%s %s", styles.muted.Render("Path:"), n.Path)
	return strings.TrimRight(b.String(), "\n")
}
