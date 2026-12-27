# AGENTS.md — agent-librarian

A Go port of [gesposito/agent-librarian](https://github.com/gesposito/agent-librarian) (MIT; this port is
Apache-2.0 with upstream's notice in `NOTICE`): memory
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
- **Every `.go` file starts with the two-line SPDX header** (`SPDX-FileCopyrightText: 2026 Blair Hamilton`,
  `SPDX-License-Identifier: Apache-2.0`); the `check-license-headers` pre-commit hook fails without it.
- **Parsers get fuzz targets** (`librarian/parse_fuzz_test.go`): anything that reads a note, a transcript
  line or a shell command. CI's Fuzz job finds every `func FuzzX` and explores on `main` and weekly.

## CI/CD

- **Shared baseline.** CI and release come from [blairham/.github](https://github.com/blairham/.github)'s
  reusable workflows (`go-ci.yml`, `go-release.yml`), pinned by the tag's commit SHA with a `# vX.Y.Z`
  comment. `.golangci.yml`, `.pre-commit-config.yaml`, `.yamllint.yml`, `.gitleaks.toml`,
  `.editorconfig`, `.github/CODEOWNERS`, `.github/renovate.json5`, `codeql.yml` and `scorecard.yml` are
  **rendered by `make sync` in blairham/.github — never edit them here**; change the baseline and re-sync.
- **Linting** runs in the pre-commit hook and CI's Pre-commit job. Do not run golangci-lint by hand.
- **Required checks** report as `CI / <job>`: Pre-commit, Detect changed files, Build and test
  (ubuntu-latest and macos-latest), plus CodeQL's Analyze.
- **Release**: release-please. Every merge to `main` updates the standing `chore(main): release X.Y.Z`
  pull request; merging it tags `vX.Y.Z`, and `release-please.yml` calls `release.yml` → GoReleaser
  (blairham/goreleaser for `homebrew_bottles:`), keyless cosign over `checksums.txt`, SLSA provenance,
  and the bottled `librarian` formula in blairham/homebrew-tap. Never tag by hand. **PR titles are
  Conventional Commits** (`pr-title.yml`, required): the title is the changelog entry and the bump.
  The release App's client ID is the `RELEASE_APP_CLIENT_ID` variable, its key the
  `RELEASE_APP_PRIVATE_KEY` secret; release.yml also passes them to `go-release.yml`, which mints the
  homebrew-tap token from the app (no tap token secret). Releases are batched: merge the release PR when Blair asks.
- **Required checks** also include `PR title`.
