// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"bytes"
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Layer is where knowledge sits. The first four follow the hierarchy in Anthropic's "The components of
// agent memory": an event log at the bottom, notes above it, pages built from them above those (the
// article says "memory representations such as wikis"), and a small set of files injected into every
// session at the top. Procedures and scratch are added here.
type Layer = string

// Source is one place knowledge sits.
type Source struct {
	Layer Layer  `json:"layer"`
	What  string `json:"what"`
	Where string `json:"where"`
	Files int    `json:"files"`
	// Bytes is -1 when not measured.
	Bytes int64  `json:"bytes"`
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
	Note  string `json:"note,omitempty"`
}

type measured struct {
	files    int
	bytes    int64
	from, to string
}

func measure(dir string, match func(name string) bool, maxDepth int) *measured {
	m := &measured{}
	minT, maxT := int64(math.MaxInt64), int64(0)
	type item struct {
		d     string
		depth int
	}
	stack := []item{{dir, 0}}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, name := range listDir(cur.d) {
			p := filepath.Join(cur.d, name)
			st, err := os.Stat(p)
			if err != nil {
				continue
			}
			if st.IsDir() {
				if cur.depth < maxDepth {
					stack = append(stack, item{p, cur.depth + 1})
				}
			} else if match(name) {
				m.files++
				m.bytes += st.Size()
				t := st.ModTime().UnixMilli()
				minT, maxT = min(minT, t), max(maxT, t)
			}
		}
	}
	if m.files > 0 {
		m.from, m.to = IsoDay(time.UnixMilli(minT)), IsoDay(time.UnixMilli(maxT))
	}
	return m
}

func one(path string) *measured {
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return &measured{files: 1, bytes: st.Size(), to: IsoDay(st.ModTime())}
}

