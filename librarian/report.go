// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// CheckMeaning says in a few words what each check means.
var CheckMeaning = map[string]string{
	"stale.missing-path":            "cites a repo path that no longer exists",
	"stale.work-landed":             "project note whose pull requests are all merged or closed",
	"stale.worktree-gone":           "points at a worktree that has been removed",
	"stale.age":                     "untouched past the review age for its type",
	"stale.review-after":            "its review_after date has passed",
	"stale.volatile-language":       `old note still saying "currently", "pending", "today"…`,
	"stale.pr-state":                "speaks of open work, but its pull requests are closed",
	"stale.missing-evidence":        "cites a local file that is gone",
	"duplicate.near":                "nearly the same text as another note",
	"contradiction.candidate":       "same subject as another note, neither cites the other",
	"contradiction.self-correction": "records a changed belief",
	"stale.symbol-moved":            "on trial: names a symbol in a file that no longer has it; the name occurs elsewhere",
	"stale.symbol-gone":             "on trial: names a symbol or a line that is no longer in the file, nor anywhere else",
	"stale.ticket-state":            "on trial: speaks of open work on a ticket the tracker reports as closed",
	"stale.tool-option":             "on trial: quotes an option the tool's help does not list",
	"structure.orphan":              "not reachable from MEMORY.md",
	"structure.dangling-link":       "links to a file that does not exist",
	"structure.link-to-archived":    "links to a note the librarian archived",
	"structure.oversized":           "larger than one fact should need",
	"structure.index-budget":        "MEMORY.md near or over the load limit",
	"structure.index-dense":         "MEMORY.md has very long lines",
	"structure.no-frontmatter":      "no frontmatter",
	"structure.no-description":      "no description",
	"structure.no-type":             "no type",
	"structure.legacy-type":         "type in the old place",
	"structure.type-mismatch":       "filename and frontmatter disagree on type",
	"structure.name-collision":      "same name as another note",
	"structure.no-index":            "notes exist but no MEMORY.md",
	"structure.name-mismatch":       "frontmatter name is not the file name",
	"structure.dangling-wikilink":   "a [[link]] names no note",
	"structure.index-state-claim":   "its index line caches a status (OPEN, MERGED…)",
	"structure.stray-file":          "a file in the memory folder that is not a note",
	"structure.index-layer-budget":  "MEMORY.md plus sub-indexes over the layer budget",
}

// MarkdownTable renders rows as a Markdown table.
func MarkdownTable(head []string, rows [][]any) string {
	sep := make([]string, len(head))
	for i := range sep {
		sep[i] = "---"
	}
	lines := []string{"| " + strings.Join(head, " | ") + " |", "| " + strings.Join(sep, " | ") + " |"}
	for _, r := range rows {
		cells := make([]string, len(r))
		for i, c := range r {
			cells[i] = strings.ReplaceAll(fmt.Sprint(c), "|", `\|`)
		}
		lines = append(lines, "| "+strings.Join(cells, " | ")+" |")
	}
	return strings.Join(lines, "\n")
}

// PrecisionTable shows how often a reader who read the note agreed that a check's nomination needed action.
func PrecisionTable(rows []CheckPrecision) string {
	var data [][]any
	for _, p := range rows {
		v := *p.Verdicts
		v.SortByCount()
		weight := "0 (not scored)"
		switch {
		case p.Measured:
			weight = fmt.Sprintf("%v (fixed %v)", p.Weight, p.FixedWeight)
		case p.FixedWeight > 0:
			more := "measured"
			if MinDecisions-p.Decisions > 0 {
				more = fmt.Sprintf("%d more to measure", MinDecisions-p.Decisions)
			}
			weight = fmt.Sprintf("%v (fixed; %s)", p.FixedWeight, more)
		}
		data = append(
			data,
			[]any{
				p.Check,
				p.Decisions,
				p.Acted,
				fmt.Sprintf("%d%%", int(jsRound(100*p.Precision))),
				p.FalseAlarms,
				v.Join(),
				weight,
			},
		)
	}
	return MarkdownTable(
		[]string{"check", "notes ruled on", "reader acted", "share", "false alarms", "verdicts", "weight"},
		data,
	)
}

func stamp16(s string) string { return strings.Replace(cut(s, 16), "T", " ", 1) }

func orQ(s string) string { return orDefault(s, "?") }

