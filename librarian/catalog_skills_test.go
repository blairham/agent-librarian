// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/blairham/agent-librarian/internal/testfixture"
	"github.com/blairham/agent-librarian/librarian"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func skill(name, body string) string {
	return "---\nname: " + name + "\ndescription: the " + name + " skill\n---\n\n" + body + "\n"
}

func skillEntries(t *testing.T, f *testfixture.Fixture) map[string]librarian.ToolEntry {
	t.Helper()
	out := map[string]librarian.ToolEntry{}
	for _, e := range librarian.BuildCatalog(f.Cfg, librarian.AggregateUsage(nil)) {
		if e.Kind == "skill" {
			out[e.Name] = e
		}
	}
	return out
}

// A copy that only sends the reader to another copy of the same skill is a pointer: it is listed
// among the locations but never compared, so it cannot make the skill look diverged.
func TestSkillPointerCopiesAreNotVersions(t *testing.T) {
	f := testfixture.Make(t)
	r := f.Repo

	// The Codex stub shape: a relative markdown link to the Claude copy.
	write(
		t,
		filepath.Join(r, ".claude/skills/linked/SKILL.md"),
		skill("linked", "Run `.claude/skills/linked/run.sh`, then read the output."),
	)
	write(
		t,
		filepath.Join(r, ".agents/skills/linked/SKILL.md"),
		skill("linked", "Read [the shared procedure](../../../.claude/skills/linked/SKILL.md) and follow it."),
	)

	// The other direction, and a link to the folder rather than the file.
	write(t, filepath.Join(r, ".agents/skills/reverse/SKILL.md"), skill("reverse", "The whole procedure, written out."))
	write(
		t,
		filepath.Join(r, ".claude/skills/reverse/SKILL.md"),
		skill("reverse", "Follow [the canonical copy](../../../.agents/skills/reverse/)."),
	)

	// A code span naming the other copy's folder, as the workspace-root pointers write it.
	write(t, filepath.Join(r, ".claude/skills/spanned/SKILL.md"), skill("spanned", "The whole procedure, written out."))
	write(
		t,
		filepath.Join(r, ".cursor/skills/spanned/SKILL.md"),
		skill("spanned", "This is a pointer. The real skill lives at `.claude/skills/spanned/`."),
	)

	// Two full copies that only mention their own scripts: still two versions.
	write(t, filepath.Join(r, ".claude/skills/forked/SKILL.md"), skill("forked", "Run `.claude/skills/forked/run.sh`."))
	write(
		t,
		filepath.Join(r, ".agents/skills/forked/SKILL.md"),
		skill("forked", "Run `.agents/skills/forked/run.sh`, an older wording."),
	)

	// Each points at the other: neither can be the real one, so both are compared.
	write(
		t,
		filepath.Join(r, ".claude/skills/cycle/SKILL.md"),
		skill("cycle", "See [the other](../../../.agents/skills/cycle/SKILL.md)."),
	)
	write(
		t,
		filepath.Join(r, ".agents/skills/cycle/SKILL.md"),
		skill("cycle", "See [the other](../../../.claude/skills/cycle/SKILL.md), reworded."),
	)

	got := skillEntries(t, f)
	for _, name := range []string{"linked", "reverse", "spanned"} {
		e := got[name]
		if slices.Contains(e.Status, "diverged") || slices.Contains(e.Status, "duplicate") {
			t.Errorf("%s: one copy is a pointer to the other, want neither diverged nor duplicate, got %v", name, e.Status)
		}
		if len(e.Locations) != 2 || e.Detail["pointers"] != 1 || e.Detail["versions"] != 1 {
			t.Errorf("%s: want 2 locations, 1 pointer, 1 version, got %v %v", name, e.Locations, e.Detail)
		}
	}
	for _, name := range []string{"forked", "cycle"} {
		if e := got[name]; !slices.Contains(e.Status, "diverged") {
			t.Errorf("%s: two differing full copies, want diverged, got %v %v", name, e.Status, e.Detail)
		}
	}
}

// Only the installed version of a plugin is loaded, so an older version left in the cache is not a
// second copy of its skills.
func TestPluginSkillsComeFromTheInstalledVersion(t *testing.T) {
	f := testfixture.Make(t)
	cache := filepath.Join(f.ClaudeHome, "plugins/cache/market/chat")
	write(t, filepath.Join(cache, "1.0.0/skills/chat-search/SKILL.md"), skill("chat-search", "The old wording."))
	write(t, filepath.Join(cache, "2.0.0/skills/chat-search/SKILL.md"), skill("chat-search", "The new wording."))

	// With no install record, every cached version is read, as before.
	if e := skillEntries(t, f)["chat-search"]; !slices.Contains(e.Status, "diverged") {
		t.Fatalf("without installed_plugins.json the whole cache is read: want diverged, got %v", e.Status)
	}

	installed := filepath.Join(cache, "2.0.0")
	write(t, filepath.Join(f.ClaudeHome, "plugins/installed_plugins.json"),
		`{"version": 2, "plugins": {"chat@market": [{"scope": "user", "installPath": "`+installed+`", "version": "2.0.0"}]}}`)
	e := skillEntries(t, f)["chat-search"]
	if slices.Contains(e.Status, "diverged") || len(e.Locations) != 1 || !strings.Contains(e.Locations[0], "2.0.0") {
		t.Errorf("want only the installed 2.0.0 copy, got %v %v", e.Status, e.Locations)
	}
}
