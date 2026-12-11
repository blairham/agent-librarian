// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"

	"github.com/blairham/agent-librarian/librarian"
)

// ToolSummaryCommand counts the catalog and says what to do about it.
type ToolSummaryCommand struct{ Meta }

func (c *ToolSummaryCommand) Name() string { return "tool summary" }
func (c *ToolSummaryCommand) Synopsis() string {
	return "Count the catalog and say what to do about it"
}

func (c *ToolSummaryCommand) Help() string {
	return helpText(`
Usage: librarian tool summary [options]

  Count the catalog by kind and intent, and list what to do: diverged or
  duplicate skills, skills and servers never used, error-prone tools, heavily
  used tools no skill mentions, and tools no intent rule reaches.

{{general}}
`)
}

func (c *ToolSummaryCommand) Run(args []string) int {
	if _, ok := c.Parse(c.Name(), nil, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	sum, err := librarian.GetCatalogSummary(cfg)
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(sum)
	}
	c.out("%d entries. By kind: %s.", sum.Total, sum.ByKind.Join())
	if len(sum.Recommendations) > 0 {
		c.out("\n%s", styles.heading.Render("What to do"))
		for i, r := range sum.Recommendations {
			c.out("%s %s", styles.accent.Render(fmt.Sprintf("%2d.", i+1)), r)
		}
	}
	return 0
}
