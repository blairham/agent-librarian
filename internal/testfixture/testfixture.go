// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package testfixture builds a made-up Claude home for tests. Nothing in it comes from a real memory.
package testfixture

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// Now is a fixed "today" so ages in the fixture never drift.
// Now is a fixed "today" so ages in the fixture never drift.
var Now = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

// Project is the fixture's one project key.
const Project = "-fixture-repo"

// The transcript records below share these keys and values with the harness's JSONL.
const (
	jUser      = "user"
	jAssistant = "assistant"
	jTimestamp = "timestamp"
	jMessage   = "message"
	jRole      = "role"
	jContent   = "content"
	jToolUse   = "tool_use"
	jName      = "name"
	jInput     = "input"
)

// Fixture is where the made-up home lives.
type Fixture struct {
	Home, ClaudeHome, DataDir, Repo, Memory, ConfigPath string
	Cfg                                                 librarian.Config
}

func daysAgo(n int) time.Time { return Now.Add(-time.Duration(n) * 24 * time.Hour) }

func writeFile(t testing.TB, path, text string, ageDays ...int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if len(ageDays) > 0 {
		at := daysAgo(ageDays[0])
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

func fixtureNote(name, typ, description, body, extra string) string {
	return "---\nname: " + name + "\ndescription: " + description + "\nmetadata: \n  node_type: memory\n  type: " + typ + "\n" + extra + "---\n\n" + body + "\n"
}

func jsonLinesOf(t testing.TB, rows []map[string]any) string {
	t.Helper()
	var b strings.Builder
	for _, r := range rows {
		j, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(j)
		b.WriteByte('\n')
	}
	return b.String()
}

// Make builds a made-up Claude home with one project. Every note exists to trip (or pass) one
// check; none of the text comes from a real memory. The environment points the kit at it, so a test never
// reads the real home folder.
func Make(t testing.TB) *Fixture {
	t.Helper()
	home := t.TempDir()
	f := &Fixture{
		Home:       home,
		ClaudeHome: filepath.Join(home, ".claude"),
		DataDir:    filepath.Join(home, "data"),
		Repo:       filepath.Join(home, "repo"),
		ConfigPath: filepath.Join(home, "config.json"),
	}
	f.Memory = filepath.Join(f.ClaudeHome, "projects", Project, "memory")
	t.Setenv("HOME", home)
	t.Setenv("AGENT_LIBRARIAN_HOME", home)
	t.Setenv("AGENT_LIBRARIAN_CONFIG", f.ConfigPath)
	t.Setenv("AGENT_LIBRARIAN_DATA", f.DataDir)
	t.Setenv("AGENT_LIBRARIAN_CLAUDE_HOME", f.ClaudeHome)

	writeFile(t, filepath.Join(f.Repo, "src", "here.ts"), "export const here = 1;\n")
	writeFile(t, filepath.Join(f.Repo, "README.md"), "# fixture\n")
	cfgJSON, _ := json.Marshal(map[string]any{
		"projects": map[string]any{Project: map[string]any{"repo": f.Repo}},
		"intents":  []any{map[string]any{"intent": "build-test", "kind": "cli", "match": `^acme(?:\s|$)`}},
	})
	writeFile(t, f.ConfigPath, string(cfgJSON))

	m := f.Memory
	writeFile(
		t,
		filepath.Join(m, "index_queue.md"),
		"# Queue notes\n\n- [retry limit](reference_retry_limit.md)\n- [retry limit, later](reference_retry_limit_v2.md)\n",
		1,
	)
	writeFile(
		t,
		filepath.Join(m, "reference_cache_key.md"),
		fixtureNote(
			"cache-key",
			"reference",
			"How the build cache key is derived",
			"Verified 2026-11-20. The cache key hashes `src/here.ts` and the lockfile. See #1200 and ACME-42.",
			"  originSessionId: sess-a\n  modified: 2026-11-20T10:00:00.000Z\n",
		),
		14,
	)
	writeFile(
		t,
		filepath.Join(m, "reference_flaky_test.md"),
		fixtureNote(
			"flaky-test",
			"reference",
			"The widget test fails when run alone",
			"The widget suite in `src/gone.ts` and `src/also-gone.ts` fails when run alone. Checked 2026-06-01.",
			"",
		),
		186,
	)
	writeFile(
		t,
		filepath.Join(m, "project_launch.md"),
		fixtureNote(
			"launch",
			"project",
			"Launch checklist for the widget release",
			"The rollout is in progress and #1300 is still open. Next step: flip the gate. Worktree at `.claude/worktrees/launch`.\n\nACME-77.",
			"",
		),
		90,
	)
	writeFile(
		t,
		filepath.Join(m, "feedback_no_force_push.md"),
		fixtureNote(
			"no-force-push",
			"feedback",
			"Never force push a shared branch",
			"Never force push a shared branch.\n\n**Why:** it dropped a colleague's commits on 2026-10-02.\n**How to apply:** use a new commit.",
			"",
		),
		60,
	)
	writeFile(
		t,
		filepath.Join(m, "reference_retry_limit.md"),
		fixtureNote(
			"retry-limit",
			"reference",
			"Queue retry limit",
			"The queue retries a job 3 times, set in ACME-90 by #1410 and #1411. Measured 2026-09-01.",
			"",
		),
		94,
	)
	writeFile(
		t,
		filepath.Join(m, "reference_retry_limit_v2.md"),
		fixtureNote(
			"retry-limit-later",
			"reference",
			"Queue retry limit after the incident",
			"The queue retries a job 5 times since #1410 and #1411 were reworked under ACME-90. The earlier note saying 3 is superseded. Measured 2026-11-25.",
			"",
		),
		9,
	)
	writeFile(
		t,
		filepath.Join(m, "project_orphan.md"),
		fixtureNote(
			"orphan",
			"project",
			"A note nothing links to",
			"Nothing links here. Decided on 2026-08-01 to skip the migration.",
			"",
		),
		120,
	)
	twin := "The importer reads the manifest, validates every row against the schema, writes rejected rows to the quarantine table, and retries the batch once before paging the owner about the importer failure."
	writeFile(
		t,
		filepath.Join(m, "reference_importer_a.md"),
		fixtureNote("importer-a", "reference", "How the importer handles bad rows", twin+" Seen 2026-11-01.", ""),
		30,
	)
	writeFile(
		t,
		filepath.Join(m, "reference_importer_b.md"),
		fixtureNote("importer-b", "reference", "Importer behavior on bad rows", twin+" Seen 2026-11-02.", ""),
		29,
	)
	writeFile(t, filepath.Join(m, "reference_bare.md"), "No frontmatter here, and no claim that can be traced.\n", 20)
	// Linked from the index so the fixture has no stray orphans beyond the intended one.
	writeFile(
		t,
		filepath.Join(m, "index_misc.md"),
		"# Misc\n\n- [importer a](reference_importer_a.md)\n- [importer b](reference_importer_b.md)\n- [bare](reference_bare.md)\n",
		1,
	)
	writeFile(t, filepath.Join(m, "MEMORY.md"), strings.Join([]string{
		"- Build: [cache key](reference_cache_key.md), [flaky test](reference_flaky_test.md), [old launch](project_launch.md)",
		"- Queue: see [index_queue.md](index_queue.md)",
		"- Style: [no force push](feedback_no_force_push.md)",
		"- Misc: see [index_misc.md](index_misc.md)",
	}, "\n")+"\n")

	// One transcript: a prompt, a shell call that fails, a skill load, an MCP call, and a write to memory.
	ts := func(h, mi int) string { return librarian.ISO(time.Date(2026, 11, 20, h, mi, 0, 0, time.UTC)) }
	lines := []map[string]any{
		{"type": "ai-title", "aiTitle": "Trace the cache key", "sessionId": "sess-a"},
		{
			"type":      jUser,
			jTimestamp:  ts(9, 0),
			"cwd":       f.Repo,
			"sessionId": "sess-a",
			jMessage: map[string]any{
				jRole:    jUser,
				jContent: "from now on always check the cache key before blaming the test",
			},
		},
		{
			"type":      jAssistant,
			jTimestamp:  ts(9, 1),
			"sessionId": "sess-a",
			jMessage: map[string]any{
				jRole: jAssistant,
				jContent: []any{
					map[string]any{
						"type": jToolUse,
						"id":   "t1",
						jName:  "Bash",
						jInput: map[string]any{"command": "cd repo && acme test --watch | head -5; TOKEN=secret gh pr view 1200"},
					},
				},
			},
		},
		{
			"type":      jUser,
			jTimestamp:  ts(9, 2),
			"sessionId": "sess-a",
			jMessage: map[string]any{
				jRole:    jUser,
				jContent: []any{map[string]any{"type": "tool_result", "tool_use_id": "t1", "is_error": true, jContent: "boom"}},
			},
		},
		{
			"type":      jAssistant,
			jTimestamp:  ts(9, 3),
			"sessionId": "sess-a",
			jMessage: map[string]any{jRole: jAssistant, jContent: []any{
				map[string]any{"type": jToolUse, "id": "t2", jName: "Skill", jInput: map[string]any{"skill": "unit-testing"}},
				map[string]any{
					"type": jToolUse,
					"id":   "t3",
					jName:  "mcp__tracker__get_issue",
					jInput: map[string]any{"id": "ACME-42"},
				},
			}},
		},
		{
			"type":      jAssistant,
			jTimestamp:  ts(9, 30),
			"sessionId": "sess-a",
			jMessage: map[string]any{
				jRole: jAssistant,
				jContent: []any{
					map[string]any{
						"type": jToolUse,
						"id":   "t4",
						jName:  "Write",
						jInput: map[string]any{"file_path": filepath.Join(m, "reference_cache_key.md"), jContent: "x"},
					},
				},
			},
		},
		{
			"type":      jUser,
			jTimestamp:  ts(11, 0),
			"cwd":       f.Repo,
			"sessionId": "sess-a",
			jMessage:    map[string]any{jRole: jUser, jContent: "no, never retry the importer more than once"},
		},
		{
			"type":      "api-request-blob",
			"sessionId": "sess-a",
			jMessage: map[string]any{
				jRole: jAssistant,
				jContent: []any{
					map[string]any{
						"type": jToolUse,
						"id":   "dup",
						jName:  "Bash",
						jInput: map[string]any{"command": "ignored copy"},
					},
				},
			},
		},
	}
	writeFile(t, filepath.Join(f.ClaudeHome, "projects", Project, "sess-a.jsonl"), jsonLinesOf(t, lines))
	ms := func(s string) int64 { return librarian.MustTime(s).UnixMilli() }
	writeFile(t, filepath.Join(f.ClaudeHome, "history.jsonl"), jsonLinesOf(t, []map[string]any{
		{
			"display":   "from now on always check the cache key before blaming the test",
			jTimestamp:  ms(ts(9, 0)),
			"project":   f.Repo,
			"sessionId": "sess-a",
		},
		{
			"display":   "no, never retry the importer more than once",
			jTimestamp:  ms(ts(11, 0)),
			"project":   f.Repo,
			"sessionId": "sess-a",
		},
	}))
	writeFile(
		t,
		filepath.Join(f.Repo, ".claude", "skills", "unit-testing", "SKILL.md"),
		"---\nname: unit-testing\ndescription: How to write and run unit tests here\n---\n\nRun acme test.\n",
	)
	writeFile(
		t,
		filepath.Join(f.Repo, ".cursor", "skills", "unit-testing", "SKILL.md"),
		"---\nname: unit-testing\ndescription: How to write and run unit tests here\n---\n\nRun acme test, an older wording.\n",
	)
	writeFile(
		t,
		filepath.Join(f.Repo, ".claude", "skills", "never-used", "SKILL.md"),
		"---\nname: never-used\ndescription: Deploy the widget to the cloud\n---\n",
	)

	cfg, err := librarian.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	f.Cfg = cfg
	return f
}

// Scanned builds the fixture and scans it at the fixed "today".
func Scanned(t testing.TB) *Fixture {
	t.Helper()
	f := Make(t)
	if _, err := librarian.Scan(f.Cfg, librarian.ScanOptions{Now: Now}); err != nil {
		t.Fatal(err)
	}
	return f
}

func FindingChecks(t testing.TB, f *Fixture, file string) []string {
	t.Helper()
	rows, err := librarian.FindingsFor(f.Cfg, Project, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		if r.File == file {
			out = append(out, r.Check)
		}
	}
	return out
}
