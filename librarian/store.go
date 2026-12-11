// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // the pure-Go SQLite driver, with FTS5
)

// The index is derived: notes, findings and the catalog are rebuilt on every scan. Session digests are
// the exception. They are kept after the harness deletes a transcript, so they are the durable part.
const schema = `
CREATE TABLE IF NOT EXISTS digests (
  path TEXT PRIMARY KEY, project TEXT NOT NULL, session TEXT NOT NULL, agent TEXT,
  size INTEGER NOT NULL, mtime INTEGER NOT NULL, first_ts TEXT, last_ts TEXT,
  json TEXT NOT NULL, present INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS digests_session ON digests(session);
CREATE TABLE IF NOT EXISTS prompts (session TEXT, project_path TEXT, ts TEXT, text TEXT, correction INTEGER, durable INTEGER);
CREATE INDEX IF NOT EXISTS prompts_session ON prompts(session, ts);
CREATE INDEX IF NOT EXISTS prompts_project ON prompts(project_path, ts);
CREATE VIRTUAL TABLE IF NOT EXISTS prompts_fts USING fts5(session UNINDEXED, project_path UNINDEXED, ts UNINDEXED, text, tokenize='porter unicode61');
CREATE TABLE IF NOT EXISTS notes (
  project TEXT NOT NULL, file TEXT NOT NULL, kind TEXT, name TEXT, description TEXT, type TEXT,
  bytes INTEGER, touched TEXT, born TEXT, hash TEXT, depth INTEGER, score REAL, action TEXT,
  provenance TEXT, body TEXT, PRIMARY KEY (project, file)
);
CREATE VIRTUAL TABLE IF NOT EXISTS notes_fts USING fts5(project UNINDEXED, file UNINDEXED, name, description, body, tokenize='porter unicode61');
CREATE TABLE IF NOT EXISTS findings (project TEXT, file TEXT, check_id TEXT, severity TEXT, detail TEXT, related TEXT, data TEXT);
CREATE INDEX IF NOT EXISTS findings_note ON findings(project, file);
CREATE TABLE IF NOT EXISTS tools (id TEXT PRIMARY KEY, kind TEXT, intent TEXT, json TEXT NOT NULL);
CREATE VIRTUAL TABLE IF NOT EXISTS tools_fts USING fts5(id UNINDEXED, name, description, intent, tokenize='porter unicode61');
CREATE TABLE IF NOT EXISTS pr_states (repo TEXT, number INTEGER, state TEXT, merged_at TEXT, fetched TEXT, PRIMARY KEY (repo, number));
CREATE TABLE IF NOT EXISTS ticket_states (id TEXT PRIMARY KEY, state TEXT, closed INTEGER, fetched TEXT);
CREATE TABLE IF NOT EXISTS tool_help (tool TEXT, command TEXT, text TEXT, fetched TEXT, PRIMARY KEY (tool, command));
CREATE TABLE IF NOT EXISTS store_notes (store TEXT NOT NULL, id TEXT NOT NULL, name TEXT, description TEXT, body TEXT, touched TEXT, PRIMARY KEY (store, id));
CREATE VIRTUAL TABLE IF NOT EXISTS store_notes_fts USING fts5(store UNINDEXED, id UNINDEXED, name, description, body, tokenize='porter unicode61');
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT);
`

// Store is the index database.
type Store struct{ *sql.DB }

// sqliteURI builds a file: URI SQLite opens with the given parameters.
func sqliteURI(path string, params ...string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(p, "%", "%25"), "?", "%3f"), "#", "%23")
	}
	u := "file:" + strings.Join(parts, "/")
	if len(params) > 0 {
		u += "?" + strings.Join(params, "&")
	}
	return u
}

// IndexPath is where the index lives.
func IndexPath(cfg Config) string { return filepath.Join(cfg.DataDir, "index.sqlite") }

