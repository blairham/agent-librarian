// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Severity is "info", "warn" or "high".
type Severity = string

// Finding is one thing a check found on a note.
type Finding struct {
	Project  string   `json:"project"`
	File     string   `json:"file"`
	Check    string   `json:"check"`
	Severity Severity `json:"severity"`
	Detail   string   `json:"detail"`
	// Related are other notes this finding points at (duplicates, collisions, link targets).
	Related []string       `json:"related,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
}

// PrState is the state of a pull request. UNKNOWN: the note names the number and no lookup has asked
// about it yet. It may be open.
type PrState struct {
	State    string `json:"state"`
	MergedAt string `json:"mergedAt,omitempty"`
}

// TicketState is the state of a ticket as the tracker reports it.
type TicketState struct {
	State  string `json:"state"`
	Closed bool   `json:"closed"`
}

// Archived is a note the librarian moved out of a project.
type Archived struct {
	Date string `json:"date"`
	Into string `json:"into,omitempty"`
	Name string `json:"name,omitempty"`
}

// CheckInput is what the checks run on.
type CheckInput struct {
	Cfg     Config
	Project string
	Notes   []Note
	Repo    *RepoIndex
	Now     time.Time
	// PrStates maps a PR number to its state, when the caller looked them up.
	PrStates map[int]PrState
	// Archived are notes the librarian moved out of this project, by file name.
	Archived map[string]Archived
	// TicketStates maps a ticket id to its state, as far as a lookup has told.
	TicketStates map[string]TicketState
	// ToolOptions maps a tool name to the options its help text lists.
	ToolOptions map[string]map[string]bool
	// Strays are the files in the memory folder that are not notes.
	Strays []string
}

// OnTrial are checks new and not yet sampled on real notes. Their findings are reported as context
// ("info"), so they neither add to a note's score nor show as a caution in recall. A check leaves the
// list, and gets a weight, once a reader has gone through a sample of its findings (methods/M11).
var OnTrial = map[string]bool{
	"stale.symbol-moved": true,
	"stale.symbol-gone":  true,
	"stale.ticket-state": true,
	"stale.tool-option":  true,
}

var (
	// Words that describe a moment, not a fact. In an old note they are probably no longer true.
	reVolatile = mustRei(
		`\b(?:in progress|in review|WIP|not yet (?:merged|shipped|deployed|landed|released|done|fixed)|next steps?|open PR|draft PR|awaiting|waiting (?:on|for)|blocked on|tomorrow|yesterday|this week|next week|this sprint|still (?:open|pending|unmerged|in flight))\b`,
	)
	// A note that says an earlier belief changed. Some other note may still hold the old belief.
	reChangedBelief = mustRei(
		`\b(?:supersede[sd]?|(?:was|were|is|are) wrong|correction:|corrected (?:on|from|after)|not true anymore|no longer (?:true|holds|applies|valid|accurate)|disproved|retracted|contrary to (?:what|the earlier|an earlier)|earlier (?:note|claim|belief|reading)|previously (?:thought|believed|claimed|said|assumed))\b`,
	)
)

// RepoIndex is what the checks need to know about a repo, gathered once.
type RepoIndex struct {
	Root     string
	TopLevel map[string]bool
	// Tracked is every tracked path, newline-framed, for suffix lookups. Empty outside a git repo.
	Tracked string
	IsGit   bool
}

func runCmd(timeout time.Duration, dir string, stdin []byte, name string, args ...string) (string, int) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	code := 0
	if err != nil {
		code = -1
		if ee, ok := err.(*exec.ExitError); ok { //nolint:errorlint // ExitError is never wrapped here
			code = ee.ExitCode()
		}
	}
	return out.String(), code
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// BuildRepoIndex gathers the repo's top level and, in a git repo, its tracked files.
func BuildRepoIndex(root string) *RepoIndex {
	r := &RepoIndex{Root: root, TopLevel: map[string]bool{}}
	for _, n := range listDir(root) {
		r.TopLevel[n] = true
	}
	if out, code := runCmd(time.Minute, "", nil, "git", "-C", root, "ls-files"); code == 0 {
		r.Tracked = "\n" + out
		r.IsGit = true
	}
	return r
}

// FindWord lists the files of the repo in which this word occurs: tracked files in a git repo, every
// text file otherwise. Literal and whole-word: a name from a note must never act as a pattern.
func (r *RepoIndex) FindWord(word string) []string {
	var out string
	if r.IsGit {
		out, _ = runCmd(15*time.Second, "", nil, "git", "-C", r.Root, "grep", "-l", "-w", "-F", "-I", "-e", word)
	} else {
		out, _ = runCmd(
			15*time.Second,
			r.Root,
			nil,
			"grep",
			"-rlwIF",
			"--exclude-dir=.git",
			"--exclude-dir=node_modules",
			"-e",
			word,
			".",
		)
	}
	var files []string
	for _, l := range nonEmptyLines(out) {
		files = append(files, strings.TrimPrefix(l, "./"))
	}
	sort.Strings(files)
	return files
}

// Ignored says which of these paths git would ignore: build output and local scratch, not code.
func (r *RepoIndex) Ignored(paths []string) map[string]bool {
	out := map[string]bool{}
	if !r.IsGit || len(paths) == 0 {
		return out
	}
	res, _ := runCmd(
		time.Minute,
		"",
		[]byte(strings.Join(paths, "\n")+"\n"),
		"git",
		"-C",
		r.Root,
		"check-ignore",
		"--stdin",
	)
	for _, l := range nonEmptyLines(res) {
		out[l] = true
	}
	return out
}

// EverTracked says which of these paths any commit ever touched. A path git never knew was a local
// file, not code. Outside a git repo it is nil and callers fall back.
func (r *RepoIndex) EverTracked(paths []string) map[string]bool {
	if !r.IsGit {
		return nil
	}
	hit := map[string]bool{}
	if len(paths) == 0 {
		return hit
	}
	// One history walk for all candidates. Literal pathspecs: a note's path must never act as a glob.
	args := append(
		[]string{"-C", r.Root, "--literal-pathspecs", "log", "--all", "--format=", "--name-only", "--"},
		paths...,
	)
	res, _ := runCmd(2*time.Minute, "", nil, "git", args...)
	touched := map[string]bool{}
	for _, l := range nonEmptyLines(res) {
		touched[l] = true
	}
	for _, p := range paths {
		if touched[p] {
			hit[p] = true
			continue
		}
		for t := range touched {
			if strings.HasPrefix(t, p+"/") {
				hit[p] = true
				break
			}
		}
	}
	return hit
}

// PathReport classifies the paths a note cites.
type PathReport struct {
	// Checked counts the paths that were checked at all.
	Checked int `json:"checked"`
	// MissingCode is tracked code that is gone: not at the root, not under any folder, not ignored.
	MissingCode []string `json:"missingCode"`
	// GoneWorktrees are worktrees that have been removed: the work they held is over.
	GoneWorktrees []string `json:"goneWorktrees"`
	// MissingLocal are local or ignored files cited as evidence that no longer exist.
	MissingLocal []string `json:"missingLocal"`
	// MovedTo maps a path in MissingCode to where the one tracked file of the same name is now.
	MovedTo map[string]string `json:"movedTo"`
}

var (
	reWorktree  = mustRe(`(?:^|/)(?:\.claude/worktrees|\.wt|worktrees)/[^/]+`)
	reKnownGone = mustRei(
		`\b(?:does(?: not|n't) exist|no longer exists?|never existed|was (?:deleted|removed|dropped)|were (?:deleted|removed)|is gone|are gone|deleted (?:by|in)|removed (?:by|in)|untracked|uncommitted|not (?:committed|tracked)|stray|moved|renamed|squashed|replaced by|left the repo|formerly|used to (?:be|live|sit))\b`,
	)
	rePlainPath = mustRe("(?<![\\w`/.~])(?:\\.\\./|~/)[\\w.@+-]+(?:/[\\w.@+-]+)*")
	reHomePath  = mustRe(`^/(?:Users|home)/`)
	reSkipPath  = mustRe(`[*<>{}$…]|\.\.\.`)
	reCheckable = mustRe(`^(?:~/|/Users/|/home/|/tmp/|/private/|/var/)`)
	reLocalDir  = mustRe(`^\.[^/]+/(?:local|tmp|cache)/`)
)

// knownGone: the note already says the path is gone or elsewhere, so citing it is deliberate, not drift.
func knownGone(path, body string) bool {
	if body == "" {
		return false
	}
	n := 0
	for _, l := range strings.Split(body, "\n") {
		if !strings.Contains(l, path) {
			continue
		}
		n++
		if !reKnownGone.Test(l) {
			return false
		}
	}
	return n > 0
}

// otherRoots are the other repos and folders a note names: `../tools`, `~/code/tools/src/x.ts`. A path
// the note cites may be written from there. Each is taken up to the nearest folder with its own
// history, else as the folder named.
func otherRoots(paths []string, repo *RepoIndex, body string) []string {
	home := ExpandHome("~")
	var out []string
	seen := map[string]bool{}
	addOut := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	// A neighbouring repo is often named in plain words, without backticks: "since then in ../tools".
	all := append(append([]string{}, paths...), rePlainPath.FindAllString(body)...)
	for _, raw := range all {
		if len(out) >= 8 {
			break
		}
		abs := ""
		switch {
		case strings.HasPrefix(raw, "~/") || reHomePath.Test(raw):
			abs = ExpandHome(raw)
		case strings.HasPrefix(raw, "../") && repo != nil:
			abs = filepath.Join(repo.Root, raw)
		}
		if abs == "" || !exists(abs) {
			continue
		}
		named := abs
		if !isDir(abs) {
			named = filepath.Dir(abs)
		}
		root := named
		for d, i := named, 0; i < 8 && d != filepath.Dir(d) && d != home; d, i = filepath.Dir(d), i+1 {
			if exists(filepath.Join(d, ".git")) {
				root = d
				break
			}
		}
		if root == home || (repo != nil && (root == repo.Root || strings.HasPrefix(repo.Root, root+"/"))) {
			continue
		}
		addOut(root)
		if named != root {
			addOut(named)
		}
	}
	return out
}

// ClassifyPaths sorts backticked path tokens against the repo. body is the note text, to see how a
// path is spoken of.
func ClassifyPaths(paths []string, repo *RepoIndex, body string) PathReport {
	out := PathReport{
		MissingCode:   []string{},
		GoneWorktrees: []string{},
		MissingLocal:  []string{},
		MovedTo:       map[string]string{},
	}
	var undecided []string
	var roots []string
	rootsDone := false
	elsewhere := func(rel string) bool {
		if !rootsDone {
			roots = otherRoots(paths, repo, body)
			rootsDone = true
		}
		for _, r := range roots {
			if exists(filepath.Join(r, rel)) {
				return true
			}
		}
		return false
	}
	for _, raw := range paths {
		if reSkipPath.Test(raw) {
			continue
		}
		if strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, "/") {
			// Only paths under a home or temp folder are worth checking; "/api/v2/x" is a route, not a file.
			if !reCheckable.Test(raw) {
				continue
			}
			out.Checked++
			if exists(ExpandHome(raw)) {
				continue
			}
			if reWorktree.Test(raw) {
				out.GoneWorktrees = append(out.GoneWorktrees, raw)
			} else {
				out.MissingLocal = append(out.MissingLocal, raw)
			}
			continue
		}
		if repo == nil {
			continue
		}
		rel := strings.TrimSuffix(strings.TrimPrefix(raw, "./"), "/")
		first := strings.Split(rel, "/")[0]
		if !repo.TopLevel[first] {
			continue
		}
		out.Checked++
		if exists(filepath.Join(repo.Root, rel)) {
			continue
		}
		switch {
		case reWorktree.Test(rel):
			out.GoneWorktrees = append(out.GoneWorktrees, raw)
		// A note inside a module often writes paths from that module's folder, not from the repo root.
		case repo.Tracked != "" && (strings.Contains(repo.Tracked, "/"+rel+"\n") || strings.Contains(repo.Tracked, "/"+rel+"/") || strings.Contains(repo.Tracked, "/"+rel+".")):
		case knownGone(raw, body):
		// The note names another repo or folder, and the path is there.
		case elsewhere(rel):
		default:
			undecided = append(undecided, rel)
		}
	}
	ignored := map[string]bool{}
	if repo != nil {
		ignored = repo.Ignored(undecided)
	}
	local := func(rel string) bool { return ignored[rel] || reLocalDir.Test(rel) }
	var candidates []string
	for _, rel := range undecided {
		if !local(rel) {
			candidates = append(candidates, rel)
		}
	}
	// Without history (not a git repo) every unresolved path is taken as code.
	var tracked map[string]bool
	if repo != nil {
		tracked = repo.EverTracked(candidates)
	}
	if tracked == nil {
		tracked = map[string]bool{}
		for _, c := range candidates {
			tracked[c] = true
		}
	}
	for _, rel := range undecided {
		if local(rel) || !tracked[rel] {
			out.MissingLocal = append(out.MissingLocal, rel)
		} else {
			out.MissingCode = append(out.MissingCode, rel)
		}
	}
	// A file that left its place and whose name one tracked file still has was most likely moved there.
	if repo != nil && repo.Tracked != "" {
		for _, rel := range out.MissingCode {
			parts := strings.Split(rel, "/")
			base := parts[len(parts)-1]
			var now []string
			for _, l := range strings.Split(repo.Tracked, "\n") {
				if l == base || strings.HasSuffix(l, "/"+base) {
					now = append(now, l)
				}
			}
			now = uniqStrings(now)
			if len(now) == 1 {
				out.MovedTo[rel] = now[0]
			}
		}
	}
	return out
}

