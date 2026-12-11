// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

// IndexFile is the memory index the harness loads every session.
const IndexFile = "MEMORY.md"

// KindNote is a memory file that is a note, as opposed to an index.
const KindNote = "note"

// Words the index, the decision log and the catalog share.
const (
	eventDecide = "decide"

	kindBuiltin      = "builtin"
	kindMCPServer    = "mcp-server"
	kindInstructions = "instructions"

	detailBytes = "bytes"
	detailKind  = "kind"
	detailScore = "score"

	intentMetaAgent = "meta-agent"
)