// AuditMarkdown is the human report of an audit.
func AuditMarkdown(cfg Config, s Status, perProject map[string][]QueueItem, now time.Time) string {
	out := []string{"# Memory audit, " + IsoDay(now), ""}
	w := s.Window
	if w == nil {
		w = &Window{}
	}
	pr := "never looked up"
	if s.PrStatesAsOf != "" {
		if s.PrStatesChecked {
			pr = fmt.Sprintf("looked up in this scan (%s)", cut(s.PrStatesAsOf, 10))
		} else {
			pr = "reused from the lookup of " + cut(s.PrStatesAsOf, 10)
		}
	}
	deleted := "."
	if w.Deleted > 0 {
		deleted = fmt.Sprintf(" (%d already deleted by the harness; their digests are kept).", w.Deleted)
	}
	out = append(
		out,
		fmt.Sprintf(
			"Scanned %s UTC. Transcripts on record: %d files from %d sessions, %s to %s%s Pull-request states: %s.",
			stamp16(s.LastScan),
			w.Transcripts,
			w.Sessions,
			orQ(cut(w.From, 10)),
			orQ(cut(w.To, 10)),
			deleted,
			pr,
		),
		"",
	)
	if s.Scan.Warning != "" {
		out = append(out, "**Late scan.** "+s.Scan.Warning, "")
	}
	for _, p := range s.Projects {
		out = append(out, "## "+p.Project, "")
		g := p.Grades
		out = append(
			out,
			fmt.Sprintf(
				"- **%d notes**, %d index files, %s. By type: %s.",
				p.Notes,
				p.Indexes,
				FmtBytes(p.Bytes),
				p.ByType.Join(),
			),
			fmt.Sprintf(
				"- **Provenance**: %d grade A (origin, evidence and a date), %d B, %d C, %d D (nothing to trace). Origin session recorded for %d, inferred from the prompt history for %d, unknown for %d.",
				g.Get("A"),
				g.Get("B"),
				g.Get("C"),
				g.Get("D"),
				p.OriginKnown,
				p.OriginInferred,
				p.Notes-p.OriginKnown-p.OriginInferred,
			),
		)
		if p.Index != nil {
			out = append(
				out,
				fmt.Sprintf(
					"- **Injected index**: MEMORY.md is %d bytes in %d lines, %d%% of the %d-byte load limit. %d notes cannot be reached from it.",
					p.Index.Bytes,
					p.Index.Lines,
					p.Index.BudgetPct,
					cfg.IndexBudget.Bytes,
					p.Unreachable,
				),
			)
		}
		out = append(out, fmt.Sprintf("- **Review queue**: %d notes score 4 or more.", p.Queue), "")
		var rows [][]any
		for _, check := range p.Findings.Keys() {
			rows = append(rows, []any{check, p.Findings.Get(check), CheckMeaning[check]})
		}
		if len(rows) > 0 {
			out = append(out, MarkdownTable([]string{"check", "notes", "meaning"}, rows), "")
		}
		if q := perProject[p.Project]; len(q) > 0 {
			out = append(out, "### Top of the queue", "")
			var qrows [][]any
			for _, i := range q {
				var why []string
				for _, f := range i.Findings {
					if f.Severity != "info" {
						why = append(why, f.Check)
					}
				}
				qrows = append(
					qrows,
					[]any{
						i.Score,
						i.File,
						deref(i.Type),
						i.AgeDays,
						i.Provenance.Grade,
						i.Action,
						strings.Join(uniqStrings(why), ", "),
					},
				)
			}
			out = append(
				out,
				MarkdownTable([]string{"score", "note", "type", "age (days)", "grade", "consider", "why"}, qrows),
				"",
			)
		}
	}
	if len(s.Stores) > 0 {
		out = append(out, "## Memory held by other harnesses", "")
		out = append(
			out,
			"Read only, never written. `recall` searches these notes and marks each hit with its store. No check runs on them: this kit cannot tell which repo one speaks of.",
			"",
		)
		var rows [][]any
		for _, x := range s.Stores {
			read := "yes"
			if !x.Read {
				read = "no: " + orDefault(x.Why, "format not recognised")
			}
			rows = append(rows, []any{x.Store, Tildify(x.Path), read, x.Notes, x.PastReview, cut(x.Newest, 10)})
		}
		out = append(
			out,
			MarkdownTable([]string{"store", "file", "read", "notes", "past the review age", "newest"}, rows),
			"",
		)
	}
	if precision := CheckPrecisionTable(cfg); len(precision) > 0 {
		out = append(out, "## How often a reader agreed with each check", "")
		out = append(
			out,
			fmt.Sprintf(
				"Of the notes a check had nominated and a reader then ruled on, the share ruled anything other than keep. From %d decisions on, a check's weight in the score is half its fixed weight and half this share on the same scale.",
				MinDecisions,
			),
			"",
		)
		out = append(out, PrecisionTable(precision), "")
	}
	return strings.Join(out, "\n")
}

