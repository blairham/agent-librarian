// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// FindingRow is a finding as the index holds it.
type FindingRow struct {
	Project  string   `json:"project"`
	File     string   `json:"file"`
	Check    string   `json:"check"`
	Severity string   `json:"severity"`
	Detail   string   `json:"detail"`
	Related  []string `json:"related"`
}

// NoteRow is a note as the index holds it.
type NoteRow struct {
	Project     string     `json:"project"`
	File        string     `json:"file"`
	Kind        string     `json:"kind"`
	Name        *string    `json:"name"`
	Description *string    `json:"description"`
	Type        *string    `json:"type"`
	Bytes       int64      `json:"bytes"`
	Touched     string     `json:"touched"`
	Born        string     `json:"born"`
	Depth       *int64     `json:"depth"`
	Score       float64    `json:"score"`
	Action      string     `json:"action"`
	AgeDays     int        `json:"ageDays"`
	Provenance  Provenance `json:"provenance"`
	body        string
}

// ErrNotScanned is returned when there is no index yet.
var ErrNotScanned = errors.New("no index")

// NotScannedError says where the index was looked for.
type NotScannedError struct{ DataDir string }

func (e *NotScannedError) Error() string {
	return fmt.Sprintf("No index at %s. Run `librarian scan` first.", e.DataDir)
}

// Is makes errors.Is(err, ErrNotScanned) true.
func (e *NotScannedError) Is(target error) bool { return target == ErrNotScanned }

func openIndex(cfg Config) (*Store, error) {
	if !exists(IndexPath(cfg)) {
		return nil, &NotScannedError{cfg.DataDir}
	}
	return OpenStore(cfg, true)
}

