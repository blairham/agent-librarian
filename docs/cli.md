# Command reference

<!-- Generated from the commands' own help by `make docs`. Do not edit by hand. -->

```
librarian <command> [<subcommand>] [options] [args]
```

Commands are noun then verb (`librarian note show`). A bare noun prints its verbs, and a plural
noun reads as the singular (`librarian notes list`). Options take one dash or two. Every command
takes `-json` and `-project=<key>`. Errors go to standard error and the exit code is 1.

| Command | What it does |
| --- | --- |
| [`status`](#status) | Show the numbers of the memory library |
| [`scan`](#scan) | Rebuild the index and digest new transcripts |
| [`audit`](#audit) | Print the numbers and write the dated report folder |
| [`note`](#note) | Read, search, check and flag memory notes |
| [`note check`](#note-check) | Before writing a note: what on file overlaps or may collide |
| [`note flag`](#note-flag) | Add a visible warning line to a note |
| [`note list`](#note-list) | The reading list, most suspect first |
| [`note relink`](#note-relink) | Point links that lead to an archived note at another note |
| [`note restore`](#note-restore) | Bring an archived note back, or undo a distill |
| [`note search`](#note-search) | Search notes; hits carry age, grade and cautions |
| [`note show`](#note-show) | One note: provenance, findings, flags, decisions |
| [`note unflag`](#note-unflag) | Remove flags from a note |
| [`decision`](#decision) | Log a reader's rulings on notes and carry them out |
| [`decision apply`](#decision-apply) | Carry out pending archive, demote, merge and distill rulings |
| [`decision backfill`](#decision-backfill) | Complete older rulings with the checks that had fired |
| [`decision log`](#decision-log) | Log a ruling on a note, with its reason |
| [`decision pending`](#decision-pending) | What apply would do, in full |
| [`decision precision`](#decision-precision) | How often a reader agreed with each check |
| [`proposal`](#proposal) | Turn what sessions left unsaved into notes |
| [`proposal accept`](#proposal-accept) | Write a proposal into memory (backs up first) |
| [`proposal candidates`](#proposal-candidates) | What sessions left unsaved: candidates for a note |
| [`proposal list`](#proposal-list) | The staged proposals, with what the check said |
| [`proposal reject`](#proposal-reject) | Drop a proposal or candidate; it is not listed again |
| [`proposal stage`](#proposal-stage) | Stage a reader's proposed notes, each checked against what is on file |
| [`tool`](#tool) | The tool catalog: which tool for this job |
| [`tool list`](#tool-list) | List the catalog; with a query, which tool for this |
| [`tool summary`](#tool-summary) | Count the catalog and say what to do about it |
| [`tui`](#tui) | Browse the reading list in the terminal |
| [`doctor`](#doctor) | Check the setup |
| [`hook`](#hook) | The write-time hook: advice on a memory write, never a block |
| [`install`](#install) | Put the skill in place; print the hook and MCP settings |
| [`mcp`](#mcp) | Run the read-only MCP server on stdio |
| [`memory`](#memory) | Work on a project's whole memory folder |
| [`memory backup`](#memory-backup) | Tar the project's memory folder into the data folder |
| [`schedule`](#schedule) | Print the entry that runs an offline scan every day |
| [`session`](#session) | Search what was asked in past sessions |
| [`session search`](#session-search) | Search what the user asked, across every session |
| [`session unsaved`](#session-unsaved) | Standing rules and corrections the user gave that no note followed |
| [`sources`](#sources) | List where knowledge sits, by layer |
| [`version`](#version) | Print the version |

## status

Show the numbers of the memory library.

```text
Usage: librarian status [options]

  Show the state of the library from the last scan: notes by type, provenance
  grades, how full MEMORY.md is, findings by check, and what waits for a reader.
  Writes nothing; 'librarian audit' also writes the report folder.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Status Options:

  -checks
    Show how often a reader agreed with each check instead. Same as
    'librarian decision precision'.
```

## scan

Rebuild the index and digest new transcripts.

```text
Usage: librarian scan [options]

  Reload every note, run the checks, rebuild the tool catalog, and digest the
  transcripts that are new or changed since the last scan. A digest outlives
  the transcript it was taken from. Nothing leaves the machine unless -gh or
  -tickets is given.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Scan Options:

  -gh
    Look up the state of referenced pull requests with the gh CLI.

  -tickets
    Look up the state of referenced tickets with the ticketCommand of the
    machine config.

  -no-transcripts
    Skip reading transcripts.

  -scheduled
    Run as the daily schedule does: offline, no configured command, one log
    line, and step aside if another scan is running.
```

## audit

Print the numbers and write the dated report folder.

```text
Usage: librarian audit [options]

  Write reports/<date>/ in the data folder: audit.md, the reading list
  (queue.jsonl), the tool catalog, the pending decisions in full, and the
  lessons sessions left unsaved. Scans first when there is no index yet.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Audit Options:

  -scan
    Scan first even when an index exists.

  -gh
    With that scan, look up pull-request states.
```

## note

Read, search, check and flag memory notes.

```text
Usage: librarian note <subcommand> [options] [args]

  Work with the notes in a project's memory folder: the reading list, one
  note with everything known about it, search, the check to run before
  writing a note, and the warning flags a reader leaves on one.

  'librarian note <file>' is the same as 'librarian note show <file>'.
```

## note check

Before writing a note: what on file overlaps or may collide.

```text
Usage: librarian note check [options] <draft-file | ->

  Check a draft note against the notes on file before writing it. The verdict
  is clear (write it), update-existing (a note on file covers the subject:
  update that one) or read-first (notes on file may collide). New information
  that collides with old must update the old note or be flagged against it.
  "-" reads the draft from standard input.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.
```

## note flag

Add a visible warning line to a note.

```text
Usage: librarian note flag [options] <file> <stale|contradiction|unverified> <text>

  Add a line '> [librarian:<kind> <date>] <text>' at the top of a note. A flag
  warns the next reader; it never changes the claim, and the note keeps the
  age it had. Search shows flags first among a hit's cautions.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.
```

## note list

The reading list, most suspect first.

```text
Usage: librarian note list [options]

  List the notes most likely to be stale, duplicated or contradicted, highest
  score first, each with the action to consider and the findings behind it.
  A note a reader has ruled on stays off the list until someone edits it.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

List Options:

  -top=<n>
    How many notes. Defaults to 20.

  -action=<action>
    Only notes with this suggested action: merge, distill-or-archive,
    verify-against-code, compare, link-or-archive, refresh, split, relabel.

  -check=<check>
    Every note one check (or a check prefix such as 'stale.') names, whatever
    its score. This is how a check on trial is sampled.

  -min=<score>
    Lowest score to list. Defaults to 1, or 0 with -check.
```

## note relink

Point links that lead to an archived note at another note.

```text
Usage: librarian note relink [options] <archived.md> <target.md>

  Point the links that still lead to a note which has left memory at another
  note, once a reader has said where they should go. Only the link target
  changes, so the notes keep their age.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Relink Options:

  -dry-run
    Say what would change and change nothing.
```

## note restore

Bring an archived note back, or undo a distill.

```text
Usage: librarian note restore [options] <file>

  Put a note that 'decision apply' archived back in the memory folder. A note
  that was distilled in place is swapped: the short version goes to the
  archive and the full one returns. The index lines it had are printed, not
  re-inserted: where they go is a judgment.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.
```

## note search

Search notes; hits carry age, grade and cautions.

```text
Usage: librarian note search [options] <query>

  Search the notes. Every hit carries its age, its provenance grade (A: origin,
  evidence and a date; D: nothing to trace) and the cautions known against it:
  stale references, possible contradictions, flags. Treat a hit with cautions
  as a lead to verify, not as a fact. Notes other harnesses hold are searched
  too and marked with their store.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Search Options:

  -k=<n>
    How many hits. Defaults to 8.

  -sessions
    Search what the user asked in past sessions instead. Same as
    'librarian session search'.
```

## note show

One note: provenance, findings, flags, decisions.

```text
Usage: librarian note show [options] <file-or-name>

  Show one note with everything known about it: which session wrote it and
  what the user had asked, the evidence it cites, the findings of the last
  scan, the flags a reader left on it, and the decisions logged about it.
  The note is found by file name, note name, or a distinctive part of either.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Show Options:

  -body
    Also print the note's text.
```

## note unflag

Remove flags from a note.

```text
Usage: librarian note unflag [options] <file> [kind]

  Remove the flags on a note: all of them, or those of one kind.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Unflag Options:

  -text=<part>
    Only the flags whose text contains this.
```

## decision

Log a reader's rulings on notes and carry them out.

```text
Usage: librarian decision <subcommand> [options] [args]

  A reader rules on a note (keep, refresh, merge, distill, demote, archive,
  contradiction) with a reason; the ruling goes into an append-only log.
  archive, demote, merge and distill wait for 'decision apply', which backs up
  the memory folder first. Every change can be traced and undone.
```

## decision apply

Carry out pending archive, demote, merge and distill rulings.

```text
Usage: librarian decision apply [options] [file...]

  Carry out the pending archive, demote, merge and distill rulings, after a
  backup of the memory folder. Name files to carry out only theirs. A note
  edited after it was ruled on is skipped: read it again and rule again.
  'librarian note restore <file>' undoes one.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Apply Options:

  -dry-run
    Say what would be done and change nothing.
```

## decision backfill

Complete older rulings with the checks that had fired.

```text
Usage: librarian decision backfill [options]

  For rulings logged before the checks that fired were recorded, take them
  from the reading list of the latest report on or before the ruling's day.
  The ruling's own line is never rewritten: a backfill line is added.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Backfill Options:

  -dry-run
    Say what would be recorded and record nothing.
```

## decision log

Log a ruling on a note, with its reason.

```text
Usage: librarian decision log [options] <file> <action>
       librarian decision log [options] -batch=<verdicts.json>

  Log a reader's ruling on a note. <action> is one of keep, refresh, merge,
  distill, demote, archive, contradiction, defer, relabel. Every ruling needs
  -reason: it is the provenance of the change. A refresh with -stale and a
  contradiction also write a flag line into the note (a contradiction into
  both notes, so name them in the reason), and a defer writes its date into
  the note's review_after at once.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Log Options:

  -reason=<text>
    Why. Required.

  -evidence=<text>
    What was checked to reach the ruling: a path, a PR, a query.

  -into=<note.md>, -with=<note.md>
    The other note: where a merge or distill puts the lessons, or the note a
    contradiction is with.

  -lessons=<file>
    What survives a merge or distill: a JSON array of strings or of
    {text, alreadyIn}, or plain text with one lesson per line.

  -stale=<claim>
    For refresh: a claim that no longer holds. Repeat for each.

  -until=<YYYY-MM-DD>
    For defer: the work is still in flight; look at the note again on this
    date. Written into the note's review_after.

  -index-line=<text>
    For relabel: the new text of the index line that points at the note, for
    a line that caches a status. It must still link to the note.

  -description=<text>
    For distill: the one-line description the short note should carry.

  -confidence=<high|medium|low>
    How sure the reader is.

  -false-alarm=<check,...>
    Checks that fired on the note and were wrong. Repeatable.

  -batch=<file | ->
    Log a reader's verdicts in one go: a JSON array or one object per line,
    each with file, action, reason (format: methods/M06). "-" reads them from
    standard input.

  -by=<name>
    Who ruled. Defaults to "librarian".
```

## decision pending

What apply would do, in full.

```text
Usage: librarian decision pending [options]

  Show every ruling 'decision apply' has yet to carry out, with its reason,
  its evidence, who links to the note, and for a distill the exact text the
  note would be reduced to. The same text is pending.md in each report.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.
```

## decision precision

How often a reader agreed with each check.

```text
Usage: librarian decision precision [options]

  Of the notes each check nominated and a reader then ruled on, the share
  ruled anything other than keep. From 20 rulings on, a check's weight in the
  score is half its fixed weight and half this share.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.
```

## proposal

Turn what sessions left unsaved into notes.

```text
Usage: librarian proposal <subcommand> [options] [args]

  The reflection pass, the half of memory upkeep that adds:

    candidates  ->  stage (into the data folder)  ->  accept (into memory)  |  reject

  Nothing reaches memory until a proposal is accepted.
```

## proposal accept

Write a proposal into memory (backs up first).

```text
Usage: librarian proposal accept [options] <proposal>

  Put a proposal into memory: a new note with its line in MEMORY.md, or an
  addition to the note it updates. The memory folder is backed up first and
  the acceptance is logged with the prompt the proposal came from. This is the
  only step of the reflection pass that writes to memory. <proposal> is an id,
  a unique prefix of one, a file name, or a candidate id.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Accept Options:

  -into=<note.md>
    Add it to this note instead.

  -new
    Write a new note even when the check said it updates one.
```

## proposal candidates

What sessions left unsaved: candidates for a note.

```text
Usage: librarian proposal candidates [options]

  List what recent sessions left unsaved, each with the prompts around it:
  standing rules and corrections no memory write followed, and sessions that
  read a lot and wrote no note at all. A reader judges each, then stages a
  note with 'proposal stage' or drops it with 'proposal reject'.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Candidates Options:

  -days=<n>
    How far back to look. Defaults to 30.

  -top=<n>
    How many. Defaults to 40.
```

## proposal list

The staged proposals, with what the check said.

```text
Usage: librarian proposal list [options]

  List the proposals waiting for the owner, oldest first, each with the
  verdict of the check it got when it was staged and the prompt it came from.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.
```

## proposal reject

Drop a proposal or candidate; it is not listed again.

```text
Usage: librarian proposal reject [options] <proposal-or-candidate>

  Drop a staged proposal, or a candidate nobody proposed a note for. The
  reason is logged, and the candidate is not listed again.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Reject Options:

  -reason=<text>
    Why. Required.

  -by=<name>
    Who rejected it.
```

## proposal stage

Stage a reader's proposed notes, each checked against what is on file.

```text
Usage: librarian proposal stage [options] <notes.json | ->

  Stage the notes a reader proposes for candidates. The input is a JSON array
  or one object per line, each with candidate (an id from 'proposal
  candidates'), name, description, type (user, feedback, project, reference)
  and body, and optionally file. An entry with "reject": "<reason>" drops its
  candidate instead. Each note is checked against the notes on file, so a
  lesson already on file is staged as an update to that note. Memory is not
  changed.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Stage Options:

  -by=<name>
    Who proposed them, for entries that do not say.
```

## tool

The tool catalog: which tool for this job.

```text
Usage: librarian tool <subcommand> [options] [args]

  The skills, MCP servers, command-line tools, scripts, hooks, rules and
  instruction files on this machine, sorted by what they are for, with
  measured usage and status (unused, duplicate, diverged, error-prone, hot).
```

## tool list

List the catalog; with a query, which tool for this.

```text
Usage: librarian tool list [options] [query]

  List the catalog grouped by intent. With a query, rank the tools that fit
  it: by their own text, by the intent group the words name, and by real use.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

List Options:

  -intent=<intent>
    Only one intent group: observe, build-test, version-control,
    deploy-cloud, perf, security, docs-lookup, plan-design, comms-tracking,
    memory-knowledge, ...

  -kind=<kind>
    Only one kind: skill, mcp-server, cli, script, hook, rule, instructions,
    builtin, agent.

  -status=<status>
    Only tools with this status: unused, duplicate, diverged,
    differs-across-repos, error-prone, hot.

  -top=<n>
    How many. Defaults to 12 with a query, all without.
```

## tool summary

Count the catalog and say what to do about it.

```text
Usage: librarian tool summary [options]

  Count the catalog by kind and intent, and list what to do: diverged or
  duplicate skills, skills and servers never used, error-prone tools, heavily
  used tools no skill mentions, and tools no intent rule reaches.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.
```

## tui

Browse the reading list in the terminal.

```text
Usage: librarian tui [options]

  Browse the reading list: the notes on the left, most suspect first, and the
  selected note with everything known about it on the right. Read-only; rule
  on a note with 'librarian decision log'.

  Keys: up/down or j/k move, pgup/pgdn page, enter shows the note's text,
  q quits.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

TUI Options:

  -top=<n>
    How many notes to load. Defaults to 200.
```

## doctor

Check the setup.

```text
Usage: librarian doctor

  Check what the kit needs: git and gh on the PATH, the harness's folder and
  prompt history, the machine config, the index, whether the last scan is
  late against the transcript retention, the schedule, and each project's repo.
```

## hook

The write-time hook: advice on a memory write, never a block.

```text
Usage: librarian hook < <PreToolUse event>

  Run by the harness before it writes a file (a PreToolUse hook on Write and
  Edit). When the file is a memory note, the draft check runs on the new text
  and its advice is handed back as added context. It never blocks: the exit
  code is always 0, and on any error it prints nothing. 'librarian install'
  prints the settings entry that registers it.
```

## install

Put the skill in place; print the hook and MCP settings.

```text
Usage: librarian install [options]

  Safe to run twice. Writes into the harness's folder and registers nothing:
  the librarian skill, the librarian-reader subagent and the /librarian-pass
  command, and an empty machine config if there is none. A file already there
  that this kit did not write is left alone. The MCP server, the write-time hook and the schedule change the
  harness or the machine, so the entries to add are printed, not written.

Install Options:

  -dry-run
    Say what would be written and write nothing.

  -uninstall
    Remove the skill, subagent and command if they are this version's.
    Settings and data are kept.
```

## mcp

Run the read-only MCP server on stdio.

```text
Usage: librarian mcp

  Serve five read-only tools over MCP on stdio: recall, note,
  check_before_write, find_tool and library_status. It is for harnesses that
  cannot run shell commands; with a shell, the command line composes better
  and adds no tool definitions to the context. Anything that changes memory
  stays in the command line. Register it with:

    claude mcp add --scope user librarian -- librarian mcp
```

## memory

Work on a project's whole memory folder.

```text
Usage: librarian memory <subcommand> [options] [args]

  Work on a project's whole memory folder.
```

## memory backup

Tar the project's memory folder into the data folder.

```text
Usage: librarian memory backup [options]

  Write a dated .tgz of the project's memory folder to backups/ in the data
  folder. 'decision apply' and 'proposal accept' take one by themselves.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.
```

## schedule

Print the entry that runs an offline scan every day.

```text
Usage: librarian schedule [options]

  Print a launchd agent (macOS) or a crontab line (elsewhere) that runs
  'librarian scan -scheduled' once a day, so transcripts are digested before
  the harness deletes them. It is printed, never installed.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Schedule Options:

  -print
    Print only the entry, for redirecting into a file or a crontab.

  -at=<HH:MM>
    Local time of day to run. Defaults to 12:30.

  -format=<launchd|cron>
    Entry format. Defaults to launchd on macOS and cron elsewhere.
```

## session

Search what was asked in past sessions.

```text
Usage: librarian session <subcommand> [options] [args]

  The event log under the notes: every prompt on record, from the harness's
  prompt history and from the digests kept of deleted transcripts.
```

## session search

Search what the user asked, across every session.

```text
Usage: librarian session search [options] <query>

  Search every prompt on record, across all projects.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Search Options:

  -k=<n>
    How many hits. Defaults to 10.
```

## session unsaved

Standing rules and corrections the user gave that no note followed.

```text
Usage: librarian session unsaved [options]

  List what the user said that reads as a standing rule ("from now on",
  "always") or a correction ("no, ..."), in sessions that wrote no note
  within the hour after. 'proposal candidates' shows them with context.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.

Unsaved Options:

  -days=<n>
    How far back to look. Defaults to 30.

  -top=<n>
    How many. Defaults to 30.
```

## sources

List where knowledge sits, by layer.

```text
Usage: librarian sources [options]

  List the places agent knowledge sits on this machine, by layer: what is
  injected into every session, pages, notes, the event log, procedures, and
  scratch. Needs no index.

General Options:

  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.
```

## version

Print the version.

```text
Usage: librarian version
```
