// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/cli"

	"github.com/blairham/agent-librarian/internal/testfixture"
)

// optionsOf maps each command to its options struct. Help is hand-written, as Nomad's is, so this table
// is what keeps it honest: TestHelpListsEveryOption fails when an option is missing from the help, and
// TestEveryOptionsTypeIsChecked fails when a new options type is missing from this table.
var optionsOf = map[string]any{
	"status":              StatusOptions{},
	"scan":                ScanOptions{},
	"audit":               AuditOptions{},
	"schedule":            ScheduleOptions{},
	"tui":                 TUIOptions{},
	"install":             InstallOptions{},
	"note list":           NoteListOptions{},
	"note show":           NoteShowOptions{},
	"note search":         NoteSearchOptions{},
	"note unflag":         NoteUnflagOptions{},
	"note relink":         NoteRelinkOptions{},
	"decision log":        DecisionLogOptions{},
	"decision apply":      DecisionApplyOptions{},
	"decision backfill":   DecisionBackfillOptions{},
	"proposal candidates": ProposalCandidatesOptions{},
	"proposal stage":      ProposalStageOptions{},
	"proposal accept":     ProposalAcceptOptions{},
	"proposal reject":     ProposalRejectOptions{},
	"session search":      SessionSearchOptions{},
	"session unsaved":     SessionUnsavedOptions{},
	"tool list":           ToolListOptions{},
}

func command(t *testing.T, name string) cli.Command {
	t.Helper()
	f, ok := Commands(Meta{Ui: cli.NewMockUi()})[name]
	if !ok {
		t.Fatalf("no command %q", name)
	}
	c, err := f()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestHelpListsEveryOption(t *testing.T) {
	for name, opts := range optionsOf {
		help := command(t, name).Help()
		typ := reflect.TypeOf(opts)
		for i := range typ.NumField() {
			long := typ.Field(i).Tag.Get("long")
			if long != "" && !strings.Contains(help, "-"+long) {
				t.Errorf("%s: option -%s is not in its help", name, long)
			}
		}
	}
}

func TestEveryOptionsTypeIsChecked(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, o := range optionsOf {
		listed[reflect.TypeOf(o).Name()] = true
	}
	found := 0
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok || !strings.HasSuffix(ts.Name.Name, "Options") || ts.Name.Name == "GeneralOptions" {
				return true
			}
			found++
			if !listed[ts.Name.Name] {
				t.Errorf("%s (%s) is not in optionsOf, so nothing checks its help", ts.Name.Name, f)
			}
			return true
		})
	}
	// The guard must be able to fire: it has to have seen the types it is guarding.
	if found < len(optionsOf) {
		t.Fatalf("found %d options types in the source, fewer than the %d listed: the scan is broken", found, len(optionsOf))
	}
}

func TestEveryCommandDescribesItself(t *testing.T) {
	for name := range Commands(Meta{Ui: cli.NewMockUi()}) {
		c := command(t, name)
		if c.Synopsis() == "" {
			t.Errorf("%s has no synopsis", name)
		}
		if !strings.Contains(c.Help(), "Usage: librarian") {
			t.Errorf("%s: help has no usage line", name)
		}
		if strings.Contains(c.Help(), "{{general}}") {
			t.Errorf("%s: help went out without helpText", name)
		}
	}
}

func TestOldFlatNamesAreGone(t *testing.T) {
	for _, name := range []string{"queue", "recall", "check", "flag", "decide", "apply", "reflect", "propose", "accept", "unsaved"} {
		if r := run(t, "", name); r.code == 0 {
			t.Errorf("%s should no longer be a command: %q", name, r.out)
		}
	}
}

type result struct {
	code     int
	out, err string
}

func run(t *testing.T, stdin string, args ...string) result {
	t.Helper()
	var out, errOut bytes.Buffer
	code := RunCustom(args, strings.NewReader(stdin), &out, &errOut)
	return result{code, out.String(), errOut.String()}
}

