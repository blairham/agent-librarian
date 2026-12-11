// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"strings"

	"github.com/blairham/agent-librarian/librarian"
)

// ToolListCommand lists the catalog, or answers "which tool for this?".
type ToolListCommand struct{ Meta }

// ToolListOptions are tool list's own options.
type ToolListOptions struct {
	Intent string `long:"intent"`
	Kind   string `long:"kind"`
	Status string `long:"status"`
	Top    int    `long:"top"`
}

func (c *ToolListCommand) Name() string { return "tool list" }
func (c *ToolListCommand) Synopsis() string {
	return "List the catalog; with a query, which tool for this"
}

func (c *ToolListCommand) Help() string {
	return helpText(`
Usage: librarian tool list [options] [query]

  List the catalog grouped by intent. With a query, rank the tools that fit
  it: by their own text, by the intent group the words name, and by real use.

{{general}}

List Options:

  -intent=<intent>
    Only one intent group: observe, build-test, version-control,
    deploy-cloud, perf, security, docs-lookup, plan-design, comms-tracking,
    memory-knowledge, ...

  -kind=<kind>
    Only one kind: skill, mcp-server, cli, script, hook, rule, instructions,
    builtin, agent.

  -status=<status>
    Only tools with this status: unused, duplicate, diverged,
    differs-across-repos, error-prone, hot.

  -top=<n>
    How many. Defaults to 12 with a query, all without.
`)
}

func (c *ToolListCommand) Run(args []string) int {
	var opts ToolListOptions
	rest, ok := c.Parse(c.Name(), &opts, args)
	if !ok {
		return 1
	}
	query := strings.Join(rest, " ")
	k := opts.Top
	if k == 0 && query != "" {
		k = 12
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	list, err := librarian.Tools(
		cfg,
		librarian.ToolFilter{Query: query, Intent: opts.Intent, Kind: opts.Kind, Status: opts.Status, K: k},
	)
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(list)
	}
	intent := ""
	for _, e := range list {
		if query == "" && e.Intent != intent {
			intent = e.Intent
			c.out("\n%s", styles.heading.Render(strings.ToUpper(intent)))
		}
		last := e.Scope
		if query != "" {
			last = e.Intent
		}
		status := pad(strings.Join(e.Status, ","), 22)
		if len(e.Status) > 0 {
			status = styles.warn.Render(status)
		}
		c.out(
			"  %s %s %s %s %s",
			styles.bold.Render(pad(e.Name, 34)),
			pad(e.Kind, 11),
			pad(fmt.Sprintf("%d calls", e.Usage.Calls), 12),
			status,
			styles.muted.Render(last),
		)
		if query != "" {
			c.out(
				"      %s\n      %s %s",
				cut(oneLine(e.Description), 150),
				styles.muted.Render("call:"),
				orDefault(e.Invoke, "?"),
			)
		}
	}
	return 0
}
