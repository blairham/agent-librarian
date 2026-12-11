// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/blairham/agent-librarian/internal/testfixture"
	"github.com/blairham/agent-librarian/librarian"
)

func TestScanFixtureEndToEnd(t *testing.T) {
	f := testfixture.Scanned(t)

	want := map[string][]string{
		"reference_flaky_test.md":     {"stale.missing-path", "stale.age"},
		"project_launch.md":           {"stale.worktree-gone", "stale.volatile-language", "stale.age"},
		"project_orphan.md":           {"structure.orphan"},
		"reference_importer_a.md":     {"duplicate.near"},
		"reference_bare.md":           {"structure.no-frontmatter"},
		"reference_retry_limit_v2.md": {"contradiction.candidate"},
	}
	for file, checks := range want {
		got := strings.Join(testfixture.FindingChecks(t, f, file), " ")
		for _, c := range checks {
			if !strings.Contains(got, c) {
				t.Errorf("%s: want %s among findings, got %q", file, c, got)
			}
		}
	}
	// A note that cites a path still in the repo must not be called stale for it.
	if got := strings.Join(
		testfixture.FindingChecks(t, f, "reference_cache_key.md"),
		" ",
	); strings.Contains(
		got,
		"stale.missing-path",
	) {
		t.Errorf("reference_cache_key.md: src/here.ts exists, got %q", got)
	}

	hits, err := librarian.Recall(f.Cfg, "importer bad rows", librarian.RecallOptions{Now: testfixture.Now})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 || !strings.HasPrefix(hits[0].File, "reference_importer") {
		t.Fatalf("recall: want an importer note first, got %+v", hits)
	}

	n, err := librarian.GetNoteInfo(f.Cfg, "reference_cache_key.md", "", testfixture.Now)
	if err != nil || n == nil {
		t.Fatalf("note info: %v %v", n, err)
	}
	if n.Provenance.Origin == nil || n.Provenance.Origin.Session != "sess-a" || n.Provenance.Grade != "A" {
		t.Errorf("cache key provenance: got %+v", n.Provenance)
	}

	tools, err := librarian.Tools(f.Cfg, librarian.ToolFilter{})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]librarian.ToolEntry{}
	for _, e := range tools {
		byID[e.ID] = e
	}
	if e := byID["cli:acme"]; e.ID != "" {
		t.Errorf("cli:acme is used once in one session and must not be catalogued: %+v", e)
	}
	if e := byID["skill:unit-testing"]; !slices.Contains(e.Status, "diverged") {
		t.Errorf("unit-testing has two differing copies in one repo: want diverged, got %+v", e.Status)
	}
	if e := byID["skill:never-used"]; !slices.Contains(e.Status, "unused") {
		t.Errorf("never-used: want unused, got %+v", e.Status)
	}
	if e := byID["tool:Bash"]; e.Usage.Calls != 1 || e.Usage.Errors != 1 {
		t.Errorf("tool:Bash: want 1 call and 1 error (the request copy is skipped), got %+v", e.Usage)
	}

	unsaved, err := librarian.UnsavedLessons(f.Cfg, librarian.UnsavedOptions{Now: testfixture.Now, SinceDays: 60})
	if err != nil {
		t.Fatal(err)
	}
	if len(unsaved) != 1 || !strings.HasPrefix(unsaved[0].TS, "2026-11-20T11:00") {
		t.Errorf(
			"unsaved: the rule at 09:00 was followed by a write at 09:30; only the 11:00 correction is unsaved; got %+v",
			unsaved,
		)
	}
}
