// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/dlclark/regexp2"
)

// jsRe wraps regexp2 in ECMAScript mode. Many of the kit's patterns need lookbehind or lookahead, which
// Go's own regexp does not have, and ECMAScript mode keeps \w, \d and \b to ASCII as JavaScript does.
type jsRe struct{ r *regexp2.Regexp }

func mustRe(pattern string) *jsRe { return &jsRe{regexp2.MustCompile(pattern, regexp2.ECMAScript)} }

func mustRei(pattern string) *jsRe {
	return &jsRe{regexp2.MustCompile(pattern, regexp2.ECMAScript|regexp2.IgnoreCase)}
}

func mustRem(pattern string) *jsRe {
	return &jsRe{regexp2.MustCompile(pattern, regexp2.ECMAScript|regexp2.Multiline)}
}

// compileRei compiles a case-insensitive pattern from configuration, where a bad one is an error, not a panic.
func compileRei(pattern string) (*jsRe, error) {
	r, err := regexp2.Compile(pattern, regexp2.ECMAScript|regexp2.IgnoreCase)
	if err != nil {
		return nil, err
	}
	return &jsRe{r}, nil
}

func (j *jsRe) Test(s string) bool {
	ok, err := j.r.MatchString(s)
	return err == nil && ok
}

func groups(m *regexp2.Match) []string {
	gs := m.Groups()
	out := make([]string, len(gs))
	for i, g := range gs {
		if len(g.Captures) > 0 {
			out[i] = g.String()
		}
	}
	return out
}

// Find returns the first match and its groups (an unmatched group is ""), or nil.
func (j *jsRe) Find(s string) []string {
	m, err := j.r.FindStringMatch(s)
	if err != nil || m == nil {
		return nil
	}
	return groups(m)
}

// FindString is the text of the first match, or "".
func (j *jsRe) FindString(s string) string {
	if m := j.Find(s); m != nil {
		return m[0]
	}
	return ""
}

// FindAll returns every match with its groups.
func (j *jsRe) FindAll(s string) [][]string {
	var out [][]string
	m, err := j.r.FindStringMatch(s)
	for err == nil && m != nil {
		out = append(out, groups(m))
		m, err = j.r.FindNextMatch(m)
	}
	return out
}

// FindAllString returns the text of every match.
func (j *jsRe) FindAllString(s string) []string {
	var out []string
	for _, m := range j.FindAll(s) {
		out = append(out, m[0])
	}
	return out
}

// Split cuts s at every match, as JavaScript's split with a pattern does (without capture groups).
func (j *jsRe) Split(s string) []string {
	runes := []rune(s)
	var out []string
	last := 0
	m, err := j.r.FindStringMatch(s)
	for err == nil && m != nil {
		if m.Length == 0 {
			m, err = j.r.FindNextMatch(m)
			continue
		}
		out = append(out, string(runes[last:m.Index]))
		last = m.Index + m.Length
		m, err = j.r.FindNextMatch(m)
	}
	return append(out, string(runes[last:]))
}

// ReplaceAll replaces every match with what fn makes of its groups.
func (j *jsRe) ReplaceAll(s string, fn func(m []string) string) string {
	out, err := j.r.ReplaceFunc(s, func(m regexp2.Match) string { return fn(groups(&m)) }, -1, -1)
	if err != nil {
		return s
	}
	return out
}

// ReplaceFirst replaces the first match only, as JavaScript's replace without the g flag.
func (j *jsRe) ReplaceFirst(s string, fn func(m []string) string) string {
	out, err := j.r.ReplaceFunc(s, func(m regexp2.Match) string { return fn(groups(&m)) }, -1, 1)
	if err != nil {
		return s
	}
	return out
}

// ReplaceAllLiteral replaces every match with fixed text.
func (j *jsRe) ReplaceAllLiteral(s, with string) string {
	return j.ReplaceAll(s, func([]string) string { return with })
}

// escapeRe makes a string match itself in a pattern.
func escapeRe(s string) string { return regexp.QuoteMeta(s) }

// jsonString encodes s as JSON.stringify does: no escaping of <, > and &.
func jsonString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimRight(b.String(), "\n")
}

// MarshalJS encodes v as JSON.stringify does: compact, no HTML escaping.
func MarshalJS(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "null"
	}
	return strings.TrimRight(b.String(), "\n")
}

// MarshalIndent encodes v with two-space indentation, as JSON.stringify(v, null, 2) does.
func MarshalIndent(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return "null"
	}
	return strings.TrimRight(b.String(), "\n")
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
