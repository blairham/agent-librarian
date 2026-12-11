// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ------------------------------------------------------------------------------------------------
// Review queue: which notes the librarian should read first, and what to consider doing with each.
// ------------------------------------------------------------------------------------------------

// FixedWeights is what each check adds to a note's score before any reader has ruled on its
// nominations. Set by judgment.
var FixedWeights = map[string]float64{
	"stale.missing-path":            3,
	"stale.review-after":            3,
	"stale.work-landed":             3,
	"stale.worktree-gone":           2,
	"duplicate.near":                3,
	"stale.age":                     2,
	"stale.volatile-language":       2,
	"stale.pr-state":                2,
	"structure.orphan":              2,
	"contradiction.candidate":       2,
	"structure.no-frontmatter":      2,
	"contradiction.self-correction": 1,
	"structure.oversized":           1,
	"stale.missing-evidence":        1,
	"structure.dangling-link":       1,
	"structure.link-to-archived":    1,
	"structure.name-collision":      1,
	"structure.no-description":      1,
	"structure.name-mismatch":       1,
	"structure.dangling-wikilink":   1,
	"structure.index-state-claim":   1,
	"structure.stray-file":          2,
	"structure.index-layer-budget":  1,
}

// ScoreNote ranks a note for the reading list and suggests what to consider doing with it: merge,
// distill-or-archive, verify-against-code, compare, link-or-archive, refresh, split, relabel or keep.
func ScoreNote(
	note Note,
	findings []Finding,
	prov Provenance,
	now time.Time,
	weights map[string]float64,
) (score float64, action string) {
	if weights == nil {
		weights = FixedWeights
	}
	has := func(check string) bool {
		for _, f := range findings {
			if f.Check == check {
				return true
			}
		}
		return false
	}
	// An "info" finding is context for the reader, not a reason to queue the note.
	counted := map[string]bool{}
	for _, f := range findings {
		if (f.Severity != "info" || f.Check == "structure.oversized") && !counted[f.Check] {
			counted[f.Check] = true
			score += weights[f.Check]
		}
	}
	for _, f := range findings {
		if f.Check == "stale.missing-path" && f.Severity == "high" {
			score += 2
			break
		}
	}
	score += map[string]float64{"A": 0, "B": 0, "C": 1, "D": 2}[prov.Grade]
	// Measured weights are fractions; one decimal is all the ranking needs.
	score = jsRound(score*10) / 10
	// A note touched this week is in someone's hands: leave it to them, whatever the checks say.
	touched := note.Mtime
	if note.Modified != "" && note.Modified > note.Mtime {
		touched = note.Modified
	}
	fresh := now.Sub(MustTime(touched)) < 7*24*time.Hour

	action = "keep"
	switch {
	case has("duplicate.near"):
		action = "merge"
	case note.Type == TypeProject && (has("stale.work-landed") || has("stale.worktree-gone") || has("stale.review-after") || (has("stale.age") && has("stale.volatile-language"))):
		action = "distill-or-archive"
	case has("stale.missing-path"):
		action = "verify-against-code"
	case has("contradiction.candidate"):
		action = "compare"
	case has("structure.orphan"):
		action = "link-or-archive"
	case has("stale.age") || has("stale.review-after") || has("stale.volatile-language") || has("stale.pr-state"):
		action = "refresh"
	case has("structure.oversized"):
		action = "split"
	case has("structure.index-state-claim"):
		action = "relabel"
	}
	if fresh && action != "merge" {
		return min(score, 3), "keep"
	}
	return score, action
}

// ------------------------------------------------------------------------------------------------
// Decision log: append-only. Every change the librarian makes to memory can be traced and undone.
// ------------------------------------------------------------------------------------------------

// Actions: keep, refresh and contradiction record a judgment; defer records that the work is still in
// flight and sets the note's review_after. archive, demote, merge, distill and relabel are executed by
// apply: archive moves the note out; demote only unlinks it; merge carries the lessons into another
// note and archives this one; distill replaces a long note by its lessons, in place, and archives the
// full text; relabel rewrites the one index line that points at the note.
var Actions = []string{"keep", "refresh", "merge", "distill", "demote", "archive", "contradiction", "defer", "relabel"}

var executed = []string{"archive", "demote", "merge", "distill", "relabel"}

// IsExecuted says whether apply executes an action.
func IsExecuted(action string) bool { return containsStr(executed, action) }

// Lesson is one thing a reader found worth keeping. AlreadyIn names the note that holds it already.
type Lesson struct {
	Text      string `json:"text"`
	AlreadyIn string `json:"alreadyIn,omitempty"`
}