func TestCommandsAgainstFixture(t *testing.T) {
	f := testfixture.Scanned(t)

	t.Run("top-level help groups the nouns", func(t *testing.T) {
		r := run(t, "", "-help")
		for _, want := range []string{"Common commands", "Other commands", nounNote, "decision", "proposal"} {
			if !strings.Contains(r.out+r.err, want) {
				t.Errorf("help lacks %q:\n%s", want, r.out+r.err)
			}
		}
	})

	t.Run("a bare noun prints its verbs", func(t *testing.T) {
		r := run(t, "", nounNote)
		if !strings.Contains(r.out+r.err, "note show") {
			t.Errorf("note: want its subcommands listed, got %q", r.out+r.err)
		}
	})

	t.Run("note show and its two old spellings agree", func(t *testing.T) {
		show := run(t, "", nounNote, "show", "-json", "reference_cache_key.md")
		bare := run(t, "", nounNote, "--json", "reference_cache_key.md")
		if show.code != 0 || bare.code != 0 {
			t.Fatalf("exit codes %d %d: %s %s", show.code, bare.code, show.err, bare.err)
		}
		var a, b map[string]any
		if json.Unmarshal([]byte(show.out), &a) != nil || json.Unmarshal([]byte(bare.out), &b) != nil {
			t.Fatalf("not JSON:\n%s\n%s", show.out, bare.out)
		}
		if a["file"] != "reference_cache_key.md" || a["file"] != b["file"] {
			t.Errorf("got %v and %v", a["file"], b["file"])
		}
	})

	t.Run("note search finds by content", func(t *testing.T) {
		r := run(t, "", nounNote, "search", "importer", "bad", "rows")
		if r.code != 0 || !strings.Contains(r.out, "reference_importer") {
			t.Errorf("note search: %d %q %q", r.code, r.out, r.err)
		}
	})

	t.Run("piped output carries no colour", func(t *testing.T) {
		r := run(t, "", nounNote, "list")
		if strings.Contains(r.out, "\x1b[") {
			t.Errorf("escape codes in piped output: %q", r.out)
		}
		if !strings.Contains(r.out, "reference_flaky_test.md") {
			t.Errorf("note list: %q", r.out)
		}
	})

	t.Run("decision log needs a reason, then logs and flags", func(t *testing.T) {
		if r := run(t, "", "decision", "log", "reference_flaky_test.md", "refresh"); r.code == 0 {
			t.Fatalf("a ruling without -reason must fail, got %q", r.out)
		}
		r := run(
			t,
			"",
			"decision",
			"log",
			"reference_flaky_test.md",
			"refresh",
			"-reason",
			"paths moved",
			"-stale",
			"src/gone.ts holds the suite",
		)
		if r.code != 0 {
			t.Fatalf("decision log: %s", r.err)
		}
		body, _ := readFile(filepath.Join(f.Memory, "reference_flaky_test.md"))
		if !strings.Contains(body, "[librarian:stale ") {
			t.Errorf("refresh -stale must flag the note:\n%s", body)
		}
	})

	t.Run("unknown flag fails with a pointer to help", func(t *testing.T) {
		r := run(t, "", "status", "-bogus")
		if r.code == 0 || !strings.Contains(r.err, "librarian status -help") {
			t.Errorf("got %d %q", r.code, r.err)
		}
	})

	t.Run("the hook never fails", func(t *testing.T) {
		if r := run(t, "not json", "hook"); r.code != 0 || r.out != "" {
			t.Errorf("hook on garbage: %d %q", r.code, r.out)
		}
	})
}

func readFile(p string) (string, error) {
	b, err := os.ReadFile(p) //nolint:gosec // test fixture
	return string(b), err
}