// CatalogMarkdown is the human report of the tool catalog.
func CatalogMarkdown(entries []ToolEntry, summary CatalogSummary, now time.Time) string {
	out := []string{"# Tool catalog, " + IsoDay(now), ""}
	w := summary.Window
	out = append(
		out,
		fmt.Sprintf(
			"%d entries. Usage counted over %d sessions, %s to %s.",
			summary.Total,
			w.Sessions,
			orQ(cut(w.From, 10)),
			orQ(cut(w.To, 10)),
		),
		"",
		fmt.Sprintf("By kind: %s.", summary.ByKind.Join()),
		"",
	)
	if len(summary.Recommendations) > 0 {
		out = append(out, "## What to do", "")
		for i, r := range summary.Recommendations {
			out = append(out, fmt.Sprintf("%d. %s", i+1, r))
		}
		out = append(out, "")
	}
	var intents []string
	for _, e := range entries {
		intents = append(intents, e.Intent)
	}
	intents = uniqStrings(intents)
	sort.Strings(intents)
	for _, intent := range intents {
		var rows [][]any
		for _, e := range entries {
			if e.Intent == intent && e.Kind != kindInstructions {
				rows = append(
					rows,
					[]any{
						e.Name,
						e.Kind,
						e.Scope,
						e.Usage.Calls,
						e.Usage.Sessions,
						e.Usage.Errors,
						cut(e.Usage.Last, 10),
						strings.Join(e.Status, ", "),
					},
				)
			}
		}
		if len(rows) == 0 {
			continue
		}
		out = append(
			out,
			"## "+intent,
			"",
			MarkdownTable([]string{"tool", "kind", "scope", "calls", "sessions", "errors", "last used", "status"}, rows),
			"",
		)
	}
	var instr [][]any
	for _, e := range entries {
		if e.Kind == kindInstructions {
			loc := e.Name
			if len(e.Locations) > 0 {
				loc = e.Locations[0]
			}
			instr = append(instr, []any{loc, e.Scope, FmtBytes(int64(f64(e.Detail[detailBytes])))})
		}
	}
	if len(instr) > 0 {
		out = append(out, "## Loaded into every session", "", MarkdownTable([]string{"file", "scope", "size"}, instr), "")
	}
	return strings.Join(out, "\n")
}

// PendingMarkdown is what apply would do, written out in full so a person can read every change before
// allowing it: the reason, the evidence, and for a rewrite the exact text the note would be reduced to.
func PendingMarkdown(cfg Config, now time.Time) string {
	out := []string{fmt.Sprintf("# Pending librarian decisions (%s)", IsoDay(now)), ""}
	all := PendingDecisions(cfg, "")
	if len(all) == 0 {
		return strings.Join(append(out, "Nothing is waiting.", ""), "\n")
	}
	out = append(
		out,
		"Nothing below has been done. `librarian apply --dry-run` lists these; `librarian apply [file…]` executes them after a backup; `librarian restore <file>` undoes one. To drop a decision, log a newer one for the same note (`librarian decide <file> keep --reason …`).",
		"",
	)
	var projects []string
	for _, d := range all {
		projects = append(projects, d.Project)
	}
	for _, project := range uniqStrings(projects) {
		var mine []LedgerEvent
		for _, d := range all {
			if d.Project == project {
				mine = append(mine, d)
			}
		}
		out = append(out, "## "+project, "", CountBy(mine, func(d LedgerEvent) string { return d.Action }).Join(), "")
		for _, d := range mine {
			out = append(out, pendingEntry(cfg, project, d, now)...)
		}
	}
	return strings.Join(out, "\n")
}

func pendingEntry(cfg Config, project string, d LedgerEvent, now time.Time) []string {
	dir := MemoryDir(cfg, project)
	p := filepath.Join(dir, d.File)
	var size int64
	if st, err := os.Stat(p); err == nil {
		size = st.Size()
	}
	var kept []Lesson
	for _, l := range d.Lessons {
		if l.AlreadyIn == "" {
			kept = append(kept, l)
		}
	}
	conf := ""
	if d.Confidence != "" {
		conf = " · reader's confidence: " + d.Confidence
	}
	out := []string{
		"### " + d.Action + ": " + d.File,
		"",
		fmt.Sprintf("- Now: %s%s · decided by %s", FmtBytes(size), conf, d.By),
		"- Why: " + d.Reason,
	}
	if d.Evidence != "" {
		out = append(out, "- Checked: "+d.Evidence)
	}
	// Who else relies on this note is part of the case for or against moving it.
	if exists(p) && d.Action != "distill" && d.Action != "relabel" {
		var inbound []string
		for _, f := range InboundLinks(dir, d.File, noteName(p)) {
			if f != IndexFile && !reIndexName.Test(f) {
				inbound = append(inbound, f)
			}
		}
		if len(inbound) > 0 {
			what := " (they will be left pointing at nothing; consider a distill instead)"
			if d.Action == "merge" {
				what = " (the links will follow the merge)"
			}
			out = append(
				out,
				fmt.Sprintf("- Linked from %d other note(s): %s%s", len(inbound), strings.Join(inbound, ", "), what),
			)
		}
	}
	switch {
	case d.Action == "distill" && d.Other == "":
		text := DistilledBody(d, size, filepath.Join(cfg.DataDir, "archive", project, d.File), now)
		desc := "The description stays as it is."
		if d.Description != "" {
			desc = fmt.Sprintf(`The description becomes: %q`, d.Description)
		}
		out = append(
			out,
			fmt.Sprintf("- After: %s, same file name. %s The body becomes:", FmtBytes(int64(len(text))), desc),
			"",
		)
		for _, l := range strings.Split(strings.TrimRight(text, " \t\r\n"), "\n") {
			out = append(out, "    "+l)
		}
	case d.Action == "relabel":
		out = append(out, "- After: its index line reads:", "", "    "+d.IndexLine)
	case d.Other != "" && d.Action != "archive":
		out = append(out, fmt.Sprintf("- After: archived; %d line(s) appended to %s:", len(kept), d.Other), "")
		for _, l := range kept {
			out = append(out, "    - "+l.Text)
		}
	default:
		what := "moved to the archive and taken out of the indexes"
		if d.Action == "demote" {
			what = "left in place, taken out of the indexes"
		}
		if d.Other != "" {
			what += "; what lasts is in " + d.Other
		}
		out = append(out, "- After: "+what)
	}
	return append(out, "")
}