// --- code symbols, ticket states, tool options: claims a note makes that other sources can contradict ---

// LineRef is a `path:line` citation. For a range, the last line.
type LineRef struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

// SymbolRef is a name the note places in a file: "`retryLimit` in `src/queue.ts`".
type SymbolRef struct {
	Symbol string `json:"symbol"`
	Path   string `json:"path"`
}

// CodeRefs is what a note says about the inside of files.
type CodeRefs struct {
	Lines   []LineRef   `json:"lines"`
	Symbols []SymbolRef `json:"symbols"`
}

const identPattern = `[A-Za-z_$][\w$]*(?:(?:\.|::|#)[A-Za-z_$][\w$]*)*`

var (
	reFileToken = mustRe(`^(?:\./)?[\w.@+-]+(?:/[\w.@+\[\]()-]+)*/[\w.@+\[\]()-]*\.[A-Za-z][A-Za-z0-9]{0,5}$`)
	reSymbolIn  = mustRe(
		"`(" + identPattern + ")(?:\\(\\))?`[ \\t]*[(,]?[ \\t]*(?:(?:is|are|lives?|sits?|defined|declared|exported|implemented|found|set)[ \\t]+)?(?:in|at|from|inside)[ \\t]+`([^`\\n]{2,200})`",
	)
	reFileHas = mustRe(
		"`([^`\\n]{2,200})`[ \\t]+(?:exports?|defines?|declares?|implements?|has|holds|contains)[ \\t]+`(" + identPattern + ")(?:\\(\\))?`",
	)
	reFileName    = mustRei(`\.(?:mdx?|[cm]?[jt]sx?|json|ya?ml|py|rb|go|rs|sh|sql|toml|lock|txt|s?css|html|env)$`)
	reSaysChanged = mustRei(
		`\b(?:renamed|moved|removed|deleted|replaced|dropped|no longer|used to|was called|formerly|is gone|are gone|deprecated)\b`,
	)
	reLineCite  = mustRe("`([^`\\n]{2,200}?):(\\d{1,6})(?:([-:])(\\d{1,6}))?`")
	reSymbolSep = mustRe(`\.|::|#`)
)

