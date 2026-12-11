// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// StatusCommand prints the numbers of the memory library.
type StatusCommand struct{ Meta }

// StatusOptions are status's own options.
type StatusOptions struct {
	Checks bool `long:"checks"`
}

// Name is the command's name.
func (c *StatusCommand) Name() string     { return nounStatus }
func (c *StatusCommand) Synopsis() string { return "Show the numbers of the memory library" }

func (c *StatusCommand) Help() string {
	return helpText(`
Usage: librarian status [options]

  Show the state of the library from the last scan: notes by type, provenance
  grades, how full MEMORY.md is, findings by check, and what waits for a reader.
  Writes nothing; 'librarian audit' also writes the report folder.

{{general}}

Status Options:

  -checks
    Show how often a reader agreed with each check instead. Same as
    'librarian decision precision'.
`)
}

func (c *StatusCommand) Run(args []string) int {
	var opts StatusOptions
	if _, ok := c.Parse(c.Name(), &opts, args); !ok {
		return 1
	}
	if opts.Checks {
		return (&DecisionPrecisionCommand{Meta: c.Meta}).run()
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	st, err := librarian.GetStatus(cfg, time.Time{})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(st)
	}
	c.printStatus(st)
	return 0
}

func prStatesLine(st librarian.Status) string {
	if st.PrStatesAsOf == "" {
		return styles.muted.Render("never looked up ('librarian scan -gh' does it)")
	}
	day := cut(st.PrStatesAsOf, 10)
	if st.PrStatesChecked {
		return fmt.Sprintf("looked up in the last scan (%s)", day)
	}
	return fmt.Sprintf("reused from the lookup of %s; the last scan made none", day)
}

func (m *Meta) printStatus(st librarian.Status) {
	cfg, _ := m.Config()
	m.printScanLine(st)

	only := ""
	if m.project != "" {
		only, _ = m.Project()
	}
	var projects []librarian.ProjectStatus
	keys := []string{}
	for _, p := range st.Projects {
		if only == "" || p.Project == only {
			projects = append(projects, p)
			keys = append(keys, p.Project)
		}
	}
	// The biggest library first: that is where the reading is.
	sort.SliceStable(projects, func(i, j int) bool { return projects[i].Notes > projects[j].Notes })
	labels := projectLabels(cfg, keys)

	rows := make([][]string, 0, len(projects))
	for _, p := range projects {
		g := p.Grades
		findings := 0
		for _, k := range p.Findings.Keys() {
			findings += p.Findings.Get(k)
		}
		index := styles.muted.Render("none")
		if p.Index != nil {
			index = budget(p.Index.BudgetPct)
		}
		queue := dimZero(p.Queue)
		if p.Queue > 0 {
			queue = styles.bad.Render(num(p.Queue))
		}
		rows = append(rows, []string{
			styles.accent.Render(labels[p.Project]), num(p.Notes),
			dimZero(g.Get("A")), dimZero(g.Get("B")), dimZero(g.Get("C")), dimZero(g.Get("D")),
			index, queue, dimZero(findings),
		})
	}
	if len(rows) > 0 {
		m.out(
			"\n%s",
			grid(
				[]string{"PROJECT", "NOTES", grade("A"), grade("B"), grade("C"), grade("D"), "MEMORY.md", "QUEUE", "FINDINGS"},
				rows,
				1,
				2,
				3,
				4,
				5,
				6,
				7,
				8,
			),
		)
		m.out(
			"%s",
			styles.muted.Render(
				"A–D: provenance grade (A: origin, evidence and a date; D: nothing to trace) · MEMORY.md: share of the load limit · QUEUE: notes at score 4+",
			),
		)
	}

	// Detail only where there is something to look at, or for the one project asked about.
	for _, p := range projects {
		if only == "" && !needsReading(p) {
			continue
		}
		m.printProject(cfg, labels[p.Project], p)
	}

	tail := []string{plural(st.DecisionsLogged, "decision") + " logged", num(st.PendingDecisions) + " pending apply"}
	if st.ProposalsWaiting > 0 {
		tail = append(tail, plural(st.ProposalsWaiting, "proposal")+" waiting")
	}
	m.out("\n%s", strings.Join(tail, " · "))
}

