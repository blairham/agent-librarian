<!--
Explain the why. The diff already says what.
Nothing but an explicit command may change a memory file, and every such
change is backed up and logged; data formats stay compatible with upstream
(CONTRIBUTING.md). A changed command needs `make docs` committed with it.
-->

## What this changes



## Why



## How it was verified

<!--
Tests are the usual answer. A bug fix comes with the test that would have
caught it; anything that parses a note, a transcript or a command has a
fuzz target.
-->



---

- [ ] I have signed the CLA (see CLA.md)
- [ ] The title is a Conventional Commit (`feat:`, `fix:`, `feat!:`, `docs:` …) — it becomes the changelog entry

Closes #
