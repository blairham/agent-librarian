# Changelog

All notable changes to agent-librarian are recorded here. A release's notes are its section here.
From the release after 0.0.0 on, release-please writes each section from the Conventional Commit
titles of the pull requests it carries (see CONTRIBUTING.md); edit a title, not this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project
adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Pre-stable releases (`v0.x.y`)
make no API-stability promise.

## [0.1.0](https://github.com/blairham/agent-librarian/compare/v0.0.0...v0.1.0) (2026-12-25)


### Added

* **release:** host the homebrew bottles on GitHub Packages ([#10](https://github.com/blairham/agent-librarian/issues/10)) ([fc80b3a](https://github.com/blairham/agent-librarian/commit/fc80b3ab30a339a0778686fe222b38153aaa2c27))


### Fixed

* **schedule:** stop padding every line of the printed entry ([#6](https://github.com/blairham/agent-librarian/issues/6)) ([a4ece74](https://github.com/blairham/agent-librarian/commit/a4ece7476567b9e440df3a6143f5f6c4eadd6ad6))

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

[0.0.0]: https://github.com/blairham/agent-librarian/releases/tag/v0.0.0
