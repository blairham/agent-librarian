// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ScanOptions shapes a scan.
type ScanOptions struct {
	Projects []string
	// NoTranscripts skips reading transcripts for tool usage and memory writes.
	NoTranscripts bool
	// GH looks up the state of referenced pull requests with the `gh` CLI. It calls the network.
	GH bool
	// Tickets looks up the state of referenced tickets with the command the machine config names.
	Tickets bool
	// Scheduled is set when the machine's scheduler started the scan, not a person: it stays offline,
	// runs no configured command, and steps aside if another scan is running.
	Scheduled bool
	Now       time.Time
	Log       func(msg string)
}

// TranscriptCounts says what a scan did with transcripts. Digested counts transcripts read in this
// scan; Added is how many of them had no digest before.
type TranscriptCounts struct {
	Files    int `json:"files"`
	Digested int `json:"digested"`
	Added    int `json:"added"`
	Kept     int `json:"kept"`
	Gone     int `json:"gone"`
}

// ScanProject is one project's result.
type ScanProject struct {
	Project  string `json:"project"`
	Repo     string `json:"repo,omitempty"`
	Notes    int    `json:"notes"`
	Findings int    `json:"findings"`
}

// ScanStore is another harness's store as read.
type ScanStore struct {
	Store string `json:"store"`
	Read  bool   `json:"read"`
	Notes int    `json:"notes"`
	Why   string `json:"why,omitempty"`
}

// ScanResult is what a scan did.
type ScanResult struct {
	Projects    []ScanProject    `json:"projects"`
	Transcripts TranscriptCounts `json:"transcripts"`
	Prompts     int              `json:"prompts"`
	Tools       int              `json:"tools"`
	Stores      []ScanStore      `json:"stores,omitempty"`
	// Skipped is set when a scheduled scan did nothing because another scan held the lock.
	Skipped string `json:"skipped,omitempty"`
}

// ScanLogEntry is one line of the scan log: what each scan read, so a schedule can be seen to work.
type ScanLogEntry struct {
	TS        string `json:"ts"`
	Scheduled bool   `json:"scheduled"`
	// Lookup: pull-request states were looked up over the network.
	Lookup bool `json:"lookup,omitempty"`
	// Tickets: ticket states were looked up with the configured command.
	Tickets     bool              `json:"tickets,omitempty"`
	Ms          int64             `json:"ms,omitempty"`
	Transcripts *TranscriptCounts `json:"transcripts,omitempty"`
	Notes       *int              `json:"notes,omitempty"`
	Findings    *int              `json:"findings,omitempty"`
	Skipped     string            `json:"skipped,omitempty"`
}

func scanLogPath(cfg Config) string { return filepath.Join(cfg.DataDir, "scans.jsonl") }