func (m *Meta) printScanLine(st librarian.Status) {
	w := st.Window
	if w == nil {
		w = &librarian.Window{}
	}
	span := ""
	if w.From != "" {
		span = fmt.Sprintf(", %s → %s", cut(w.From, 10), cut(w.To, 10))
	}
	deleted := ""
	if w.Deleted > 0 {
		deleted = fmt.Sprintf(" (%s deleted by the harness; digests kept)", num(w.Deleted))
	}
	m.out("%s %s UTC · %s from %s%s%s", styles.heading.Render("Last scan:"), stamp(st.LastScan),
		plural(w.Transcripts, "transcript"), plural(w.Sessions, "session"), span, deleted)
	if st.Scan.Warning != "" {
		m.out("%s %s", styles.bad.Render("!!"), styles.warn.Render(st.Scan.Warning))
	}
	m.out("%s %s", styles.heading.Render("Pull requests:"), prStatesLine(st))
	if st.TicketStatesAsOf != "" {
		m.out(
			"%s last looked up %s; a scan without -tickets reuses them",
			styles.heading.Render("Tickets:"),
			cut(st.TicketStatesAsOf, 10),
		)
	}
	for _, x := range st.Stores {
		what := styles.warn.Render(fmt.Sprintf("not read (%s)", orDefault(x.Why, "format not recognised")))
		if x.Read {
			what = plural(x.Notes, nounNote) + " read (read-only)"
			if x.PastReview > 0 {
				what += fmt.Sprintf(", %s past the review age", num(x.PastReview))
			}
		}
		m.out("%s %s", styles.heading.Render("Other store "+x.Store+":"), what)
	}
}

func (m *Meta) printProject(cfg librarian.Config, label string, p librarian.ProjectStatus) {
	where := ""
	if repo := librarian.ProjectRepo(cfg, p.Project); repo != "" && librarian.Tildify(repo) != label {
		where = "  " + styles.muted.Render(librarian.Tildify(repo))
	}
	m.out("\n%s%s", styles.title.Render(label), where)

	byType := *p.ByType
	byType.SortByCount()
	m.out(
		"  %s · %s · %s · %s",
		plural(p.Notes, nounNote),
		byType.Join(),
		librarian.FmtBytes(p.Bytes),
		plural(p.Indexes, "index file"),
	)
	unknown := p.Notes - p.OriginKnown - p.OriginInferred
	origin := fmt.Sprintf("origin recorded for %s, inferred for %s", num(p.OriginKnown), num(p.OriginInferred))
	if unknown > 0 {
		origin += fmt.Sprintf(", unknown for %s", num(unknown))
	}
	reach := styles.good.Render("all reachable from MEMORY.md")
	if p.Index == nil {
		reach = styles.bad.Render("no MEMORY.md")
	} else if p.Unreachable > 0 {
		reach = styles.warn.Render(plural(p.Unreachable, nounNote) + " unreachable from MEMORY.md")
	}
	m.out("  %s · %s", origin, reach)
	if p.Index != nil && p.Index.BudgetPct >= 70 {
		m.out(
			"  MEMORY.md is at %s of the load limit (%s, %s): past it, the tail is silently dropped",
			budget(p.Index.BudgetPct),
			librarian.FmtBytes(p.Index.Bytes),
			plural(p.Index.Lines, "line"),
		)
	}
	if p.Queue > 0 {
		m.out(
			"  %s · 'librarian note list -project=%s' reads them",
			styles.bad.Render(plural(p.Queue, nounNote)+" at score 4+"),
			projectHint(cfg, label, p.Project),
		)
	}
	if p.Findings.Len() == 0 {
		return
	}
	rows := make([][]string, 0, p.Findings.Len())
	for _, check := range p.Findings.Keys() {
		meaning := librarian.CheckMeaning[check]
		rows = append(
			rows,
			[]string{num(p.Findings.Get(check)), checkStyle(check).Render(check), styles.muted.Render(meaning)},
		)
	}
	m.out("%s", indent(grid([]string{"NOTES", "CHECK", "MEANING"}, rows, 0), "  "))
}

// budget colours MEMORY.md's share of the harness's load limit.
func budget(pct int) string {
	s := fmt.Sprintf("%d%%", pct)
	switch {
	case pct >= 100:
		return styles.bad.Render(s)
	case pct >= 70:
		return styles.warn.Render(s)
	default:
		return s
	}
}

// needsReading says whether a project gets a detail block: something on its reading list, a check that
// counts toward a score, a note the index cannot reach, or an index near its limit. Findings that are only
// context (a legacy type key, a check on trial) are counted in the table and left at that.
func needsReading(p librarian.ProjectStatus) bool {
	if p.Queue > 0 || p.Unreachable > 0 || p.Index == nil || p.Index.BudgetPct >= 70 {
		return true
	}
	for _, check := range p.Findings.Keys() {
		if librarian.FixedWeights[check] > 0 && !librarian.OnTrial[check] {
			return true
		}
	}
	return false
}

func indent(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = prefix + l
	}
	return strings.Join(lines, "\n")
}

// projectHint is the shortest -project value that still names this project: the label's last part
// when that resolves to it, else the label as a key, else the key itself.
func projectHint(cfg librarian.Config, label, project string) string {
	for _, h := range []string{filepath.Base(label), keyOf(label)} {
		if got, err := librarian.DefaultProject(cfg, h); err == nil && got == project && !strings.HasPrefix(h, "~") {
			return h
		}
	}
	return project
}