// OpenStore opens the index, creating it and its schema unless readonly.
func OpenStore(cfg Config, readonly bool) (*Store, error) {
	if !readonly {
		if _, err := EnsureDataDir(cfg); err != nil {
			return nil, err
		}
	}
	path := IndexPath(cfg)
	dsn := sqliteURI(path, "_pragma=busy_timeout(5000)")
	if readonly {
		dsn = sqliteURI(path, "mode=ro", "_pragma=busy_timeout(5000)")
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One connection: SQLite serialises writers, and a transaction must see its own writes.
	db.SetMaxOpenConns(1)
	if !readonly {
		if _, err := db.ExecContext(context.Background(), "PRAGMA journal_mode = WAL"); err != nil {
			_ = db.Close()
			return nil, err
		}
		if _, err := db.ExecContext(context.Background(), schema); err != nil {
			_ = db.Close()
			return nil, err
		}
	} else if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Store{db}, nil
}

// SetMeta stores a JSON value under a key.
func (s *Store) SetMeta(key string, value any) error {
	_, err := s.ExecContext(
		context.Background(),
		"INSERT INTO meta(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		key,
		MarshalJS(value),
	)
	return err
}

// GetMeta reads a JSON value stored under a key into v. ok is false when there is none.
func (s *Store) GetMeta(key string, v any) bool {
	var raw string
	if err := s.QueryRowContext(context.Background(), "SELECT value FROM meta WHERE key = ?", key).Scan(&raw); err != nil {
		return false
	}
	return json.Unmarshal([]byte(raw), v) == nil
}

// DigestRow is one transcript's digest as stored.
type DigestRow struct {
	Path    string
	Project string
	Session string
	Agent   string
	Size    int64
	Mtime   int64
	Present bool
	Digest  Digest
}

// AllDigests reads every digest on record.
func (s *Store) AllDigests() ([]DigestRow, error) {
	rows, err := s.QueryContext(
		context.Background(),
		"SELECT path, project, session, agent, size, mtime, present, json FROM digests",
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []DigestRow
	for rows.Next() {
		var r DigestRow
		var agent sql.NullString
		var present int
		var js string
		if err := rows.Scan(&r.Path, &r.Project, &r.Session, &agent, &r.Size, &r.Mtime, &present, &js); err != nil {
			return nil, err
		}
		r.Agent = agent.String
		r.Present = present != 0
		if err := json.Unmarshal([]byte(js), &r.Digest); err != nil {
			continue
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

var (
	reFtsWord  = mustRe(`[a-z0-9_]{2,}`)
	reFtsWord3 = mustRe(`[a-z0-9_]{3,}`)
)

// FtsQuery quotes a free-text query for FTS5: every word must match, the last one as a prefix.
func FtsQuery(q string) string {
	words := reFtsWord.FindAllString(strings.ToLower(q))
	if len(words) == 0 {
		return `""`
	}
	parts := make([]string, len(words))
	for i, w := range words {
		if i == len(words)-1 {
			parts[i] = fmt.Sprintf(`%q*`, w)
		} else {
			parts[i] = fmt.Sprintf(`%q`, w)
		}
	}
	return strings.Join(parts, " ")
}

// FtsAny is a looser form for ranking: any word may match.
func FtsAny(q string) string {
	words := uniqStrings(reFtsWord3.FindAllString(strings.ToLower(q)))
	if len(words) > 40 {
		words = words[:40]
	}
	if len(words) == 0 {
		return `""`
	}
	parts := make([]string, len(words))
	for i, w := range words {
		parts[i] = fmt.Sprintf(`%q`, w)
	}
	return strings.Join(parts, " OR ")
}

// scanMaps reads every row into a map of column name to value. Byte slices come back as strings.
func scanMaps(rows *sql.Rows) ([]map[string]any, error) {
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				m[c] = string(b)
			} else {
				m[c] = vals[i]
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) queryMaps(q string, args ...any) ([]map[string]any, error) {
	rows, err := s.QueryContext(context.Background(), q, args...)
	if err != nil {
		return nil, err
	}
	return scanMaps(rows)
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	default:
		return fmt.Sprint(x)
	}
}

func i64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	case int:
		return int64(x)
	default:
		return 0
	}
}

func f64(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	default:
		return 0
	}
}
