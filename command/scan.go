// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// ScanCommand rebuilds the index.
type ScanCommand struct{ Meta }

// ScanOptions are scan's own options.
type ScanOptions struct {
	GH            bool `long:"gh"`
	Tickets       bool `long:"tickets"`
	NoTranscripts bool `long:"no-transcripts"`
	Scheduled     bool `long:"scheduled"`
}

func (c *ScanCommand) Name() string     { return "scan" }
func (c *ScanCommand) Synopsis() string { return "Rebuild the index and digest new transcripts" }

func (c *ScanCommand) Help() string {
	return helpText(`
Usage: librarian scan [options]

  Reload every note, run the checks, rebuild the tool catalog, and digest the
  transcripts that are new or changed since the last scan. A digest outlives
  the transcript it was taken from. Nothing leaves the machine unless -gh or
  -tickets is given.

{{general}}

Scan Options:

  -gh
    Look up the state of referenced pull requests with the gh CLI.

  -tickets
    Look up the state of referenced tickets with the ticketCommand of the
    machine config.

  -no-transcripts
    Skip reading transcripts.

  -scheduled
    Run as the daily schedule does: offline, no configured command, one log
    line, and step aside if another scan is running.
`)
}

func (c *ScanCommand) Run(args []string) int {
	var opts ScanOptions
	if _, ok := c.Parse(c.Name(), &opts, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	so := librarian.ScanOptions{
		NoTranscripts: opts.NoTranscripts,
		GH:            opts.GH,
		Tickets:       opts.Tickets,
		Scheduled:     opts.Scheduled,
	}
	if c.project != "" {
		// A part of the key, as every other command takes it; before the first scan only the full key is known.
		key := c.project
		if p, err := c.Project(); err == nil {
			key = p
		}
		so.Projects = []string{key}
	}
	if !c.json && !opts.Scheduled {
		so.Log = func(msg string) { c.Ui.Info(styles.muted.Render(msg)) }
	}
	res, err := librarian.Scan(cfg, so)
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(res)
	}
	// Nobody watches a scheduled scan: one dated line, for the log file its output goes to.
	if opts.Scheduled {
		line := "skipped: another scan was running"
		if res.Skipped == "" {
			notes := 0
			for _, p := range res.Projects {
				notes += p.Notes
			}
			t := res.Transcripts
			line = fmt.Sprintf("scan: %d transcript(s) read, %d new, %d gone; %d notes", t.Digested, t.Added, t.Gone, notes)
		}
		c.out("%sZ %s", time.Now().UTC().Format("2006-01-02T15:04:05"), line)
		return 0
	}
	t := res.Transcripts
	c.out(
		"Transcripts: %d on disk, %d read now, %d unchanged, %d gone since last scan.",
		t.Files,
		t.Digested,
		t.Kept,
		t.Gone,
	)
	c.out("Prompts on record: %d. Tools catalogued: %d.", res.Prompts, res.Tools)
	for _, p := range res.Projects {
		note := ""
		if p.Repo == "" {
			note = styles.warn.Render("  (repo not found: path checks skipped)")
		}
		c.out("  %s %s %d findings%s", pad(p.Project, 62), pad(fmt.Sprintf("%d notes", p.Notes), 11), p.Findings, note)
	}
	for _, x := range res.Stores {
		what := fmt.Sprintf("%d notes read, nothing written", x.Notes)
		if !x.Read {
			what = styles.warn.Render("not read: " + orDefault(x.Why, "format not recognised"))
		}
		c.out("  %s %s", pad("other store: "+x.Store, 62), what)
	}
	return 0
}
