// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import "github.com/blairham/agent-librarian/librarian"

// ProposalAcceptCommand writes a proposal into memory.
type ProposalAcceptCommand struct{ Meta }

// ProposalAcceptOptions are proposal accept's own options.
type ProposalAcceptOptions struct {
	Into string `long:"into"`
	New  bool   `long:"new"`
}

func (c *ProposalAcceptCommand) Name() string { return "proposal accept" }
func (c *ProposalAcceptCommand) Synopsis() string {
	return "Write a proposal into memory (backs up first)"
}

func (c *ProposalAcceptCommand) Help() string {
	return helpText(`
Usage: librarian proposal accept [options] <proposal>

  Put a proposal into memory: a new note with its line in MEMORY.md, or an
  addition to the note it updates. The memory folder is backed up first and
  the acceptance is logged with the prompt the proposal came from. This is the
  only step of the reflection pass that writes to memory. <proposal> is an id,
  a unique prefix of one, a file name, or a candidate id.

{{general}}

Accept Options:

  -into=<note.md>
    Add it to this note instead.

  -new
    Write a new note even when the check said it updates one.
`)
}

func (c *ProposalAcceptCommand) Run(args []string) int {
	var opts ProposalAcceptOptions
	rest, ok := c.Parse(c.Name(), &opts, args)
	if !ok {
		return 1
	}
	if len(rest) != 1 {
		return c.usage(c, "This command takes one argument: <proposal>")
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	res, err := librarian.AcceptProposal(cfg, rest[0], librarian.AcceptOptions{Into: opts.Into, AsNew: opts.New})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(res)
	}
	if res.Backup != "" {
		c.out("Backup: %s", librarian.Tildify(res.Backup))
	}
	if res.Updated != "" {
		c.out("Added to %s under a dated heading, with the prompt it came from.", res.Updated)
	} else {
		c.out("Wrote %s and its line in MEMORY.md.", res.Wrote)
	}
	return 0
}
