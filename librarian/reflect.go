// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

// The reflection pass: the half of memory upkeep that adds. Code gathers what sessions left unsaved and
// stages what a reader proposes; a note reaches memory only when a proposal is accepted.
//
//	candidates (reflect)  ->  proposals in the data folder (propose)  ->  memory (accept)  |  dropped (reject)

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ContextPrompt is a prompt of the same session around a candidate. Here marks the candidate's own.
type ContextPrompt struct {
	TS   string `json:"ts"`
	Text string `json:"text"`
	Here bool   `json:"here,omitempty"`
}

// Calls counts how much an investigation read and how little it changed.
type Calls struct {
	Looked  int `json:"looked"`
	Changed int `json:"changed"`
}

// Candidate is something a session left unsaved.
type Candidate struct {
	ID string `json:"id"`
	// Kind is "durable" (a standing rule), "correction", or "investigation" (a session of much reading
	// that wrote no note).
	Kind    string `json:"kind"`
	Session string `json:"session"`
	// Project is the project whose memory folder a note from this session would go to.
	Project string `json:"project"`
	// Cwd is where the session ran.
	Cwd string `json:"cwd"`
	TS  string `json:"ts"`
	// Text is the prompt that makes this a candidate; for an investigation, the last thing asked.
	Text    string          `json:"text"`
	Title   string          `json:"title,omitempty"`
	Context []ContextPrompt `json:"context"`
	// Transcript is set while the harness has not deleted it yet: the reader should open it.
	Transcript string `json:"transcript,omitempty"`
	Calls      *Calls `json:"calls,omitempty"`
	// Also: for an investigation whose last prompt was also nominated as a rule or a correction. This one
	// candidate stands for both.
	Also []string `json:"also,omitempty"`
}

// InvestigationMinCalls is how many reading, searching and shell calls make a session an investigation.
const InvestigationMinCalls = 40

var (
	lookKeys = []string{
		"tool:Read",
		"tool:Grep",
		"tool:Glob",
		"tool:Bash",
		"tool:LSP",
		"tool:WebFetch",
		"tool:WebSearch",
		"tool:Agent",
		"tool:Task",
	}
	changeKeys = []string{"tool:Edit", "tool:Write", "tool:MultiEdit", "tool:NotebookEdit"}
)

func candidateID(session, ts, kind string) string {
	k := "prompt"
	if kind == "investigation" {
		k = kind
	}
	return Sha(session + "|" + ts + "|" + k)
}

func proposalsDir(cfg Config) string { return filepath.Join(cfg.DataDir, "proposals") }

// handled are candidates a reader has dealt with: accepted, rejected, or waiting as a proposal.
func handled(cfg Config) map[string]bool {
	out := map[string]bool{}
	for _, e := range readLedgerQuiet(cfg) {
		if e.Event == "accept" || e.Event == "reject" {
			if c, ok := e.Detail["candidate"].(string); ok {
				out[c] = true
			}
		}
	}
	for _, p := range ListProposals(cfg) {
		out[p.Candidate] = true
	}
	return out
}

// ReflectOptions scopes the reflection pass.
type ReflectOptions struct {
	SinceDays int
	Project   string
	K         int
	Now       time.Time
	// All includes candidates a reader has already dealt with.
	All bool
}

type sessionInfo struct {
	project, path string
	present       bool
	digest        Digest
}

