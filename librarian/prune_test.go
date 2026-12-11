// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blairham/agent-librarian/internal/testfixture"
	"github.com/blairham/agent-librarian/librarian"
)

// The checks carried over from the memory-prune skill's hook: review_after, a name that is not the
// file name, a [[link]] to nothing, a status cached in an index line, a stray file, the index layer.
func TestMemoryPruneChecks(t *testing.T) {
	f := testfixture.Make(t)
	write := func(name, text string, age int) {
		t.Helper()
		p := filepath.Join(f.Memory, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		at := testfixture.Now.Add(-time.Duration(age) * 24 * time.Hour)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	note := func(name, typ, extra, body string) string {
		return "---\nname: " + name + "\ndescription: a note\nmetadata:\n  type: " + typ + "\n" + extra + "---\n\n" + body + "\n"
	}
	write(
		"project_due.md",
		note("project_due", "project", "  review_after: 2026-11-01\n", "Waiting on the vendor. See [[cache_key]]."),
		10,
	)
	write(
		"project_later.md",
		note("project_later", "project", "  review_after: 2027-02-01\n", "Long-running; checked monthly."),
		200,
	)
	write(
		"feedback_renamed.md",
		note("something-else-entirely", "feedback", "", "Links [[retry-limit-old]] and quotes `[[:space:]]` in code."),
		5,
	)
	write("feedback_prefix_only.md", note("prefix-only", "feedback", "", "Rule."), 5)
	write("MEMORY.md.bak-20260709", "an old copy", 5)
	memory := filepath.Join(f.Memory, librarian.IndexFile)
	text, err := os.ReadFile(memory) //nolint:gosec // the fixture's own file
	if err != nil {
		t.Fatal(err)
	}
	extra := "- [due](project_due.md) — vendor fix, tr#12 OPEN\n- [later](project_later.md)\n- [renamed](feedback_renamed.md), [prefix](feedback_prefix_only.md)\n"
	if err := os.WriteFile(memory, append(text, extra...), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := f.Cfg
	cfg.IndexBudget.LayerBytes = 100
	if _, err := librarian.Scan(cfg, librarian.ScanOptions{Now: testfixture.Now}); err != nil {
		t.Fatal(err)
	}
	has := func(file, check string) bool { return slices.Contains(testfixture.FindingChecks(t, f, file), check) }
	for _, c := range []struct {
		file, check string
		want        bool
	}{
		{"project_due.md", "stale.review-after", true},
		{"project_due.md", "structure.index-state-claim", true},
		{"project_due.md", "structure.dangling-wikilink", false}, // [[cache_key]] resolves by name
		{"project_later.md", "stale.review-after", false},
		{"project_later.md", "stale.age", false}, // a date still ahead: in flight, age not held against it
		{"feedback_renamed.md", "structure.name-mismatch", true},
		{"feedback_renamed.md", "structure.dangling-wikilink", true},
		{"feedback_prefix_only.md", "structure.name-mismatch", true},
		{"MEMORY.md.bak-20260709", "structure.stray-file", true},
		{librarian.IndexFile, "structure.index-layer-budget", true},
		{"feedback_no_force_push.md", "structure.index-state-claim", false},
	} {
		if got := has(c.file, c.check); got != c.want {
			t.Errorf(
				"%s %s: got %v, want %v (findings %v)",
				c.file,
				c.check,
				got,
				c.want,
				testfixture.FindingChecks(t, f, c.file),
			)
		}
	}

	rows, err := librarian.FindingsFor(f.Cfg, testfixture.Project, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		switch {
		case r.File == "feedback_renamed.md" && r.Check == "structure.dangling-wikilink":
			if strings.Contains(r.Detail, "space") || !strings.Contains(r.Detail, "reference_retry_limit") {
				t.Errorf("wiki link detail should skip code and name the likely target: %s", r.Detail)
			}
			if r.Severity != "warn" {
				t.Errorf("a likely rename should count: severity %s", r.Severity)
			}
		case r.File == "feedback_prefix_only.md" && r.Check == "structure.name-mismatch" && r.Severity != "info":
			t.Errorf("a name differing only by its type prefix is context, got %s", r.Severity)
		case r.File == "feedback_renamed.md" && r.Check == "structure.name-mismatch" && r.Severity != "warn":
			t.Errorf("a different name altogether counts, got %s", r.Severity)
		}
	}
}

func TestDeferWritesReviewAfter(t *testing.T) {
	f := testfixture.Scanned(t)
	in := librarian.DecisionInput{
		Project: testfixture.Project,
		File:    "project_launch.md",
		Action:  "defer",
		Reason:  "rollout still running",
		Now:     testfixture.Now,
	}
	if _, err := librarian.Decide(f.Cfg, in); err == nil {
		t.Fatal("defer without a date should be refused")
	}
	in.Until = "2026-11-01"
	if _, err := librarian.Decide(f.Cfg, in); err == nil {
		t.Fatal("defer to a past date should be refused")
	}
	in.Until = "2027-01-15"
	e, err := librarian.Decide(f.Cfg, in)
	if err != nil {
		t.Fatal(err)
	}
	if e.Until != "2027-01-15" || librarian.IsExecuted("defer") {
		t.Fatalf("defer should be logged with its date and not wait for apply: %+v", e)
	}

	p := filepath.Join(f.Memory, "project_launch.md")
	before, _ := os.Stat(p)
	for _, date := range []string{"2027-01-15", "2027-03-01"} {
		if err := librarian.SetReviewAfter(f.Cfg, testfixture.Project, "project_launch.md", date); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := os.ReadFile(p) //nolint:gosec // the fixture's own file
	fm := librarian.ParseFrontmatter(string(raw))
	if got := fm.Map("metadata")["review_after"]; got != "2027-03-01" {
		t.Errorf("review_after under metadata: got %q in\n%s", got, raw)
	}
	if n := strings.Count(string(raw), "review_after"); n != 1 {
		t.Errorf("a second defer replaces the date, got %d lines", n)
	}
	if after, _ := os.Stat(p); !after.ModTime().Equal(before.ModTime()) {
		t.Error("a defer is a remark about the note: its age must not change")
	}
	if err := librarian.SetReviewAfter(f.Cfg, testfixture.Project, "reference_bare.md", "2027-01-01"); err == nil {
		t.Error("a note with no frontmatter has nowhere to put the date")
	}
}

func TestRelabelRewritesOneIndexLine(t *testing.T) {
	f := testfixture.Scanned(t)
	decide := func(file, line string) error {
		_, err := librarian.Decide(
			f.Cfg,
			librarian.DecisionInput{
				Project:   testfixture.Project,
				File:      file,
				Action:    "relabel",
				Reason:    "status rots",
				IndexLine: line,
				Now:       testfixture.Now,
			},
		)
		return err
	}
	if err := decide("feedback_no_force_push.md", "- Style: never force push"); err == nil {
		t.Fatal("a line that no longer links to the note should be refused")
	}
	newLine := "- Style: [no force push](feedback_no_force_push.md) — it dropped a colleague's commits"
	if err := decide("feedback_no_force_push.md", newLine); err != nil {
		t.Fatal(err)
	}
	// MEMORY.md's first line links three notes; a rewording that keeps only one would unlink two.
	if err := decide("reference_cache_key.md", "- Build: [cache key](reference_cache_key.md)"); err != nil {
		t.Fatal(err)
	}

	dry, err := librarian.ApplyDecisions(
		f.Cfg,
		testfixture.Project,
		librarian.ApplyOptions{DryRun: true, Now: testfixture.Now},
	)
	if err != nil {
		t.Fatal(err)
	}
	memory := filepath.Join(f.Memory, librarian.IndexFile)
	untouched, _ := os.ReadFile(memory) //nolint:gosec // the fixture's own file
	if strings.Contains(string(untouched), newLine) || len(dry.Applied) != 2 {
		t.Fatalf("dry run changed MEMORY.md or missed a decision: %+v", dry.Applied)
	}

	res, err := librarian.ApplyDecisions(f.Cfg, testfixture.Project, librarian.ApplyOptions{Now: testfixture.Now})
	if err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(memory) //nolint:gosec // the fixture's own file
	if !strings.Contains(string(text), newLine+"\n") ||
		strings.Contains(string(text), "[no force push](feedback_no_force_push.md)\n") {
		t.Errorf("MEMORY.md should carry the new line:\n%s", text)
	}
	for _, a := range res.Applied {
		if a.Decision.File == "reference_cache_key.md" && !strings.Contains(a.Skipped, "drop the link") {
			t.Errorf("a rewording that unlinks other notes must be skipped, got %+v", a)
		}
	}
	if !strings.Contains(string(text), "[flaky test](reference_flaky_test.md)") {
		t.Error("the other notes on the first line must still be linked")
	}
	if res.Backup == "" {
		t.Error("apply backs up the memory folder first")
	}
}
