---
description: Run a librarian pass over a project's memory — read the notes on the reading list, rule on each, stop before anything changes
argument-hint: "[project] [-top=N] [-check=<check>]"
allowed-tools: Bash(librarian status:*), Bash(librarian scan:*), Bash(librarian note list:*), Bash(librarian note show:*), Bash(librarian note search:*), Bash(librarian decision log:*), Bash(librarian decision pending:*), Bash(gh pr view:*), Bash(git log:*), Bash(git show:*), Read, Grep, Glob, Task, Agent
---

Run a librarian pass, following the librarian skill. Arguments: `$ARGUMENTS`.

1. **Choose the project.** If the arguments name one, use it as `-project=<it>`. Otherwise run
   `librarian status` and take the project at the top of its table with notes on its reading list
   (the QUEUE column), and say which one you picked.
2. **Scan.** `librarian scan -gh -project=<key>`. If `librarian status` warns that the scan is late,
   say so.
3. **Take the reading list.** `librarian note list -project=<key> -json -top=<N>` (default 12). With
   `-check=<check>` in the arguments, list that check's notes instead (`-check=<check>`): that is how to
   work through, say, `contradiction.candidate`, `stale.review-after` or `structure.index-state-claim`. If the list is empty, say so and stop.
4. **Read.** For up to 12 notes, read them yourself following the librarian skill. For more, split the
   list into batches of 8 to 12 and hand each batch to a `librarian-reader` subagent, in parallel,
   with the project key and the file names. Each returns a JSON array of verdicts. Check every array
   before you use it: one verdict per file you sent, each with an action and a reason. Send back any
   batch that is missing files or reasons.
5. **Log.** Join all verdicts into one JSON array and pipe it in, so no file is left behind:
   `librarian decision log -project=<key> -batch=- <<'EOF'` … `EOF`. Contradictions and refreshes
   write their flags into the notes now; that is expected.
6. **Show, then stop.** Run `librarian decision pending -project=<key>` and give the user:
   - a table of the verdicts: note, verdict, confidence, one-line reason;
   - the notes a reader was unsure about (`confidence: low`), first;
   - which checks were most often named false alarms;
   - the command to carry the changes out: `librarian decision apply -project=<key> -dry-run`, then
     without `-dry-run`.

   **Do not run `librarian decision apply`.** It rewrites and moves notes, and that is the user's call;
   it is left out of this command's allowed tools, so it asks for permission even if you try.
   If they say to apply, run it with `-dry-run` first, show the result, then apply; and prefer naming
   the first few files (`librarian decision apply -project=<key> <file>`) so they can look at the result.