func stripLine(t string) string {
	return reTrailPunct.ReplaceAllLiteral(reLineSuffix.ReplaceAllLiteral(t, ""), "")
}

// ExtractCodeRefs finds line citations and names a note places in a file.
func ExtractCodeRefs(body string) CodeRefs {
	out := CodeRefs{Lines: []LineRef{}, Symbols: []SymbolRef{}}
	seen := map[string]bool{}
	push := func(symbol, rawPath string) {
		p := stripLine(strings.TrimSpace(rawPath))
		// The last part is what the file has to contain: `Queue.retryLimit` is found as `retryLimit`.
		parts := reSymbolSep.Split(symbol)
		name := parts[len(parts)-1]
		if len(name) < 3 || reFileName.Test(symbol) || !reFileToken.Test(p) || seen[name+"|"+p] {
			return
		}
		seen[name+"|"+p] = true
		out.Symbols = append(out.Symbols, SymbolRef{name, p})
	}
	for _, line := range strings.Split(body, "\n") {
		if reSaysChanged.Test(line) {
			continue
		}
		for _, m := range reLineCite.FindAll(line) {
			p := strings.TrimSpace(m[1])
			key := ":" + p + ":" + m[2]
			if reFileToken.Test(p) && !seen[key] {
				seen[key] = true
				// `41-60` is a range, and its end must exist; `41:7` is a line and a column.
				n, _ := strconv.Atoi(m[2])
				if m[3] == "-" {
					if e, _ := strconv.Atoi(m[4]); e > n {
						n = e
					}
				}
				out.Lines = append(out.Lines, LineRef{p, n})
			}
		}
		for _, m := range reSymbolIn.FindAll(line) {
			push(m[1], m[2])
		}
		for _, m := range reFileHas.FindAll(line) {
			push(m[2], m[1])
		}
	}
	return out
}

// MovedSymbol is a name no longer in its file that occurs elsewhere.
type MovedSymbol struct {
	Symbol string   `json:"symbol"`
	Path   string   `json:"path"`
	Now    []string `json:"now"`
}

// PastEnd is a line citation past the end of the file.
type PastEnd struct {
	Path  string `json:"path"`
	Line  int    `json:"line"`
	Lines int    `json:"lines"`
}

// CodeReport is what checking code references found.
type CodeReport struct {
	// Checked counts references whose file was found and read.
	Checked int           `json:"checked"`
	Moved   []MovedSymbol `json:"moved"`
	Gone    []SymbolRef   `json:"gone"`
	PastEnd []PastEnd     `json:"pastEnd"`
}

// fileInRepo is the file a note means by a repo-relative path: at the root, or the one tracked file
// that ends with it.
func fileInRepo(repo *RepoIndex, raw string) string {
	rel := strings.TrimPrefix(raw, "./")
	direct := filepath.Join(repo.Root, rel)
	if isFile(direct) {
		return direct
	}
	if repo.Tracked == "" {
		return ""
	}
	var hits []string
	for _, p := range strings.Split(repo.Tracked, "\n") {
		if strings.HasSuffix(p, "/"+rel) {
			hits = append(hits, p)
		}
	}
	if len(hits) == 1 {
		return filepath.Join(repo.Root, hits[0])
	}
	return ""
}

// CheckCodeRefs checks line citations and named symbols against the files. A file that is missing is
// the path check's business.
func CheckCodeRefs(refs CodeRefs, repo *RepoIndex) CodeReport {
	out := CodeReport{Moved: []MovedSymbol{}, Gone: []SymbolRef{}, PastEnd: []PastEnd{}}
	if repo == nil {
		return out
	}
	texts := map[string]*string{}
	read := func(p string) *string {
		if t, ok := texts[p]; ok {
			return t
		}
		var text *string
		if file := fileInRepo(repo, p); file != "" {
			if st, err := os.Stat(file); err == nil && st.Size() <= 1_000_000 {
				if s, err := readText(file); err == nil && !strings.Contains(s, "\x00") {
					text = &s
				}
			}
		}
		texts[p] = text
		return text
	}
	for _, l := range refs.Lines {
		text := read(l.Path)
		if text == nil {
			continue
		}
		out.Checked++
		lines := len(strings.Split(strings.TrimSuffix(*text, "\n"), "\n"))
		if l.Line > lines {
			out.PastEnd = append(out.PastEnd, PastEnd{l.Path, l.Line, lines})
		}
	}
	for _, s := range refs.Symbols {
		text := read(s.Path)
		if text == nil {
			continue
		}
		out.Checked++
		word := mustRe(`(?<![\w$])` + escapeRe(s.Symbol) + `(?![\w$])`)
		if word.Test(*text) {
			continue
		}
		rel := strings.TrimPrefix(s.Path, "./")
		var now []string
		for _, p := range repo.FindWord(s.Symbol) {
			if p != rel && !strings.HasSuffix(p, "/"+rel) {
				now = append(now, p)
			}
		}
		if len(now) > 0 {
			out.Moved = append(out.Moved, MovedSymbol{s.Symbol, s.Path, now})
		} else {
			out.Gone = append(out.Gone, s)
		}
	}
	return out
}

