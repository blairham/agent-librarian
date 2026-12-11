// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import "github.com/blairham/agent-librarian/librarian"

// SessionUnsavedCommand lists rules and corrections no note followed.
type SessionUnsavedCommand struct{ Meta }

// SessionUnsavedOptions are session unsaved's own options.
type SessionUnsavedOptions struct {
	Days int `long:"days" default:"30"`
	Top  int `long:"top"  default:"30"`
}

func (c *SessionUnsavedCommand) Name() string { return "session unsaved" }
func (c *SessionUnsavedCommand) Synopsis() string {
	return "Standing rules and corrections the user gave that no note followed"
}

func (c *SessionUnsavedCommand) Help() string {
	return helpText(`
Usage: librarian session unsaved [options]

  List what the user said that reads as a standing rule ("from now on",
  "always") or a correction ("no, ..."), in sessions that wrote no note
  within the hour after. 'proposal candidates' shows them with context.

{{general}}

Unsaved Options:

  -days=<n>
    How far back to look. Defaults to 30.

  -top=<n>
    How many. Defaults to 30.
`)
}

func (c *SessionUnsavedCommand) Run(args []string) int {
	var opts SessionUnsavedOptions
	if _, ok := c.Parse(c.Name(), &opts, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	items, err := librarian.UnsavedLessons(
		cfg,
		librarian.UnsavedOptions{SinceDays: opts.Days, K: opts.Top, Project: c.project},
	)
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(items)
	}
	for _, u := range items {
		kind := styles.accent.Render(pad(u.Kind, 10))
		if u.Kind == "correction" {
			kind = styles.warn.Render(pad(u.Kind, 10))
		}
		c.out(
			"%s  %s %s  %s",
			styles.muted.Render(stamp(u.TS)),
			kind,
			styles.muted.Render(cut(u.Session, 8)),
			cut(oneLine(u.Text), 150),
		)
	}
	return 0
}