// QueueLine is one line of a report's queue.jsonl.
type QueueLine struct {
	Project  string         `json:"project"`
	File     string         `json:"file"`
	Score    float64        `json:"score"`
	Consider string         `json:"consider"`
	Type     *string        `json:"type"`
	AgeDays  int            `json:"ageDays"`
	Grade    string         `json:"grade"`
	Findings []QueueFinding `json:"findings"`
}

// QueueFinding is a finding as a report's queue.jsonl holds it.
type QueueFinding struct {
	Check    string   `json:"check"`
	Severity string   `json:"severity"`
	Detail   string   `json:"detail"`
	Related  []string `json:"related"`
}

func jsonLines[T any](xs []T) string {
	lines := make([]string, len(xs))
	for i, x := range xs {
		lines[i] = MarshalJS(x)
	}
	return strings.Join(lines, "\n") + "\n"
}

// WriteReports writes the dated report folder and returns where it is and the files in it.
func WriteReports(cfg Config, now time.Time) (string, []string, error) {
	if now.IsZero() {
		now = time.Now()
	}
	dir := filepath.Join(cfg.DataDir, "reports", IsoDay(now))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", nil, err
	}
	s, err := GetStatus(cfg, now)
	if err != nil {
		return "", nil, err
	}
	perProject := map[string][]QueueItem{}
	var everything []QueueLine
	four, one := 4.0, 1.0
	for _, p := range s.Projects {
		q, err := Queue(cfg, QueueOptions{Project: p.Project, Top: 40, MinScore: &four, Now: now})
		if err != nil {
			return "", nil, err
		}
		perProject[p.Project] = q
		all, err := Queue(cfg, QueueOptions{Project: p.Project, Top: 100_000, MinScore: &one, Now: now})
		if err != nil {
			return "", nil, err
		}
		for _, i := range all {
			var fs []QueueFinding
			for _, f := range i.Findings {
				fs = append(fs, QueueFinding{f.Check, f.Severity, f.Detail, f.Related})
			}
			if fs == nil {
				fs = []QueueFinding{}
			}
			everything = append(
				everything,
				QueueLine{i.Project, i.File, i.Score, i.Action, i.Type, i.AgeDays, i.Provenance.Grade, fs},
			)
		}
	}
	entries, err := Tools(cfg, ToolFilter{})
	if err != nil {
		return "", nil, err
	}
	summary, err := GetCatalogSummary(cfg)
	if err != nil {
		return "", nil, err
	}
	unsaved, err := UnsavedLessons(cfg, UnsavedOptions{K: 200, Now: now})
	if err != nil {
		return "", nil, err
	}
	files := []struct{ name, text string }{
		{"audit.md", AuditMarkdown(cfg, s, perProject, now)},
		{"audit.json", MarshalIndent(map[string]any{"status": s, "sources": Inventory(cfg)})},
		{"queue.jsonl", jsonLines(everything)},
		{"CATALOG.md", CatalogMarkdown(entries, summary, now)},
		{"catalog.json", MarshalIndent(map[string]any{"summary": summary, "entries": entries})},
		{"pending.md", PendingMarkdown(cfg, now)},
		{"unsaved-lessons.jsonl", jsonLines(unsaved)},
	}
	names := make([]string, 0, len(files))
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.name), []byte(f.text), 0o600); err != nil {
			return dir, names, err
		}
		names = append(names, f.name)
	}
	return dir, names, nil
}
