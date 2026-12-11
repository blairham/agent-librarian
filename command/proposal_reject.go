// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// ProposalRejectCommand drops a proposal or a candidate.
type ProposalRejectCommand struct{ Meta }

// ProposalRejectOptions are proposal reject's own options.
type ProposalRejectOptions struct {
	Reason string `long:"reason"`
	By     string `long:"by"`
}

func (c *ProposalRejectCommand) Name() string { return "proposal reject" }
func (c *ProposalRejectCommand) Synopsis() string {
	return "Drop a proposal or candidate; it is not listed again"
}

func (c *ProposalRejectCommand) Help() string {
	return helpText(`
Usage: librarian proposal reject [options] <proposal-or-candidate>

  Drop a staged proposal, or a candidate nobody proposed a note for. The
  reason is logged, and the candidate is not listed again.

{{general}}

Reject Options:

  -reason=<text>
    Why. Required.

  -by=<name>
    Who rejected it.
`)
}

func (c *ProposalRejectCommand) Run(args []string) int {
	var opts ProposalRejectOptions
	rest, ok := c.Parse(c.Name(), &opts, args)
	if !ok {
		return 1
	}
	if len(rest) != 1 {
		return c.usage(c, "This command takes one argument: <proposal-or-candidate>")
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	res, err := librarian.RejectProposal(cfg, rest[0], opts.Reason, opts.By, time.Time{})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(res)
	}
	file := ""
	if res.File != "" {
		file = " " + res.File
	}
	c.out("Rejected%s: candidate %s will not be listed again.", file, res.Candidate)
	return 0
}