// ReflectCandidates lists what recent sessions left unsaved, each with enough of its session to judge
// it: standing rules and corrections with no memory write after them, and sessions that read a lot and
// wrote no note at all. It reads the index only.
func ReflectCandidates(cfg Config, opts ReflectOptions) ([]Candidate, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	sinceDays := opts.SinceDays
	if sinceDays == 0 {
		sinceDays = 30
	}
	lessons, err := UnsavedLessons(cfg, UnsavedOptions{SinceDays: sinceDays, K: 100_000, Now: now})
	if err != nil {
		return nil, err
	}
	db, err := openIndex(cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	rows, err := db.AllDigests()
	if err != nil {
		return nil, err
	}
	main := map[string]sessionInfo{}
	var mainOrder []string
	wrote := map[string]bool{}
	for _, r := range rows {
		if len(r.Digest.MemoryWrites) > 0 {
			wrote[r.Session] = true
		}
		if r.Agent == "" {
			if _, ok := main[r.Session]; !ok {
				mainOrder = append(mainOrder, r.Session)
			}
			main[r.Session] = sessionInfo{r.Project, r.Path, r.Present, r.Digest}
		}
	}
	around := func(session, ts string, before, after int) []ContextPrompt {
		// The prompt history is the longer record; a session it does not hold still has the prompts of its digest.
		recs, _ := db.queryMaps("SELECT ts, text FROM prompts WHERE session = ? ORDER BY ts", session)
		var all []ContextPrompt
		for _, r := range recs {
			all = append(all, ContextPrompt{TS: str(r["ts"]), Text: str(r["text"])})
		}
		if len(all) == 0 {
			for _, p := range main[session].digest.Prompts {
				all = append(all, ContextPrompt{TS: p.TS, Text: p.Text})
			}
		}
		var filtered []ContextPrompt
		for _, p := range all {
			if !strings.HasPrefix(p.Text, "/") {
				filtered = append(filtered, p)
			}
		}
		i := -1
		for j, p := range filtered {
			if p.TS == ts {
				i = j
				break
			}
		}
		if i < 0 {
			n := before + after + 1
			if len(filtered) > n {
				filtered = filtered[len(filtered)-n:]
			}
			return append([]ContextPrompt{}, filtered...)
		}
		out := []ContextPrompt{}
		for _, p := range filtered[max(0, i-before):min(len(filtered), i+after+1)] {
			p.Here = p.TS == ts
			out = append(out, p)
		}
		return out
	}

	var out []Candidate
	for _, l := range lessons {
		s, ok := main[l.Session]
		if !ok {
			continue
		}
		c := Candidate{
			ID:      candidateID(l.Session, l.TS, l.Kind),
			Kind:    l.Kind,
			Session: l.Session,
			Project: s.project,
			Cwd:     l.Project,
			TS:      l.TS,
			Text:    l.Text,
			Title:   s.digest.Title,
			Context: around(l.Session, l.TS, 2, 2),
		}
		if s.present {
			c.Transcript = s.path
		}
		out = append(out, c)
	}

	since := ISO(now.Add(-time.Duration(sinceDays) * 24 * time.Hour))
	for _, session := range mainOrder {
		s := main[session]
		if wrote[session] || s.digest.LastTS == "" || s.digest.LastTS < since {
			continue
		}
		sum := func(keys []string) int {
			n := 0
			for _, k := range keys {
				n += s.digest.Tools[k].Calls
			}
			return n
		}
		looked, changed := sum(lookKeys), sum(changeKeys)
		// Much reading and little changing: the session found something out. Whether it was worth a note is the reader's call.
		if looked < InvestigationMinCalls || changed*4 > looked {
			continue
		}
		ctx := around(session, "", 1, 3)
		text := s.digest.Title
		if len(ctx) > 0 {
			text = ctx[len(ctx)-1].Text
		}
		if text == "" {
			text = "(no prompt on record)"
		}
		c := Candidate{
			ID:      candidateID(session, s.digest.LastTS, "investigation"),
			Kind:    "investigation",
			Session: session,
			Project: s.project,
			Cwd:     s.digest.Cwd,
			TS:      s.digest.LastTS,
			Text:    text,
			Title:   s.digest.Title,
			Context: ctx,
			Calls:   &Calls{looked, changed},
		}
		if s.present {
			c.Transcript = s.path
		}
		out = append(out, c)
	}

	// A prompt is listed once. An investigation is judged from its transcript, which holds the prompt too:
	// when its last prompt was also nominated as a rule or a correction, the investigation takes that in.
	folded := map[string]bool{}
	for i := range out {
		c := &out[i]
		if c.Kind != "investigation" || len(c.Context) == 0 {
			continue
		}
		last := c.Context[len(c.Context)-1]
		for _, o := range out {
			if o.Kind == "investigation" || o.Session != c.Session || o.TS != last.TS {
				continue
			}
			if !containsStr(c.Also, o.Kind) {
				c.Also = append(c.Also, o.Kind)
			}
			folded[o.ID] = true
		}
	}

	skip := map[string]bool{}
	if !opts.All {
		skip = handled(cfg)
	}
	order := map[string]int{"durable": 0, "correction": 1, "investigation": 2}
	var kept []Candidate
	for _, c := range out {
		if folded[c.ID] || skip[c.ID] {
			continue
		}
		if opts.Project != "" && c.Project != opts.Project && !strings.Contains(c.Cwd, opts.Project) {
			continue
		}
		kept = append(kept, c)
	}
	sort.SliceStable(kept, func(i, j int) bool {
		if order[kept[i].Kind] != order[kept[j].Kind] {
			return order[kept[i].Kind] < order[kept[j].Kind]
		}
		return kept[i].TS > kept[j].TS
	})
	k := opts.K
	if k == 0 {
		k = 40
	}
	if len(kept) > k {
		kept = kept[:k]
	}
	if kept == nil {
		kept = []Candidate{}
	}
	return kept, nil
}

// ProposalInput is a note a reader proposes for one candidate.
type ProposalInput struct {
	Candidate   string   `json:"candidate"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        NoteType `json:"type"`
	Body        string   `json:"body"`
	File        string   `json:"file,omitempty"`
	By          string   `json:"by,omitempty"`
}

// Proposal is a note staged in the data folder, waiting for the owner.
type Proposal struct {
	ID        string `json:"id"`
	Candidate string `json:"candidate"`
	Project   string `json:"project"`
	// File is the file the note would be written to in the project's memory folder.
	File        string   `json:"file"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Type        NoteType `json:"type"`
	Body        string   `json:"body"`
	// Provenance: the session, the prompt it came from, when that was said, when and by whom it was proposed.
	Session      string `json:"session"`
	SourcePrompt string `json:"sourcePrompt"`
	PromptAt     string `json:"promptAt"`
	ProposedAt   string `json:"proposedAt"`
	By           string `json:"by"`
	// Verdict is what the draft check said when the proposal was staged.
	Verdict string `json:"verdict"`
	// Updates is the note on file this proposal would update, when one already covers the subject.
	Updates string   `json:"updates,omitempty"`
	Related []string `json:"related"`
	// Path is where the proposal is staged.
	Path string `json:"path"`
}

func yamlStr(s string) string { return jsonString(oneLine(s)) }

func proposalText(p Proposal) string {
	head := []string{
		"---",
		"name: " + yamlStr(p.Name),
		"description: " + yamlStr(p.Description),
		"metadata:",
		"  type: " + p.Type,
		"  originSessionId: " + yamlStr(p.Session),
		"proposal:",
		"  id: " + p.ID,
		"  candidate: " + p.Candidate,
		"  project: " + yamlStr(p.Project),
		"  file: " + yamlStr(p.File),
		"  sourcePrompt: " + yamlStr(p.SourcePrompt),
		"  promptAt: " + p.PromptAt,
		"  proposedAt: " + p.ProposedAt,
		"  by: " + yamlStr(p.By),
		"  verdict: " + p.Verdict,
	}
	if p.Updates != "" {
		head = append(head, "  updates: "+yamlStr(p.Updates))
	}
	head = append(head, "  related: "+yamlStr(strings.Join(p.Related, ", ")), "---")
	return strings.Join(head, "\n") + "\n\n" + strings.TrimSpace(p.Body) + "\n"
}

func readProposal(path string) *Proposal {
	text, err := readText(path)
	if err != nil {
		return nil
	}
	fm := ParseFrontmatter(text)
	x, ok := fm.Data["proposal"].(map[string]string)
	if !fm.Has || !ok || x["id"] == "" || x["candidate"] == "" || x["file"] == "" {
		return nil
	}
	meta := fm.Map("metadata")
	typ := meta["type"]
	if !isNoteType(typ) {
		typ = TypeReference
	}
	related := []string{}
	for _, s := range strings.Split(x["related"], ",") {
		if t := strings.TrimSpace(s); t != "" {
			related = append(related, t)
		}
	}
	return &Proposal{
		ID:           x["id"],
		Candidate:    x["candidate"],
		Project:      x["project"],
		File:         x["file"],
		Name:         fm.Str("name"),
		Description:  fm.Str("description"),
		Type:         typ,
		Body:         strings.TrimSpace(fm.Body),
		Session:      meta["originSessionId"],
		SourcePrompt: x["sourcePrompt"],
		PromptAt:     x["promptAt"],
		ProposedAt:   x["proposedAt"],
		By:           x["by"],
		Verdict:      x["verdict"],
		Updates:      x["updates"],
		Related:      related,
		Path:         path,
	}
}

// ListProposals lists the proposals waiting for the owner, oldest first.
func ListProposals(cfg Config) []Proposal {
	dir := proposalsDir(cfg)
	out := []Proposal{}
	for _, n := range listDir(dir) {
		if !strings.HasSuffix(n, ".md") {
			continue
		}
		if p := readProposal(filepath.Join(dir, n)); p != nil {
			out = append(out, *p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ProposedAt != out[j].ProposedAt {
			return out[i].ProposedAt < out[j].ProposedAt
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func findCandidate(cfg Config, id string, now time.Time) (*Candidate, error) {
	all, err := ReflectCandidates(cfg, ReflectOptions{SinceDays: 3650, K: 100_000, Now: now, All: true})
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].ID == id {
			return &all[i], nil
		}
	}
	return nil, nil //nolint:nilnil // not found is not an error here
}

var reNoteFile = mustRe(`^[\w.-]+\.md$`)

// Propose stages a note a reader proposes for one candidate. The file goes to the data folder, never to
// memory. The draft check runs on it, so a lesson already on file is staged as an update to that note.
func Propose(cfg Config, input ProposalInput, now time.Time) (Proposal, error) {
	if now.IsZero() {
		now = time.Now()
	}
	c, err := findCandidate(cfg, input.Candidate, now)
	if err != nil {
		return Proposal{}, err
	}
	if c == nil {
		return Proposal{}, fmt.Errorf("no such candidate: %s; `librarian reflect` lists them with their ids", input.Candidate)
	}
	name, description := oneLine(input.Name), oneLine(input.Description)
	if name == "" || description == "" || strings.TrimSpace(input.Body) == "" {
		return Proposal{}, errors.New("a proposal needs a name, a description and a body")
	}
	if !isNoteType(input.Type) {
		return Proposal{}, fmt.Errorf("a proposal's type is one of %s", strings.Join(NoteTypes, ", "))
	}
	file := input.File
	if file == "" {
		file = input.Type + "_" + strings.ReplaceAll(Slug(name), "-", "_") + ".md"
	}
	if !reNoteFile.Test(file) || file == IndexFile || reIndexName.Test(file) {
		return Proposal{}, fmt.Errorf("not a usable note file name: %s", file)
	}
	check, err := CheckDraft(cfg, name+" "+description+"\n"+input.Body, DraftOptions{Project: c.Project, Now: now})
	if err != nil {
		return Proposal{}, err
	}
	p := Proposal{
		ID:           Sha(c.ID + "|" + file),
		Candidate:    c.ID,
		Project:      c.Project,
		File:         file,
		Name:         name,
		Description:  description,
		Type:         input.Type,
		Body:         strings.TrimSpace(input.Body),
		Session:      c.Session,
		SourcePrompt: cut(oneLine(c.Text), 300),
		PromptAt:     c.TS,
		ProposedAt:   ISO(now),
		By:           orDefault(oneLine(input.By), "reader"),
		Verdict:      check.Verdict,
		Related:      check.Existing,
	}
	if check.Verdict == "update-existing" && len(check.Existing) > 0 {
		p.Updates = check.Existing[0]
	}
	dir := proposalsDir(cfg)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return p, err
	}
	p.Path = filepath.Join(dir, p.ID+".md")
	return p, os.WriteFile(p.Path, []byte(proposalText(p)), 0o600)
}

// errNoProposal marks a lookup that found no proposal.
var errNoProposal = errors.New("no such proposal")

func findProposal(cfg Config, ref string) (Proposal, error) {
	var hit []Proposal
	for _, p := range ListProposals(cfg) {
		if p.ID == ref || strings.HasPrefix(p.ID, ref) || p.File == ref || p.Candidate == ref {
			hit = append(hit, p)
		}
	}
	switch len(hit) {
	case 1:
		return hit[0], nil
	case 0:
		return Proposal{}, fmt.Errorf("%w: %s; `librarian proposals` lists them", errNoProposal, ref)
	default:
		return Proposal{}, fmt.Errorf(`"%s" matches %d proposals; give more of the id`, ref, len(hit))
	}
}

func settle(cfg Config, p Proposal, into string) (string, error) {
	dir := filepath.Join(proposalsDir(cfg), into)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	to := filepath.Join(dir, p.ID+".md")
	return to, os.Rename(p.Path, to)
}

// Accepted is what AcceptProposal did.
type Accepted struct {
	Proposal  Proposal `json:"proposal"`
	Wrote     string   `json:"wrote,omitempty"`
	Updated   string   `json:"updated,omitempty"`
	IndexLine string   `json:"indexLine,omitempty"`
	Backup    string   `json:"backup,omitempty"`
	KeptAt    string   `json:"keptAt"`
}

// AcceptOptions says where an accepted proposal goes.
type AcceptOptions struct {
	// Into adds the proposal to this note instead.
	Into string
	// AsNew writes a new note even when the proposal would update one.
	AsNew bool
	Now   time.Time
}

// AcceptProposal puts a proposal into memory: a new note with its index line, or an addition to the note
// that already covers the subject. The memory folder is backed up first, and the action is logged with
// the proposal's provenance. This is the only step of the reflection pass that writes to memory.
func AcceptProposal(cfg Config, ref string, opts AcceptOptions) (Accepted, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	p, err := findProposal(cfg, ref)
	if err != nil {
		return Accepted{}, err
	}
	dir := MemoryDir(cfg, p.Project)
	into := opts.Into
	if into == "" && !opts.AsNew {
		into = p.Updates
	}
	target := filepath.Join(dir, orDefault(into, p.File))
	if into != "" && !exists(target) {
		return Accepted{}, fmt.Errorf("no such note: %s in %s", into, p.Project)
	}
	if into == "" && exists(target) {
		return Accepted{}, fmt.Errorf(
			"%s exists in memory already; accept with --into %s to add to it, or reject the proposal",
			p.File,
			p.File,
		)
	}
	from := fmt.Sprintf(`From session %s, %s: %q`, p.Session, cut(p.PromptAt, 10), cut(p.SourcePrompt, 200))
	backup := ""
	if exists(dir) {
		if backup, err = BackupMemory(cfg, p.Project, now); err != nil {
			return Accepted{}, err
		}
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return Accepted{}, err
	}
	indexLine := ""
	if into != "" {
		// Read at the last moment and append only: another session may be writing the same note.
		current, err := readText(target)
		if err != nil {
			return Accepted{}, err
		}
		text := fmt.Sprintf(
			"%s\n\n## Added %s\n\n> %s\n\n%s\n",
			strings.TrimRight(current, " \t\r\n"),
			IsoDay(now),
			from,
			p.Body,
		)
		if err := os.WriteFile(target, []byte(text), 0o600); err != nil {
			return Accepted{}, err
		}
	} else {
		text := fmt.Sprintf(
			"---\nname: %s\ndescription: %s\nmetadata:\n  type: %s\n  originSessionId: %s\n---\n\n%s\n\n> %s\n",
			yamlStr(p.Name),
			yamlStr(p.Description),
			p.Type,
			yamlStr(p.Session),
			p.Body,
			from,
		)
		if err := os.WriteFile(target, []byte(text), 0o600); err != nil {
			return Accepted{}, err
		}
		indexLine = fmt.Sprintf("- [%s](%s) — %s", p.Name, p.File, p.Description)
		index := filepath.Join(dir, IndexFile)
		current, _ := readText(index)
		sep := ""
		if current != "" && !strings.HasSuffix(current, "\n") {
			sep = "\n"
		}
		if err := os.WriteFile(index, []byte(current+sep+indexLine+"\n"), 0o600); err != nil {
			return Accepted{}, err
		}
	}
	keptAt, err := settle(cfg, p, "accepted")
	if err != nil {
		return Accepted{}, err
	}
	wrote := ""
	if into == "" {
		wrote = p.File
	}
	detail := map[string]any{
		"proposal":     p.ID,
		"candidate":    p.Candidate,
		"session":      p.Session,
		"promptAt":     p.PromptAt,
		"sourcePrompt": p.SourcePrompt,
		"by":           p.By,
		"keptAt":       keptAt,
	}
	for k, v := range map[string]string{"wrote": wrote, "updated": into, "indexLine": indexLine, "backup": backup} {
		if v != "" {
			detail[k] = v
		}
	}
	err = AppendLedger(
		cfg,
		LedgerEvent{
			Event:   "accept",
			ID:      Sha(p.ID + "|" + ISO(now)),
			TS:      ISO(now),
			Project: p.Project,
			File:    orDefault(into, p.File),
			Detail:  detail,
		},
	)
	return Accepted{Proposal: p, Wrote: wrote, Updated: into, IndexLine: indexLine, Backup: backup, KeptAt: keptAt}, err
}

// Rejected is what RejectProposal did.
type Rejected struct {
	Candidate string `json:"candidate"`
	Proposal  string `json:"proposal,omitempty"`
	File      string `json:"file,omitempty"`
}

// RejectProposal drops a proposal, or a candidate nobody proposed a note for. The reason is logged, and
// the candidate is not listed again.
func RejectProposal(cfg Config, ref, reason, by string, now time.Time) (Rejected, error) {
	if now.IsZero() {
		now = time.Now()
	}
	if strings.TrimSpace(reason) == "" {
		return Rejected{}, errors.New("rejecting needs a reason: it is what keeps the candidate from coming back unexplained")
	}
	p, err := findProposal(cfg, ref)
	var prop *Proposal
	switch {
	case err == nil:
		prop = &p
	case !errors.Is(err, errNoProposal):
		return Rejected{}, err
	}
	var c *Candidate
	if prop == nil {
		if c, err = findCandidate(cfg, ref, now); err != nil {
			return Rejected{}, err
		}
		if c == nil {
			return Rejected{}, fmt.Errorf(
				`no proposal or candidate matches "%s"; `+"`librarian proposals` and `librarian reflect`"+` list them`,
				ref,
			)
		}
	}
	out := Rejected{}
	detail := map[string]any{"reason": oneLine(reason), "by": orDefault(oneLine(by), "librarian")}
	project := ""
	if prop != nil {
		keptAt, err := settle(cfg, *prop, "rejected")
		if err != nil {
			return out, err
		}
		out = Rejected{Candidate: prop.Candidate, Proposal: prop.ID, File: prop.File}
		project = prop.Project
		detail["candidate"], detail["proposal"], detail["session"], detail["sourcePrompt"], detail["keptAt"] = prop.Candidate, prop.ID, prop.Session, prop.SourcePrompt, keptAt
	} else {
		out = Rejected{Candidate: c.ID}
		project = c.Project
		detail["candidate"], detail["session"], detail["sourcePrompt"] = c.ID, c.Session, cut(oneLine(c.Text), 300)
	}
	err = AppendLedger(
		cfg,
		LedgerEvent{
			Event:   "reject",
			ID:      Sha(out.Candidate + "|" + ISO(now)),
			TS:      ISO(now),
			Project: project,
			File:    out.File,
			Detail:  detail,
		},
	)
	return out, err
}
