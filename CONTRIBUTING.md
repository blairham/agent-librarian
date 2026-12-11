# Contributing

Thank you for considering a contribution. Please read the two rules below before opening a pull
request -- both are non-negotiable.

## 1. Memory changes only when someone asks, and never without a way back

librarian reads people's agent memory and session transcripts. A change that lets a check, a scan,
the MCP server or the write-time hook modify a memory file will not be merged. Neither will one
that lets an explicit command change a note without a backup and a log entry, or that sends
anything off the machine without a flag asking for it. The index schema and the data folder's
files keep upstream's formats ([`AGENTS.md`](AGENTS.md)), so a change to them needs a design
discussion in an issue first. See [`SECURITY.md`](SECURITY.md) for the trust model.

## 2. The Contributor License Agreement

Contributions require a signed CLA; the text is in [`CLA.md`](CLA.md).

**Why.** The project may need to offer different licensing terms in future. That is only possible
if one party can license the whole work, and copyright in a contribution stays with its author
unless licensed onward.

The CLA does **not** take your copyright. You keep it; you grant a license broad enough to include
sublicensing, and you affirm the work is your own -- including that no employer holds rights to it.

## Practical

- Open an issue before a large change, so the design can be agreed first.
- Work on a branch and open a pull request against `main`. Pull requests are squash-merged.
- Commit messages explain the **why**, not a restatement of the diff.
- Commits must be signed.
- Every `.go` file carries the two-line SPDX header; the pre-commit hook fails without it.
- A new or changed command needs `make docs`: `docs/cli.md` is generated from the commands' help,
  and `TestCLIReferenceIsCurrent` fails while it is out of date.
- `pre-commit install` once per checkout. The hooks format, lint and scan for secrets on every
  commit; never bypass them with `--no-verify`.
- `go test -race ./...` must pass, and must never touch your real `~/.claude` or data folder: use
  `internal/testfixture`, which points `HOME` and every `AGENT_LIBRARIAN_*` variable at
  `t.TempDir()`. **New functionality comes with tests in the same pull request.** A bug fix comes
  with the test that would have caught it. Anything that parses a note, a transcript or a command
  has a fuzz target.
- Add a line under `## [Unreleased]` in [`CHANGELOG.md`](CHANGELOG.md) for anything a user would
  notice.

## Releases

A release is a `vX.Y.Z` tag on `main`. Before tagging, move `[Unreleased]` in `CHANGELOG.md` under
`## [X.Y.Z] - <date>`: the release workflow publishes that section as the release notes and fails
when it is missing. The tag runs `.github/workflows/release.yml`, which builds, signs and attests
the archives and updates the Homebrew formula.

Please also read the [Code of Conduct](CODE_OF_CONDUCT.md). Security issues go through
[SECURITY.md](SECURITY.md), never a public issue.