var (
	// Words that speak of a ticket as work still to come.
	reOpenWork = mustRei(
		`\b(?:blocked (?:on|by)|waiting (?:on|for)|awaiting|pending|depends on|in progress|in review|still open|is open|remains open|not (?:yet )?(?:done|fixed|shipped|merged|released|closed|resolved)|to be (?:done|fixed|handled)|will be (?:done|fixed|handled))\b`,
	)
	reTicketID  = mustRe(`\b[A-Z][A-Z0-9]{1,7}-\d{1,6}\b`)
	reOption    = mustRei(`^--[a-z0-9][\w-]*`)
	reListedOpt = mustRei(`(?<![\w-])--(\[no-\])?([a-z0-9][\w-]*)`)
	reFence     = mustRe("^\\s*(?:```|~~~)")
	reSpan      = mustRe("`([^`\\n]+)`")
	reCmdSep    = mustRe(`^(?:\||\|\||&&|;)$`)
	reSentence  = mustRe(`(?<=[.;!?])\s+`)
)

// TicketClaim is a line that speaks of open work on a ticket the tracker reports as closed.
type TicketClaim struct {
	Ticket string `json:"ticket"`
	Phrase string `json:"phrase"`
	State  string `json:"state"`
}

// ClosedTicketClaims lists lines that speak of open work and name a ticket the tracker reports as closed.
func ClosedTicketClaims(body string, states map[string]TicketState) []TicketClaim {
	var out []TicketClaim
	seen := map[string]bool{}
	for _, line := range strings.Split(body, "\n") {
		phrase := reOpenWork.FindString(line)
		if phrase == "" {
			continue
		}
		for _, id := range reTicketID.FindAllString(line) {
			s, ok := states[id]
			if !ok || !s.Closed || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, TicketClaim{id, phrase, s.State})
		}
	}
	return out
}

// ListedOptions are the long options a help text lists. `--[no-]color` lists both forms.
func ListedOptions(help string) map[string]bool {
	out := map[string]bool{}
	for _, m := range reListedOpt.FindAll(help) {
		out["--"+m[2]] = true
		if m[1] != "" {
			out["--no-"+m[2]] = true
		}
	}
	return out
}

// QuotedOption is a long option a note quotes for a tool.
type QuotedOption struct {
	Tool   string `json:"tool"`
	Option string `json:"option"`
}

// QuotedOptions lists long options a note quotes for one of tools: inside a quoted command that runs the
// tool, or as a quoted option on a line that names the tool. Short options are left out: one letter
// proves nothing.
func QuotedOptions(body string, tools []string) []QuotedOption {
	var out []QuotedOption
	seen := map[string]bool{}
	add := func(tool, raw string) {
		option := reOption.FindString(raw)
		if option == "" || seen[tool+" "+option] {
			return
		}
		seen[tool+" "+option] = true
		out = append(out, QuotedOption{tool, option})
	}
	fenced := false
	for _, line := range strings.Split(body, "\n") {
		if reFence.Test(line) {
			fenced = !fenced
			continue
		}
		if reSaysChanged.Test(line) {
			continue
		}
		spans := []string{line}
		if !fenced {
			spans = nil
			for _, m := range reSpan.FindAll(line) {
				spans = append(spans, m[1])
			}
		}
		for _, span := range spans {
			words := strings.Fields(span)
			// Options after the tool's name, up to the next command of the same line.
			for _, tool := range tools {
				at := -1
				for i, w := range words {
					if w == tool || strings.HasSuffix(w, "/"+tool) {
						at = i
						break
					}
				}
				if at < 0 {
					continue
				}
				for _, w := range words[at+1:] {
					if reCmdSep.Test(w) {
						break
					}
					add(tool, w)
				}
			}
			if !fenced && len(words) == 1 && reOption.Test(words[0]) {
				// A lone option belongs to the tool its own sentence names; the rest of a long line proves nothing.
				sentence := line
				for _, s := range reSentence.Split(line) {
					if strings.Contains(s, "`"+span+"`") {
						sentence = s
						break
					}
				}
				for _, tool := range tools {
					if mustRe(`(?<![\w-])` + escapeRe(tool) + `(?![\w-])`).Test(sentence) {
						add(tool, words[0])
					}
				}
			}
		}
	}
	return out
}

type vec map[string]float64

func tfidf(docs [][]string) []vec {
	df := map[string]int{}
	for _, d := range docs {
		seen := map[string]bool{}
		for _, t := range d {
			if !seen[t] {
				seen[t] = true
				df[t]++
			}
		}
	}
	n := float64(len(docs))
	out := make([]vec, len(docs))
	for i, d := range docs {
		tf := map[string]int{}
		for _, t := range d {
			tf[t]++
		}
		v := vec{}
		norm := 0.0
		for t, f := range tf {
			dft := float64(df[t])
			if dft == 0 {
				dft = 1
			}
			w := (1 + math.Log(float64(f))) * math.Log(1+n/dft)
			v[t] = w
			norm += w * w
		}
		norm = math.Sqrt(norm)
		if norm == 0 {
			norm = 1
		}
		for t, w := range v {
			v[t] = w / norm
		}
		out[i] = v
	}
	return out
}

// SimilarPair is two texts by index and their cosine similarity.
type SimilarPair struct {
	A, B  int
	Score float64
}

// SimilarPairs computes the cosine similarity of every pair that shares a term, through an inverted index.
func SimilarPairs(texts []string, threshold float64) []SimilarPair {
	docs := make([][]string, len(texts))
	for i, t := range texts {
		docs[i] = Tokens(t)
	}
	vecs := tfidf(docs)
	type posting struct {
		doc int
		w   float64
	}
	index := map[string][]posting{}
	for i, v := range vecs {
		for t, w := range v {
			index[t] = append(index[t], posting{i, w})
		}
	}
	scores := map[int]float64{}
	n := len(texts)
	limit := math.Max(50, float64(n)/3)
	for _, list := range index {
		// Terms in a third of all notes cannot make two notes near-duplicates; skipping them bounds the work.
		if float64(len(list)) > limit {
			continue
		}
		sort.Slice(list, func(i, j int) bool { return list[i].doc < list[j].doc })
		for a := range list {
			for b := a + 1; b < len(list); b++ {
				scores[list[a].doc*n+list[b].doc] += list[a].w * list[b].w
			}
		}
	}
	var out []SimilarPair
	for key, s := range scores {
		if s >= threshold {
			out = append(out, SimilarPair{key / n, key % n, s})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].A != out[j].A {
			return out[i].A < out[j].A
		}
		return out[i].B < out[j].B
	})
	return out
}

type checker struct {
	in       CheckInput
	findings []Finding
}

func (c *checker) add(file, check string, severity Severity, detail string, related []string, data map[string]any) {
	if OnTrial[check] {
		severity = "info"
	}
	c.findings = append(
		c.findings,
		Finding{
			Project:  c.in.Project,
			File:     file,
			Check:    check,
			Severity: severity,
			Detail:   detail,
			Related:  related,
			Data:     data,
		},
	)
}

