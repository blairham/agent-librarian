// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Refs are the things a note names that other sources can confirm or contradict.
type Refs struct {
	PRs     []int    `json:"prs"`
	Tickets []string `json:"tickets"`
	SHAs    []string `json:"shas"`
	// Paths are backticked path-like tokens, classified against a repo later, in the checks.
	Paths []string `json:"paths"`
	URLs  []string `json:"urls"`
	// Dates are absolute dates written in the body, ISO form.
	Dates []string `json:"dates"`
}

// Note is one memory file as read from disk.
type Note struct {
	Project string `json:"project"`
	File    string `json:"file"`
	Path    string `json:"path"`
	// Kind is "index-root" (MEMORY.md), "index" or "note".
	Kind           string   `json:"kind"`
	HasFrontmatter bool     `json:"hasFrontmatter"`
	Name           string   `json:"name,omitempty"`
	Description    string   `json:"description,omitempty"`
	Type           NoteType `json:"type,omitempty"`
	// TypeSource says where the type came from: "metadata" (current format), "top-level" (legacy),
	// "filename" or "none".
	TypeSource      string `json:"typeSource"`
	OriginSessionID string `json:"originSessionId,omitempty"`
	// Modified is `modified` from frontmatter when present.
	Modified string `json:"modified,omitempty"`
	// ReviewAfter is the frontmatter's review_after date: until then the note is work in flight and its
	// age is not held against it; after it, the note is due for a read.
	ReviewAfter string   `json:"reviewAfter,omitempty"`
	Bytes       int64    `json:"bytes"`
	Mtime       string   `json:"mtime"`
	Birthtime   string   `json:"birthtime"`
	Hash        string   `json:"hash"`
	Body        string   `json:"body"`
	BodyOffset  int      `json:"bodyOffset"`
	MdLinks     []string `json:"mdLinks"`
	WikiLinks   []string `json:"wikiLinks"`
	Refs        Refs     `json:"refs"`
}

func isNoteType(s string) bool { return containsStr(NoteTypes, s) }

// Prefixes that look like ticket keys but are standards, encodings or hashes.
var notTicket = map[string]bool{
	"UTF": true, "SHA": true, "ISO": true, "RFC": true, "HTTP": true, "TLS": true, "AES": true, "ES": true, "MD": true,
	"CVE": true, "GPT": true, "V": true, "P": true, "H": true, "X": true, "IPV": true, "OAUTH": true, "ECMA": true,
	"COVID": true, "UTC": true,
}

var (
	rePRHash     = mustRe(`(?<![\w/&])#(\d{3,6})\b`)
	rePRURL      = mustRe(`/pull/(\d{1,6})\b`)
	reTicket     = mustRe(`\b([A-Z][A-Z0-9]{1,7})-(\d{1,6})\b`)
	reTick       = mustRe("`([^`\\n]{2,200})`")
	reSHA        = mustRe(`^[0-9a-f]{7,40}$`)
	reDigit      = mustRe(`\d`)
	reHexLetter  = mustRe(`[a-f]`)
	reLineSuffix = mustRe(`:\d+(?:[-:]\d+)?$`)
	reTrailPunct = mustRe(`[.,;]+$`)
	rePathLike   = mustRe(`^(?:~/|\.{0,2}/)?[\w.@+-]+(?:/[\w.@+\[\]()-]+)+/?$`)
	reFraction   = mustRe(`^\d+/\d+`)
	reURL        = mustRe("https?://[^\\s)>\\]`\"']+")
	reDate       = mustRe(`\b(20\d{2})-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])\b`)
	reMdLink     = mustRe(`\]\(([^)\s]+?\.md)(?:#[^)]*)?\)`)
	reHTTP       = mustRe(`^https?:`)
	reWikiLink   = mustRe(`\[\[([^\]|\n]+)(?:\|[^\]]*)?\]\]`)
	// A sub-index: index-*.md, or *_index.md and *_archive.md (an index of what was retired).
	reIndexName  = mustRei(`^index[_-]|[_-](?:index|archive)\.md$`)
	reLinkLine   = mustRe(`\]\([^)]+\.md\)`)
	reTypePrefix = mustRe(`^(user|feedback|project|reference)[_-]`)
)

