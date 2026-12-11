# AGENTS.md — agent-librarian

A Go port of [gesposito/agent-librarian](https://github.com/gesposito/agent-librarian) (MIT): memory
hygiene (provenance, contradiction checks, pruning) and an intent-grouped tool catalog for coding agents.
One binary, `librarian`, replaces the Bun CLI, the MCP server, the write-time hook script and the
install script.

## Quick reference

| | |
| --- | --- |
| `make build` | `build/librarian` |
| `make test` | `go test -race ./...` |
| `make install` | `go install ./cmd/librarian` |
| `make docs` | regenerate `docs/cli.md` from the commands' help |

## Structure

- `librarian/` — the public code API (package `librarian`). One file per upstream module: `config`,
  `frontmatter`, `memory`, `provenance`, `store` (SQLite + FTS5), `stores` (other harnesses, read-only),
  `transcripts`, `sources`, `catalog`, `checks`, `ledger` (decisions, apply, flags), `reflect`, `api`,
  `scan`, `report`, `schedule`, `hook`.
- `command/` — the CLI, laid out as HashiCorp Nomad's: one type per command and one file per command
  (`note_show.go` is `librarian note show`), each embedding `Meta` (UI, stdin, the general options
  `-json`/`-project`, the lazily loaded config). `commands.go` is the `hashicorp/cli` factory and the
  grouped top-level help; `reference.go` generates `docs/cli.md` from every command's help. Options are parsed with go-flags; help text is hand-written
  Nomad-style, and `command_test.go` fails when an option is missing from its command's help.
  Styling is lipgloss (`style.go`), which goes plain when output is not a terminal; `tui` is bubbletea.
- `cmd/librarian/` — `main`.
- `internal/testfixture/` — the synthetic Claude home every test runs against.
- `assets.go` — embeds what `librarian install` writes into `~/.claude`: the skill (`skills/librarian`),
  the `librarian-reader` subagent (`agents/`) and the `/librarian-pass` command (`commands/`).
- `skills/`, `methods/`, `docs/`, `openspec/` — carried over from upstream.

## Conventions

- **Commands are `noun verb`** (`note show`, `decision log`, `proposal accept`); a bare noun prints its
  verbs, and a plural noun reads as the singular (`tools list`). There are no aliases: the original kit's
  flat names (`decide`, `recall`, `queue`, …) were removed, because an alias that expands to a noun and
  a verb swallows the next word as an argument (`tools list` became a search for "list").
- **A new command** gets its own file and type embedding `Meta`, an entry in `Commands`, and, if it has
  options, an entry in `optionsOf` in `command_test.go`. Then `make docs`: `TestCLIReferenceIsCurrent`
  fails while `docs/cli.md` differs from the commands' help.
- **Data formats stay compatible with upstream.** The index schema, `decisions.jsonl`, `scans.jsonl`,
  `hook.jsonl`, digests and proposal files keep upstream's field names and shapes, so an existing
  `~/.local/share/agent-librarian` should keep working (not yet verified against a real data folder). Timestamps are always `librarian.ISO` (JavaScript's
  `toISOString` form) because they are compared as strings.
- **Regexes go through `jsRe`** (`librarian/re.go`, dlclark/regexp2 in ECMAScript mode). Upstream's
  patterns use lookbehind/lookahead and JavaScript's ASCII `\w`; Go's `regexp` has neither. regexp2
  match indexes are rune offsets, not byte offsets.
- **Pure Go:** `modernc.org/sqlite`, no cgo.
- Tests never touch the real home: `testfixture.Make` (`internal/testfixture`) points every
  `AGENT_LIBRARIAN_*` variable and `HOME` at `t.TempDir()`.
- No check changes a file; memory changes only through explicit commands, each logged with a reason.
