// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"path/filepath"
	"strings"

	"github.com/blairham/agent-librarian/librarian"
)

// ScheduleCommand prints the entry that runs a scan every day.
type ScheduleCommand struct{ Meta }

// ScheduleOptions are schedule's own options.
type ScheduleOptions struct {
	Print  bool   `long:"print"`
	At     string `long:"at"     default:"12:30"`
	Format string `long:"format"`
}

func (c *ScheduleCommand) Name() string { return "schedule" }
func (c *ScheduleCommand) Synopsis() string {
	return "Print the entry that runs an offline scan every day"
}

func (c *ScheduleCommand) Help() string {
	return helpText(`
Usage: librarian schedule [options]

  Print a launchd agent (macOS) or a crontab line (elsewhere) that runs
  'librarian scan -scheduled' once a day, so transcripts are digested before
  the harness deletes them. It is printed, never installed.

{{general}}

Schedule Options:

  -print
    Print only the entry, for redirecting into a file or a crontab.

  -at=<HH:MM>
    Local time of day to run. Defaults to 12:30.

  -format=<launchd|cron>
    Entry format. Defaults to launchd on macOS and cron elsewhere.
`)
}

func (c *ScheduleCommand) Run(args []string) int {
	var opts ScheduleOptions
	if _, ok := c.Parse(c.Name(), &opts, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	sch, err := librarian.ScheduleEntry(cfg, librarian.ScheduleOptions{At: opts.At, Format: opts.Format})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(sch)
	}
	if opts.Print {
		c.out("%s", sch.Entry)
		return 0
	}
	kind := "crontab line"
	if sch.Format == "launchd" {
		kind = "launchd agent"
	}
	c.out(
		"This %s runs 'librarian scan -scheduled' once a day. The scan is incremental, makes no network call, and steps aside if another scan is running. %s\n",
		kind,
		styles.bold.Render("Nothing has been installed."),
	)
	c.out("%s", renderLines(styles.muted, sch.Entry))
	c.out("\n%s\n  %s", styles.heading.Render("To install it:"), strings.Join(sch.Install, "\n  "))
	c.out("\n%s\n  %s", styles.heading.Render("To remove it:"), strings.Join(sch.Remove, "\n  "))
	if sch.RuntimePinned {
		c.out("\n%s", styles.warn.Render(librarian.RuntimePinned))
	}
	c.out(
		"\nIts output goes to %s; every scan is also recorded in %s. 'librarian doctor' shows when a scheduled scan last ran.",
		librarian.Tildify(sch.Log),
		librarian.Tildify(filepath.Join(cfg.DataDir, "scans.jsonl")),
	)
	return 0
}