// RunChecks runs every check over one project's notes.
func RunChecks(in CheckInput) []Finding {
	c := &checker{in: in}
	resolve := BuildResolver(in.Notes)
	var real []*Note
	var root *Note
	for i := range in.Notes {
		n := &in.Notes[i]
		if n.Kind == KindNote {
			real = append(real, n)
		}
		if n.Kind == "index-root" && root == nil {
			root = n
		}
	}
	depth := c.checkStructure(resolve, real, root)
	_ = depth
	c.checkStaleness(real)
	c.checkSimilarity(resolve, real)
	if c.findings == nil {
		return []Finding{}
	}
	return c.findings
}

// linkDepth is how many links from MEMORY.md each note is.
func linkDepth(resolve Resolver, root *Note) map[string]int {
	depth := map[string]int{}
	if root == nil {
		return depth
	}
	depth[root.File] = 0
	queue := []*Note{root}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, l := range append(append([]string{}, cur.MdLinks...), cur.WikiLinks...) {
			if t := resolve(l); t != nil {
				if _, ok := depth[t.File]; !ok {
					depth[t.File] = depth[cur.File] + 1
					queue = append(queue, t)
				}
			}
		}
	}
	return depth
}

func (c *checker) checkStructure(resolve Resolver, real []*Note, root *Note) map[string]int {
	cfg := c.in.Cfg
	// --- the injected index and what it can reach ---
	if root == nil {
		if len(real) > 0 {
			c.add(
				IndexFile,
				"structure.no-index",
				"high",
				fmt.Sprintf("%d notes and no MEMORY.md: nothing is loaded at session start", len(real)),
				nil,
				nil,
			)
		}
	} else {
		lines := strings.Split(root.Body, "\n")
		maxBytes, maxLines := cfg.IndexBudget.Bytes, cfg.IndexBudget.Lines
		pct := int(jsRound(100 * float64(root.Bytes) / float64(maxBytes)))
		if root.Bytes > int64(maxBytes) || len(lines) > maxLines {
			c.add(
				root.File,
				"structure.index-budget",
				"high",
				fmt.Sprintf(
					"MEMORY.md is %d bytes / %d lines, over the %d bytes / %d lines the harness loads: the tail is silently dropped",
					root.Bytes,
					len(lines),
					maxBytes,
					maxLines,
				),
				nil,
				nil,
			)
		} else if pct >= 70 {
			c.add(
				root.File,
				"structure.index-budget",
				"warn",
				fmt.Sprintf(
					"MEMORY.md is at %d%% of the %d-byte load limit (%d bytes, %d lines)",
					pct,
					maxBytes,
					root.Bytes,
					len(lines),
				),
				nil,
				nil,
			)
		}
		longest := 0
		for _, l := range lines {
			longest = max(longest, len([]rune(l)))
		}
		lineChars := cfg.IndexBudget.LineChars
		if lineChars <= 0 {
			lineChars = 1500
		}
		if longest > lineChars {
			c.add(
				root.File,
				"structure.index-dense",
				"info",
				fmt.Sprintf(
					"longest MEMORY.md line is %d characters (limit %d): dense lines are hard to scan and to edit safely",
					longest,
					lineChars,
				),
				nil,
				nil,
			)
		}
		if layer := cfg.IndexBudget.LayerBytes; layer > 0 {
			total := root.Bytes
			var subs []string
			for i := range c.in.Notes {
				n := &c.in.Notes[i]
				if n.Kind != "index-root" && (n.Kind == "index" || reIndexName.Test(n.File)) {
					total += n.Bytes
					subs = append(subs, n.File)
				}
			}
			if total > int64(layer) {
				c.add(
					root.File,
					"structure.index-layer-budget",
					"warn",
					fmt.Sprintf(
						"MEMORY.md and its %d sub-index(es) total %d bytes, over the %d-byte budget: moving lines into a sub-index does not shrink it, retiring them does",
						len(subs),
						total,
						layer,
					),
					subs,
					map[string]any{detailBytes: total, "budget": layer},
				)
			}
		}
	}
	for _, f := range c.in.Strays {
		c.add(
			f,
			"structure.stray-file",
			"warn",
			"not a note, yet it sits in the memory folder: move it out (a backup belongs in 'librarian memory backup')",
			nil,
			nil,
		)
	}
	depth := linkDepth(resolve, root)

	// A link to a note the librarian archived: unlike a link to a note not written yet, this one is known dead.
	if len(c.in.Archived) > 0 {
		type gone struct{ file, date, into string }
		goneBySlug := map[string]gone{}
		for _, file := range sortedKeys(c.in.Archived) {
			a := c.in.Archived[file]
			if resolve(file) != nil {
				continue
			}
			for _, key := range []string{strings.TrimSuffix(file, ".md"), a.Name} {
				if s := Slug(key); s != "" {
					goneBySlug[s] = gone{file, a.Date, a.Into}
				}
			}
		}
		for _, n := range real {
			var hits []gone
			seen := map[string]bool{}
			for _, l := range append(append([]string{}, n.MdLinks...), n.WikiLinks...) {
				if resolve(l) != nil {
					continue
				}
				g, ok := goneBySlug[Slug(strings.TrimSuffix(lastSegment(l), ".md"))]
				if ok && !seen[g.file] {
					seen[g.file] = true
					hits = append(hits, g)
				}
			}
			for _, g := range hits {
				var next string
				related := []string{}
				switch {
				case g.into == n.File:
					next = "; this note holds what lasts of it: drop the link"
				case g.into != "":
					next = fmt.Sprintf(
						"; what lasts of it is in %s: point the link there (`librarian relink %s %s`) or drop it",
						g.into,
						g.file,
						g.into,
					)
					related = []string{g.into}
				default:
					next = ": drop the link, point it at a note that covers the subject, or restore the note if it is still needed"
				}
				c.add(
					n.File,
					"structure.link-to-archived",
					"warn",
					fmt.Sprintf("links to %s, which was archived on %s%s", g.file, g.date, next),
					related,
					nil,
				)
			}
		}
	}

	for i := range c.in.Notes {
		n := &c.in.Notes[i]
		var dangling []string
		for _, l := range n.MdLinks {
			if resolve(l) == nil {
				dangling = append(dangling, l)
			}
		}
		if len(dangling) > 0 {
			sev := "warn"
			if n.Kind == KindNote {
				sev = "info"
			}
			shown := dangling
			if len(shown) > 5 {
				shown = shown[:5]
			}
			c.add(
				n.File,
				"structure.dangling-link",
				sev,
				fmt.Sprintf("%d link(s) to files that do not exist: %s", len(dangling), strings.Join(shown, ", ")),
				nil,
				map[string]any{"dangling": dangling},
			)
		}
	}
	c.checkWikiLinks(resolve)
	c.checkIndexLines(resolve)

	names := map[string][]*Note{}
	var nameOrder []string
	for _, n := range real {
		if n.Name != "" {
			if _, ok := names[n.Name]; !ok {
				nameOrder = append(nameOrder, n.Name)
			}
			names[n.Name] = append(names[n.Name], n)
		}
		if !n.HasFrontmatter {
			detail := "no frontmatter: the note has no name, description or type to recall it by"
			if late := strings.Index(
				n.Body,
				"\n---\n",
			); late >= 0 && late < 600 &&
				strings.Contains(n.Body[late:min(len(n.Body), late+600)], "\nname:") {
				detail = "its frontmatter does not start the file: text above the '---' block stops it parsing, so it has no description to recall it by"
			}
			c.add(n.File, "structure.no-frontmatter", "warn", detail, nil, nil)
		} else {
			if n.Description == "" {
				c.add(
					n.File,
					"structure.no-description",
					"warn",
					"no description: recall decides relevance from this line",
					nil,
					nil,
				)
			}
			if stem := strings.TrimSuffix(n.File, ".md"); n.Name != "" && n.Name != stem && !strings.ContainsAny(n.Name, " \t") {
				// Only the type prefix or the punctuation differs: the librarian still matches them, but an
				// agent that opens [[name]] as name.md does not. A different name altogether counts.
				sev := Severity("warn")
				if Slug(reTypePrefix.ReplaceAllLiteral(n.Name, "")) == Slug(reTypePrefix.ReplaceAllLiteral(stem, "")) {
					sev = "info"
				}
				c.add(
					n.File,
					"structure.name-mismatch",
					sev,
					fmt.Sprintf(`name %q is not the file name %q: a [[link]] written from one misses the other`, n.Name, stem),
					nil,
					map[string]any{"name": n.Name},
				)
			}
			if n.TypeSource == "top-level" {
				c.add(
					n.File,
					"structure.legacy-type",
					"info",
					"type is a top-level key; the current format nests it under metadata",
					nil,
					nil,
				)
			}
			if n.TypeSource == "filename" || n.TypeSource == "none" {
				c.add(n.File, "structure.no-type", "warn", "no type in frontmatter", nil, nil)
			}
		}
		if m := reTypePrefix.Find(n.File); m != nil && n.Type != "" && m[1] != n.Type {
			c.add(
				n.File,
				"structure.type-mismatch",
				"info",
				fmt.Sprintf("filename says %s, frontmatter says %s", m[1], n.Type),
				nil,
				nil,
			)
		}
		if n.Bytes > int64(cfg.OversizedBytes) {
			c.add(
				n.File,
				"structure.oversized",
				"info",
				fmt.Sprintf("%d bytes: one note should hold one fact; split it or distill the durable part", n.Bytes),
				nil,
				nil,
			)
		}
		if _, ok := depth[n.File]; root != nil && !ok {
			c.add(
				n.File,
				"structure.orphan",
				"warn",
				"not reachable from MEMORY.md through any index or link: only a search will find it",
				nil,
				nil,
			)
		}
	}
	for _, name := range nameOrder {
		group := names[name]
		if len(group) < 2 {
			continue
		}
		for _, n := range group {
			var related []string
			for _, g := range group {
				if g != n {
					related = append(related, g.File)
				}
			}
			c.add(
				n.File,
				"structure.name-collision",
				"warn",
				fmt.Sprintf(`name %q is shared by %d notes`, name, len(group)),
				related,
				nil,
			)
		}
	}
	return depth
}

