// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Memory held by other harnesses on this machine. Read-only by construction: a store is opened in a
// mode that cannot write, and nothing in the kit has a function that changes one.

// StoreNote is one memory another harness holds.
type StoreNote struct {
	// Store is the store it came from, for example "codex".
	Store       string `json:"store"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Body        string `json:"body"`
	// Touched is when the store says the memory was written.
	Touched string `json:"touched"`
}

// StoreReport is what was found of one other store.
type StoreReport struct {
	Store string `json:"store"`
	Label string `json:"label"`
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	// Read is false when the file is there and its format is not one this kit knows.
	Read  bool        `json:"read"`
	Why   string      `json:"why,omitempty"`
	Notes []StoreNote `json:"notes"`
}

var reFirstLineLead = mustRe(`^[#>*\s-]+`)

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(reFirstLineLead.ReplaceAllLiteral(l, "")); t != "" {
			return cut(t, 200)
		}
	}
	return ""
}

var reCodexFile = mustRe(`^memories_(\d+)\.sqlite$`)

// readCodex reads Codex's memories: a SQLite file, `memories_<n>.sqlite`, one row per session in
// `stage1_outputs` with the memory text, a summary of the session, and when it was generated. The
// format is recognised by those columns, not by the file's name.
func readCodex(home string) *StoreReport {
	dir := filepath.Join(home, ".codex")
	type cand struct {
		name string
		n    int
	}
	var files []cand
	for _, n := range listDir(dir) {
		if m := reCodexFile.Find(n); m != nil {
			k, _ := strconv.Atoi(m[1])
			files = append(files, cand{n, k})
		}
	}
	if len(files) == 0 {
		return nil
	}
	sort.Slice(files, func(i, j int) bool { return files[i].n > files[j].n })
	path := filepath.Join(dir, files[0].name)
	report := &StoreReport{Store: "codex", Label: "Codex memories (SQLite)", Path: path, Notes: []StoreNote{}}
	fail := func(err error) *StoreReport {
		report.Read = false
		report.Notes = []StoreNote{}
		report.Why = fmt.Sprintf("could not be opened read-only (%s)", cut(err.Error(), 80))
		return report
	}
	st, err := os.Stat(path)
	if err != nil {
		return fail(err)
	}
	report.Bytes = st.Size()
	// A URI that lets SQLite open a file it must not change: no lock file, no journal, no write.
	db, err := sql.Open("sqlite", sqliteURI(path, "mode=ro", "immutable=1"))
	if err != nil {
		return fail(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(context.Background(), "PRAGMA table_info(stage1_outputs)")
	if err != nil {
		return fail(err)
	}
	info, err := scanMaps(rows)
	if err != nil {
		return fail(err)
	}
	columns := map[string]bool{}
	for _, c := range info {
		columns[str(c["name"])] = true
	}
	for _, c := range []string{"thread_id", "raw_memory", "rollout_summary", "generated_at"} {
		if !columns[c] {
			report.Why = "format not recognised"
			return report
		}
	}
	slug := "NULL"
	if columns["rollout_slug"] {
		slug = "rollout_slug"
	}
	rows, err = db.QueryContext(
		context.Background(),
		`SELECT thread_id, raw_memory, rollout_summary, `+slug+` AS slug, generated_at FROM stage1_outputs ORDER BY generated_at DESC LIMIT 5000`,
	)
	if err != nil {
		return fail(err)
	}
	data, err := scanMaps(rows)
	if err != nil {
		return fail(err)
	}
	report.Read = true
	for _, r := range data {
		// Seconds since 1970 in the versions seen; tolerate milliseconds.
		g := f64(r["generated_at"])
		if s, ok := r["generated_at"].(string); ok {
			g, _ = strconv.ParseFloat(s, 64)
		}
		at := g * 1000
		if g > 1e11 {
			at = g
		}
		if at <= 0 {
			at = 0
		}
		summary, memory := str(r["rollout_summary"]), str(r["raw_memory"])
		name := str(r["slug"])
		if name == "" {
			name = str(r["thread_id"])
		}
		desc := firstLine(summary)
		if desc == "" {
			desc = firstLine(memory)
		}
		var body []string
		for _, b := range []string{strings.TrimSpace(memory), strings.TrimSpace(summary)} {
			if b != "" {
				body = append(body, b)
			}
		}
		report.Notes = append(report.Notes, StoreNote{
			Store: "codex", ID: str(r["thread_id"]), Name: name, Description: desc,
			Body: strings.Join(body, "\n\n"), Touched: ISO(time.UnixMilli(int64(at))),
		})
	}
	return report
}

// OtherStores lists every other harness's memory store found on this machine, read where the format
// is known. It never fails.
func OtherStores(home string) []StoreReport {
	if home == "" {
		home = Home()
	}
	var out []StoreReport
	if r := readCodex(home); r != nil {
		out = append(out, *r)
	}
	return out
}