// Inventory lists where knowledge sits on this machine, by layer.
func Inventory(cfg Config) []Source {
	var out []Source
	add := func(layer, what, where string, m *measured, note string) {
		if m != nil && m.files > 0 {
			out = append(
				out,
				Source{
					Layer: layer,
					What:  what,
					Where: Tildify(where),
					Files: m.files,
					Bytes: m.bytes,
					From:  m.from,
					To:    m.to,
					Note:  note,
				},
			)
		}
	}
	isMd := func(n string) bool { return strings.HasSuffix(n, ".md") }
	for _, project := range ListProjects(cfg) {
		dir := filepath.Join(ProjectsDir(cfg), project)
		add(
			"event-log",
			"transcripts: "+project,
			dir,
			measure(dir, func(n string) bool { return strings.HasSuffix(n, ".jsonl") }, 0),
			"deleted by the harness after its retention period (30 days unless cleanupPeriodDays is set)",
		)
		if sub := measure(
			dir,
			func(n string) bool { return strings.HasSuffix(n, ".jsonl") && strings.HasPrefix(n, "agent-") },
			4,
		); sub.files > 0 {
			add("event-log", "subagent transcripts: "+project, dir, sub, "")
		}
		mem := MemoryDir(cfg, project)
		if isDir(mem) {
			add(
				"notes",
				"memory notes: "+project,
				mem,
				measure(mem, func(n string) bool { return isMd(n) && n != IndexFile && !reIndexName.Test(n) }, 0),
				"",
			)
			add(
				"pages",
				"sub-indexes: "+project,
				mem,
				measure(mem, func(n string) bool { return reIndexName.Test(n) && isMd(n) }, 0),
				"",
			)
			add(
				"injected",
				"MEMORY.md: "+project,
				filepath.Join(mem, IndexFile),
				one(filepath.Join(mem, IndexFile)),
				"only the first 200 lines or 25 KB are loaded",
			)
		}
	}
	home := Home()
	add(
		"event-log",
		"prompt history (every prompt, all projects)",
		filepath.Join(cfg.ClaudeHome, "history.jsonl"),
		one(filepath.Join(cfg.ClaudeHome, "history.jsonl")),
		"outlives transcripts: the long record of what was asked and when",
	)
	add(
		"event-log",
		"Codex prompt history",
		filepath.Join(home, ".codex", "history.jsonl"),
		one(filepath.Join(home, ".codex", "history.jsonl")),
		"",
	)
	// Another harness's memory: read where the format is known, and said to be unread where it is not.
	for _, s := range OtherStores("") {
		note := "not read: " + orDefault(s.Why, "format not recognised")
		if s.Read {
			note = "read by `scan`, read-only: " + strconv.Itoa(
				len(s.Notes),
			) + ` memories, searched by ` + "`recall`" + ` and marked "` + s.Store + `"`
		}
		add("notes", s.Label, s.Path, one(s.Path), note)
	}
	add(
		"pages",
		"saved plans",
		filepath.Join(cfg.ClaudeHome, "plans"),
		measure(filepath.Join(cfg.ClaudeHome, "plans"), func(string) bool { return true }, 3),
		"",
	)

	add(
		"injected",
		"global instructions (Claude)",
		filepath.Join(cfg.ClaudeHome, "CLAUDE.md"),
		one(filepath.Join(cfg.ClaudeHome, "CLAUDE.md")),
		"",
	)
	add(
		"injected",
		"global rules (Claude)",
		filepath.Join(cfg.ClaudeHome, "rules"),
		measure(filepath.Join(cfg.ClaudeHome, "rules"), isMd, 0),
		"",
	)
	add(
		"injected",
		"global instructions (Codex)",
		filepath.Join(home, ".codex", "AGENTS.md"),
		one(filepath.Join(home, ".codex", "AGENTS.md")),
		"",
	)
	add(
		"injected",
		"global instructions (opencode)",
		filepath.Join(home, ".config", "opencode", "AGENTS.md"),
		one(filepath.Join(home, ".config", "opencode", "AGENTS.md")),
		"",
	)
	isSkill := func(n string) bool { return n == "SKILL.md" }
	add(
		"procedures",
		"global skills",
		filepath.Join(home, ".agents", "skills"),
		measure(filepath.Join(home, ".agents", "skills"), isSkill, 1),
		"",
	)

	for _, repo := range KnownRepos(cfg) {
		for _, f := range []string{"CLAUDE.md", "AGENTS.md"} {
			add("injected", f+": "+repo.Label, filepath.Join(repo.Path, f), one(filepath.Join(repo.Path, f)), "")
		}
		add(
			"injected",
			"rules: "+repo.Label,
			filepath.Join(repo.Path, ".claude", "rules"),
			measure(filepath.Join(repo.Path, ".claude", "rules"), isMd, 0),
			"",
		)
		add(
			"procedures",
			"skills: "+repo.Label,
			filepath.Join(repo.Path, ".claude", "skills"),
			measure(filepath.Join(repo.Path, ".claude", "skills"), isSkill, 1),
			"",
		)
		// A folder of machine-local files inside the repo, kept out of git. No convention is common enough
		// to guess, so the machine config names it.
		for _, dir := range cfg.LocalDirs {
			local := filepath.Join(repo.Path, dir)
			if !exists(local) {
				continue
			}
			docs := filepath.Join(local, "docs")
			add("pages", "local docs: "+repo.Label, docs, measure(docs, func(n string) bool {
				return strings.HasSuffix(n, ".md") || strings.HasSuffix(n, ".txt") || strings.HasSuffix(n, ".sql")
			}, 3), "")
			bin := filepath.Join(local, "bin")
			add(
				"procedures",
				"local scripts: "+repo.Label,
				bin,
				measure(bin, func(n string) bool { return !strings.HasPrefix(n, ".") }, 0),
				"",
			)
			add(
				"scratch",
				"logs: "+repo.Label,
				local,
				measure(local, func(n string) bool { return strings.HasSuffix(n, ".log") }, 0),
				"run output, not knowledge: safe to clear once the work it belongs to has landed",
			)
			if tmp := filepath.Join(local, "tmp"); isDir(tmp) {
				out = append(
					out,
					Source{
						Layer: "scratch",
						What:  "temp files: " + repo.Label,
						Where: Tildify(tmp),
						Files: len(listDir(tmp)),
						Bytes: -1,
						Note:  "top-level entries counted, size not measured (use du); notes cite files here as evidence, so check before clearing",
					},
				)
			}
		}
	}
	order := []string{"injected", "pages", "notes", "event-log", "procedures", "scratch"}
	idx := func(l string) int {
		for i, o := range order {
			if o == l {
				return i
			}
		}
		return len(order)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if idx(out[i].Layer) != idx(out[j].Layer) {
			return idx(out[i].Layer) < idx(out[j].Layer)
		}
		return out[i].Bytes > out[j].Bytes
	})
	return out
}

// runCombined runs a command and returns what it wrote to both streams. Missing commands give "".
func runCombined(timeout time.Duration, argv []string) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // commands the machine config names
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	_ = cmd.Run()
	return out.String() + "\n" + errOut.String()
}