var reSaysOpen = mustRei(
	`\b(?:(?:PR|pull request|#\d+|stack|branch)\b[^.\n]{0,40}\b(?:is|are|still|remains?|left)\s+(?:open|in draft|a draft|in review|unmerged)|(?:open|draft) PRs?\b|awaiting review|in review|needs review|not (?:yet )?merged|unmerged)\b`,
)

func firstN(xs []string, n int) []string {
	if len(xs) > n {
		return xs[:n]
	}
	return xs
}

func (c *checker) checkStaleness(real []*Note) {
	in := c.in
	for _, n := range real {
		touched := LastTouched(*n)
		age := daysBetweenStr(touched, in.Now)
		limit := in.Cfg.staleLimit(n.Type)
		today := IsoDay(in.Now)
		switch {
		case n.ReviewAfter != "" && cut(n.ReviewAfter, 10) < today:
			c.add(
				n.File,
				"stale.review-after",
				"warn",
				fmt.Sprintf("review_after %s has passed: check whether that work is done", cut(n.ReviewAfter, 10)),
				nil,
				map[string]any{"reviewAfter": n.ReviewAfter},
			)
		case n.ReviewAfter != "":
			// A date still ahead says the work is in flight: its age is not held against it.
		case age > limit:
			c.add(
				n.File,
				"stale.age",
				"warn",
				fmt.Sprintf("%s note untouched for %d days (review after %d)", orDefault(n.Type, "untyped"), age, limit),
				nil,
				map[string]any{"age": age, "limit": limit},
			)
		}

		paths := ClassifyPaths(n.Refs.Paths, in.Repo, n.Body)
		if m := paths.MissingCode; len(m) > 0 {
			// A path with a known new place is a line to correct, not a sign that the note's subject is gone.
			lost := 0
			for _, p := range m {
				if paths.MovedTo[p] == "" {
					lost++
				}
			}
			var named []string
			for _, p := range firstN(m, 4) {
				if to := paths.MovedTo[p]; to != "" {
					named = append(named, fmt.Sprintf("%s (a file of that name is at %s)", p, to))
				} else {
					named = append(named, p)
				}
			}
			sev := "warn"
			if lost >= 2 || (lost > 0 && len(m) == paths.Checked) {
				sev = "high"
			}
			c.add(
				n.File,
				"stale.missing-path",
				sev,
				fmt.Sprintf(
					"%d of %d referenced path(s) were in the repo once and are gone now: %s",
					len(m),
					paths.Checked,
					strings.Join(named, ", "),
				),
				nil,
				map[string]any{"missing": m, "checked": paths.Checked, "movedTo": paths.MovedTo},
			)
		}
		if g := paths.GoneWorktrees; len(g) > 0 {
			c.add(
				n.File,
				"stale.worktree-gone",
				"warn",
				fmt.Sprintf(
					"%d worktree(s) it points at have been removed, so that work is over: %s",
					len(g),
					strings.Join(firstN(g, 3), ", "),
				),
				nil,
				map[string]any{"gone": g},
			)
		}
		if l := paths.MissingLocal; len(l) > 0 {
			c.add(
				n.File,
				"stale.missing-evidence",
				"info",
				fmt.Sprintf("%d local file(s) cited as evidence are gone: %s", len(l), strings.Join(firstN(l, 3), ", ")),
				nil,
				map[string]any{"missing": l},
			)
		}

		if v := reVolatile.FindString(n.Body); v != "" && age > 30 {
			c.add(
				n.File,
				"stale.volatile-language",
				"warn",
				fmt.Sprintf(`says %q and has not been touched for %d days`, v, age),
				nil,
				map[string]any{"phrase": v, "age": age},
			)
		}

		c.checkPRs(n)
		c.checkCode(n)

		if len(in.TicketStates) > 0 && len(n.Refs.Tickets) > 0 {
			if claims := ClosedTicketClaims(n.Body, in.TicketStates); len(claims) > 0 {
				var parts []string
				for i, cl := range claims {
					if i >= 3 {
						break
					}
					parts = append(
						parts,
						fmt.Sprintf(`says %q of %s, which the tracker reports as %q`, cl.Phrase, cl.Ticket, cl.State),
					)
				}
				c.add(n.File, "stale.ticket-state", "warn", strings.Join(parts, "; "), nil, map[string]any{"claims": claims})
			}
		}

		if len(in.ToolOptions) > 0 {
			var unlisted []QuotedOption
			for _, q := range QuotedOptions(n.Body, sortedKeys(in.ToolOptions)) {
				listed := in.ToolOptions[q.Tool]
				// `--no-x` is the usual negation of a listed `--x`; `--help` and `--version` are everywhere.
				if !listed[q.Option] && !listed["--"+strings.TrimPrefix(q.Option, "--no-")] && q.Option != "--help" &&
					q.Option != "--version" {
					unlisted = append(unlisted, q)
				}
			}
			if len(unlisted) > 0 {
				var parts []string
				for i, u := range unlisted {
					if i >= 4 {
						break
					}
					parts = append(parts, fmt.Sprintf("%#q for %s", u.Option, u.Tool))
				}
				c.add(
					n.File,
					"stale.tool-option",
					"warn",
					fmt.Sprintf("quotes %s, which the tool's help does not list", strings.Join(parts, ", ")),
					nil,
					map[string]any{"unlisted": unlisted},
				)
			}
		}

		if m := reChangedBelief.FindString(n.Body); m != "" {
			c.add(
				n.File,
				"contradiction.self-correction",
				"info",
				fmt.Sprintf(`records a changed belief (%q): check that no other note still holds the old one`, m),
				nil,
				nil,
			)
		}
	}
}