func ns(v any) *string {
	if v == nil {
		return nil
	}
	s := str(v)
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func toNoteRow(r map[string]any, now time.Time) NoteRow {
	n := NoteRow{
		Project: str(r["project"]), File: str(r["file"]), Kind: str(r["kind"]),
		Name: ns(r["name"]), Description: ns(r["description"]), Type: ns(r["type"]),
		Bytes: i64(r[detailBytes]), Touched: str(r["touched"]), Born: str(r["born"]),
		Score: f64(r[detailScore]), Action: str(r["action"]), body: str(r["body"]),
	}
	if r["depth"] != nil {
		d := i64(r["depth"])
		n.Depth = &d
	}
	_ = json.Unmarshal([]byte(str(r["provenance"])), &n.Provenance)
	n.AgeDays = daysBetweenStr(n.Touched, now)
	return n
}

func toFinding(r map[string]any) FindingRow {
	f := FindingRow{
		Project:  str(r["project"]),
		File:     str(r["file"]),
		Check:    str(r["check_id"]),
		Severity: str(r["severity"]),
		Detail:   str(r["detail"]),
		Related:  []string{},
	}
	_ = json.Unmarshal([]byte(orDefault(str(r["related"]), "[]")), &f.Related)
	return f
}

// DefaultProject picks the project to act on: the one named (exactly, by suffix, or by a part), else
// the one with the most notes.
func DefaultProject(cfg Config, wanted string) (string, error) {
	var rows []map[string]any
	db, err := openIndex(cfg)
	switch {
	case err == nil:
		defer func() { _ = db.Close() }()
		if rows, err = db.queryMaps(
			"SELECT project, COUNT(*) n FROM notes WHERE kind = 'note' GROUP BY project ORDER BY n DESC",
		); err != nil {
			return "", err
		}
	case wanted == "":
		return "", err
	}
	// With no index yet (the first scan), a project asked for by name is still found on disk below.
	if wanted != "" {
		for _, match := range []func(string) bool{
			func(p string) bool { return p == wanted },
			func(p string) bool { return strings.HasSuffix(p, wanted) },
			func(p string) bool { return strings.Contains(p, wanted) },
		} {
			for _, r := range rows {
				if p := str(r["project"]); match(p) {
					return p, nil
				}
			}
		}
		for _, p := range ListProjects(cfg) {
			if p == wanted || strings.HasSuffix(p, wanted) {
				return p, nil
			}
		}
		var known []string
		for _, r := range rows {
			known = append(known, str(r["project"]))
		}
		return "", fmt.Errorf("unknown project %q; known: %s", wanted, strings.Join(known, ", "))
	}
	if len(rows) == 0 {
		return "", errors.New("no notes indexed yet")
	}
	return str(rows[0]["project"]), nil
}

// RetentionDays is how long the harness keeps a transcript before deleting it, in days.
func RetentionDays(cfg Config) int {
	s := readJSON(filepath.Join(cfg.ClaudeHome, "settings.json"))
	if n, ok := s["cleanupPeriodDays"].(float64); ok && n > 0 && !math.IsInf(n, 0) {
		return int(n)
	}
	return 30
}

// ScanHealth says whether the evidence is safe.
type ScanHealth struct {
	LastScan      string `json:"lastScan,omitempty"`
	AgeDays       *int   `json:"ageDays,omitempty"`
	RetentionDays int    `json:"retentionDays"`
	// Undigested counts transcripts on disk with no digest yet, or changed since theirs was taken.
	Undigested int `json:"undigested"`
	// FirstLoss is the day the harness is due to delete the oldest of them.
	FirstLoss string `json:"firstLoss,omitempty"`
	DaysLeft  *int   `json:"daysLeft,omitempty"`
	// Late: the last scan is older than half the retention period.
	Late bool `json:"late"`
	// LastScheduled is the last scan the machine's scheduler started, if any.
	LastScheduled string `json:"lastScheduled,omitempty"`
	Warning       string `json:"warning,omitempty"`
}

// GetScanHealth checks the evidence. A digest can only be taken while the transcript exists, so what
// matters is how long ago the last scan ran against how long the harness keeps transcripts. It works
// without an index.
func GetScanHealth(cfg Config, now time.Time) ScanHealth {
	retention := RetentionDays(cfg)
	lastScan := ""
	type known struct{ size, mtime int64 }
	seen := map[string]known{}
	if exists(IndexPath(cfg)) {
		if db, err := OpenStore(cfg, true); err == nil {
			db.GetMeta("lastScan", &lastScan)
			if rows, err := db.queryMaps("SELECT path, size, mtime FROM digests"); err == nil {
				for _, r := range rows {
					seen[str(r["path"])] = known{i64(r["size"]), i64(r["mtime"])}
				}
			}
			_ = db.Close()
		}
	}
	undigested := 0
	var oldest time.Time
	for _, f := range TranscriptFiles(cfg, ListProjects(cfg)) {
		st, err := os.Stat(f.Path)
		if err != nil {
			continue
		}
		if prev, ok := seen[f.Path]; ok && prev.size == st.Size() && prev.mtime == st.ModTime().UnixMilli() {
			continue
		}
		undigested++
		if oldest.IsZero() || st.ModTime().Before(oldest) {
			oldest = st.ModTime()
		}
	}
	out := ScanHealth{LastScan: lastScan, RetentionDays: retention, Undigested: undigested}
	if lastScan != "" {
		a := daysBetweenStr(lastScan, now)
		out.AgeDays = &a
		out.Late = float64(a) > float64(retention)/2
	} else {
		out.Late = undigested > 0 && float64(DaysBetween(oldest, now)) > float64(retention)/2
	}
	if undigested > 0 {
		out.FirstLoss = IsoDay(oldest.Add(time.Duration(retention) * 24 * time.Hour))
		left := retention - DaysBetween(oldest, now)
		out.DaysLeft = &left
	}
	for _, e := range ReadScanLog(cfg) {
		if e.Scheduled && e.Skipped == "" {
			out.LastScheduled = e.TS
		}
	}
	if out.Late {
		when := "No scan has run yet"
		if out.AgeDays != nil {
			when = fmt.Sprintf(
				"The last scan was %d days ago, more than half the %d-day transcript retention",
				*out.AgeDays,
				retention,
			)
		}
		risk := "No transcript is waiting, so nothing is at risk yet."
		if undigested > 0 {
			due := "now"
			if *out.DaysLeft > 0 {
				due = fmt.Sprintf("in %d day(s), on %s", *out.DaysLeft, out.FirstLoss)
			}
			risk = fmt.Sprintf("%d transcript(s) are not digested; the oldest is due to be deleted %s.", undigested, due)
		}
		out.Warning = fmt.Sprintf(
			"%s. %s Run `librarian scan`; `librarian schedule` prints an entry that runs it daily.",
			when,
			risk,
		)
	}
	return out
}

// StoreStatus is another harness's store as the last scan found it.
type StoreStatus struct {
	Store string `json:"store"`
	Label string `json:"label"`
	Path  string `json:"path"`
	Read  bool   `json:"read"`
	Why   string `json:"why,omitempty"`
	Notes int    `json:"notes"`
	// PastReview counts notes older than the default review age.
	PastReview int    `json:"pastReview"`
	Newest     string `json:"newest,omitempty"`
}

// IndexStatus is how full the injected index is.
type IndexStatus struct {
	Bytes     int64 `json:"bytes"`
	Lines     int   `json:"lines"`
	BudgetPct int   `json:"budgetPct"`
}

// ProjectStatus is one project's numbers.
type ProjectStatus struct {
	Project        string       `json:"project"`
	Notes          int          `json:"notes"`
	Indexes        int          `json:"indexes"`
	Bytes          int64        `json:"bytes"`
	ByType         *Counts      `json:"byType"`
	Grades         *Counts      `json:"grades"`
	OriginKnown    int          `json:"originKnown"`
	OriginInferred int          `json:"originInferred"`
	Findings       *Counts      `json:"findings"`
	Index          *IndexStatus `json:"index,omitempty"`
	Unreachable    int          `json:"unreachable"`
	Queue          int          `json:"queue"`
}

// Status is the state of the memory library.
type Status struct {
	LastScan string  `json:"lastScan,omitempty"`
	Window   *Window `json:"window,omitempty"`
	// PrStatesChecked says whether the last scan made that lookup.
	PrStatesChecked bool `json:"prStatesChecked"`
	// PrStatesAsOf is when pull-request states were last looked up. A scan without the lookup reuses them.
	PrStatesAsOf string `json:"prStatesAsOf,omitempty"`
	// TicketStatesAsOf is when ticket states were last looked up; empty when they never were.
	TicketStatesAsOf string          `json:"ticketStatesAsOf,omitempty"`
	Stores           []StoreStatus   `json:"stores"`
	Scan             ScanHealth      `json:"scan"`
	Projects         []ProjectStatus `json:"projects"`
	PendingDecisions int             `json:"pendingDecisions"`
	// ProposalsWaiting counts notes proposed by the reflection pass that nobody accepted or rejected yet.
	ProposalsWaiting int `json:"proposalsWaiting"`
	DecisionsLogged  int `json:"decisionsLogged"`
}

// GetStatus reads the state of the library from the index.
func GetStatus(cfg Config, now time.Time) (Status, error) {
	if now.IsZero() {
		now = time.Now()
	}
	db, err := openIndex(cfg)
	if err != nil {
		return Status{}, err
	}
	defer func() { _ = db.Close() }()
	out := Status{Stores: []StoreStatus{}, Projects: []ProjectStatus{}, Scan: GetScanHealth(cfg, now)}
	db.GetMeta("lastScan", &out.LastScan)
	var w Window
	if db.GetMeta("window", &w) {
		out.Window = &w
	}
	db.GetMeta("gh", &out.PrStatesChecked)
	var at sql.NullString
	if qerr := db.QueryRowContext(context.Background(), "SELECT MAX(fetched) FROM pr_states").Scan(&at); qerr != nil {
		return out, qerr
	}
	out.PrStatesAsOf = at.String
	db.GetMeta("ticketsLookedUp", &out.TicketStatesAsOf)
	var stores []StoreStatus
	db.GetMeta("stores", &stores)
	limit := ISO(now.Add(-time.Duration(cfg.StaleDays["default"]) * 24 * time.Hour))
	for _, s := range stores {
		if s.Read {
			touched := storeTouched(db, s.Store)
			sort.Strings(touched)
			for _, t := range touched {
				if t < limit {
					s.PastReview++
				}
			}
			if len(touched) > 0 {
				s.Newest = touched[len(touched)-1]
			}
		}
		out.Stores = append(out.Stores, s)
	}
	out.PendingDecisions = len(PendingDecisions(cfg, ""))
	out.ProposalsWaiting = len(ListProposals(cfg))
	for _, e := range readLedgerQuiet(cfg) {
		if e.Event == eventDecide {
			out.DecisionsLogged++
		}
	}
	projects, err := db.queryMaps("SELECT DISTINCT project FROM notes ORDER BY project")
	if err != nil {
		return out, err
	}
	for _, pr := range projects {
		project := str(pr["project"])
		ps, err := projectStatus(cfg, db, project, now)
		if err != nil {
			return out, err
		}
		out.Projects = append(out.Projects, ps)
	}
	return out, nil
}

func projectStatus(cfg Config, db *Store, project string, now time.Time) (ProjectStatus, error) {
	rows, err := db.queryMaps("SELECT * FROM notes WHERE project = ?", project)
	if err != nil {
		return ProjectStatus{}, err
	}
	ps := ProjectStatus{Project: project, ByType: NewCounts(), Grades: NewCounts(), Findings: NewCounts()}
	var root *NoteRow
	for _, r := range rows {
		n := toNoteRow(r, now)
		ps.Bytes += n.Bytes
		if n.Kind != KindNote {
			ps.Indexes++
			if n.Kind == "index-root" && root == nil {
				nn := n
				root = &nn
			}
			continue
		}
		ps.Notes++
		ps.ByType.Add(orDefault(deref(n.Type), "untyped"), 1)
		ps.Grades.Add(n.Provenance.Grade, 1)
		if o := n.Provenance.Origin; o != nil {
			switch o.Confidence {
			case "recorded":
				ps.OriginKnown++
			case "inferred":
				ps.OriginInferred++
			}
		}
		if n.Depth == nil {
			ps.Unreachable++
		}
		if n.Score >= 4 {
			ps.Queue++
		}
	}
	frows, err := db.queryMaps(
		"SELECT check_id, COUNT(DISTINCT file) n FROM findings WHERE project = ? GROUP BY check_id ORDER BY n DESC",
		project,
	)
	if err != nil {
		return ps, err
	}
	for _, f := range frows {
		ps.Findings.Add(str(f["check_id"]), int(i64(f["n"])))
	}
	if root != nil {
		ps.Index = &IndexStatus{
			Bytes:     root.Bytes,
			Lines:     len(strings.Split(root.body, "\n")),
			BudgetPct: int(jsRound(100 * float64(root.Bytes) / float64(cfg.IndexBudget.Bytes))),
		}
	}
	return ps, nil
}

// storeTouched: an index built before other stores were read has no table for them: that is "none", not an error.
func storeTouched(db *Store, store string) []string {
	rows, err := db.queryMaps("SELECT touched FROM store_notes WHERE store = ?", store)
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range rows {
		out = append(out, str(r["touched"]))
	}
	return out
}

// QueueItem is a note on the reading list, with its findings.
type QueueItem struct {
	NoteRow
	Findings []FindingRow `json:"findings"`
}

// QueueOptions filters the reading list.
type QueueOptions struct {
	Project string
	Top     int
	Action  string
	// Check: asking for one check is how a check on trial is sampled; its findings do not score, so no
	// minimum applies.
	Check    string
	MinScore *float64
	Now      time.Time
}

// Queue is the librarian's reading list, most suspect first.
func Queue(cfg Config, opts QueueOptions) ([]QueueItem, error) {
	db, err := openIndex(cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	minScore := 1.0
	if opts.Check != "" {
		minScore = 0
	}
	if opts.MinScore != nil {
		minScore = *opts.MinScore
	}
	where := []string{"kind = 'note'", "score >= ?"}
	args := []any{minScore}
	if opts.Project != "" {
		where = append(where, "project = ?")
		args = append(args, opts.Project)
	}
	if opts.Action != "" {
		where = append(where, "action = ?")
		args = append(args, opts.Action)
	}
	if opts.Check != "" {
		where = append(
			where,
			"EXISTS (SELECT 1 FROM findings f WHERE f.project = notes.project AND f.file = notes.file AND f.check_id LIKE ?)",
		)
		args = append(args, opts.Check+"%")
	}
	top := opts.Top
	if top == 0 {
		top = 25
	}
	rows, err := db.queryMaps(
		"SELECT * FROM notes WHERE "+strings.Join(where, " AND ")+" ORDER BY score DESC, touched ASC LIMIT ?",
		append(args, top)...,
	)
	if err != nil {
		return nil, err
	}
	out := []QueueItem{}
	for _, r := range rows {
		fs, err := findingsOf(db, str(r["project"]), str(r["file"]), false)
		if err != nil {
			return nil, err
		}
		out = append(out, QueueItem{NoteRow: toNoteRow(r, now), Findings: fs})
	}
	return out, nil
}

func findingsOf(db *Store, project, file string, skipInfo bool) ([]FindingRow, error) {
	q := "SELECT * FROM findings WHERE project = ? AND file = ?"
	if skipInfo {
		q += " AND severity != 'info'"
	}
	rows, err := db.queryMaps(q, project, file)
	if err != nil {
		return nil, err
	}
	out := []FindingRow{}
	for _, r := range rows {
		out = append(out, toFinding(r))
	}
	return out, nil
}

// NoteInfo is one note with everything known about it.
type NoteInfo struct {
	NoteRow
	Path      string        `json:"path"`
	Body      string        `json:"body"`
	Findings  []FindingRow  `json:"findings"`
	Flags     []Flag        `json:"flags"`
	Decisions []LedgerEvent `json:"decisions"`
}

// GetNoteInfo reads one note with everything known about it: where it came from, what is wrong with it,
// what was decided. It returns nil when no note matches ref (a file name, a note name, or a part of either).
func GetNoteInfo(cfg Config, ref, project string, now time.Time) (*NoteInfo, error) {
	db, err := openIndex(cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	if now.IsZero() {
		now = time.Now()
	}
	file := ref
	if !strings.HasSuffix(file, ".md") {
		file += ".md"
	}
	scope := ""
	var extra []any
	if project != "" {
		scope = " AND project = ?"
		extra = []any{project}
	}
	var row map[string]any
	for _, q := range []struct {
		sql string
		arg any
	}{
		{"SELECT * FROM notes WHERE file = ?" + scope, file},
		{"SELECT * FROM notes WHERE name = ?" + scope, ref},
		{"SELECT * FROM notes WHERE file LIKE ?" + scope + " ORDER BY length(file) LIMIT 1", "%" + strings.TrimSuffix(ref, ".md") + "%"},
	} {
		rows, err := db.queryMaps(q.sql, append([]any{q.arg}, extra...)...)
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			row = rows[0]
			break
		}
	}
	if row == nil {
		return nil, nil //nolint:nilnil // no match is not an error
	}
	n := toNoteRow(row, now)
	fs, err := findingsOf(db, n.Project, n.File, false)
	if err != nil {
		return nil, err
	}
	decisions := []LedgerEvent{}
	for _, e := range readLedgerQuiet(cfg) {
		if e.Project == n.Project && e.File == n.File {
			decisions = append(decisions, e)
		}
	}
	return &NoteInfo{
		NoteRow:   n,
		Path:      filepath.Join(MemoryDir(cfg, n.Project), n.File),
		Body:      n.body,
		Findings:  fs,
		Flags:     ReadFlags(n.body),
		Decisions: decisions,
	}, nil
}

// RecallHit is one search result.
type RecallHit struct {
	Project     string  `json:"project"`
	File        string  `json:"file"`
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Type        *string `json:"type"`
	Snippet     string  `json:"snippet"`
	AgeDays     int     `json:"ageDays"`
	Grade       string  `json:"grade"`
	// Cautions are reasons not to take the note at its word. Empty means nothing is known against it.
	Cautions []string `json:"cautions"`
	// Source is set when the note is held by another harness: the store's name. Such a hit has no grade
	// and no checks.
	Source string `json:"source,omitempty"`
}

// RecallOptions narrows a search.
type RecallOptions struct {
	Project string
	K       int
	Now     time.Time
}

var reStaleCheck = mustRe(`^(stale|contradiction|duplicate)\.`)

func collapseSpace(s string) string { return mustReSpace.ReplaceAllLiteral(s, " ") }

var mustReSpace = mustRe(`\s+`)

// Recall searches memory. Every hit carries its age, its provenance grade and any known problem, so a
// stale fact is not returned with total confidence.
func Recall(cfg Config, query string, opts RecallOptions) ([]RecallHit, error) {
	db, err := openIndex(cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	k := opts.K
	if k == 0 {
		k = 8
	}
	run := func(match string) ([]map[string]any, error) {
		scope := ""
		args := []any{match}
		if opts.Project != "" {
			scope = "AND notes_fts.project = ?"
			args = append(args, opts.Project)
		}
		return db.queryMaps(
			`SELECT n.*, snippet(notes_fts, 4, '«', '»', ' … ', 18) snip FROM notes_fts JOIN notes n ON n.project = notes_fts.project AND n.file = notes_fts.file
           WHERE notes_fts MATCH ? `+scope+` ORDER BY bm25(notes_fts, 0, 0, 6, 4, 1) LIMIT ?`,
			append(args, k)...,
		)
	}
	rows, err := run(FtsQuery(query))
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		if rows, err = run(FtsAny(query)); err != nil {
			return nil, err
		}
	}
	hits := []RecallHit{}
	for _, r := range rows {
		n := toNoteRow(r, now)
		fs, err := findingsOf(db, n.Project, n.File, true)
		if err != nil {
			return nil, err
		}
		cautions := []string{}
		for _, f := range fs {
			if reStaleCheck.Test(f.Check) {
				cautions = append(cautions, f.Check+": "+f.Detail)
			}
		}
		var flags []string
		for _, fl := range ReadFlags(n.body) {
			flags = append(flags, fmt.Sprintf("flagged %s on %s: %s", fl.Kind, fl.Date, fl.Text))
		}
		// Flags come first, the last one at the top.
		for _, f := range flags {
			cautions = append([]string{f}, cautions...)
		}
		hits = append(
			hits,
			RecallHit{
				Project:     n.Project,
				File:        n.File,
				Name:        n.Name,
				Description: n.Description,
				Type:        n.Type,
				Snippet:     collapseSpace(str(r["snip"])),
				AgeDays:     n.AgeDays,
				Grade:       n.Provenance.Grade,
				Cautions:    cautions,
			},
		)
	}
	return append(hits, recallStores(db, cfg, query, min(3, k), now)...), nil
}

// recallStores finds hits among the notes other harnesses hold, each marked with its store. They come
// after this harness's own.
func recallStores(db *Store, cfg Config, query string, k int, now time.Time) []RecallHit {
	run := func(match string) ([]map[string]any, error) {
		return db.queryMaps(
			`SELECT s.*, snippet(store_notes_fts, 4, '«', '»', ' … ', 18) snip FROM store_notes_fts JOIN store_notes s ON s.store = store_notes_fts.store AND s.id = store_notes_fts.id
         WHERE store_notes_fts MATCH ? ORDER BY bm25(store_notes_fts, 0, 0, 6, 4, 1) LIMIT ?`,
			match,
			k,
		)
	}
	rows, err := run(FtsQuery(query))
	if err != nil {
		// an index built before other stores were read
		return nil
	}
	if len(rows) == 0 {
		if rows, err = run(FtsAny(query)); err != nil {
			return nil
		}
	}
	var out []RecallHit
	for _, r := range rows {
		age := daysBetweenStr(str(r["touched"]), now)
		store := str(r["store"])
		cautions := []string{
			fmt.Sprintf("held by %s, not by this harness: no check has run on it, and this kit cannot change it", store),
		}
		if age > cfg.StaleDays["default"] {
			cautions = append(
				cautions,
				fmt.Sprintf("written %d days ago, past the review age of %d", age, cfg.StaleDays["default"]),
			)
		}
		out = append(
			out,
			RecallHit{
				Project:     "store:" + store,
				File:        str(r["name"]),
				Name:        ns(r["name"]),
				Description: ns(r["description"]),
				Snippet:     collapseSpace(str(r["snip"])),
				AgeDays:     age,
				Grade:       "-",
				Cautions:    cautions,
				Source:      store,
			},
		)
	}
	return out
}

// PromptHit is one past prompt that matches.
type PromptHit struct {
	Session string `json:"session"`
	Project string `json:"project"`
	TS      string `json:"ts"`
	Text    string `json:"text"`
}

// RecallPrompts searches what the user asked, across every session on record: the event log under the notes.
func RecallPrompts(cfg Config, query string, k int) ([]PromptHit, error) {
	db, err := openIndex(cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	if k == 0 {
		k = 10
	}
	rows, err := db.queryMaps(
		"SELECT session, project_path project, ts, text FROM prompts_fts WHERE prompts_fts MATCH ? ORDER BY bm25(prompts_fts) LIMIT ?",
		FtsQuery(query),
		k,
	)
	if err != nil {
		return nil, err
	}
	out := []PromptHit{}
	for _, r := range rows {
		out = append(out, PromptHit{str(r["session"]), str(r["project"]), str(r["ts"]), cut(str(r["text"]), 300)})
	}
	return out, nil
}

// DraftRelated is a note on file that a draft overlaps.
type DraftRelated struct {
	File        string  `json:"file"`
	Name        *string `json:"name"`
	Description *string `json:"description"`
	AgeDays     int     `json:"ageDays"`
	Grade       string  `json:"grade"`
	// Flags are flag lines a reader left on the note, as "kind date: text".
	Flags   []string `json:"flags"`
	Why     []string `json:"why"`
	Overlap float64  `json:"overlap"`
	// Wording is the share of the draft's distinct words that the note also uses, 0 to 1.
	Wording float64 `json:"wording"`
	// Focus is the share of the note's distinct words that the draft also uses, 0 to 1. A long note uses
	// most words of any short draft: this is what tells the two apart.
	Focus float64 `json:"focus"`
}

// DraftCheck is the verdict on a draft: clear (write it), update-existing (one note on file covers the
// subject) or read-first (notes on file may collide).
type DraftCheck struct {
	Verdict string `json:"verdict"`
	// Existing are the notes the verdict is about: the ones to update, or to read first. Empty when clear.
	Existing []string       `json:"existing"`
	Related  []DraftRelated `json:"related"`
	Advice   string         `json:"advice"`
}

// DraftOptions scopes a draft check.
type DraftOptions struct {
	Project string
	K       int
	Now     time.Time
	// Exclude is the file the draft is a new version of: it always overlaps, so it is left out.
	Exclude string
}

const linkedWhy = "the draft links to it"

// How much of a note the draft's words must be before wording counts: a tenth to be worth reading, a
// quarter to cover the subject.
const (
	focusRead  = 0.1
	focusCover = 0.25
)

func refEntities(r Refs) []string {
	var out []string
	for _, p := range r.PRs {
		out = append(out, fmt.Sprintf("#%d", p))
	}
	out = append(out, r.Tickets...)
	out = append(out, r.SHAs...)
	return append(out, r.Paths...)
}

type scoredRow struct {
	row     map[string]any
	why     []string
	overlap float64
}

// CheckDraft is run before writing a note. New information that collides with old must update the old
// note or be flagged against it; a second note saying something different is how a memory starts to
// contradict itself.
func CheckDraft(cfg Config, draft string, opts DraftOptions) (DraftCheck, error) {
	db, err := openIndex(cfg)
	if err != nil {
		return DraftCheck{}, err
	}
	defer func() { _ = db.Close() }()
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	mine := map[string]bool{}
	for _, e := range refEntities(ExtractRefs(draft)) {
		mine[e] = true
	}
	scope := ""
	var extra []any
	if opts.Project != "" {
		scope = "AND notes_fts.project = ?"
		extra = []any{opts.Project}
	}
	// A new version of a note always overlaps the version on file: the caller names it and it is left out.
	others := func(rows []map[string]any) []map[string]any {
		if opts.Exclude == "" {
			return rows
		}
		var out []map[string]any
		for _, r := range rows {
			if str(r["file"]) != opts.Exclude {
				out = append(out, r)
			}
		}
		return out
	}
	toks := Tokens(draft)
	if len(toks) > 60 {
		toks = toks[:60]
	}
	lexRows, err := db.queryMaps(
		`SELECT n.*, bm25(notes_fts, 0, 0, 6, 4, 1) rank FROM notes_fts JOIN notes n ON n.project = notes_fts.project AND n.file = notes_fts.file WHERE notes_fts MATCH ? `+scope+` ORDER BY rank LIMIT 30`,
		append([]any{FtsAny(strings.Join(toks, " "))}, extra...)...,
	)
	if err != nil {
		return DraftCheck{}, err
	}
	lexical := others(lexRows)
	// A note the draft links to is listed, so a reader sees it. It never decides the verdict: notes link to
	// their neighbours all the time, and a link says the writer knows the note, not that the two collide.
	md, wiki := ExtractLinks(draft)
	linked := map[string]bool{}
	for _, l := range append(md, wiki...) {
		if s := Slug(strings.TrimSuffix(lastSegment(l), ".md")); s != "" {
			linked[s] = true
		}
	}
	var all []map[string]any
	if len(mine) > 0 || len(linked) > 0 {
		q := "SELECT * FROM notes WHERE kind = 'note'"
		var args []any
		if opts.Project != "" {
			q += " AND project = ?"
			args = append(args, opts.Project)
		}
		rows, err := db.queryMaps(q, args...)
		if err != nil {
			return DraftCheck{}, err
		}
		all = others(rows)
	}

	scored := map[string]*scoredRow{}
	var order []string
	for i, row := range lexical {
		if i < 8 {
			f := str(row["file"])
			if _, ok := scored[f]; !ok {
				order = append(order, f)
			}
			scored[f] = &scoredRow{row, []string{fmt.Sprintf("similar wording (rank %d)", i+1)}, math.Max(0, float64(8-i)) / 8}
		}
	}
	for _, row := range all {
		var prov struct {
			Refs Refs `json:"refs"`
		}
		_ = json.Unmarshal([]byte(str(row["provenance"])), &prov)
		var shared []string
		for _, e := range refEntities(prov.Refs) {
			if mine[e] {
				shared = append(shared, e)
			}
		}
		isLinked := linked[Slug(strings.TrimSuffix(str(row["file"]), ".md"))] ||
			(row["name"] != nil && linked[Slug(str(row["name"]))])
		if len(shared) == 0 && !isLinked {
			continue
		}
		f := str(row["file"])
		cur := scored[f]
		if cur == nil {
			cur = &scoredRow{row: row}
			scored[f] = cur
			order = append(order, f)
		}
		if len(shared) > 0 {
			cur.why = append(cur.why, "also about "+strings.Join(firstN(shared, 4), ", "))
		}
		if isLinked {
			cur.why = append(cur.why, linkedWhy)
			cur.overlap += 0.5
		}
		cur.overlap += float64(len(shared))
	}
	names := func(why []string) bool {
		for _, w := range why {
			if strings.HasPrefix(w, "also about") {
				return true
			}
		}
		return false
	}
	isStrong := func(r *scoredRow) bool { return names(r.why) || r.overlap >= 0.85 }
	ranked := make([]*scoredRow, 0, len(order))
	for _, f := range order {
		ranked = append(ranked, scored[f])
	}
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].overlap > ranked[j].overlap })
	// Once a note clearly on the same subject is found, weaker word matches are noise: leave them out.
	anyStrong := false
	for _, r := range ranked {
		if isStrong(r) {
			anyStrong = true
		}
	}
	kept := ranked
	if anyStrong {
		kept = nil
		for _, r := range ranked {
			if isStrong(r) || r.overlap >= 0.7 {
				kept = append(kept, r)
			}
		}
	}
	words := map[string]bool{}
	for _, t := range Tokens(draft) {
		words[t] = true
	}
	k := opts.K
	if k == 0 {
		k = 6
	}
	related := []DraftRelated{}
	for i, r := range kept {
		if i >= k {
			break
		}
		row := r.row
		var prov struct {
			Grade string `json:"grade"`
		}
		_ = json.Unmarshal([]byte(str(row["provenance"])), &prov)
		var flags []string
		for _, f := range ReadFlags(str(row["body"])) {
			flags = append(flags, fmt.Sprintf("%s %s: %s", f.Kind, f.Date, f.Text))
		}
		if flags == nil {
			flags = []string{}
		}
		theirs := map[string]bool{}
		for _, t := range Tokens(str(row["name"]) + " " + str(row["description"]) + " " + str(row["body"])) {
			theirs[t] = true
		}
		wording, focus := 0.0, 0.0
		if len(words) > 0 && len(theirs) > 0 {
			shared := 0
			for w := range words {
				if theirs[w] {
					shared++
				}
			}
			wording = jsRound(100*float64(shared)/float64(len(words))) / 100
			focus = jsRound(100*float64(shared)/float64(len(theirs))) / 100
		}
		related = append(related, DraftRelated{
			File: str(row["file"]), Name: ns(row["name"]), Description: ns(row["description"]),
			AgeDays: daysBetweenStr(str(row["touched"]), now), Grade: orDefault(prov.Grade, "?"), Flags: flags,
			Why: r.why, Overlap: jsRound(r.overlap*100) / 100, Wording: wording, Focus: focus,
		})
	}
	return draftVerdict(related), nil
}