// ExtractRefs finds the pull requests, tickets, commits, paths, URLs and dates a body names.
func ExtractRefs(body string) Refs {
	var prs []int
	seenPR := map[int]bool{}
	addPR := func(s string) {
		n, err := strconv.Atoi(s)
		if err == nil && !seenPR[n] {
			seenPR[n] = true
			prs = append(prs, n)
		}
	}
	for _, m := range rePRHash.FindAll(body) {
		addPR(m[1])
	}
	for _, m := range rePRURL.FindAll(body) {
		addPR(m[1])
	}
	var tickets []string
	for _, m := range reTicket.FindAll(body) {
		if !notTicket[m[1]] {
			tickets = append(tickets, m[0])
		}
	}
	var ticks []string
	for _, m := range reTick.FindAll(body) {
		ticks = append(ticks, strings.TrimSpace(m[1]))
	}
	var shas, paths []string
	for _, t := range ticks {
		if reSHA.Test(t) && reDigit.Test(t) && reHexLetter.Test(t) {
			shas = append(shas, t)
		}
		p := reTrailPunct.ReplaceAllLiteral(reLineSuffix.ReplaceAllLiteral(t, ""), "")
		if rePathLike.Test(p) && !reFraction.Test(p) {
			paths = append(paths, p)
		}
	}
	var urls []string
	for _, u := range reURL.FindAllString(body) {
		urls = append(urls, reTrailPunct.ReplaceAllLiteral(u, ""))
	}
	dates := uniqStrings(reDate.FindAllString(body))
	sort.Strings(dates)
	if prs == nil {
		prs = []int{}
	}
	return Refs{
		PRs:     prs,
		Tickets: uniqStrings(tickets),
		SHAs:    uniqStrings(shas),
		Paths:   uniqStrings(paths),
		URLs:    uniqStrings(urls),
		Dates:   dates,
	}
}

// ExtractLinks finds a body's markdown links to .md files and its [[wiki links]].
func ExtractLinks(body string) (mdLinks, wikiLinks []string) {
	body = withoutCode(body)
	var md []string
	for _, m := range reMdLink.FindAll(body) {
		if !reHTTP.Test(m[1]) {
			md = append(md, m[1])
		}
	}
	var wiki []string
	for _, m := range reWikiLink.FindAll(body) {
		wiki = append(wiki, strings.TrimSpace(m[1]))
	}
	return uniqStrings(md), uniqStrings(wiki)
}

var reInlineCode = mustRe("`[^`\n]*`")

// withoutCode drops fenced blocks and inline code spans. Notes quote regexes and shell, and a bracket
// pair there (`[[:space:]]`) is prose, not a link.
func withoutCode(body string) string {
	var out []string
	fence := false
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
			continue
		}
		if !fence {
			out = append(out, reInlineCode.ReplaceAllLiteral(l, ""))
		}
	}
	return strings.Join(out, "\n")
}

// StrayFiles lists the files in a memory folder that are not notes: a backup copy of MEMORY.md, an
// export, a script. The harness may still load them, and nothing indexes them. Dotfiles and the
// librarian's own in-flight writes are left out.
func StrayFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		n := e.Name()
		if !e.Type().IsRegular() || strings.HasSuffix(n, ".md") || strings.HasPrefix(n, ".") ||
			strings.Contains(n, ".librarian-") {
			continue
		}
		out = append(out, n)
	}
	return out
}

// looksLikeIndex: body text that is mostly a list of links is an index, whatever its filename says.
func looksLikeIndex(file, body string, hasFrontmatter bool) bool {
	if reIndexName.Test(file) {
		return true
	}
	if hasFrontmatter {
		return false
	}
	var lines []string
	for _, l := range strings.Split(body, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) < 3 {
		return false
	}
	links := 0
	for _, l := range lines {
		if reLinkLine.Test(l) {
			links++
		}
	}
	return float64(links)/float64(len(lines)) > 0.6
}