func (c *checker) checkPRs(n *Note) {
	if c.in.PrStates == nil || len(n.Refs.PRs) == 0 {
		return
	}
	var known []string
	open := 0
	for _, p := range n.Refs.PRs {
		s, ok := c.in.PrStates[p]
		if !ok {
			continue
		}
		known = append(known, fmt.Sprintf("%d:%s", p, s.State))
		if s.State == "OPEN" || s.State == "UNKNOWN" {
			open++
		}
	}
	if len(known) > 0 && open == 0 && n.Type == TypeProject {
		c.add(
			n.File,
			"stale.work-landed",
			"warn",
			fmt.Sprintf(
				"all %d referenced PR(s) are merged or closed: what is left to remember from this project note?",
				len(known),
			),
			nil,
			map[string]any{"prs": known},
		)
	}
	if reSaysOpen.Test(n.Body) && len(known) > 0 && open == 0 {
		c.add(
			n.File,
			"stale.pr-state",
			"warn",
			"text speaks of open or in-review work, but every referenced PR is merged or closed",
			nil,
			nil,
		)
	}
}

func (c *checker) checkCode(n *Note) {
	code := CheckCodeRefs(ExtractCodeRefs(n.Body), c.in.Repo)
	if len(code.Moved) > 0 {
		var list []string
		for i, m := range code.Moved {
			if i >= 3 {
				break
			}
			more := ""
			if len(m.Now) > 3 {
				more = fmt.Sprintf(" and %d more", len(m.Now)-3)
			}
			list = append(
				list,
				fmt.Sprintf(
					"%#q is no longer in %s and now occurs in %s%s",
					m.Symbol,
					m.Path,
					strings.Join(firstN(m.Now, 3), ", "),
					more,
				),
			)
		}
		tail := ""
		if len(code.Moved) > 3 {
			tail = fmt.Sprintf("; and %d more", len(code.Moved)-3)
		}
		moved := make([]MovedSymbol, len(code.Moved))
		for i, m := range code.Moved {
			moved[i] = MovedSymbol{m.Symbol, m.Path, firstN(m.Now, 10)}
		}
		c.add(n.File, "stale.symbol-moved", "warn", strings.Join(list, "; ")+tail, nil, map[string]any{"moved": moved})
	}
	if len(code.Gone) > 0 || len(code.PastEnd) > 0 {
		var list []string
		for _, g := range code.Gone {
			list = append(list, fmt.Sprintf("%#q is no longer in %s, nor anywhere else in the code", g.Symbol, g.Path))
		}
		for _, p := range code.PastEnd {
			list = append(list, fmt.Sprintf("cites line %d of %s, which now has %d lines", p.Line, p.Path, p.Lines))
		}
		tail := ""
		if len(list) > 3 {
			tail = fmt.Sprintf("; and %d more", len(list)-3)
		}
		c.add(
			n.File,
			"stale.symbol-gone",
			"warn",
			strings.Join(firstN(list, 3), "; ")+tail,
			nil,
			map[string]any{"gone": code.Gone, "pastEnd": code.PastEnd},
		)
	}
}

type pairCandidate struct {
	a, b                  *Note
	common                []string
	jaccard, cos, rank    float64
	gap                   int
	corrects, sameSubject bool
}