func TestInstallWritesOnlyItsOwnFiles(t *testing.T) {
	f := testfixture.Make(t)
	foreign := filepath.Join(f.ClaudeHome, "commands", "librarian-pass.md")
	if err := os.MkdirAll(filepath.Dir(foreign), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(foreign, []byte("someone else's command\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := run(t, "", "install")
	if r.code != 0 {
		t.Fatalf("install: %s", r.err)
	}
	if n := strings.Count(r.out, "done "); n != 2 {
		t.Errorf("first install: want 2 files written (skill, subagent), got %d:\n%s", n, r.out)
	}
	for _, p := range []string{"skills/librarian/SKILL.md", "agents/librarian-reader.md"} {
		if _, err := os.Stat(filepath.Join(f.ClaudeHome, p)); err != nil {
			t.Errorf("%s not written: %v", p, err)
		}
	}
	if got, _ := readFile(foreign); got != "someone else's command\n" || !strings.Contains(r.out, "STOP") {
		t.Errorf("a file the kit did not write must be left alone and reported: %q\n%s", got, r.out)
	}

	if again := run(t, "", "install"); strings.Contains(again.out, "done ") {
		t.Errorf("a second install must change nothing:\n%s", again.out)
	}

	if r := run(t, "", "install", "-uninstall"); r.code != 0 {
		t.Fatalf("uninstall: %s", r.err)
	}
	if _, err := os.Stat(filepath.Join(f.ClaudeHome, "agents/librarian-reader.md")); !os.IsNotExist(err) {
		t.Errorf("uninstall must remove the kit's own subagent: %v", err)
	}
	if got, _ := readFile(foreign); got != "someone else's command\n" {
		t.Errorf("uninstall must not remove a file the kit did not write: %q", got)
	}
}

func TestBatchFromStdinAndScanByPartOfTheKey(t *testing.T) {
	testfixture.Scanned(t)
	if r := run(
		t,
		"",
		"scan",
		"-project=fixture-repo",
		"-json",
	); r.code != 0 ||
		!strings.Contains(r.out, `"project": "-fixture-repo"`) {
		t.Fatalf("scan by part of the key must scan that project: %d %s %s", r.code, r.out, r.err)
	}
	verdicts := `[{"file":"reference_bare.md","action":"keep","reason":"plain text, still true"}]`
	r := run(t, verdicts, "decision", "log", "-batch=-", "-json")
	if r.code != 0 || !strings.Contains(r.out, `"action": "keep"`) {
		t.Fatalf("-batch=- must read the verdicts from stdin: %d %s %s", r.code, r.out, r.err)
	}
}

func TestDeferAndRelabelFromABatch(t *testing.T) {
	f := testfixture.Scanned(t)
	verdicts := `[{"file":"project_launch.md","action":"defer","until":"2099-01-01","reason":"rollout still running"},
	{"file":"feedback_no_force_push.md","action":"relabel","indexLine":"- Style: [no force push](feedback_no_force_push.md) — shared branches only","reason":"status-free wording"}]`
	if r := run(t, verdicts, "decision", "log", "-batch=-"); r.code != 0 {
		t.Fatalf("defer and relabel verdicts must log: %d %s %s", r.code, r.out, r.err)
	}
	raw, err := os.ReadFile(filepath.Join(f.Memory, "project_launch.md"))
	if err != nil || !strings.Contains(string(raw), "review_after: 2099-01-01") {
		t.Errorf("a logged defer writes review_after at once:\n%s", raw)
	}
	r := run(t, "", "decision", "pending")
	if !strings.Contains(r.out, "shared branches only") || strings.Contains(r.out, "project_launch.md") {
		t.Errorf("pending lists the relabel with its new line, and not the defer:\n%s", r.out)
	}
}

func TestPluralNounTakesItsVerb(t *testing.T) {
	testfixture.Scanned(t)
	want := run(t, "", "tool", "summary").out
	if got := run(t, "", "tools", "summary"); got.code != 0 || got.out != want {
		t.Errorf("'tools summary' should be 'tool summary':\n%s\n%s", got.out, got.err)
	}
	list := run(t, "", "tool", "list").out
	if got := run(t, "", "tools", "list").out; got != list {
		t.Errorf("'tools list' should list the catalog, not search for \"list\":\n%s", got)
	}
	if got := run(t, "", "tools"); got.out+got.err != run(t, "", "tool").out+run(t, "", "tool").err {
		t.Errorf("a bare 'tools' prints the verbs of 'tool':\n%s%s", got.out, got.err)
	}
	if got := run(t, "", "notes", "list").out; got != run(t, "", nounNote, "list").out {
		t.Errorf("'notes list' should be 'note list'")
	}
}

// docs/cli.md is generated from the commands' help. UPDATE_CLI_REFERENCE=1 (make docs) rewrites it.
func TestCLIReferenceIsCurrent(t *testing.T) {
	path := filepath.Join("..", "docs", "cli.md")
	want := Reference()
	if os.Getenv("UPDATE_CLI_REFERENCE") == "1" {
		if err := os.WriteFile(path, []byte(want), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Error("docs/cli.md is out of date with the commands' help: run 'make docs'")
	}
}

// lipgloss pads each line of a multi-line block to the widest one; the plist's PATH line made every
// other line trail hundreds of spaces.
func TestScheduleLinesCarryNoPadding(t *testing.T) {
	testfixture.Scanned(t)
	t.Setenv("PATH", "/usr/bin:/bin:"+strings.Repeat("/a/very/long/path/entry", 20))
	r := run(t, "", "schedule", "-format=launchd")
	if r.code != 0 {
		t.Fatalf("schedule: %d %s", r.code, r.err)
	}
	for i, l := range strings.Split(r.out, "\n") {
		if strings.HasSuffix(l, "  ") {
			t.Errorf("line %d ends in padding: %q", i+1, l)
			break
		}
	}
}
