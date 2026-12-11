# agent-librarian

[![CI](https://github.com/blairham/agent-librarian/actions/workflows/ci.yml/badge.svg)](https://github.com/blairham/agent-librarian/actions/workflows/ci.yml)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/blairham/agent-librarian/badge)](https://scorecard.dev/viewer/?uri=github.com/blairham/agent-librarian)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

Memory hygiene and a tool catalog for coding agents. A Go port of
[gesposito/agent-librarian](https://github.com/gesposito/agent-librarian).

Claude Code keeps a memory folder per project (`~/.claude/projects/<key>/memory/`): a `MEMORY.md`
index plus one file per note. Sessions add notes and rarely remove any, so the folder fills with
notes about work that shipped, paths that moved, pull requests that merged, and rules that a newer
note contradicts. `MEMORY.md` also has a load limit, and past it the tail is silently dropped.

`librarian` reads those folders and builds an index. It runs deterministic checks on every note and
ranks the suspect ones into a **reading list**. A reader (you, or Claude) then rules on each note,
and `librarian` carries the rulings out with a backup and a log that can be undone. It changes
nothing on its own.

It also does two related jobs:

- **Reflection:** it finds rules and corrections you gave in past sessions that no note recorded.
- **Tool catalog:** it lists the skills, MCP servers, CLIs, hooks and scripts on the machine, with
  measured usage, and answers "which tool for this job".

## Contents

- [Install](#install)
- [Quick start](#quick-start)
- [Cleaning up memory with Claude: `/librarian-pass`](#cleaning-up-memory-with-claude-librarian-pass)
- [Cleaning up by hand](#cleaning-up-by-hand)
- [Reading `librarian status`](#reading-librarian-status)
- [Verdicts](#verdicts)
- [Coming from memory-prune](#coming-from-memory-prune)
- [Undoing things](#undoing-things)
- [Before writing a note](#before-writing-a-note)
- [Finding what sessions never saved](#finding-what-sessions-never-saved)
- [The tool catalog](#the-tool-catalog)
- [Keeping it running](#keeping-it-running)
- [Command reference](#command-reference)
- [Files and configuration](#files-and-configuration)
- [Development](#development)

## Install

```sh
brew install blairham/tap/librarian
```

or with Go:

```sh
go install github.com/blairham/agent-librarian/cmd/librarian@latest
```

Release archives are signed and carry build provenance; [SECURITY.md](SECURITY.md#verifying-a-release)
shows how to verify them.

From a checkout, `make install` builds the binary into `$(go env GOPATH)/bin`. Set
`INSTALL_DIR=...` to put it elsewhere. asdf's Go sets `GOBIN` to a version folder that is not on
`PATH`, which is why the Makefile does not use `GOBIN`.

Then put the Claude pieces in place:

```sh
librarian install -dry-run   # say what it would write
librarian install            # write it
librarian doctor             # check the setup
```

`install` writes three files into `~/.claude` and registers nothing:

| File | What it is |
| --- | --- |
| `skills/librarian/SKILL.md` | The skill. It tells Claude when to check memory and how to run a pass. |
| `agents/librarian-reader.md` | A read-only subagent that rules on a batch of notes and returns JSON verdicts. |
| `commands/librarian-pass.md` | The `/librarian-pass` slash command, which runs the whole loop. |

Running it again is safe. It updates its own older copies and leaves alone any file it did not
write. `librarian install -uninstall` removes only its own files.

It also *prints*, without applying, three optional settings: the MCP server, the write-time hook
and a daily schedule. Each one changes your harness or your machine, so adding them is your
decision. See [Keeping it running](#keeping-it-running).

## Quick start

```sh
librarian scan -gh     # build the index; -gh looks up pull-request states (leave it out to stay offline)
librarian status       # one row per project: notes, provenance grades, MEMORY.md load, reading list
librarian note list -project=blairham        # the reading list for one project, most suspect first
librarian note show feedback_foo.md -project=blairham -body   # one note, with everything known about it
librarian tui -project=blairham              # browse the reading list in the terminal
```

`-project` takes the harness's folder key (`-Users-me-code-acme`) or any unique part of it
(`acme`). Every command takes `-json`.

## Cleaning up memory with Claude: `/librarian-pass`

The fastest way is to let Claude do the reading. In a Claude Code session, type:

```
/librarian-pass blairham
```

The command then:

1. **Scans** the project with `-gh`.
2. **Takes the reading list** (12 notes by default).
3. **Reads each note** and checks its claims. Do the paths still exist? Did the pull requests merge?
   Does a newer note say otherwise? Up to 12 notes, Claude reads them itself. For more, it splits
   them into batches and hands each to a `librarian-reader` subagent, in parallel.
4. **Logs a verdict per note** with a reason and evidence, through `librarian decision log -batch=-`.
5. **Shows you a table** of the verdicts, the uncertain ones first, **and stops**.

You then look over the verdicts and apply them yourself:

```sh
librarian decision pending -project=blairham          # exactly what apply would do
librarian decision apply -project=blairham -dry-run
librarian decision apply -project=blairham            # or name a few files first to try it
```

`/librarian-pass` is never allowed to run `decision apply`. The command's allowed tools leave it
out, so even if Claude tries, you get a permission prompt.

More forms:

```
/librarian-pass                                      # take the project with the longest reading list
/librarian-pass my-service -top=30                   # a bigger batch
/librarian-pass my-service -check=contradiction.candidate   # work through one kind of finding
```

Outside the slash command, the **librarian skill** fires on its own. When Claude is about to write a
memory note, or recalls one that may be stale, it checks with `librarian note check` and
`librarian note search` first. You can also just ask: "prune my memory for my-service" or "which
of my tools are unused?".

## Cleaning up by hand

The same loop without Claude:

```sh
librarian note list -project=acme                        # what to read
librarian note show project_old_migration.md -project=acme -body
librarian decision log project_old_migration.md archive -project=acme \
    -reason="Migration shipped 2026-09-02 (PR #412 merged); nothing here is used." \
    -evidence="gh pr view 412: MERGED"
librarian decision log feedback_retry.md refresh -project=acme \
    -reason="The retry limit moved" -stale="the limit is in src/queue.ts"
librarian decision pending -project=acme
librarian decision apply -project=acme -dry-run
librarian decision apply -project=acme
```

Narrow the list with `-check=stale.` (one check, or a prefix of checks), `-action=merge`, `-top=N`
or `-min=<score>`. `librarian tui` shows the same list with the note's text beside it
(`j`/`k` move, `enter` shows the text, `J`/`K` scroll it, `q` quits).

## Reading `librarian status`

An example (the numbers are made up):

```
PROJECT  NOTES   A   B    C   D  MEMORY.md  QUEUE  FINDINGS
acme/api   412  12  80  260  60       112%     41       188
acme/web    96   3  20   60  13        64%      9        31
```

- **A–D** is the provenance grade. A note has an A when its origin, evidence and date are all on
  record, and a D when there is nothing to trace it back to.
- **MEMORY.md** is the index's share of the harness's load limit. At 70% it turns yellow, and at
  100% or more it is red, because lines past the limit are never loaded.
- **QUEUE** counts the notes at score 4 or more. That is the reading list worth working through.
- **FINDINGS** counts how many times the checks fired.

Below the table, every project with something to read gets a block. It shows the notes by type,
which notes `MEMORY.md` cannot reach, and a table of checks, each with how many notes it named and
what it means.

`librarian status -checks` (the same as `librarian decision precision`) shows how often readers
agreed with each check. A check that is mostly false alarms deserves less trust.

## Verdicts

| Verdict | When | What apply does |
| --- | --- | --- |
| `keep` | Still true and useful; the finding was a false alarm. | Nothing. The note leaves the list. |
| `refresh` | Worth keeping, but some claims are stale (`-stale=`). | Writes a warning flag into the note at once. |
| `contradiction` | It disagrees with another note (`-with=`). | Flags both notes at once. |
| `distill` | The work is over; a few lessons are worth keeping. | Rewrites the note to its lessons, with a new description. |
| `merge` | Another note covers the same thing (`-into=`). | Moves the unique lessons there and archives this note. |
| `demote` | Keep the note, but drop its line from `MEMORY.md`. | Removes the index line. |
| `archive` | Nothing here is still needed. | Moves the note to the archive and drops its index line. |
| `defer` | Work still in flight (`-until=YYYY-MM-DD`). | Writes `review_after` into the note at once. |
| `relabel` | The note holds, but its index line caches a status (`-index-line=`). | Rewrites that one index line. |

`refresh`, `contradiction` and `defer` only add a remark to the note, so they take effect when they
are logged. The other five wait for `decision apply`, which tars the memory folder into the data folder before
changing anything.

`-false-alarm=<check>` records that a check was wrong about a note, whatever the verdict. That is
what `decision precision` counts.

## Coming from memory-prune

The checks of the `memory-prune` skill and its `check-memory-size.sh` hook are all here, and they
show up on the reading list like any other finding:

| memory-prune | librarian check | Settled by |
| --- | --- | --- |
| `stale`, past `review_after` | `stale.review-after` | `archive`, `distill` or `defer` |
| `stale`, untouched 30+ days | `stale.age` (per type: `staleDays` in the config) | the same; a future `review_after` silences it |
| `stateclaims` in MEMORY.md | `structure.index-state-claim` (MEMORY.md and every sub-index) | `relabel` |
| `namemm` | `structure.name-mismatch` | edit the `name:` |
| `broken` | `structure.dangling-link`, `structure.dangling-wikilink` (names the likely rename) | `note relink`, or edit the link |
| `orphan` | `structure.orphan` | link it from an index, or `archive` |
| `oversize` | `structure.oversized` (`oversizedBytes`) | `distill` |
| `badfm` | `structure.no-frontmatter` (says when text sits above the block) | edit the note |
| `stray` | `structure.stray-file` | move it out |
| `bytes`, `longest`, `index` | `structure.index-budget`, `structure.index-dense`, `structure.index-layer-budget` | demote, archive, or move lines |

To use the hook's limits, put them in `~/.config/agent-librarian/config.json`:

```json
{
  "staleDays": { "project": 30 },
  "oversizedBytes": 6144,
  "indexBudget": { "bytes": 8192, "lineChars": 1200, "layerBytes": 170000 }
}
```

Then `/librarian-pass <project> -check=stale.review-after` (or `-check=structure.`) works through one
category, the way `/memory-prune stale` did. A status word can be the lesson itself ("BLOCKED is not
'needs a rebase'"); the reader marks that a false alarm, and `decision precision` tracks how often it
happens.

## Undoing things

- Every ruling is in an append-only log (`decisions.jsonl` in the data folder) with its reason.
- `librarian note restore <file> -project=...` brings an archived note back, or undoes a distill.
- `librarian note unflag <file> -project=...` removes the flags a refresh or contradiction left.
- `librarian note relink <archived.md> <target.md> -project=...` points links that lead to an archived note at another note.
- `librarian memory backup -project=...` tars the whole memory folder at any time, and
  `decision apply` does it on its own before every change.

## Before writing a note

```sh
librarian note check draft.md -project=acme       # or pipe the draft in: ... note check - -project=acme
librarian note search "retry limit" -project=acme
```

`note check` compares a draft with the notes on file. It reports a note that already says the same
thing, a likely collision with one that says the opposite, and its suggestion: write it, update
the existing note, or merge. The skill makes Claude do this before every memory write. The optional
write-time hook does the same check automatically, and it only advises, never blocks.

## Finding what sessions never saved

Transcripts hold rules and corrections you gave ("no, never retry the payment call") that no note
recorded. `scan` digests transcripts before the harness deletes them (after 30 days by default).

```sh
librarian session unsaved -project=acme          # standing rules and corrections no note followed
librarian session search "deploy" -project=acme  # what you asked, across every session

librarian proposal candidates -project=acme -days=30   # candidates, with the prompts around each
librarian proposal stage notes.json -project=acme      # stage a reader's proposed notes (checked)
librarian proposal list -project=acme
librarian proposal accept <id> -project=acme           # write it into memory (backs up first)
librarian proposal reject <id> -project=acme
```

Nothing reaches memory until a proposal is accepted. You can ask Claude to "reflect on what the
last month's sessions left unsaved", and the skill walks through these steps.

## The tool catalog

```sh
librarian tool list "query a postgres database"   # which tool fits this job, ranked
librarian tool list -status=unused                # also: duplicate, diverged, error-prone, hot
librarian tool list -kind=skill                   # or mcp-server, cli, script, hook, rule, ...
librarian tool summary                            # counts and what to do about them
librarian sources                                 # where knowledge sits on this machine, by layer
```

## Keeping it running

`librarian install` prints these and applies none of them:

- **A daily scan.** `librarian schedule` prints a launchd or cron entry for an offline scan.
  Transcripts expire after about 30 days, so without regular scans their digests are lost.
  `librarian doctor` warns when no schedule is on record.
- **The write-time hook.** It is a `PreToolUse` entry for `~/.claude/settings.json` that runs
  `librarian hook` whenever a session writes into a memory folder, and adds advice from
  `note check`. Ignored for every other file.
- **The MCP server.** `claude mcp add --scope user librarian -- librarian mcp` exposes the read-only
  commands (status, reading list, note info, recall, draft check, tools) for harnesses that cannot
  run shell commands.

## Command reference

`librarian help` lists everything, and `librarian <command> -help` shows a command's options.
Commands are noun-verb, and a bare noun prints its subcommands. Flags take one dash or two
(`-project` and `--project` are the same).

| Command | Does |
| --- | --- |
| `status` | Projects, grades, MEMORY.md load, reading list size. `-checks` for check precision. |
| `scan` | Rebuild the index, run the checks, digest new transcripts. `-gh`, `-tickets`, `-no-transcripts`. |
| `audit` | `status` plus a dated report folder in the data folder. |
| `tui` | Browse the reading list. |
| `note list` | The reading list. `-top`, `-check`, `-action`, `-min`. |
| `note show <file>` | One note: provenance, findings, flags, decisions. `-body` for its text. Also `note <file>`. |
| `note search <query>` | Full-text search; hits carry age, grade and cautions. |
| `note check <draft \| ->` | What on file overlaps or may collide with a draft. |
| `note flag` / `note unflag` | Add or remove a visible warning line. |
| `note restore` / `note relink` | Undo an archive or distill; fix links to archived notes. |
| `decision log` | Log a ruling. `-reason` is required. `-batch=<file \| ->` logs a JSON array of verdicts. |
| `decision pending` | What apply would do, in full. |
| `decision apply [file...]` | Carry out archive, demote, merge and distill. `-dry-run`. |
| `decision precision` | How often readers agreed with each check. |
| `decision backfill` | Complete older rulings with the checks that had fired. |
| `proposal candidates / stage / list / accept / reject` | The reflection pass. |
| `session search` / `session unsaved` | Past prompts, and rules no note followed. |
| `tool list` / `tool summary` | The tool catalog. |
| `memory backup` | Tar a project's memory folder. |
| `sources` | Where knowledge sits, by layer. |
| `doctor` | Check the setup. |
| `install` | Write the skill, subagent and command; print the optional settings. |
| `schedule` | Print the daily scan entry. |
| `mcp` | The read-only MCP server on stdio. |
| `hook` | The write-time hook (reads the harness's hook JSON on stdin). |

A plural noun reads as the singular (`librarian tools list`, `librarian notes`). The original kit's
single-word names (`queue`, `recall`, `decide`, `apply`, …) are gone; [docs/cli.md](docs/cli.md) has
every command's full help, generated from the binary.

## Files and configuration

| Path | What | Override |
| --- | --- | --- |
| `~/.claude` | Claude home: memory folders, transcripts, prompt history | `AGENT_LIBRARIAN_CLAUDE_HOME` |
| `~/.config/agent-librarian/config.json` | Machine config: project-to-repo mapping, script folders, intents | `AGENT_LIBRARIAN_CONFIG` |
| `~/.local/share/agent-librarian` | Index, decision log, scan log, digests, proposals, backups, reports | `AGENT_LIBRARIAN_DATA` |

The index is SQLite with full-text search. Transcripts and the Codex store are read-only. Memory
folders change only through `decision apply`, `proposal accept`, the flag and restore commands, and
`decision log` for refresh and contradiction flags.

The data formats keep upstream's shapes, so a data folder written by the TypeScript version should
work with this one. That has not yet been tried on a real data folder.

## Further reading

- `docs/`: getting started, concepts, configuration, CLI, MCP, API and troubleshooting. `cli.md` is
  generated from the commands' help (`make docs`). The others were written for the original
  TypeScript kit: the command names are current, but install steps and source paths still describe
  that version.
- `methods/`: the method behind each piece (M01–M13), such as how the checks were validated and
  how a librarian pass works.
- The Go API is the `librarian` package (`librarian.LoadConfig`, `GetStatus`, `Queue`, `Recall`,
  `CheckDraft`, `Decide`, `ApplyDecisions`, …). The CLI, the MCP server and the hook are thin
  wrappers around it.

## Development

```sh
make build      # build/librarian
make install    # into $(go env GOPATH)/bin
make test       # go test -race ./...
make check      # vet + test (what CI runs; push and read CI rather than running it locally)
make docs       # regenerate docs/cli.md after changing a command
```

The layout follows HashiCorp Nomad. There is one file per command in `command/`, each embedding
`Meta` for the shared flags and output, and `Commands()` is the factory. `AGENTS.md` has the
checklist for adding a command. Tests run against a synthetic Claude home in
`internal/testfixture` and never touch the real one. [CONTRIBUTING.md](CONTRIBUTING.md) has the rules
for a pull request.

## License

Apache-2.0. See [LICENSE](LICENSE). agent-librarian is a port of
[gesposito/agent-librarian](https://github.com/gesposito/agent-librarian), which is MIT-licensed;
its notice is kept in [NOTICE](NOTICE).
