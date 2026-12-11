// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"os"
	"strings"
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// AuditCommand scans if needed and writes the dated report folder.
type AuditCommand struct{ Meta }

// AuditOptions are audit's own options.
type AuditOptions struct {
	Scan bool `long:"scan"`
	GH   bool `long:"gh"`
}

func (c *AuditCommand) Name() string { return "audit" }
func (c *AuditCommand) Synopsis() string {
	return "Print the numbers and write the dated report folder"
}

func (c *AuditCommand) Help() string {
	return helpText(`
Usage: librarian audit [options]

  Write reports/<date>/ in the data folder: audit.md, the reading list
  (queue.jsonl), the tool catalog, the pending decisions in full, and the
  lessons sessions left unsaved. Scans first when there is no index yet.

{{general}}

Audit Options:

  -scan
    Scan first even when an index exists.

  -gh
    With that scan, look up pull-request states.
`)
}

func (c *AuditCommand) Run(args []string) int {
	var opts AuditOptions
	if _, ok := c.Parse(c.Name(), &opts, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	if _, err := os.Stat(librarian.IndexPath(cfg)); err != nil || opts.Scan {
		if _, err := librarian.Scan(
			cfg,
			librarian.ScanOptions{GH: opts.GH, Log: func(msg string) { c.Ui.Info(styles.muted.Render(msg)) }},
		); err != nil {
			return c.fail(err)
		}
	}
	dir, files, err := librarian.WriteReports(cfg, time.Time{})
	if err != nil {
		return c.fail(err)
	}
	st, err := librarian.GetStatus(cfg, time.Time{})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(map[string]any{"dir": dir, "files": files, "status": st})
	}
	c.printStatus(st)
	c.out("\nReport written to %s: %s", styles.accent.Render(librarian.Tildify(dir)), strings.Join(files, ", "))
	return 0
}
