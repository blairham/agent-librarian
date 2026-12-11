// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/cli"
)

// Reference is docs/cli.md: every command's help, as the binary prints it. It is generated, so it
// cannot drift from the commands; TestCLIReferenceIsCurrent fails when the file is out of date, and
// `make docs` rewrites it.
func Reference() string {
	cmds := Commands(Meta{Ui: cli.NewMockUi()})
	var nouns []string
	for name := range cmds {
		if !strings.Contains(name, " ") {
			nouns = append(nouns, name)
		}
	}
	// Common commands first, in the order the top-level help gives them; then the rest by name.
	rank := map[string]int{}
	for i, n := range commonCommands {
		rank[n] = i + 1
	}
	sort.Slice(nouns, func(i, j int) bool {
		ri, rj := rank[nouns[i]], rank[nouns[j]]
		if (ri == 0) != (rj == 0) {
			return ri != 0
		}
		if ri != rj {
			return ri < rj
		}
		return nouns[i] < nouns[j]
	})
	verbsOf := func(noun string) []string {
		var out []string
		for name := range cmds {
			if strings.HasPrefix(name, noun+" ") {
				out = append(out, name)
			}
		}
		sort.Strings(out)
		return out
	}
	anchor := func(name string) string { return strings.ReplaceAll(name, " ", "-") }

	var b strings.Builder
	b.WriteString("# Command reference\n\n")
	b.WriteString("<!-- Generated from the commands' own help by `make docs`. Do not edit by hand. -->\n\n")
	b.WriteString("```\nlibrarian <command> [<subcommand>] [options] [args]\n```\n\n")
	b.WriteString("Commands are noun then verb (`librarian note show`). A bare noun prints its verbs, and a plural\n")
	b.WriteString("noun reads as the singular (`librarian notes list`). Options take one dash or two. Every command\n")
	b.WriteString("takes `-json` and `-project=<key>`. Errors go to standard error and the exit code is 1.\n\n")
	b.WriteString("| Command | What it does |\n| --- | --- |\n")
	for _, n := range nouns {
		for _, name := range append([]string{n}, verbsOf(n)...) {
			c, _ := cmds[name]()
			fmt.Fprintf(&b, "| [`%s`](#%s) | %s |\n", name, anchor(name), c.Synopsis())
		}
	}
	for _, n := range nouns {
		for _, name := range append([]string{n}, verbsOf(n)...) {
			c, _ := cmds[name]()
			fmt.Fprintf(&b, "\n## %s\n\n%s.\n\n```text\n%s\n```\n", name, c.Synopsis(), strings.TrimSpace(c.Help()))
		}
	}
	return b.String()
}