// LedgerEvent is one line of the decision log: a decision ("decide"), or the record of something done
// ("apply", "restore", "flag", "unflag", "relink", "backfill", "accept", "reject").
type LedgerEvent struct {
	Event   string `json:"event"`
	ID      string `json:"id"`
	TS      string `json:"ts"`
	Project string `json:"project"`
	File    string `json:"file"`

	// For a decision.
	Action string `json:"action,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Evidence is what was checked to reach the decision: a path, a PR, a query, the user's word.
	Evidence string `json:"evidence,omitempty"`
	// Other is, for merge and distill into another note, the note that receives the lessons; for a
	// contradiction, the other note.
	Other string `json:"other,omitempty"`
	// Lessons are what survives a merge or a distill. Written by the reader, never by code.
	Lessons []Lesson `json:"lessons,omitempty"`
	// Description is, for distill, the one-line description the short note should carry.
	Description string `json:"description,omitempty"`
	// StaleClaims are, for refresh, the claims that no longer hold, in the reader's words.
	StaleClaims []string `json:"staleClaims,omitempty"`
	// Until is, for defer, the date to look at the note again (its new review_after).
	Until string `json:"until,omitempty"`
	// IndexLine is, for relabel, the new text of the index line that points at the note.
	IndexLine  string `json:"indexLine,omitempty"`
	Confidence string `json:"confidence,omitempty"`
	// Checks are the checks that had fired on the note when it was ruled on. Nil on decisions logged
	// before this was recorded.
	Checks *[]string `json:"checks,omitempty"`
	// FalseAlarms are, of those, the ones the reader found wrong on this note.
	FalseAlarms []string `json:"falseAlarms,omitempty"`
	By          string   `json:"by,omitempty"`

	// For a record of something done.
	Decision string         `json:"decision,omitempty"`
	Detail   map[string]any `json:"detail,omitempty"`
}

func (e LedgerEvent) detailStr(key string) string { return str(e.Detail[key]) }

func ledgerPath(cfg Config) string { return filepath.Join(cfg.DataDir, "decisions.jsonl") }

// ReadLedger reads every event of the decision log.
func ReadLedger(cfg Config) ([]LedgerEvent, error) {
	f, err := os.Open(ledgerPath(cfg))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var out []LedgerEvent
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadString('\n')
		if strings.TrimSpace(line) != "" {
			var e LedgerEvent
			if jerr := json.Unmarshal([]byte(line), &e); jerr != nil {
				return nil, fmt.Errorf("decision log %s: %w", ledgerPath(cfg), jerr)
			}
			out = append(out, e)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func readLedgerQuiet(cfg Config) []LedgerEvent {
	events, _ := ReadLedger(cfg)
	return events
}

func appendLine(path, line string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the kit's own data files
	if err != nil {
		return err
	}
	_, err = f.WriteString(line + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// AppendLedger adds one event to the decision log.
func AppendLedger(cfg Config, e LedgerEvent) error { return appendLine(ledgerPath(cfg), MarshalJS(e)) }

func newID(seed string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return Sha(fmt.Sprintf("%s|%d|%s", seed, time.Now().UnixNano(), hex.EncodeToString(b)))
}

// DecisionInput is a reader's ruling on one note.
type DecisionInput struct {
	Project     string
	File        string
	Action      string
	Reason      string
	Evidence    string
	Other       string
	Lessons     []Lesson
	Description string
	StaleClaims []string
	Until       string
	IndexLine   string
	Confidence  string
	// Checks, when nil, are taken from the index: the checks with a finding on the note.
	Checks      []string
	FalseAlarms []string
	By          string
	Now         time.Time
}

// Decide logs a reader's decision on a note.
func Decide(cfg Config, d DecisionInput) (LedgerEvent, error) {
	if strings.TrimSpace(d.Reason) == "" {
		return LedgerEvent{}, errors.New("a decision needs a reason: it is the provenance of the change")
	}
	if !containsStr(Actions, d.Action) {
		return LedgerEvent{}, fmt.Errorf("unknown action %q: use one of %s", d.Action, strings.Join(Actions, ", "))
	}
	if (d.Action == "merge" || d.Action == "contradiction") && d.Other == "" {
		return LedgerEvent{}, fmt.Errorf(`"%s" needs the other note (--into or --with)`, d.Action)
	}
	var lessons []Lesson
	for _, l := range d.Lessons {
		if t := oneLine(l.Text); t != "" {
			lessons = append(lessons, Lesson{Text: t, AlreadyIn: l.AlreadyIn})
		}
	}
	description := oneLine(d.Description)
	ownLesson := false
	for _, l := range lessons {
		if l.AlreadyIn == "" {
			ownLesson = true
		}
	}
	if d.Action == "distill" && d.Other == "" && !ownLesson {
		return LedgerEvent{}, errors.New(
			`"distill" needs the lessons to keep (--lessons) or the note that already holds them (--into); with neither, it is an archive`,
		)
	}
	dir := MemoryDir(cfg, d.Project)
	if !exists(filepath.Join(dir, d.File)) {
		return LedgerEvent{}, fmt.Errorf("no such note: %s in %s", d.File, d.Project)
	}
	now := d.Now
	if now.IsZero() {
		now = time.Now()
	}
	until := strings.TrimSpace(d.Until)
	if d.Action == "defer" {
		t, err := time.Parse("2006-01-02", until)
		if err != nil {
			return LedgerEvent{}, errors.New(`"defer" needs the date to look again, as YYYY-MM-DD (--until)`)
		}
		if IsoDay(t) <= IsoDay(now) {
			return LedgerEvent{}, fmt.Errorf(`"defer" needs a date after today; %s has passed`, until)
		}
	}
	indexLine := strings.TrimSpace(d.IndexLine)
	if d.Action == "relabel" {
		md, wiki := linkForms(d.File, noteName(filepath.Join(dir, d.File)))
		if indexLine == "" || strings.Contains(indexLine, "\n") {
			return LedgerEvent{}, errors.New(`"relabel" needs the new index line (--index-line), on one line`)
		}
		if !md.Test(indexLine) && !wiki.Test(indexLine) {
			return LedgerEvent{}, fmt.Errorf(
				`the new index line must still link to %s, or the note drops out of the index`,
				d.File,
			)
		}
	}
	if d.Other != "" && !exists(filepath.Join(dir, d.Other)) {
		return LedgerEvent{}, fmt.Errorf("no such note: %s in %s", d.Other, d.Project)
	}
	if d.Other == d.File {
		return LedgerEvent{}, errors.New("a note cannot be merged into itself")
	}
	// What had nominated the note is part of the record: it is how each check's precision is measured later.
	var checks *[]string
	if d.Checks != nil {
		c := uniqStrings(d.Checks)
		sort.Strings(c)
		checks = &c
	} else {
		checks = FiredChecks(cfg, d.Project, d.File)
	}
	// A false alarm is a ruling on a finding the note had: a name that did not fire, a slip or a typo, is left out.
	var falseAlarms []string
	for _, c := range uniqStrings(d.FalseAlarms) {
		if checks == nil || containsStr(*checks, c) {
			falseAlarms = append(falseAlarms, c)
		}
	}
	sort.Strings(falseAlarms)
	e := LedgerEvent{
		Event:       eventDecide,
		ID:          newID(d.File),
		TS:          ISO(now),
		Project:     d.Project,
		File:        d.File,
		Action:      d.Action,
		Reason:      d.Reason,
		Evidence:    d.Evidence,
		Other:       d.Other,
		Lessons:     lessons,
		Description: description,
		StaleClaims: d.StaleClaims,
		Until:       until,
		IndexLine:   indexLine,
		Confidence:  d.Confidence,
		Checks:      checks,
		FalseAlarms: falseAlarms,
		By:          d.By,
	}
	return e, AppendLedger(cfg, e)
}

// FiredChecks lists the checks with a finding on this note in the index, or nil when there is no
// index to ask.
func FiredChecks(cfg Config, project, file string) *[]string {
	if !exists(IndexPath(cfg)) {
		return nil
	}
	db, err := OpenStore(cfg, true)
	if err != nil {
		return nil
	}
	defer func() { _ = db.Close() }()
	rows, err := db.queryMaps(
		"SELECT DISTINCT check_id FROM findings WHERE project = ? AND file = ? ORDER BY check_id",
		project,
		file,
	)
	if err != nil {
		return nil
	}
	out := []string{}
	for _, r := range rows {
		out = append(out, str(r["check_id"]))
	}
	return &out
}

// ------------------------------------------------------------------------------------------------
// Precision: how often a reader, having read the note, agreed that a check's nomination needed action.
// ------------------------------------------------------------------------------------------------

const (
	// MinDecisions is how many of a check's nominations must have been ruled on before its measured
	// precision replaces part of its fixed weight.
	MinDecisions = 20
	// MinWeight: a check a reader always overrules still counts for something: at zero it could never
	// be seen to improve.
	MinWeight = 0.5
	maxWeight = 3
)

// CheckPrecision is how often a reader agreed with one check.
type CheckPrecision struct {
	Check string `json:"check"`
	// Decisions counts nominated notes a reader has ruled on.
	Decisions int `json:"decisions"`
	// Acted counts those ruled anything other than keep, less the ones whose reader named this check a
	// false alarm.
	Acted int `json:"acted"`
	// FalseAlarms counts how often a reader named this check a false alarm on a note.
	FalseAlarms int `json:"falseAlarms"`
	// Precision is Acted / Decisions, 0 to 1.
	Precision   float64 `json:"precision"`
	Verdicts    *Counts `json:"verdicts"`
	FixedWeight float64 `json:"fixedWeight"`
	// Weight is the weight the score uses: the fixed one until there are enough decisions, then half
	// fixed, half measured.
	Weight   float64 `json:"weight"`
	Measured bool    `json:"measured"`
}

// judgedDecisions are the decisions that count as a reader's judgment, each with the checks that had
// fired. A ruling replaced before apply ran (a distill logged again with a description, an archive taken
// back) is the same judgment said twice, or withdrawn: only the last one counts.
func judgedDecisions(events []LedgerEvent) []LedgerEvent {
	applied := map[string]bool{}
	backfilled := map[string][]string{}
	for _, e := range events {
		if e.Event == "apply" && e.Decision != "" {
			applied[e.Decision] = true
		}
		if e.Event == "backfill" && e.Decision != "" {
			if cs, ok := e.Detail["checks"].([]any); ok {
				var list []string
				for _, c := range cs {
					list = append(list, str(c))
				}
				backfilled[e.Decision] = list
			}
		}
	}
	var out []LedgerEvent
	last := map[string]string{}
	for _, e := range events {
		if e.Event != eventDecide {
			continue
		}
		key := e.Project + "\n" + e.File
		if prevID, ok := last[key]; ok {
			for i, p := range out {
				if p.ID == prevID && IsExecuted(p.Action) && !applied[p.ID] {
					out = append(out[:i], out[i+1:]...)
					break
				}
			}
		}
		out = append(out, e)
		last[key] = e.ID
	}
	var judged []LedgerEvent
	for _, e := range out {
		if e.Checks != nil {
			judged = append(judged, e)
		} else if cs, ok := backfilled[e.ID]; ok {
			c := cs
			e.Checks = &c
			judged = append(judged, e)
		}
	}
	return judged
}

// CheckPrecisionTable measures every check that readers have ruled on.
func CheckPrecisionTable(cfg Config) []CheckPrecision {
	by := map[string]*CheckPrecision{}
	for _, d := range judgedDecisions(readLedgerQuiet(cfg)) {
		for _, check := range uniqStrings(*d.Checks) {
			p := by[check]
			if p == nil {
				fixed := FixedWeights[check]
				p = &CheckPrecision{Check: check, Verdicts: NewCounts(), FixedWeight: fixed, Weight: fixed}
				by[check] = p
			}
			p.Decisions++
			// A verdict follows the note, not each finding: the reader may act on the note and still call one check wrong.
			wrong := containsStr(d.FalseAlarms, check)
			if wrong {
				p.FalseAlarms++
			}
			if d.Action != "keep" && !wrong {
				p.Acted++
			}
			p.Verdicts.Add(d.Action, 1)
		}
	}
	out := make([]CheckPrecision, 0, len(by))
	for _, p := range by {
		p.Precision = float64(p.Acted) / float64(p.Decisions)
		// A check with no fixed weight is on trial: it is reported, and counts only once code gives it a weight.
		p.Measured = p.Decisions >= MinDecisions && p.FixedWeight > 0
		if p.Measured {
			p.Weight = max(MinWeight, jsRound((p.FixedWeight+maxWeight*p.Precision)/2*10)/10)
		}
		out = append(out, *p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Decisions != out[j].Decisions {
			return out[i].Decisions > out[j].Decisions
		}
		return out[i].Check < out[j].Check
	})
	return out
}

// EffectiveWeights is the weight of every check as the score should use it today.
func EffectiveWeights(cfg Config) map[string]float64 {
	out := map[string]float64{}
	for k, v := range FixedWeights {
		out[k] = v
	}
	for _, p := range CheckPrecisionTable(cfg) {
		if p.Measured {
			out[p.Check] = p.Weight
		}
	}
	return out
}

// BackfillRecord is a decision completed with the checks of its day's report.
type BackfillRecord struct {
	Decision string   `json:"decision"`
	File     string   `json:"file"`
	Date     string   `json:"date"`
	Checks   []string `json:"checks"`
	Source   string   `json:"source"`
}

// Unresolved is a decision with no report on or before its day.
type Unresolved struct {
	Decision string `json:"decision"`
	File     string `json:"file"`
	Date     string `json:"date"`
}

// Backfill is what BackfillChecks did.
type Backfill struct {
	Recorded   []BackfillRecord `json:"recorded"`
	Unresolved []Unresolved     `json:"unresolved"`
}

var reDayDir = mustRe(`^\d{4}-\d{2}-\d{2}$`)

// BackfillChecks completes decisions logged before checks were stored: it takes them from the reading
// list a report of that day wrote (`reports/<date>/queue.jsonl`, the latest one not after the
// decision). A note that list does not hold had nothing counting against it. A decision with no such
// report is left as it is and reported.
func BackfillChecks(cfg Config, dryRun bool, now time.Time) (Backfill, error) {
	if now.IsZero() {
		now = time.Now()
	}
	events, err := ReadLedger(cfg)
	if err != nil {
		return Backfill{}, err
	}
	done := map[string]bool{}
	for _, e := range events {
		if e.Event == "backfill" {
			done[e.Decision] = true
		}
	}
	reportsDir := filepath.Join(cfg.DataDir, "reports")
	var days []string
	for _, d := range listDir(reportsDir) {
		if reDayDir.Test(d) && exists(filepath.Join(reportsDir, d, "queue.jsonl")) {
			days = append(days, d)
		}
	}
	sort.Strings(days)
	lists := map[string]map[string][]string{}
	listOf := func(day string) map[string][]string {
		if m, ok := lists[day]; ok {
			return m
		}
		m := map[string][]string{}
		text, _ := readText(filepath.Join(reportsDir, day, "queue.jsonl"))
		for _, line := range strings.Split(text, "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var o struct {
				Project  string `json:"project"`
				File     string `json:"file"`
				Findings []struct {
					Check string `json:"check"`
				} `json:"findings"`
			}
			// A damaged line holds nothing to take.
			if json.Unmarshal([]byte(line), &o) != nil {
				continue
			}
			var cs []string
			for _, f := range o.Findings {
				cs = append(cs, f.Check)
			}
			cs = uniqStrings(cs)
			sort.Strings(cs)
			m[o.Project+"\n"+o.File] = cs
		}
		lists[day] = m
		return m
	}
	out := Backfill{Recorded: []BackfillRecord{}, Unresolved: []Unresolved{}}
	for _, e := range events {
		if e.Event != eventDecide || e.Checks != nil || done[e.ID] {
			continue
		}
		date := cut(e.TS, 10)
		day := ""
		for _, d := range days {
			if d <= date {
				day = d
			}
		}
		if day == "" {
			out.Unresolved = append(out.Unresolved, Unresolved{e.ID, e.File, date})
			continue
		}
		checks := listOf(day)[e.Project+"\n"+e.File]
		if checks == nil {
			checks = []string{}
		}
		source := "reports/" + day + "/queue.jsonl"
		out.Recorded = append(out.Recorded, BackfillRecord{e.ID, e.File, date, checks, source})
		if !dryRun {
			if err := AppendLedger(
				cfg,
				LedgerEvent{
					Event:    "backfill",
					ID:       newID(e.ID),
					TS:       ISO(now),
					Project:  e.Project,
					File:     e.File,
					Decision: e.ID,
					Detail:   map[string]any{"checks": checks, "source": source},
				},
			); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}

// PendingDecisions are the decisions apply has yet to execute. A later decision on the same note
// replaces an earlier one. An empty project means every project.
func PendingDecisions(cfg Config, project string) []LedgerEvent {
	events := readLedgerQuiet(cfg)
	applied := map[string]bool{}
	for _, e := range events {
		if e.Event == "apply" && e.Decision != "" {
			applied[e.Decision] = true
		}
	}
	latest := map[string]LedgerEvent{}
	var order []string
	for _, e := range events {
		if e.Event == eventDecide && (project == "" || e.Project == project) {
			key := e.Project + "\n" + e.File
			if _, ok := latest[key]; !ok {
				order = append(order, key)
			}
			latest[key] = e
		}
	}
	var out []LedgerEvent
	for _, k := range order {
		e := latest[k]
		if IsExecuted(e.Action) && !applied[e.ID] {
			out = append(out, e)
		}
	}
	return out
}

// ------------------------------------------------------------------------------------------------
// Index editing: take a note's entry out of MEMORY.md and the sub-indexes without disturbing the rest.
// ------------------------------------------------------------------------------------------------

var reEmptyHeading = mustRe(`^\s*[-*]\s*[^:\[\]]{1,60}:\s*$`)

// RemoveIndexEntries takes every link to file out of an index's text.
func RemoveIndexEntries(text, file string) (string, []string) {
	link := `\[(?:[^\[\]]|\[[^\[\]]*\])*\]\((?:\./)?` + escapeRe(file) + `(?:#[^)]*)?\)`
	one := mustRe(link)
	whole := mustRe(`^\s*[-*]\s*` + link + `(?:\s*(?:[—–:-]|\().*)?\s*$`)
	withLead := mustRe(`,\s*` + link)
	withTrail := mustRe(link + `\s*,\s*`)
	removed := []string{}
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if !one.Test(line) {
			out = append(out, line)
			continue
		}
		// A list item that is only this link, with or without a trailing description, goes whole.
		if whole.Test(line) {
			removed = append(removed, strings.TrimSpace(line))
			continue
		}
		next := line
		for {
			m := one.FindString(next)
			if m == "" {
				break
			}
			removed = append(removed, m)
			switch {
			case withLead.Test(next):
				next = withLead.ReplaceFirst(next, func([]string) string { return "" })
			case withTrail.Test(next):
				next = withTrail.ReplaceFirst(next, func([]string) string { return "" })
			default:
				next = one.ReplaceFirst(next, func([]string) string { return "" })
			}
		}
		// "- Topic:" with nothing left after it is an empty heading; drop it too.
		if reEmptyHeading.Test(next) || strings.TrimSpace(next) == "" {
			continue
		}
		out = append(out, strings.TrimRight(next, " \t\r\n"))
	}
	return strings.Join(out, "\n"), removed
}

func atomicWrite(path, text string) error {
	tmp := fmt.Sprintf("%s.librarian-%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, []byte(text), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// writeKeepingAge writes a remark about a note, not a revision of it: the note keeps the age it had.
func writeKeepingAge(path, text string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if err := atomicWrite(path, text); err != nil {
		return err
	}
	return os.Chtimes(path, st.ModTime(), st.ModTime())
}

func unlinkFromIndexes(dir, file string, dryRun bool) (map[string][]string, error) {
	touched := map[string][]string{}
	for _, name := range listDir(dir) {
		if !strings.HasSuffix(name, ".md") || name == file || (name != IndexFile && !reIndexName.Test(name)) {
			continue
		}
		p := filepath.Join(dir, name)
		// Read at the last moment: another session may be writing the index.
		text, err := readText(p)
		if err != nil {
			continue
		}
		out, removed := RemoveIndexEntries(text, file)
		if len(removed) == 0 {
			continue
		}
		touched[name] = removed
		if !dryRun {
			if err := atomicWrite(p, out); err != nil {
				return touched, err
			}
		}
	}
	return touched, nil
}

var reStampChars = mustRe(`[:.]`)

// BackupMemory tars a project's memory folder into the data folder and returns the archive's path.
func BackupMemory(cfg Config, project string, now time.Time) (string, error) {
	if now.IsZero() {
		now = time.Now()
	}
	dir := filepath.Join(cfg.DataDir, "backups")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	out := filepath.Join(dir, fmt.Sprintf("%s-%s.tgz", project, reStampChars.ReplaceAllLiteral(ISO(now), "-")))
	cmd := exec.CommandContext(
		context.Background(),
		"tar",
		"-czf",
		out,
		"-C",
		filepath.Dir(MemoryDir(cfg, project)),
		"memory",
	) //nolint:gosec // fixed program
	if msg, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("backup failed, nothing was changed: %s", strings.TrimSpace(string(msg)))
	}
	return out, nil
}

// Applied is what apply did with one decision.
type Applied struct {
	Decision   LedgerEvent         `json:"decision"`
	Indexes    map[string][]string `json:"indexes"`
	ArchivedTo string              `json:"archivedTo,omitempty"`
	// Relinked are, after a merge, other notes whose links were pointed at the surviving note, with the
	// number of links.
	Relinked map[string]int `json:"relinked,omitempty"`
	// LinkedFrom are, after an archive, other notes that still link to the note. They are not changed.
	LinkedFrom []string `json:"linkedFrom,omitempty"`
	// Wrote is the note that was rewritten or appended to.
	Wrote   string `json:"wrote,omitempty"`
	Skipped string `json:"skipped,omitempty"`
}

// ApplyResult is what ApplyDecisions did.
type ApplyResult struct {
	Backup  string    `json:"backup,omitempty"`
	Applied []Applied `json:"applied"`
}

// linkForms are the ways another note can point at this one: a markdown link to the file, or a
// [[wiki link]] to its stem or its name.
func linkForms(file, name string) (md, wiki *jsRe) {
	stem := strings.TrimSuffix(file, ".md")
	var names []string
	for _, n := range uniqStrings([]string{stem, name}) {
		if n != "" {
			names = append(names, escapeRe(n))
		}
	}
	return mustRe(
			`\]\((?:\./)?` + escapeRe(file) + `((?:#[^)]*)?)\)`,
		), mustRe(
			`\[\[\s*(?:` + strings.Join(names, "|") + `)\s*((?:\|[^\]]*)?)\]\]`,
		)
}

func noteName(path string) string {
	text, err := readText(path)
	if err != nil {
		return ""
	}
	return ParseFrontmatter(text).Str("name")
}

// InboundLinks lists the other notes in the folder that link to file.
func InboundLinks(dir, file, name string) []string {
	md, wiki := linkForms(file, name)
	var out []string
	for _, n := range listDir(dir) {
		if !strings.HasSuffix(n, ".md") || n == file {
			continue
		}
		text, err := readText(filepath.Join(dir, n))
		if err == nil && (md.Test(text) || wiki.Test(text)) {
			out = append(out, n)
		}
	}
	return out
}

// RetargetLinks points every link to a merged note at the note that now holds its content. Only the
// link target changes, so the notes keep their age. It returns the notes touched and how many links each had.
func RetargetLinks(dir, fromFile, fromName, toFile string, dryRun bool) (map[string]int, error) {
	md, wiki := linkForms(fromFile, fromName)
	toStem := strings.TrimSuffix(toFile, ".md")
	touched := map[string]int{}
	for _, n := range InboundLinks(dir, fromFile, fromName) {
		if n == toFile {
			continue
		}
		p := filepath.Join(dir, n)
		text, err := readText(p)
		if err != nil {
			continue
		}
		count := 0
		text = md.ReplaceAll(text, func(m []string) string { count++; return "](" + toFile + m[1] + ")" })
		text = wiki.ReplaceAll(text, func(m []string) string { count++; return "[[" + toStem + m[1] + "]]" })
		if count == 0 {
			continue
		}
		touched[n] = count
		if !dryRun {
			if err := writeKeepingAge(p, text); err != nil {
				return touched, err
			}
		}
	}
	return touched, nil
}

// RelinkNotes points the links that still lead to a note which has left memory at another note. For
// cleaning up after an archive, once a reader has said where those links should go.
func RelinkNotes(cfg Config, project, from, to string, dryRun bool, now time.Time) (map[string]int, error) {
	if now.IsZero() {
		now = time.Now()
	}
	dir := MemoryDir(cfg, project)
	if exists(filepath.Join(dir, from)) {
		return nil, fmt.Errorf(
			"%s is still in memory. Links to a live note are not redirected; merge or archive it first",
			from,
		)
	}
	if !exists(filepath.Join(dir, to)) {
		return nil, fmt.Errorf("no such note: %s in %s", to, project)
	}
	touched, err := RetargetLinks(dir, from, ArchivedNotes(cfg, project)[from].Name, to, dryRun)
	if err != nil {
		return touched, err
	}
	if !dryRun && len(touched) > 0 {
		err = AppendLedger(
			cfg,
			LedgerEvent{
				Event:   "relink",
				ID:      newID(from),
				TS:      ISO(now),
				Project: project,
				File:    from,
				Detail:  map[string]any{"to": to, "touched": touched},
			},
		)
	}
	return touched, err
}

// ArchivedNotes are the notes the librarian moved out of a project's memory and that have not been
// restored, by file name.
func ArchivedNotes(cfg Config, project string) map[string]Archived {
	events := readLedgerQuiet(cfg)
	decisions := map[string]LedgerEvent{}
	for _, e := range events {
		if e.Event == eventDecide {
			decisions[e.ID] = e
		}
	}
	out := map[string]Archived{}
	for _, e := range events {
		if e.Project != project {
			continue
		}
		if e.Event == "restore" {
			delete(out, e.File)
		}
		if e.Event != "apply" || e.detailStr("archivedTo") == "" || e.detailStr("wrote") == e.File {
			continue
		}
		a := Archived{Date: cut(e.TS, 10), Name: noteName(e.detailStr("archivedTo"))}
		if d, ok := decisions[e.Decision]; ok && e.Decision != "" {
			a.Into = d.Other
		}
		out[e.File] = a
	}
	return out
}

func bullets(lessons []Lesson) string {
	lines := make([]string, len(lessons))
	for i, l := range lessons {
		lines[i] = "- " + l.Text
	}
	return strings.Join(lines, "\n")
}

// DistilledBody is the text a distilled note is reduced to: where it came from, what it still teaches,
// where the rest lives.
func DistilledBody(d LedgerEvent, originalBytes int64, archivedTo string, now time.Time) string {
	var own, elsewhere []Lesson
	for _, l := range d.Lessons {
		if l.AlreadyIn == "" {
			own = append(own, l)
		} else {
			elsewhere = append(elsewhere, l)
		}
	}
	lines := []string{
		fmt.Sprintf(
			"> Distilled %s from a %s note. %s Full text: %#q (`librarian restore %s` brings it back).",
			IsoDay(now),
			FmtBytes(originalBytes),
			oneLine(d.Reason),
			Tildify(archivedTo),
			d.File,
		),
	}
	if d.Evidence != "" {
		lines = append(lines, "> Checked against: "+oneLine(d.Evidence))
	}
	lines = append(lines, "", bullets(own))
	if len(elsewhere) > 0 {
		lines = append(lines, "", "Recorded in other notes:")
		for _, l := range elsewhere {
			lines = append(lines, fmt.Sprintf("- [%s](%s): %s", l.AlreadyIn, l.AlreadyIn, l.Text))
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

var reDescriptionLine = mustRem(`^description:[ \t]*(?![|>][-+0-9]*[ \t]*$)\S.*$`)

// WithDescription replaces the frontmatter's one-line description. A description written as a block,
// or a note with none, is left as it is: rewriting YAML structure is not worth the risk for one line.
func WithDescription(frontmatter, description string) string {
	if description == "" || !reDescriptionLine.Test(frontmatter) {
		return frontmatter
	}
	return reDescriptionLine.ReplaceFirst(
		frontmatter,
		func([]string) string { return "description: " + jsonString(description) },
	)
}

// ApplyOptions limits and shapes an apply run.
type ApplyOptions struct {
	DryRun bool
	Now    time.Time
	// Only limits the run to the named notes, so a reader can apply one decision and look at the result.
	Only []string
}

// ApplyDecisions executes pending decisions. A backup of the whole memory folder is taken first.
func ApplyDecisions(cfg Config, project string, opts ApplyOptions) (ApplyResult, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	var pending []LedgerEvent
	for _, d := range PendingDecisions(cfg, project) {
		if len(opts.Only) == 0 || containsStr(opts.Only, d.File) {
			pending = append(pending, d)
		}
	}
	result := ApplyResult{Applied: []Applied{}}
	if len(pending) == 0 {
		return result, nil
	}
	dir := MemoryDir(cfg, project)
	dry := opts.DryRun
	if !dry {
		b, err := BackupMemory(cfg, project, now)
		if err != nil {
			return result, err
		}
		result.Backup = b
	}
	archiveDir := filepath.Join(cfg.DataDir, "archive", project)
	logIt := func(a Applied) error {
		if a.Indexes == nil {
			a.Indexes = map[string][]string{}
		}
		result.Applied = append(result.Applied, a)
		if dry {
			return nil
		}
		detail := map[string]any{"action": a.Decision.Action, "indexes": a.Indexes}
		if a.ArchivedTo != "" {
			detail["archivedTo"] = a.ArchivedTo
		}
		if a.Wrote != "" {
			detail["wrote"] = a.Wrote
		}
		if a.Relinked != nil {
			detail["relinked"] = a.Relinked
		}
		if a.LinkedFrom != nil {
			detail["linkedFrom"] = a.LinkedFrom
		}
		if a.Skipped != "" {
			detail["skipped"] = a.Skipped
		}
		if result.Backup != "" {
			detail["backup"] = result.Backup
		}
		return AppendLedger(
			cfg,
			LedgerEvent{
				Event:    "apply",
				ID:       newID(a.Decision.ID),
				TS:       ISO(now),
				Project:  project,
				File:     a.Decision.File,
				Decision: a.Decision.ID,
				Detail:   detail,
			},
		)
	}

	for _, d := range pending {
		a, err := applyOne(cfg, dir, archiveDir, d, dry, now)
		if err != nil {
			return result, err
		}
		if err := logIt(a); err != nil {
			return result, err
		}
	}
	return result, nil
}

func applyOne(cfg Config, dir, archiveDir string, d LedgerEvent, dry bool, now time.Time) (Applied, error) {
	src := filepath.Join(dir, d.File)
	st, err := os.Stat(src)
	if errors.Is(err, fs.ErrNotExist) {
		// A missing note is reported, not an error.
		return Applied{Decision: d, Skipped: "note no longer exists"}, nil
	}
	if err != nil {
		return Applied{}, err
	}
	// The ruling was made on the text as it stood. If someone has edited the note since, the ruling is about
	// an older note: leave it alone and ask for a fresh read. Flags do not count, they keep the note's age.
	if editedAt := ISO(st.ModTime()); editedAt > d.TS {
		return Applied{
			Decision: d,
			Skipped: fmt.Sprintf(
				"edited %s UTC, after it was ruled on; read it again and decide again",
				strings.Replace(cut(editedAt, 16), "T", " ", 1),
			),
		}, nil
	}
	if d.Action == "demote" {
		idx, err := unlinkFromIndexes(dir, d.File, dry)
		return Applied{Decision: d, Indexes: idx}, err
	}
	if d.Action == "relabel" {
		return relabelInIndexes(dir, d, dry)
	}
	archivedTo := filepath.Join(archiveDir, d.File)
	if exists(archivedTo) {
		archivedTo = filepath.Join(archiveDir, fmt.Sprintf("%s-%s-%s", IsoDay(now), d.ID, d.File))
	}
	if !dry {
		if err := os.MkdirAll(archiveDir, 0o750); err != nil {
			return Applied{}, err
		}
	}
	into := ""
	if d.Action == "merge" || d.Action == "distill" {
		into = d.Other
	}
	var carried []Lesson
	for _, l := range d.Lessons {
		if l.AlreadyIn == "" {
			carried = append(carried, l)
		}
	}

	if d.Action == "distill" && into == "" {
		// In place: the file name stays, so every link and index entry to it still resolves.
		raw, err := readText(src)
		if err != nil {
			return Applied{}, err
		}
		fm := ParseFrontmatter(raw)
		if !dry {
			if err := copyFile(src, archivedTo); err != nil {
				return Applied{}, err
			}
			// Flags outlive the rewrite: a warning about this note is still a warning about its short form.
			var flags []string
			for _, l := range strings.Split(fm.Body, "\n") {
				if reFlagLine.Test(l) {
					flags = append(flags, l)
				}
			}
			head := WithDescription(raw[:fm.BodyOffset], d.Description)
			var b strings.Builder
			b.WriteString(head)
			if fm.Has {
				b.WriteString("\n")
			}
			if len(flags) > 0 {
				b.WriteString(strings.Join(flags, "\n") + "\n\n")
			}
			b.WriteString(DistilledBody(d, int64(len(raw)), archivedTo, now))
			if err := atomicWrite(src, b.String()); err != nil {
				return Applied{}, err
			}
		}
		return Applied{Decision: d, ArchivedTo: archivedTo, Wrote: d.File}, nil
	}

	if into != "" {
		target := filepath.Join(dir, into)
		if !exists(target) {
			return Applied{Decision: d, Skipped: into + " no longer exists; nothing was moved"}, nil
		}
		if len(carried) > 0 && !dry {
			// Read at the last moment and append only: another session may be writing the same note.
			current, err := readText(target)
			if err != nil {
				return Applied{}, err
			}
			text := fmt.Sprintf(
				"%s\n\n## Carried over from %s (%s)\n\n%s\n",
				strings.TrimRight(current, " \t\r\n"),
				d.File,
				IsoDay(now),
				bullets(carried),
			)
			if err := atomicWrite(target, text); err != nil {
				return Applied{}, err
			}
		}
	}
	indexes, err := unlinkFromIndexes(dir, d.File, dry)
	if err != nil {
		return Applied{}, err
	}
	name := noteName(src)
	a := Applied{Decision: d, Indexes: indexes, ArchivedTo: archivedTo}
	// What lived here now lives in `into`, so links can follow it. After a plain archive the links have
	// nowhere to go: they are reported, and the audit marks them, but the notes are not edited.
	if into != "" {
		relinked, err := RetargetLinks(dir, d.File, name, into, dry)
		if err != nil {
			return a, err
		}
		if len(relinked) > 0 {
			a.Relinked = relinked
		}
		if len(carried) > 0 {
			a.Wrote = into
		}
	} else if lf := InboundLinks(dir, d.File, name); len(lf) > 0 {
		a.LinkedFrom = lf
	}
	if !dry {
		if err := os.Rename(src, archivedTo); err != nil {
			return a, err
		}
	}
	return a, nil
}

func copyFile(from, to string) error {
	b, err := os.ReadFile(from) //nolint:gosec // a memory note
	if err != nil {
		return err
	}
	return os.WriteFile(to, b, 0o600)
}

// Restored is what RestoreNote did.
type Restored struct {
	RestoredTo         string              `json:"restoredTo"`
	FormerIndexEntries map[string][]string `json:"formerIndexEntries"`
	Replaced           string              `json:"replaced,omitempty"`
}

// RestoreNote puts an archived note back. Its index entries are returned, not re-inserted: where they go
// is a judgment. A note that was distilled in place is swapped: the short version goes to the archive,
// the full one returns.
func RestoreNote(cfg Config, project, file string, now time.Time) (Restored, error) {
	if now.IsZero() {
		now = time.Now()
	}
	events, err := ReadLedger(cfg)
	if err != nil {
		return Restored{}, err
	}
	var last *LedgerEvent
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Event == "apply" && e.Project == project && e.File == file && e.detailStr("archivedTo") != "" {
			last = &events[i]
			break
		}
	}
	if last == nil {
		return Restored{}, fmt.Errorf("no archive record for %s in %s", file, project)
	}
	from := last.detailStr("archivedTo")
	to := filepath.Join(MemoryDir(cfg, project), file)
	if !exists(from) {
		return Restored{}, fmt.Errorf("archived copy is missing at %s; the backup is at %s", from, last.detailStr("backup"))
	}
	replaced := ""
	if exists(to) {
		if last.detailStr("wrote") != file {
			return Restored{}, fmt.Errorf(
				"%s exists again in memory; not overwriting it; the archived copy stays at %s",
				file,
				from,
			)
		}
		replaced = fmt.Sprintf("%s.distilled-%s", from, IsoDay(now))
		if err := os.Rename(to, replaced); err != nil {
			return Restored{}, err
		}
	}
	if err := os.Rename(from, to); err != nil {
		return Restored{}, err
	}
	former := map[string][]string{}
	for k, v := range asMap(last.Detail["indexes"]) {
		if list, ok := v.([]any); ok {
			for _, x := range list {
				former[k] = append(former[k], str(x))
			}
		}
	}
	detail := map[string]any{"from": from, "formerIndexEntries": former}
	if replaced != "" {
		detail["replaced"] = replaced
	}
	err = AppendLedger(
		cfg,
		LedgerEvent{
			Event:    "restore",
			ID:       newID(file),
			TS:       ISO(now),
			Project:  project,
			File:     file,
			Decision: last.Decision,
			Detail:   detail,
		},
	)
	return Restored{RestoredTo: to, FormerIndexEntries: former, Replaced: replaced}, err
}

// ------------------------------------------------------------------------------------------------
// Flags: a visible line at the top of a note. A flag warns the next reader; it never changes the claim.
// ------------------------------------------------------------------------------------------------

// FlagKinds are the kinds of flag a note can carry.
var FlagKinds = []string{"stale", "contradiction", "unverified"}

var reFlagLine = mustRe(`^> \[librarian:(stale|contradiction|unverified) (\d{4}-\d{2}-\d{2})\] (.*)$`)

// IsFlagLine says whether a line is a librarian flag.
func IsFlagLine(l string) bool { return reFlagLine.Test(l) }

// Flag is one warning line in a note.
type Flag struct {
	Kind string `json:"kind"`
	Date string `json:"date"`
	Text string `json:"text"`
}

// ReadFlags lists the flag lines in a body.
func ReadFlags(body string) []Flag {
	out := []Flag{}
	for _, l := range strings.Split(body, "\n") {
		if m := reFlagLine.Find(l); m != nil {
			out = append(out, Flag{m[1], m[2], m[3]})
		}
	}
	return out
}

var reLeadingNewlines = mustRe(`^\n+`)

// FlagNote adds a visible warning line to a note. added is false when the same flag is already there.
func FlagNote(cfg Config, project, file, kind, text string, now time.Time) (added bool, line string, err error) {
	if !containsStr(FlagKinds, kind) {
		return false, "", fmt.Errorf("unknown flag kind %q: use one of %s", kind, strings.Join(FlagKinds, ", "))
	}
	if now.IsZero() {
		now = time.Now()
	}
	p := filepath.Join(MemoryDir(cfg, project), file)
	raw, err := readText(p)
	if err != nil {
		return false, "", err
	}
	clean := oneLine(text)
	line = fmt.Sprintf("> [librarian:%s %s] %s", kind, IsoDay(now), clean)
	fm := ParseFrontmatter(raw)
	for _, f := range ReadFlags(fm.Body) {
		if f.Kind == kind && f.Text == clean {
			return false, line, nil
		}
	}
	head := raw[:fm.BodyOffset]
	body := reLeadingNewlines.ReplaceAllLiteral(raw[fm.BodyOffset:], "")
	sep := ""
	if fm.Has {
		sep = "\n"
	}
	if err := writeKeepingAge(p, head+sep+line+"\n\n"+body); err != nil {
		return false, line, err
	}
	err = AppendLedger(
		cfg,
		LedgerEvent{
			Event:   "flag",
			ID:      newID(file),
			TS:      ISO(now),
			Project: project,
			File:    file,
			Detail:  map[string]any{detailKind: kind, "text": clean},
		},
	)
	return true, line, err
}

// UnflagNote removes flags from a note: all of them, those of one kind, or with text only those whose
// text contains it.
func UnflagNote(cfg Config, project, file, kind, text string, now time.Time) (int, error) {
	if now.IsZero() {
		now = time.Now()
	}
	p := filepath.Join(MemoryDir(cfg, project), file)
	raw, err := readText(p)
	if err != nil {
		return 0, err
	}
	lines := strings.Split(raw, "\n")
	var kept []string
	part := strings.ToLower(oneLine(text))
	removed := 0
	for i := 0; i < len(lines); i++ {
		m := reFlagLine.Find(lines[i])
		if m != nil && (kind == "" || m[1] == kind) && (part == "" || strings.Contains(strings.ToLower(m[3]), part)) {
			removed++
			if i+1 < len(lines) && strings.TrimSpace(lines[i+1]) == "" {
				i++
			}
			continue
		}
		kept = append(kept, lines[i])
	}
	if removed > 0 {
		if err := writeKeepingAge(p, strings.Join(kept, "\n")); err != nil {
			return removed, err
		}
		k := kind
		if k == "" {
			k = "all"
		}
		detail := map[string]any{detailKind: k, "removed": removed}
		if part != "" {
			detail["text"] = part
		}
		err = AppendLedger(
			cfg,
			LedgerEvent{Event: "unflag", ID: newID(file), TS: ISO(now), Project: project, File: file, Detail: detail},
		)
	}
	return removed, err
}

// relabelInIndexes rewrites the index line that points at a note. It needs exactly one such line: with
// several, which one the reader meant is a guess, and a guess does not get to edit MEMORY.md.
func relabelInIndexes(dir string, d LedgerEvent, dry bool) (Applied, error) {
	md, wiki := linkForms(d.File, noteName(filepath.Join(dir, d.File)))
	type hit struct {
		index string
		line  int
	}
	var hits []hit
	texts := map[string][]string{}
	for _, name := range listDir(dir) {
		if !strings.HasSuffix(name, ".md") || name == d.File || (name != IndexFile && !reIndexName.Test(name)) {
			continue
		}
		text, err := readText(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		lines := strings.Split(text, "\n")
		texts[name] = lines
		for i, l := range lines {
			if md.Test(l) || wiki.Test(l) {
				hits = append(hits, hit{name, i})
			}
		}
	}
	switch {
	case len(hits) == 0:
		return Applied{Decision: d, Skipped: "no index line links to it"}, nil
	case len(hits) > 1:
		var where []string
		for _, h := range hits {
			where = append(where, fmt.Sprintf("%s:%d", h.index, h.line+1))
		}
		return Applied{
			Decision: d,
			Skipped: fmt.Sprintf(
				"%d index lines link to it (%s); reword the one you meant by hand",
				len(hits),
				strings.Join(where, ", "),
			),
		}, nil
	}
	h := hits[0]
	lines := texts[h.index]
	old := lines[h.line]
	if strings.TrimSpace(old) == d.IndexLine {
		return Applied{Decision: d, Skipped: "the line already reads that way"}, nil
	}
	// The line may point at other notes too: a rewording that drops one of them unlinks that note.
	oldMd, oldWiki := ExtractLinks(old)
	newMd, newWiki := ExtractLinks(d.IndexLine)
	var dropped []string
	for _, l := range oldMd {
		if !containsStr(newMd, l) {
			dropped = append(dropped, l)
		}
	}
	for _, l := range oldWiki {
		if !containsStr(newWiki, l) {
			dropped = append(dropped, "[["+l+"]]")
		}
	}
	if len(dropped) > 0 {
		return Applied{
			Decision: d,
			Skipped: fmt.Sprintf(
				"the new line would drop the link(s) to %s that %s:%d holds; keep them in it",
				strings.Join(dropped, ", "),
				h.index,
				h.line+1,
			),
		}, nil
	}
	lead := old[:len(old)-len(strings.TrimLeft(old, " \t"))]
	lines[h.line] = lead + d.IndexLine
	if !dry {
		if err := atomicWrite(filepath.Join(dir, h.index), strings.Join(lines, "\n")); err != nil {
			return Applied{}, err
		}
	}
	return Applied{Decision: d, Indexes: map[string][]string{h.index: {strings.TrimSpace(old)}}, Wrote: h.index}, nil
}

var (
	reReviewAfterLine = mustRem(`^([ \t]*)review_after:.*$`)
	reMetadataLine    = mustRem(`^metadata:[ \t]*$`)
)

// SetReviewAfter writes a note's review_after date into its frontmatter: under metadata when the note
// has that block, else at the top level. Like a flag, it is a remark about the note, so the note keeps
// its age.
func SetReviewAfter(cfg Config, project, file, date string) error {
	path := filepath.Join(MemoryDir(cfg, project), file)
	raw, err := readText(path)
	if err != nil {
		return err
	}
	fm := ParseFrontmatter(raw)
	if !fm.Has {
		return fmt.Errorf("%s has no frontmatter to hold review_after", file)
	}
	head, body := raw[:fm.BodyOffset], raw[fm.BodyOffset:]
	switch {
	case reReviewAfterLine.Test(head):
		head = reReviewAfterLine.ReplaceFirst(head, func(m []string) string { return m[1] + "review_after: " + date })
	case reMetadataLine.Test(head):
		// Indent as the block's first key does.
		head = reMetadataLine.ReplaceFirst(head, func(m []string) string {
			rest := head[strings.Index(head, m[0])+len(m[0]):]
			indent := "  "
			if lines := strings.SplitN(strings.TrimPrefix(rest, "\n"), "\n", 2); len(lines) > 0 {
				if ws := lines[0][:len(lines[0])-len(strings.TrimLeft(lines[0], " \t"))]; ws != "" {
					indent = ws
				}
			}
			return m[0] + "\n" + indent + "review_after: " + date
		})
	default:
		closing := strings.LastIndex(head, "\n---")
		if closing < 0 {
			return fmt.Errorf("%s: cannot find the end of the frontmatter", file)
		}
		head = head[:closing+1] + "review_after: " + date + head[closing:]
	}
	return writeKeepingAge(path, head+body)
}