// draftVerdict reads the verdict off the related notes. Ranking first by wording is not evidence: some
// note always ranks first. Nor is using the draft's words: a note fifty times the draft's length uses
// most of them whatever it is about. So wording counts only together with focus, the share of the note's
// own words that the draft uses. A note is worth reading when it names something the draft names, or
// the wording matches both ways. It covers the subject when a shared name and the wording agree, or
// nearly all words do.
func draftVerdict(related []DraftRelated) DraftCheck {
	names := func(r DraftRelated) bool {
		for _, w := range r.Why {
			if strings.HasPrefix(w, "also about") {
				return true
			}
		}
		return false
	}
	var strong, covers []DraftRelated
	for _, r := range related {
		if names(r) || (r.Wording >= 0.5 && r.Focus >= focusRead) {
			strong = append(strong, r)
		}
	}
	for _, r := range strong {
		if (names(r) && r.Wording >= 0.5 && r.Focus >= focusRead) || (r.Wording >= 0.75 && r.Focus >= focusCover) {
			covers = append(covers, r)
		}
	}
	files := func(rs []DraftRelated) []string {
		out := []string{}
		for _, r := range rs {
			out = append(out, r.File)
		}
		return out
	}
	var verdict, advice string
	switch {
	case len(covers) > 0:
		verdict = "update-existing"
		cover, that := "covers", "that note"
		if len(covers) > 1 {
			cover, that = "cover", "the one that fits"
		}
		advice = fmt.Sprintf(
			"%s already %s this subject. Update %s; do not write a second version. If the draft disagrees with it, say in the old note what changed and why, or flag the contradiction on both.",
			strings.Join(files(covers), ", "),
			cover,
			that,
		)
	case len(strong) > 0:
		verdict = "read-first"
		advice = fmt.Sprintf(
			"Read %s first. If the draft agrees, update that note. If it disagrees, do not write a second version: update the old note and say what changed and why, or flag the contradiction on both.",
			strings.Join(files(strong), ", "),
		)
	default:
		verdict = "clear"
		if len(related) > 0 {
			advice = "Loosely related notes exist. Skim the top ones; link to them with [[name]] instead of repeating what they say."
		} else {
			advice = "Nothing on file overlaps this draft. Write it as a new note, with how you know it and today's date."
		}
	}
	existing := files(strong)
	if len(covers) > 0 {
		existing = files(covers)
	}
	return DraftCheck{Verdict: verdict, Existing: existing, Related: related, Advice: advice}
}

