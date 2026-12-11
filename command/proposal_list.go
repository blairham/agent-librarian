// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"strings"

	"github.com/blairham/agent-librarian/librarian"
)

// ProposalListCommand lists the staged proposals.
type ProposalListCommand struct{ Meta }

func (c *ProposalListCommand) Name() string { return "proposal list" }
func (c *ProposalListCommand) Synopsis() string {
	return "The staged proposals, with what the check said"
}

func (c *ProposalListCommand) Help() string {
	return helpText(`
Usage: librarian proposal list [options]

  List the proposals waiting for the owner, oldest first, each with the
  verdict of the check it got when it was staged and the prompt it came from.

{{general}}
`)
}

func (c *ProposalListCommand) Run(args []string) int {
	if _, ok := c.Parse(c.Name(), nil, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	project, err := c.ProjectIfGiven()
	if err != nil {
		return c.fail(err)
	}
	list := []librarian.Proposal{}
	for _, p := range librarian.ListProposals(cfg) {
		if project == "" || p.Project == project {
			list = append(list, p)
		}
	}
	if c.json {
		return c.emit(list)
	}
	if len(list) == 0 {
		c.out("No proposal is waiting.")
		return 0
	}
	for _, p := range list {
		c.out(
			"%s  %s %s  %s",
			styles.muted.Render(p.ID),
			verdict(p.Verdict, 16),
			styles.bold.Render(p.File),
			styles.muted.Render("("+p.Type+", proposed "+cut(p.ProposedAt, 10)+" by "+p.By+")"),
		)
		c.out("    %s", p.Description)
		c.out("    from session %s, %s: %q", cut(p.Session, 8), cut(p.PromptAt, 10), cut(p.SourcePrompt, 120))
		if p.Updates != "" {
			c.out("    would be added to %s", p.Updates)
		} else if len(p.Related) > 0 {
			c.out("    read first: %s", strings.Join(p.Related, ", "))
		}
	}
	return 0
}