func (c *checker) checkSimilarity(resolve Resolver, real []*Note) {
	cfg := c.in.Cfg
	texts := make([]string, len(real))
	for i, n := range real {
		texts[i] = n.Name + " " + n.Description + " " + n.Body
	}
	type pk struct{ a, b int }
	key := func(a, b int) pk {
		if a < b {
			return pk{a, b}
		}
		return pk{b, a}
	}
	cosine := map[pk]float64{}
	var pairOrder []pk
	for _, p := range SimilarPairs(texts, math.Min(0.3, cfg.NearDuplicate)) {
		k := key(p.A, p.B)
		cosine[k] = p.Score
		pairOrder = append(pairOrder, k)
	}

	duplicates := map[pk]bool{}
	for _, k := range pairOrder {
		score := cosine[k]
		if score < cfg.NearDuplicate {
			continue
		}
		duplicates[k] = true
		x, y := real[k.a], real[k.b]
		detail := func(other *Note) string {
			return fmt.Sprintf("%d%% similar to %s: merge, or state how they differ", int(jsRound(score*100)), other.File)
		}
		c.add(x.File, "duplicate.near", "warn", detail(y), []string{y.File}, map[string]any{detailScore: score})
		c.add(y.File, "duplicate.near", "warn", detail(x), []string{x.File}, map[string]any{detailScore: score})
	}

	// Two notes are about the same subject when they name the same rare things (a pull request, a
	// ticket, a commit, a file) or read alike. If neither cites the other, nothing guarantees they agree:
	// that pair is where a contradiction would hide. Deciding whether they do disagree takes reading, so
	// this check only nominates pairs.
	entities := make([][]string, len(real))
	entitySets := make([]map[string]bool, len(real))
	for i, n := range real {
		var es []string
		for _, p := range n.Refs.PRs {
			es = append(es, fmt.Sprintf("#%d", p))
		}
		es = append(es, n.Refs.Tickets...)
		es = append(es, n.Refs.SHAs...)
		for _, p := range n.Refs.Paths {
			if strings.Contains(p, "/") && len(p) > 12 {
				es = append(es, p)
			}
		}
		entities[i] = uniqStrings(es)
		entitySets[i] = map[string]bool{}
		for _, e := range entities[i] {
			entitySets[i][e] = true
		}
	}
	owners := map[string][]int{}
	var entityOrder []string
	for i, set := range entities {
		for _, e := range set {
			if _, ok := owners[e]; !ok {
				entityOrder = append(entityOrder, e)
			}
			owners[e] = append(owners[e], i)
		}
	}
	shared := map[pk][]string{}
	var sharedOrder []pk
	for _, e := range entityOrder {
		list := owners[e]
		// An entity named by many notes says little about any two of them.
		if len(list) < 2 || len(list) > 8 {
			continue
		}
		for a := range list {
			for b := a + 1; b < len(list); b++ {
				k := key(list[a], list[b])
				if _, ok := shared[k]; !ok {
					sharedOrder = append(sharedOrder, k)
				}
				shared[k] = append(shared[k], e)
			}
		}
	}
	linksTo := func(a, b *Note) bool {
		for _, l := range append(append([]string{}, a.MdLinks...), a.WikiLinks...) {
			if resolve(l) != nil && resolve(l).File == b.File {
				return true
			}
		}
		return false
	}
	var candidates []pairCandidate
	for _, k := range sharedOrder {
		if duplicates[k] {
			continue
		}
		common := shared[k]
		a, b := real[k.a], real[k.b]
		union := map[string]bool{}
		for e := range entitySets[k.a] {
			union[e] = true
		}
		for e := range entitySets[k.b] {
			union[e] = true
		}
		jaccard := float64(len(common)) / math.Max(1, float64(len(union)))
		cos := cosine[k]
		gap := DaysBetween(MustTime(LastTouched(*a)), MustTime(LastTouched(*b)))
		if gap < 0 {
			gap = -gap
		}
		corrects := reChangedBelief.Test(a.Body) || reChangedBelief.Test(b.Body)
		same := (cos >= 0.4 && len(common) >= 1) || (len(common) >= 2 && jaccard >= 0.25) || len(common) >= 4
		rank := cos*2 + jaccard*2 + float64(min(len(common), 5))*0.2
		if gap >= 14 {
			rank += 0.5
		}
		if corrects {
			rank += 0.5
		}
		if same && !linksTo(a, b) && !linksTo(b, a) {
			candidates = append(candidates, pairCandidate{a, b, common, jaccard, cos, rank, gap, corrects, same})
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].rank > candidates[j].rank })
	partners := map[string]int{}
	for _, cand := range candidates {
		// Cap partners per note so one hub note does not flood the queue.
		if partners[cand.a.File] >= 2 || partners[cand.b.File] >= 2 {
			continue
		}
		partners[cand.a.File]++
		partners[cand.b.File]++
		older, newer := cand.a, cand.b
		if LastTouched(*cand.a) > LastTouched(*cand.b) {
			older, newer = cand.b, cand.a
		}
		// Written far apart, or one of them records a changed belief: the likelier place for old and new to disagree.
		sev := "info"
		if cand.gap >= 14 || cand.corrects {
			sev = "warn"
		}
		wording := ""
		if cand.cos >= 0.3 {
			wording = fmt.Sprintf("; %d%% similar wording", int(jsRound(cand.cos*100)))
		}
		what := func(other string) string {
			return fmt.Sprintf(
				"same subject as %s (%s%s), %d days apart, neither cites the other",
				other,
				strings.Join(firstN(cand.common, 4), ", "),
				wording,
				cand.gap,
			)
		}
		data := map[string]any{"shared": cand.common, "rank": roundTo(cand.rank, 2), "cosine": roundTo(cand.cos, 2)}
		c.add(
			newer.File,
			"contradiction.candidate",
			sev,
			what(older.File)+": read both; if they disagree, fix the older or flag both",
			[]string{older.File},
			data,
		)
		c.add(
			older.File,
			"contradiction.candidate",
			sev,
			what(newer.File)+": the newer note may supersede this one",
			[]string{newer.File},
			data,
		)
	}
}

// NoteAge is the days from a note's last touch to now.
func NoteAge(n Note, now time.Time) int { return daysBetweenStr(LastTouched(n), now) }

// checkWikiLinks: a [[link]] that names no note. Often it marks a note not written yet, which is fine;
// when a note with a close name exists, it is more likely a rename the link did not follow.
func (c *checker) checkWikiLinks(resolve Resolver) {
	for i := range c.in.Notes {
		n := &c.in.Notes[i]
		var missing, near []string
		for _, l := range n.WikiLinks {
			if resolve(l) != nil {
				continue
			}
			missing = append(missing, l)
			if m := nearestNote(c.in.Notes, l); m != "" {
				near = append(near, fmt.Sprintf("[[%s]] → %s?", l, m))
			}
		}
		if len(missing) == 0 {
			continue
		}
		sev, detail := "info", fmt.Sprintf(
			"%d [[link(s)]] to notes that do not exist: %s",
			len(missing),
			strings.Join(firstN(missing, 5), ", "),
		)
		if len(near) > 0 {
			sev = "warn"
			detail += "; likely renamed: " + strings.Join(firstN(near, 3), ", ")
		}
		c.add(n.File, "structure.dangling-wikilink", Severity(sev), detail, nil, map[string]any{"dangling": missing})
	}
}

// nearestNote finds the note a dangling link most likely meant: one whose name or file name contains
// the link's slug, or the other way round. Short slugs match too much to say.
func nearestNote(notes []Note, link string) string {
	want := Slug(reTypePrefix.ReplaceAllLiteral(link, ""))
	if len(want) < 6 {
		return ""
	}
	for _, n := range notes {
		if n.Kind == "index-root" {
			continue
		}
		for _, key := range []string{strings.TrimSuffix(n.File, ".md"), n.Name} {
			s := Slug(reTypePrefix.ReplaceAllLiteral(key, ""))
			if len(s) >= 6 && (strings.Contains(s, want) || strings.Contains(want, s)) {
				return n.File
			}
		}
	}
	return ""
}

// reStateWord is GitHub or tracker status cached in an index line. It rots in days and is one lookup
// away; the line should carry what lasts (the hazard, the decision) and keep the number as a key.
var reStateWord = mustRe(`\b(?:OPEN|MERGED|CLOSED|APPROVED|UNFILED|DEFERRED|BLOCKED|UNFIXED)\b|⏳`)

// checkIndexLines: an index line that caches a status. The finding goes on the note the line points
// at, since rewording that line (a relabel) is what settles it.
func (c *checker) checkIndexLines(resolve Resolver) {
	for i := range c.in.Notes {
		idx := &c.in.Notes[i]
		if idx.Kind != "index-root" && idx.Kind != "index" && !reIndexName.Test(idx.File) {
			continue
		}
		for _, line := range strings.Split(withoutCode(idx.Body), "\n") {
			word := reStateWord.FindString(line)
			if word == "" {
				continue
			}
			md, wiki := ExtractLinks(line)
			for _, l := range append(md, wiki...) {
				t := resolve(l)
				if t == nil || t.File == idx.File {
					continue
				}
				c.add(
					t.File,
					"structure.index-state-claim",
					"warn",
					fmt.Sprintf(
						`its line in %s says %q: a status that rots; reword the line to what lasts and keep the number as a lookup key`,
						idx.File,
						word,
					),
					[]string{idx.File},
					map[string]any{"index": idx.File, "line": strings.TrimSpace(line)},
				)
			}
		}
	}
}
