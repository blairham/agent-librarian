# Changelog

All notable changes to agent-librarian are recorded here. The release workflow publishes a tag's
section as that GitHub release's notes, and fails a release whose section is missing: before
tagging, move `[Unreleased]` under `## [X.Y.Z] - <date>`.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Pre-stable releases (`v0.x.y`)
make no API-stability promise.

## [Unreleased]

## [0.0.0] - 2026-12-11

### Added

- A Go port of [gesposito/agent-librarian](https://github.com/gesposito/agent-librarian): one
  `librarian` binary in place of the Bun CLI, the MCP server, the write-time hook script and the
  install script, reading and writing the same data folder.
- `docs/cli.md` is generated from the commands' own help (`make docs`).

### Changed

- Commands are `noun verb` only; the original kit's flat aliases are gone, because an alias that
  expanded to a noun and a verb swallowed the next word (`tools list` searched for "list").
- Licensed under Apache-2.0; upstream's MIT notice is kept in `NOTICE`.

### Fixed

- A project whose folder was deleted kept its notes and findings in the index, and `status` kept
  listing it, however often you rescanned. A scan now drops it.
- A note whose frontmatter block is empty (`---` then `---`) crashed the scan.

[Unreleased]: https://github.com/blairham/agent-librarian/compare/v0.0.0...HEAD
[0.0.0]: https://github.com/blairham/agent-librarian/releases/tag/v0.0.0