// ToolFilter narrows the catalog.
type ToolFilter struct {
	Intent string
	Kind   string
	Status string
	Query  string
	K      int
}

func readToolEntries(db *Store) ([]ToolEntry, error) {
	rows, err := db.queryMaps("SELECT json FROM tools")
	if err != nil {
		return nil, err
	}
	out := []ToolEntry{}
	for _, r := range rows {
		var e ToolEntry
		if json.Unmarshal([]byte(str(r["json"])), &e) == nil {
			out = append(out, e)
		}
	}
	return out, nil
}

// Tools lists the catalog. With a query it answers "which tool for this?".
func Tools(cfg Config, filter ToolFilter) ([]ToolEntry, error) {
	db, err := openIndex(cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	all, err := readToolEntries(db)
	if err != nil {
		return nil, err
	}
	var entries []ToolEntry
	if filter.Query != "" {
		// Two ways a tool can answer "which tool for this?": its own text matches the words, or the
		// words name an intent group it belongs to. Among candidates, the one in real use ranks higher.
		byID := map[string]ToolEntry{}
		for _, e := range all {
			byID[e.ID] = e
		}
		ids, err := db.queryMaps(
			"SELECT id FROM tools_fts WHERE tools_fts MATCH ? ORDER BY bm25(tools_fts, 0, 8, 3, 5) LIMIT 60",
			FtsAny(filter.Query),
		)
		if err != nil {
			return nil, err
		}
		guessed := IntentOf(cfg, "query", filter.Query, "")
		score := map[string]float64{}
		var order []string
		for i, r := range ids {
			id := str(r["id"])
			if _, ok := score[id]; !ok {
				order = append(order, id)
			}
			score[id] = math.Max(0.5, 6-float64(i)*0.4)
		}
		if guessed != "uncategorized" {
			for _, e := range all {
				if e.Intent == guessed && e.Usage.Calls > 0 {
					if _, ok := score[e.ID]; !ok {
						order = append(order, e.ID)
					}
					score[e.ID] += 3
				}
			}
		}
		type ranked struct {
			e ToolEntry
			s float64
		}
		var list []ranked
		for _, id := range order {
			e, ok := byID[id]
			if !ok {
				continue
			}
			list = append(list, ranked{e, score[id] + math.Log10(1+float64(e.Usage.Calls))*1.5})
		}
		sort.SliceStable(list, func(i, j int) bool { return list[i].s > list[j].s })
		for _, r := range list {
			entries = append(entries, r.e)
		}
	} else {
		entries = all
		sort.SliceStable(entries, func(i, j int) bool {
			if entries[i].Intent != entries[j].Intent {
				return entries[i].Intent < entries[j].Intent
			}
			return entries[i].Usage.Calls > entries[j].Usage.Calls
		})
	}
	out := []ToolEntry{}
	for _, e := range entries {
		if (filter.Intent == "" || e.Intent == filter.Intent) && (filter.Kind == "" || e.Kind == filter.Kind) &&
			(filter.Status == "" || e.hasStatus(filter.Status)) {
			out = append(out, e)
		}
	}
	if filter.K > 0 && len(out) > filter.K {
		out = out[:filter.K]
	}
	return out, nil
}

// GetCatalogSummary counts the catalog and writes its recommendations.
func GetCatalogSummary(cfg Config) (CatalogSummary, error) {
	db, err := openIndex(cfg)
	if err != nil {
		return CatalogSummary{}, err
	}
	defer func() { _ = db.Close() }()
	var w Window
	db.GetMeta("window", &w)
	entries, err := readToolEntries(db)
	if err != nil {
		return CatalogSummary{}, err
	}
	return SummarizeCatalog(entries, w), nil
}

// UnsavedLesson is something the user said that sounds like a standing rule or a correction, in a
// session that wrote no note soon after.
type UnsavedLesson struct {
	Session string `json:"session"`
	TS      string `json:"ts"`
	Text    string `json:"text"`
	// Kind is "durable" or "correction".
	Kind    string `json:"kind"`
	Project string `json:"project"`
}

// UnsavedOptions scopes the search for unsaved lessons.
type UnsavedOptions struct {
	Project   string
	SinceDays int
	K         int
	Now       time.Time
}

// UnsavedLessons lists things the user said that sound like a standing rule or a correction, in sessions
// that wrote no note within the following hour. Candidates for what a later reflection pass should
// turn into memory.
func UnsavedLessons(cfg Config, opts UnsavedOptions) ([]UnsavedLesson, error) {
	db, err := openIndex(cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	sinceDays := opts.SinceDays
	if sinceDays == 0 {
		sinceDays = 30
	}
	since := ISO(now.Add(-time.Duration(sinceDays) * 24 * time.Hour))
	rows, err := db.queryMaps(
		"SELECT session, project_path, ts, text, correction, durable FROM prompts WHERE ts >= ? AND (durable = 1 OR correction = 1) AND text NOT LIKE '/%' ORDER BY ts DESC",
		since,
	)
	if err != nil {
		return nil, err
	}
	digests, err := db.AllDigests()
	if err != nil {
		return nil, err
	}
	writes := map[string][]string{}
	scanned := map[string]bool{}
	for _, d := range digests {
		scanned[d.Session] = true
		for _, w := range d.Digest.MemoryWrites {
			writes[d.Session] = append(writes[d.Session], w.TS)
		}
	}
	out := []UnsavedLesson{}
	for _, r := range rows {
		session, ts := str(r["session"]), str(r["ts"])
		// Without the transcript we cannot tell whether a note followed, so say nothing about that session.
		if !scanned[session] {
			continue
		}
		if opts.Project != "" && !strings.Contains(str(r["project_path"]), opts.Project) {
			continue
		}
		end := ISO(MustTime(ts).Add(time.Hour))
		followed := false
		for _, w := range writes[session] {
			if w >= ts && w <= end {
				followed = true
				break
			}
		}
		if followed {
			continue
		}
		kind := "correction"
		if i64(r["durable"]) != 0 {
			kind = "durable"
		}
		out = append(out, UnsavedLesson{session, ts, str(r["text"]), kind, str(r["project_path"])})
	}
	// Standing rules first: they are the likeliest to be worth a note.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind == out[j].Kind {
			return out[i].TS > out[j].TS
		}
		return out[i].Kind == "durable"
	})
	k := opts.K
	if k == 0 {
		k = 40
	}
	if len(out) > k {
		out = out[:k]
	}
	return out, nil
}

// FindingsFor lists findings, by project and by check prefix.
func FindingsFor(cfg Config, project, check string) ([]FindingRow, error) {
	db, err := openIndex(cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	var where []string
	var args []any
	if project != "" {
		where = append(where, "project = ?")
		args = append(args, project)
	}
	if check != "" {
		where = append(where, "check_id LIKE ?")
		args = append(args, check+"%")
	}
	q := "SELECT * FROM findings"
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	rows, err := db.queryMaps(q, args...)
	if err != nil {
		return nil, err
	}
	out := []FindingRow{}
	for _, r := range rows {
		out = append(out, toFinding(r))
	}
	return out, nil
}
