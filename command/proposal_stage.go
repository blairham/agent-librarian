// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// ProposalStageCommand stages proposed notes in the data folder.
type ProposalStageCommand struct{ Meta }

// ProposalStageOptions are proposal stage's own options.
type ProposalStageOptions struct {
	By string `long:"by"`
}

func (c *ProposalStageCommand) Name() string { return "proposal stage" }
func (c *ProposalStageCommand) Synopsis() string {
	return "Stage a reader's proposed notes, each checked against what is on file"
}

func (c *ProposalStageCommand) Help() string {
	return helpText(`
Usage: librarian proposal stage [options] <notes.json | ->

  Stage the notes a reader proposes for candidates. The input is a JSON array
  or one object per line, each with candidate (an id from 'proposal
  candidates'), name, description, type (user, feedback, project, reference)
  and body, and optionally file. An entry with "reject": "<reason>" drops its
  candidate instead. Each note is checked against the notes on file, so a
  lesson already on file is staged as an update to that note. Memory is not
  changed.

{{general}}

Stage Options:

  -by=<name>
    Who proposed them, for entries that do not say.
`)
}

func (c *ProposalStageCommand) Run(args []string) int {
	var opts ProposalStageOptions
	rest, ok := c.Parse(c.Name(), &opts, args)
	if !ok {
		return 1
	}
	if len(rest) != 1 {
		return c.usage(c, "This command takes one argument: <notes.json | ->")
	}
	text, err := c.readInput(rest[0])
	if err != nil {
		return c.fail(err)
	}
	where := rest[0]
	if where == "-" {
		where = "the input"
	}
	rows, err := readRows(text, where)
	if err != nil {
		return c.fail(err)
	}
	for i, row := range rows {
		if _, ok := row["candidate"].(string); !ok {
			return c.fail(fmt.Errorf(`entry %d in %s needs "candidate": an id from 'librarian proposal candidates'`, i+1, where))
		}
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	staged := []librarian.Proposal{}
	dropped := []string{}
	for _, row := range rows {
		by := orDefault(str(row["by"]), opts.By)
		if reason := str(row["reject"]); reason != "" {
			res, err := librarian.RejectProposal(cfg, str(row["candidate"]), reason, by, time.Time{})
			if err != nil {
				return c.fail(err)
			}
			dropped = append(dropped, res.Candidate)
			continue
		}
		p, err := librarian.Propose(
			cfg,
			librarian.ProposalInput{
				Candidate:   str(row["candidate"]),
				Name:        str(row["name"]),
				Description: str(row["description"]),
				Type:        str(row["type"]),
				Body:        str(row["body"]),
				File:        str(row["file"]),
				By:          by,
			},
			time.Time{},
		)
		if err != nil {
			return c.fail(err)
		}
		staged = append(staged, p)
	}
	if c.json {
		return c.emit(map[string]any{"staged": staged, "dropped": dropped})
	}
	for _, p := range staged {
		up := ""
		if p.Updates != "" {
			up = "  -> updates " + p.Updates
		}
		c.out("%s  %s %s%s", styles.muted.Render(p.ID), verdict(p.Verdict, 16), p.File, up)
	}
	drop := ""
	if len(dropped) > 0 {
		drop = fmt.Sprintf("; dropped %d candidate(s)", len(dropped))
	}
	c.out(
		"Staged %d proposal(s) in %s%s. Memory is unchanged: 'librarian proposal accept <proposal>' writes one.",
		len(staged),
		librarian.Tildify(filepath.Join(cfg.DataDir, "proposals")),
		drop,
	)
	return 0
}
