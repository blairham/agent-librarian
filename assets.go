// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package agentlibrarian holds the files the binary carries with it and `librarian install` puts in
// the harness's folder: the skill an agent follows, the reader subagent of a librarian pass, and the
// slash command that runs one.
package agentlibrarian

import "embed"

// Assets are the skill, the subagent and the slash command, at their paths in this repo.
//
//go:embed skills/librarian/SKILL.md agents/librarian-reader.md commands/librarian-pass.md
var Assets embed.FS

// Asset is one file `librarian install` writes into the harness's folder.
type Asset struct {
	// Source is its path in Assets.
	Source string
	// Target is its path under the harness's folder (~/.claude).
	Target string
	// Marker is a line only this kit's file has: an older copy carrying it is ours to update.
	Marker string
}

// Installed lists what `librarian install` writes.
var Installed = []Asset{
	{Source: "skills/librarian/SKILL.md", Target: "skills/librarian/SKILL.md", Marker: "name: librarian\n"},
	{Source: "agents/librarian-reader.md", Target: "agents/librarian-reader.md", Marker: "name: librarian-reader\n"},
	{
		Source: "commands/librarian-pass.md",
		Target: "commands/librarian-pass.md",
		Marker: "Run a librarian pass, following the librarian skill.",
	},
}