// LoadNote reads one note.
func LoadNote(project, dir, file string) (Note, error) {
	path := filepath.Join(dir, file)
	text, err := readText(path)
	if err != nil {
		return Note{}, err
	}
	st, err := os.Stat(path)
	if err != nil {
		return Note{}, err
	}
	fm := ParseFrontmatter(text)
	meta := fm.Map("metadata")

	typ, typeSource := "", "none"
	prefix := ""
	if m := reTypePrefix.Find(file); m != nil {
		prefix = m[1]
	}
	switch {
	case isNoteType(meta["type"]):
		typ, typeSource = meta["type"], "metadata"
	case isNoteType(fm.Str("type")):
		typ, typeSource = fm.Str("type"), "top-level"
	case prefix != "":
		typ, typeSource = prefix, "filename"
	}

	kind := KindNote
	if file == IndexFile {
		kind = "index-root"
	} else if looksLikeIndex(file, fm.Body, fm.Has) {
		kind = "index"
	}
	origin := meta["originSessionId"]
	if origin == "" {
		origin = fm.Str("originSessionId")
	}
	modified := meta["modified"]
	if modified == "" {
		modified = fm.Str("modified")
	}
	reviewAfter := meta["review_after"]
	if reviewAfter == "" {
		reviewAfter = fm.Str("review_after")
	}
	md, wiki := ExtractLinks(fm.Body)
	return Note{
		Project:         project,
		File:            file,
		Path:            path,
		Kind:            kind,
		HasFrontmatter:  fm.Has,
		Name:            fm.Str("name"),
		Description:     fm.Str("description"),
		Type:            typ,
		TypeSource:      typeSource,
		OriginSessionID: origin,
		Modified:        modified,
		ReviewAfter:     strings.TrimSpace(reviewAfter),
		Bytes:           st.Size(),
		Mtime:           ISO(st.ModTime()),
		Birthtime:       ISO(birthTime(st)),
		Hash:            Sha(text),
		Body:            fm.Body,
		BodyOffset:      fm.BodyOffset,
		MdLinks:         md,
		WikiLinks:       wiki,
		Refs:            ExtractRefs(fm.Body),
	}, nil
}

// LoadNotes reads every .md file of a memory folder, in name order.
func LoadNotes(project, dir string) []Note {
	names := listDir(dir)
	sort.Strings(names)
	var out []Note
	for _, f := range names {
		if !strings.HasSuffix(f, ".md") {
			continue
		}
		if n, err := LoadNote(project, dir, f); err == nil {
			out = append(out, n)
		}
	}
	return out
}

var (
	reNonSlug  = mustRe(`[^a-z0-9]+`)
	reSlugTrim = mustRe(`^-+|-+$`)
	reMdSuffix = mustRe(`\.md$`)
)

// Slug is the normal form used to match a [[wiki link]] to a note by its name or its filename.
func Slug(s string) string {
	s = strings.ToLower(s)
	s = reMdSuffix.ReplaceAllLiteral(s, "")
	s = reNonSlug.ReplaceAllLiteral(s, "-")
	return reSlugTrim.ReplaceAllLiteral(s, "")
}

// Resolver finds the note a link points at, or nil.
type Resolver func(link string) *Note

func lastSegment(link string) string {
	parts := strings.Split(link, "/")
	base := parts[len(parts)-1]
	if d, err := url.PathUnescape(base); err == nil {
		return d
	}
	return base
}

// BuildResolver indexes notes by file name and by slug of stem, unprefixed stem and name.
func BuildResolver(notes []Note) Resolver {
	byFile := map[string]*Note{}
	bySlug := map[string]*Note{}
	for i := range notes {
		n := &notes[i]
		byFile[n.File] = n
		stem := strings.TrimSuffix(n.File, ".md")
		for _, key := range []string{stem, reTypePrefix.ReplaceAllLiteral(stem, ""), n.Name} {
			s := Slug(key)
			if _, ok := bySlug[s]; s != "" && !ok {
				bySlug[s] = n
			}
		}
	}
	return func(link string) *Note {
		base := lastSegment(link)
		if n := byFile[base]; n != nil {
			return n
		}
		if n := byFile[base+".md"]; n != nil {
			return n
		}
		return bySlug[Slug(base)]
	}
}

// LastTouched is the moment a note was last known to be touched: frontmatter `modified` when it is
// later than the file's mtime, else the mtime.
func LastTouched(n Note) string {
	if t, ok := ParseTime(n.Modified); ok && n.Modified != "" {
		if m := ISO(t); m > n.Mtime {
			return m
		}
	}
	return n.Mtime
}
