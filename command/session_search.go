// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"strings"

	"github.com/blairham/agent-librarian/librarian"
)

// SessionSearchCommand searches past prompts.
type SessionSearchCommand struct{ Meta }

// SessionSearchOptions are session search's own options.
type SessionSearchOptions struct {
	K int `long:"k" default:"10"`
}

func (c *SessionSearchCommand) Name() string { return "session search" }
func (c *SessionSearchCommand) Synopsis() string {
	return "Search what the user asked, across every session"
}

func (c *SessionSearchCommand) Help() string {
	return helpText(`
Usage: librarian session search [options] <query>

  Search every prompt on record, across all projects.

{{general}}

Search Options:

  -k=<n>
    How many hits. Defaults to 10.
`)
}

func (c *SessionSearchCommand) Run(args []string) int {
	var opts SessionSearchOptions
	rest, ok := c.Parse(c.Name(), &opts, args)
	if !ok {
		return 1
	}
	q := strings.Join(rest, " ")
	if q == "" {
		return c.usage(c, "This command takes a query")
	}
	return c.search(q, opts.K)
}

func (c *SessionSearchCommand) search(q string, k int) int {
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	hits, err := librarian.RecallPrompts(cfg, q, k)
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(hits)
	}
	for _, h := range hits {
		c.out("%s  %s  %s", styles.muted.Render(stamp(h.TS)), styles.muted.Render(cut(h.Session, 8)), oneLine(h.Text))
	}
	return 0
}
