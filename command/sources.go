// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"strings"

	"github.com/blairham/agent-librarian/librarian"
)

// SourcesCommand lists where knowledge sits.
type SourcesCommand struct{ Meta }

func (c *SourcesCommand) Name() string     { return "sources" }
func (c *SourcesCommand) Synopsis() string { return "List where knowledge sits, by layer" }

func (c *SourcesCommand) Help() string {
	return helpText(`
Usage: librarian sources [options]

  List the places agent knowledge sits on this machine, by layer: what is
  injected into every session, pages, notes, the event log, procedures, and
  scratch. Needs no index.

{{general}}
`)
}

func (c *SourcesCommand) Run(args []string) int {
	if _, ok := c.Parse(c.Name(), nil, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	src := librarian.Inventory(cfg)
	if c.json {
		return c.emit(src)
	}
	layer := ""
	for _, x := range src {
		if x.Layer != layer {
			layer = x.Layer
			c.out("\n%s", styles.heading.Render(strings.ToUpper(layer)))
		}
		span := x.To
		if x.From != "" && x.From != x.To {
			span = x.From + " to " + x.To
		}
		size := "?"
		if x.Bytes >= 0 {
			size = librarian.FmtBytes(x.Bytes)
		}
		c.out(
			"  %s %s %s %s",
			pad(x.What, 58),
			pad(fmt.Sprintf("%d files", x.Files), 12),
			pad(size, 10),
			styles.muted.Render(span),
		)
		if x.Note != "" {
			c.out("      %s", styles.muted.Render(x.Note))
		}
	}
	return 0
}