// ReadScanLog reads the scan log. A line cut short by a crash says nothing and is skipped.
func ReadScanLog(cfg Config) []ScanLogEntry {
	text, err := readText(scanLogPath(cfg))
	if err != nil {
		return nil
	}
	var out []ScanLogEntry
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var e ScanLogEntry
		if json.Unmarshal([]byte(line), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

// ScanRunningError is returned when another scan holds the lock.
type ScanRunningError struct {
	PID   int
	Since string
}

func (e *ScanRunningError) Error() string {
	pid, since := "?", "?"
	if e.PID != 0 {
		pid = fmt.Sprint(e.PID)
	}
	if e.Since != "" {
		since = strings.Replace(cut(e.Since, 16), "T", " ", 1)
	}
	return fmt.Sprintf(
		"Another scan is running (process %s, started %s UTC). Wait for it to finish. If that process is gone, delete scan.lock in the data folder.",
		pid,
		since,
	)
}

func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}

// lockMaxAge: a lock older than this was left by a scan that died and whose process id went to something else.
const lockMaxAge = 6 * time.Hour

// takeLock takes the scan lock, or returns ScanRunningError. It returns the function that gives it back.
func takeLock(cfg Config) (func(), error) {
	if _, err := EnsureDataDir(cfg); err != nil {
		return nil, err
	}
	p := filepath.Join(cfg.DataDir, "scan.lock")
	for attempt := 0; attempt < 2; attempt++ {
		// O_EXCL fails when the file exists: creating it is the test and the claim in one step.
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the kit's own lock
		if err == nil {
			_, _ = f.WriteString(MarshalJS(map[string]any{"pid": os.Getpid(), "started": ISO(time.Now())}))
			_ = f.Close()
			return func() { _ = os.Remove(p) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		var held struct {
			PID     int    `json:"pid"`
			Started string `json:"started"`
		}
		if b, err := os.ReadFile(p); err == nil { //nolint:gosec // the kit's own lock
			_ = json.Unmarshal(b, &held)
		}
		started, ok := ParseTime(held.Started)
		fresh := ok && time.Since(started) < lockMaxAge
		if held.PID != 0 && alive(held.PID) && fresh {
			return nil, &ScanRunningError{held.PID, held.Started}
		}
		_ = os.Remove(p)
	}
	return nil, &ScanRunningError{}
}

// TranscriptFile is one transcript on disk.
type TranscriptFile struct {
	Path    string
	Project string
	Session string
	Agent   string
}

// TranscriptFiles lists the transcripts of these projects, subagent transcripts included.
func TranscriptFiles(cfg Config, projects []string) []TranscriptFile {
	var out []TranscriptFile
	for _, project := range projects {
		dir := filepath.Join(ProjectsDir(cfg), project)
		for _, name := range listDir(dir) {
			p := filepath.Join(dir, name)
			if strings.HasSuffix(name, ".jsonl") {
				out = append(out, TranscriptFile{p, project, strings.TrimSuffix(name, ".jsonl"), ""})
				continue
			}
			if name == "memory" || !isDir(filepath.Join(p, "subagents")) {
				continue
			}
			stack := []string{filepath.Join(p, "subagents")}
			for len(stack) > 0 {
				d := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				for _, child := range listDir(d) {
					cp := filepath.Join(d, child)
					if strings.HasSuffix(child, ".jsonl") {
						out = append(out, TranscriptFile{cp, project, name, strings.TrimSuffix(child, ".jsonl")})
					} else if isDir(cp) {
						stack = append(stack, cp)
					}
				}
			}
		}
	}
	return out
}

func refreshDigests(db *Store, files []TranscriptFile, log func(string)) (TranscriptCounts, error) {
	type known struct {
		size, mtime, v int64
	}
	seen := map[string]known{}
	rows, err := db.queryMaps("SELECT path, size, mtime, json_extract(json, '$.v') v FROM digests")
	if err != nil {
		return TranscriptCounts{}, err
	}
	for _, r := range rows {
		v := i64(r["v"])
		if r["v"] == nil {
			v = 1
		}
		seen[str(r["path"])] = known{i64(r["size"]), i64(r["mtime"]), v}
	}
	type todoItem struct {
		TranscriptFile
		size, mtime int64
	}
	var todo []todoItem
	for _, f := range files {
		st, err := os.Stat(f.Path)
		if err != nil {
			continue
		}
		prev, ok := seen[f.Path]
		mt := st.ModTime().UnixMilli()
		// Unchanged files are skipped, unless their digest was made by an older reduction that saw less.
		if !ok || prev.size != st.Size() || prev.mtime != mt || prev.v < DigestVersion {
			todo = append(todo, todoItem{f, st.Size(), mt})
		}
	}
	sort.SliceStable(todo, func(i, j int) bool { return todo[i].size < todo[j].size })
	var total int64
	added := 0
	for _, t := range todo {
		total += t.size
		if _, ok := seen[t.Path]; !ok {
			added++
		}
	}

	type result struct {
		item   todoItem
		digest Digest
		err    error
	}
	jobs := make(chan todoItem)
	results := make(chan result)
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range jobs {
				d, err := DigestTranscript(it.Path, it.Session, it.Agent)
				results <- result{it, d, err}
			}
		}()
	}
	go func() {
		for _, t := range todo {
			jobs <- t
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()
	upsert := "INSERT INTO digests(path, project, session, agent, size, mtime, first_ts, last_ts, json, present) VALUES (?,?,?,?,?,?,?,?,?,1) ON CONFLICT(path) DO UPDATE SET size=excluded.size, mtime=excluded.mtime, first_ts=excluded.first_ts, last_ts=excluded.last_ts, json=excluded.json, present=1"
	done := 0
	var bytesDone int64
	var firstErr error
	for r := range results {
		if r.err != nil {
			log(fmt.Sprintf("  could not read %s: %s", r.item.Path, r.err))
			continue
		}
		if firstErr != nil {
			continue
		}
		_, err := db.ExecContext(
			context.Background(),
			upsert,
			r.item.Path,
			r.item.Project,
			r.item.Session,
			nullable(r.item.Agent),
			r.item.size,
			r.item.mtime,
			nullable(r.digest.FirstTS),
			nullable(r.digest.LastTS),
			MarshalJS(r.digest),
		)
		if err != nil {
			firstErr = err
			continue
		}
		done++
		bytesDone += r.item.size
		if done%200 == 0 {
			log(
				fmt.Sprintf(
					"  transcripts: %d read, %d%% of bytes",
					done,
					int(jsRound(100*float64(bytesDone)/float64(max(1, total)))),
				),
			)
		}
	}
	if firstErr != nil {
		return TranscriptCounts{}, firstErr
	}

	// A transcript the harness has deleted keeps its digest: that row is now the only record of the session.
	present := map[string]bool{}
	for _, f := range files {
		present[f.Path] = true
	}
	gone := 0
	for p := range seen {
		if !present[p] && !exists(p) {
			if _, err := db.ExecContext(context.Background(), "UPDATE digests SET present = 0 WHERE path = ?", p); err != nil {
				return TranscriptCounts{}, err
			}
			gone++
		}
	}
	return TranscriptCounts{
		Files:    len(files),
		Digested: len(todo),
		Added:    added,
		Kept:     len(files) - len(todo),
		Gone:     gone,
	}, nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func withTx(db *Store, fn func(tx *sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func rebuildPrompts(db *Store, cfg Config, digests []Digest) (int, error) {
	n := 0
	history := filepath.Join(cfg.ClaudeHome, "history.jsonl")
	// Emptied and refilled in one step: a session that searches during a scan sees the old rows or the new ones.
	err := withTx(db, func(tx *sql.Tx) (rerr error) {
		if _, err := tx.ExecContext(context.Background(), "DELETE FROM prompts"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(context.Background(), "DELETE FROM prompts_fts"); err != nil {
			return err
		}
		ins, err := tx.PrepareContext(
			context.Background(),
			"INSERT INTO prompts(session, project_path, ts, text, correction, durable) VALUES (?,?,?,?,?,?)",
		)
		if err != nil {
			return err
		}
		defer func() { rerr = errors.Join(rerr, ins.Close()) }()
		fts, err := tx.PrepareContext(
			context.Background(),
			"INSERT INTO prompts_fts(session, project_path, ts, text) VALUES (?,?,?,?)",
		)
		if err != nil {
			return err
		}
		defer func() { rerr = errors.Join(rerr, fts.Close()) }()
		add := func(session, projectPath, ts, text string) error {
			short := cut(text, 400)
			c, d := ClassifyPrompt(short)
			if _, err := ins.ExecContext(
				context.Background(),
				session,
				projectPath,
				ts,
				short,
				boolInt(c),
				boolInt(d),
			); err != nil {
				return err
			}
			if !strings.HasPrefix(short, "/") {
				if _, err := fts.ExecContext(context.Background(), session, projectPath, ts, short); err != nil {
					return err
				}
			}
			n++
			return nil
		}
		if text, err := readText(history); err == nil {
			// The prompt history outlives transcripts, so it is the longer record of what was asked and when.
			for _, line := range strings.Split(text, "\n") {
				if strings.TrimSpace(line) == "" {
					continue
				}
				var o struct {
					Display   any    `json:"display"`
					SessionID string `json:"sessionId"`
					Project   string `json:"project"`
					Timestamp any    `json:"timestamp"`
				}
				// Skip a damaged line.
				if json.Unmarshal([]byte(line), &o) != nil {
					continue
				}
				display, ok := o.Display.(string)
				if !ok || o.SessionID == "" || !truthy(o.Timestamp) {
					continue
				}
				var ts time.Time
				switch t := o.Timestamp.(type) {
				case float64:
					ts = time.UnixMilli(int64(t))
				case string:
					if ts, ok = ParseTime(t); !ok {
						continue
					}
				default:
					continue
				}
				if err := add(o.SessionID, o.Project, ISO(ts), display); err != nil {
					return err
				}
			}
			return nil
		}
		for _, d := range digests {
			for _, p := range d.Prompts {
				if err := add(d.Session, d.Cwd, p.TS, p.Text); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return n, err
}

var reRemote = mustRe(`[:/]([^/:]+)/([^/]+?)(?:\.git)?$`)

func repoSlug(repo string) (owner, name string, ok bool) {
	out, _ := runCmd(30*time.Second, "", nil, "git", "-C", repo, "remote", "get-url", "origin")
	m := reRemote.Find(strings.TrimSpace(out))
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// prStatesFor gives the state of each referenced pull request. With lookup, unknown and open numbers are
// asked for through `gh` and remembered. Without it nothing leaves the machine: the remembered states are
// used, and a number no lookup has asked about is UNKNOWN, so a note is never called finished on the
// strength of a guess.
func prStatesFor(db *Store, repo string, numbers []int, lookup bool, log func(string)) (map[int]PrState, error) {
	out := map[int]PrState{}
	owner, name, ok := repoSlug(repo)
	if !ok {
		return out, nil
	}
	slug := owner + "/" + name
	type cachedPR struct{ state, mergedAt string }
	cached := map[int]cachedPR{}
	rows, err := db.queryMaps("SELECT number, state, merged_at FROM pr_states WHERE repo = ?", slug)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		cached[int(i64(r["number"]))] = cachedPR{str(r["state"]), str(r["merged_at"])}
	}
	if !lookup && len(cached) == 0 {
		return out, nil
	}
	if lookup {
		// Merged and closed are final; only unknown and open numbers are worth asking about.
		var need []int
		for _, n := range numbers {
			if c, ok := cached[n]; !ok || c.state == "OPEN" {
				need = append(need, n)
			}
		}
		save := "INSERT INTO pr_states(repo, number, state, merged_at, fetched) VALUES (?,?,?,?,?) ON CONFLICT(repo, number) DO UPDATE SET state=excluded.state, merged_at=excluded.merged_at, fetched=excluded.fetched"
		for i := 0; i < len(need); i += 40 {
			batch := need[i:min(i+40, len(need))]
			var parts []string
			for _, n := range batch {
				parts = append(parts, fmt.Sprintf("p%d: pullRequest(number: %d) { state mergedAt }", n, n))
			}
			query := fmt.Sprintf(`query { repository(owner: %q, name: %q) { %s } }`, owner, name, strings.Join(parts, " "))
			res, code := runCmd(2*time.Minute, "", nil, "gh", "api", "graphql", "-f", "query="+query)
			var data struct {
				Data struct {
					Repository map[string]*struct {
						State    string  `json:"state"`
						MergedAt *string `json:"mergedAt"`
					} `json:"repository"`
				} `json:"data"`
			}
			if json.Unmarshal([]byte(res), &data) != nil || (code != 0 && data.Data.Repository == nil) {
				log(fmt.Sprintf("  gh: no answer for %s", slug))
				break
			}
			for _, n := range batch {
				pr := data.Data.Repository[fmt.Sprintf("p%d", n)]
				// A number that is not a pull request (an issue, another repo's PR) is remembered so it is not asked again.
				state, merged := "NOT_A_PR", ""
				if pr != nil {
					state = pr.State
					if pr.MergedAt != nil {
						merged = *pr.MergedAt
					}
				}
				if _, err := db.ExecContext(
					context.Background(),
					save,
					slug,
					n,
					state,
					nullable(merged),
					ISO(time.Now()),
				); err != nil {
					return nil, err
				}
				cached[n] = cachedPR{state, merged}
			}
		}
	}
	for _, n := range numbers {
		c, ok := cached[n]
		switch {
		case !ok:
			out[n] = PrState{State: "UNKNOWN"}
		case c.state != "NOT_A_PR":
			out[n] = PrState{State: c.state, MergedAt: c.mergedAt}
		}
	}
	return out, nil
}

// ticketStatesFor gives the state of each referenced ticket. With lookup, ids never asked about and ids
// last seen open are asked for through the configured command, one call each, and remembered; a closed
// state is final. Without it nothing is run and the remembered states are used.
func ticketStatesFor(
	db *Store,
	cfg Config,
	ids []string,
	lookup bool,
	log func(string),
) (map[string]TicketState, error) {
	cached := map[string]TicketState{}
	rows, err := db.queryMaps("SELECT id, state, closed FROM ticket_states")
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		cached[str(r["id"])] = TicketState{str(r["state"]), i64(r["closed"]) != 0}
	}
	if lookup {
		closed, err := compileRei(cfg.TicketClosed)
		if err != nil {
			return nil, fmt.Errorf("ticketClosed in the machine config is not a valid pattern: %w", err)
		}
		template := strings.Fields(cfg.TicketCommand)
		var need []string
		for _, id := range ids {
			if !cached[id].Closed {
				need = append(need, id)
			}
		}
		// A bound on one scan; the rest are asked for by the next lookup.
		const maxLookups = 200
		if len(need) > maxLookups {
			log(fmt.Sprintf("  tickets: %d to look up, taking the first %d", len(need), maxLookups))
			need = need[:maxLookups]
		}
		save := "INSERT INTO ticket_states(id, state, closed, fetched) VALUES (?,?,?,?) ON CONFLICT(id) DO UPDATE SET state=excluded.state, closed=excluded.closed, fetched=excluded.fetched"
		hasPlaceholder := false
		for _, a := range template {
			if strings.Contains(a, "{id}") {
				hasPlaceholder = true
			}
		}
		failures := 0
		for _, id := range need {
			cmd := make([]string, 0, len(template)+1)
			for _, a := range template {
				cmd = append(cmd, strings.ReplaceAll(a, "{id}", id))
			}
			if !hasPlaceholder {
				cmd = append(cmd, id)
			}
			state := ""
			if res, code := runCmd(15*time.Second, "", nil, cmd[0], cmd[1:]...); code == 0 {
				for _, l := range strings.Split(res, "\n") {
					if t := strings.TrimSpace(l); t != "" {
						state = cut(t, 60)
						break
					}
				}
			}
			if state == "" {
				// Three in a row with no answer: the command or the network is down, and asking on would only take time.
				failures++
				if failures >= 3 {
					log(fmt.Sprintf("  tickets: no answer from %#q three times in a row; stopping the lookup", template[0]))
					break
				}
				continue
			}
			failures = 0
			s := TicketState{state, closed.Test(state)}
			if _, err := db.ExecContext(
				context.Background(),
				save,
				id,
				s.State,
				boolInt(s.Closed),
				ISO(time.Now()),
			); err != nil {
				return nil, err
			}
			cached[id] = s
		}
	}
	out := map[string]TicketState{}
	for _, id := range ids {
		if s, ok := cached[id]; ok {
			out[id] = s
		}
	}
	return out, nil
}

// toolOptionsFor gives the options each configured tool's help lists. With run, the help commands are
// executed and their text remembered; without it (a scheduled scan) the remembered text is used. A tool
// whose help yields no option is left out, so nothing is said about it.
func toolOptionsFor(db *Store, cfg Config, run bool, log func(string)) (map[string]map[string]bool, error) {
	out := map[string]map[string]bool{}
	save := "INSERT INTO tool_help(tool, command, text, fetched) VALUES (?,?,?,?) ON CONFLICT(tool, command) DO UPDATE SET text=excluded.text, fetched=excluded.fetched"
	for _, tool := range sortedKeys(cfg.ToolHelp) {
		options := map[string]bool{}
		for _, command := range cfg.ToolHelp[tool] {
			if run {
				argv := strings.Fields(command)
				if len(argv) == 0 {
					continue
				}
				text := runCombined(10*time.Second, argv)
				// Keep the last good text if the tool is missing today.
				if len(ListedOptions(text)) > 0 {
					if _, err := db.ExecContext(
						context.Background(),
						save,
						tool,
						command,
						cut(text, 200_000),
						ISO(time.Now()),
					); err != nil {
						return nil, err
					}
				} else {
					log(fmt.Sprintf("  tool help: %#q listed no option; using what was remembered, if anything", command))
				}
			}
			var text string
			if err := db.QueryRowContext(context.Background(), "SELECT text FROM tool_help WHERE tool = ? AND command = ?", tool, command).
				Scan(&text); err == nil {
				for o := range ListedOptions(text) {
					options[o] = true
				}
			}
		}
		if len(options) > 0 {
			out[tool] = options
		}
	}
	return out, nil
}

// refreshStores copies what other harnesses hold into the index, for recall and the audit. Their files are only read.
func refreshStores(db *Store) ([]ScanStore, error) {
	stores := OtherStores("")
	err := withTx(db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(context.Background(), "DELETE FROM store_notes"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(context.Background(), "DELETE FROM store_notes_fts"); err != nil {
			return err
		}
		for _, s := range stores {
			for _, n := range s.Notes {
				if _, err := tx.ExecContext(
					context.Background(),
					"INSERT OR REPLACE INTO store_notes(store, id, name, description, body, touched) VALUES (?,?,?,?,?,?)",
					n.Store,
					n.ID,
					n.Name,
					n.Description,
					n.Body,
					n.Touched,
				); err != nil {
					return err
				}
				name := strings.NewReplacer("-", " ", "_", " ").Replace(n.Name)
				if _, err := tx.ExecContext(
					context.Background(),
					"INSERT INTO store_notes_fts(store, id, name, description, body) VALUES (?,?,?,?,?)",
					n.Store,
					n.ID,
					name,
					n.Description,
					n.Body,
				); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	summary := make([]StoreStatus, 0, len(stores))
	out := make([]ScanStore, 0, len(stores))
	for _, s := range stores {
		summary = append(
			summary,
			StoreStatus{Store: s.Store, Label: s.Label, Path: s.Path, Read: s.Read, Notes: len(s.Notes), Why: s.Why},
		)
		out = append(out, ScanStore{s.Store, s.Read, len(s.Notes), s.Why})
	}
	return out, db.SetMeta("stores", summary)
}

// Scan rebuilds the index: digests new or changed transcripts, reloads every note, runs the checks,
// rebuilds the catalog.
func Scan(cfg Config, opts ScanOptions) (ScanResult, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	// The schedule exists to keep evidence, and must work with no network and nobody watching.
	if opts.Scheduled && opts.GH {
		return ScanResult{}, errors.New("a scheduled scan stays offline: leave out the pull-request lookup")
	}
	if opts.Scheduled && opts.Tickets {
		return ScanResult{}, errors.New("a scheduled scan stays offline: leave out the ticket lookup")
	}
	if opts.Tickets && strings.TrimSpace(cfg.TicketCommand) == "" {
		return ScanResult{}, errors.New("no ticket lookup is configured: set ticketCommand in the machine config")
	}
	record := func(e ScanLogEntry) {
		e.TS, e.Scheduled = ISO(now), opts.Scheduled
		_ = appendLine(scanLogPath(cfg), MarshalJS(e))
	}
	release, err := takeLock(cfg)
	if err != nil {
		var running *ScanRunningError
		if !opts.Scheduled || !errors.As(err, &running) {
			return ScanResult{}, err
		}
		record(ScanLogEntry{Skipped: "another scan was running"})
		return ScanResult{Projects: []ScanProject{}, Skipped: err.Error()}, nil
	}
	defer release()
	started := time.Now()
	result, err := scanLocked(cfg, opts, now)
	if err != nil {
		return result, err
	}
	notes, findings := 0, 0
	for _, p := range result.Projects {
		notes += p.Notes
		findings += p.Findings
	}
	t := result.Transcripts
	record(
		ScanLogEntry{
			Lookup:      opts.GH,
			Tickets:     opts.Tickets,
			Ms:          time.Since(started).Milliseconds(),
			Transcripts: &t,
			Notes:       &notes,
			Findings:    &findings,
		},
	)
	return result, nil
}

func scanLocked(cfg Config, opts ScanOptions, now time.Time) (ScanResult, error) {
	log := opts.Log
	if log == nil {
		log = func(string) {}
	}
	db, err := OpenStore(cfg, false)
	if err != nil {
		return ScanResult{}, err
	}
	defer func() { _ = db.Close() }()
	var projects []string
	src := opts.Projects
	if len(src) == 0 {
		src = ListProjects(cfg)
	}
	for _, p := range src {
		if isDir(filepath.Join(ProjectsDir(cfg), p)) {
			projects = append(projects, p)
		}
	}
	// A project replaces its rows only when the loop below visits it, and that loop visits only folders
	// that exist. Without this, a project whose folder was deleted keeps its notes and findings from the
	// last scan in the index forever, and status keeps listing it.
	if clearErr := clearRemovedProjects(cfg, db, opts.Projects); clearErr != nil {
		return ScanResult{}, clearErr
	}

	result := ScanResult{Projects: []ScanProject{}}
	if !opts.NoTranscripts {
		log("Reading transcripts (only new or changed files)…")
		if result.Transcripts, err = refreshDigests(db, TranscriptFiles(cfg, ListProjects(cfg)), log); err != nil {
			return result, err
		}
	}
	rows, err := db.AllDigests()
	if err != nil {
		return result, err
	}
	digests := make([]Digest, len(rows))
	for i, r := range rows {
		digests[i] = r.Digest
	}
	if result.Prompts, err = rebuildPrompts(db, cfg, digests); err != nil {
		return result, err
	}

	titles := map[string]string{}
	writesByProject := map[string]map[string][]WriteRec{}
	for _, r := range rows {
		if r.Agent == "" && r.Digest.Title != "" {
			titles[r.Session] = r.Digest.Title
		}
		for _, w := range r.Digest.MemoryWrites {
			files := writesByProject[w.MemProject]
			if files == nil {
				files = map[string][]WriteRec{}
				writesByProject[w.MemProject] = files
			}
			files[w.File] = append(files[w.File], WriteRec{Session: r.Session, Agent: r.Agent, TS: w.TS, Op: w.Op})
		}
	}
	for _, files := range writesByProject {
		for _, list := range files {
			sort.SliceStable(list, func(i, j int) bool { return list[i].TS < list[j].TS })
		}
	}

	// Fixed weights, replaced for a check by what readers' verdicts have shown once there are enough of them.
	weights := EffectiveWeights(cfg)
	// A scheduled scan runs no configured command: it uses the help text an earlier scan remembered.
	toolOptions, err := toolOptionsFor(db, cfg, !opts.Scheduled, log)
	if err != nil {
		return result, err
	}
	type loadedProject struct {
		project string
		notes   []Note
	}
	var loaded []loadedProject
	var ticketIDs []string
	for _, p := range projects {
		dir := MemoryDir(cfg, p)
		var notes []Note
		if isDir(dir) {
			notes = LoadNotes(p, dir)
		}
		loaded = append(loaded, loadedProject{p, notes})
		for _, n := range notes {
			ticketIDs = append(ticketIDs, n.Refs.Tickets...)
		}
	}
	ticketIDs = uniqStrings(ticketIDs)
	if opts.Tickets {
		log(fmt.Sprintf("Looking up %d ticket(s)…", len(ticketIDs)))
	}
	ticketStates := map[string]TicketState{}
	if len(ticketIDs) > 0 {
		if ticketStates, err = ticketStatesFor(db, cfg, ticketIDs, opts.Tickets, log); err != nil {
			return result, err
		}
	}
	if opts.Tickets {
		if err := db.SetMeta("ticketsLookedUp", ISO(now)); err != nil {
			return result, err
		}
	}
	ledger := readLedgerQuiet(cfg)
	for _, lp := range loaded {
		sp, scanErr := scanProject(
			cfg,
			db,
			opts,
			now,
			lp.project,
			lp.notes,
			scanContext{writesByProject[lp.project], titles, weights, toolOptions, ticketStates, ledger},
		)
		if scanErr != nil {
			return result, scanErr
		}
		if sp != nil {
			result.Projects = append(result.Projects, *sp)
		}
	}

	catalog := BuildCatalog(cfg, AggregateUsage(digests))
	if catErr := writeCatalog(db, catalog); catErr != nil {
		return result, catErr
	}
	result.Tools = len(catalog)
	if result.Stores, err = refreshStores(db); err != nil {
		return result, err
	}

	var stamps []string
	sessions := map[string]bool{}
	deleted := 0
	for i, d := range digests {
		for _, t := range []string{d.FirstTS, d.LastTS} {
			if t != "" {
				stamps = append(stamps, t)
			}
		}
		sessions[d.Session] = true
		if !rows[i].Present {
			deleted++
		}
	}
	sort.Strings(stamps)
	w := Window{Sessions: len(sessions), Transcripts: len(rows), Deleted: deleted}
	if len(stamps) > 0 {
		w.From, w.To = stamps[0], stamps[len(stamps)-1]
	}
	for k, v := range map[string]any{"lastScan": ISO(now), "window": w, "gh": opts.GH} {
		if err := db.SetMeta(k, v); err != nil {
			return result, err
		}
	}
	return result, nil
}

type scanContext struct {
	writes       map[string][]WriteRec
	titles       map[string]string
	weights      map[string]float64
	toolOptions  map[string]map[string]bool
	ticketStates map[string]TicketState
	ledger       []LedgerEvent
}

// writeCatalog replaces the tool catalog in one transaction.
func writeCatalog(db *Store, catalog []ToolEntry) error {
	return withTx(db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(context.Background(), "DELETE FROM tools"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(context.Background(), "DELETE FROM tools_fts"); err != nil {
			return err
		}
		for _, e := range catalog {
			if _, err := tx.ExecContext(
				context.Background(),
				"INSERT OR REPLACE INTO tools(id, kind, intent, json) VALUES (?,?,?,?)",
				e.ID,
				e.Kind,
				e.Intent,
				MarshalJS(e),
			); err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				context.Background(),
				"INSERT INTO tools_fts(id, name, description, intent) VALUES (?,?,?,?)",
				e.ID,
				e.Name,
				e.Description,
				strings.ReplaceAll(e.Intent, "-", " "),
			); err != nil {
				return err
			}
		}
		return nil
	})
}

// clearRemovedProjects drops the rows of every indexed project whose folder under the projects
// directory is gone. A scan limited to some projects (requested) only clears those.
func clearRemovedProjects(cfg Config, db *Store, requested []string) error {
	candidates := requested
	if len(candidates) == 0 {
		rows, err := db.queryMaps("SELECT project FROM notes UNION SELECT project FROM findings")
		if err != nil {
			return err
		}
		for _, r := range rows {
			candidates = append(candidates, str(r["project"]))
		}
	}
	var gone []string
	for _, p := range candidates {
		if p != "" && !isDir(filepath.Join(ProjectsDir(cfg), p)) {
			gone = append(gone, p)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	return withTx(db, func(tx *sql.Tx) error {
		for _, p := range gone {
			if err := clearProject(tx, p); err != nil {
				return err
			}
		}
		return nil
	})
}

func clearProject(tx *sql.Tx, project string) error {
	for _, q := range []string{"DELETE FROM notes WHERE project = ?", "DELETE FROM notes_fts WHERE project = ?", "DELETE FROM findings WHERE project = ?"} {
		if _, err := tx.ExecContext(context.Background(), q, project); err != nil {
			return err
		}
	}
	return nil
}

// scanProject runs the checks on one project and replaces its rows in one transaction, after its checks
// have run. Sessions keep working during a scan: the write-time hook and recall must see the notes of the
// last scan until the new ones are in, never an empty project.
func scanProject(
	cfg Config,
	db *Store,
	opts ScanOptions,
	now time.Time,
	project string,
	notes []Note,
	sc scanContext,
) (*ScanProject, error) {
	log := opts.Log
	if log == nil {
		log = func(string) {}
	}
	if len(notes) == 0 {
		return nil, withTx(db, func(tx *sql.Tx) error { return clearProject(tx, project) })
	}
	repo := ProjectRepo(cfg, project)
	var prStates map[int]PrState
	if repo != "" {
		var numbers []int
		seen := map[int]bool{}
		for _, n := range notes {
			for _, p := range n.Refs.PRs {
				if !seen[p] {
					seen[p] = true
					numbers = append(numbers, p)
				}
			}
		}
		if len(numbers) > 0 {
			if opts.GH {
				log(fmt.Sprintf("Looking up %d pull request(s) for %s…", len(numbers), filepath.Base(repo)))
			}
			states, err := prStatesFor(db, repo, numbers, opts.GH, log)
			if err != nil {
				return nil, err
			}
			if len(states) > 0 {
				prStates = states
			}
		}
	}
	var repoIndex *RepoIndex
	if repo != "" {
		repoIndex = BuildRepoIndex(repo)
	}
	findings := RunChecks(
		CheckInput{
			Cfg:          cfg,
			Project:      project,
			Notes:        notes,
			Strays:       StrayFiles(MemoryDir(cfg, project)),
			Repo:         repoIndex,
			Now:          now,
			PrStates:     prStates,
			Archived:     ArchivedNotes(cfg, project),
			TicketStates: sc.ticketStates,
			ToolOptions:  sc.toolOptions,
		},
	)
	byFile := map[string][]Finding{}
	for _, f := range findings {
		byFile[f.File] = append(byFile[f.File], f)
	}
	var root *Note
	for i := range notes {
		if notes[i].Kind == "index-root" {
			root = &notes[i]
			break
		}
	}
	depth := linkDepth(BuildResolver(notes), root)

	writes := sc.writes
	if writes == nil {
		writes = map[string][]WriteRec{}
	}
	src := ProvenanceSources{
		Writes: writes, SessionTitles: sc.titles, Accepted: map[string]Trigger{},
		PromptsBySession: func(s string) []PromptRow {
			rows, err := db.queryMaps("SELECT session, project_path, ts, text FROM prompts WHERE session = ? ORDER BY ts", s)
			if err != nil {
				return nil
			}
			out := make([]PromptRow, 0, len(rows))
			for _, r := range rows {
				out = append(out, PromptRow{str(r["session"]), str(r["project_path"]), str(r["ts"]), str(r["text"])})
			}
			return out
		},
		PromptBefore: func(ts string, hours int) *PromptRow {
			if repo == "" {
				return nil
			}
			from := ISO(MustTime(ts).Add(-time.Duration(hours) * time.Hour))
			rows, err := db.queryMaps(
				"SELECT session, project_path, ts, text FROM prompts WHERE project_path LIKE ? AND ts <= ? AND ts >= ? ORDER BY ts DESC LIMIT 1",
				repo+"%",
				ts,
				from,
			)
			if err != nil {
				return nil
			}
			if len(rows) == 0 {
				return nil
			}
			r := rows[0]
			return &PromptRow{str(r["session"]), str(r["project_path"]), str(r["ts"]), str(r["text"])}
		},
	}

	// A note a reader has ruled on stays out of the reading list until someone edits it: otherwise every
	// pass would nominate the same notes again. What the ruling asks for is tracked by apply and by flags.
	decidedAt := map[string]string{}
	for _, e := range sc.ledger {
		if e.Project != project {
			continue
		}
		if e.Event == eventDecide {
			decidedAt[e.File] = e.TS
		}
		// A note that began as an accepted proposal: its trigger is the prompt the proposal came from.
		if e.Event == "accept" && e.detailStr("wrote") == e.File {
			if at, ok := e.Detail["promptAt"].(string); ok {
				if sp, ok := e.Detail["sourcePrompt"].(string); ok {
					src.Accepted[e.File] = Trigger{at, cut(sp, 240)}
				}
			}
		}
	}

	type noteRow struct {
		n      Note
		prov   Provenance
		score  float64
		action string
	}
	prepared := make([]noteRow, 0, len(notes))
	for _, n := range notes {
		prov := BuildProvenance(n, src, now)
		score, action := 0.0, "keep"
		reviewed := decidedAt[n.File] > LastTouched(n)
		if n.Kind == KindNote && !reviewed {
			score, action = ScoreNote(n, byFile[n.File], prov, now, sc.weights)
		}
		refs := n.Refs
		prov.Refs = &refs
		prepared = append(prepared, noteRow{n, prov, score, action})
	}
	err := withTx(db, func(tx *sql.Tx) error {
		if err := clearProject(tx, project); err != nil {
			return err
		}
		for _, p := range prepared {
			n := p.n
			var d any
			if v, ok := depth[n.File]; ok {
				d = v
			}
			if _, err := tx.ExecContext(
				context.Background(),
				"INSERT INTO notes(project, file, kind, name, description, type, bytes, touched, born, hash, depth, score, action, provenance, body) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
				project,
				n.File,
				n.Kind,
				nullable(n.Name),
				nullable(n.Description),
				nullable(n.Type),
				n.Bytes,
				LastTouched(n),
				n.Birthtime,
				n.Hash,
				d,
				p.score,
				p.action,
				MarshalJS(p.prov),
				n.Body,
			); err != nil {
				return err
			}
			if n.Kind == KindNote {
				if _, err := tx.ExecContext(
					context.Background(),
					"INSERT INTO notes_fts(project, file, name, description, body) VALUES (?,?,?,?,?)",
					project,
					n.File,
					n.Name,
					n.Description,
					n.Body,
				); err != nil {
					return err
				}
			}
		}
		for _, f := range findings {
			related := f.Related
			if related == nil {
				related = []string{}
			}
			data := f.Data
			if data == nil {
				data = map[string]any{}
			}
			if _, err := tx.ExecContext(
				context.Background(),
				"INSERT INTO findings(project, file, check_id, severity, detail, related, data) VALUES (?,?,?,?,?,?,?)",
				f.Project,
				f.File,
				f.Check,
				f.Severity,
				f.Detail,
				MarshalJS(related),
				MarshalJS(data),
			); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	real := 0
	for _, n := range notes {
		if n.Kind == KindNote {
			real++
		}
	}
	return &ScanProject{Project: project, Repo: repo, Notes: real, Findings: len(findings)}, nil
}
