// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package librarian is the code API of agent-librarian: memory hygiene (provenance, contradiction
// checks, pruning) and an intent-grouped tool catalog for coding agents.
//
// The command line and the MCP server are thin wrappers over these functions, so a program can import
// this package and loop, filter and join in code instead of making one call per step:
//
//	cfg, _ := librarian.LoadConfig(librarian.Config{})
//	items, _ := librarian.Queue(cfg, librarian.QueueOptions{Top: 5})
//	for _, q := range items {
//		hits, _ := librarian.Recall(cfg, q.File, librarian.RecallOptions{K: 3})
//		fmt.Println(q.File, hits)
//	}
package librarian

import (
	"crypto/sha1" //nolint:gosec // a short content id, not a security boundary
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Home is the home folder everything is discovered under. AGENT_LIBRARIAN_HOME overrides it so tests
// never read the real one.
func Home() string {
	if h := os.Getenv("AGENT_LIBRARIAN_HOME"); h != "" {
		return h
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "/"
	}
	return h
}

// ExpandHome turns a leading "~" into the home folder.
func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		return Home() + p[1:]
	}
	return p
}

// Tildify writes a path under the home folder with a leading "~".
func Tildify(p string) string {
	h := Home()
	if strings.HasPrefix(p, h) {
		return "~" + p[len(h):]
	}
	return p
}

// A folder named after a version: `1.4.5`, `v22.3.0`. A version manager removes it when the runtime is upgraded.
var versionSegment = mustRe(`^v?\d+\.\d+(?:\.\d+)?(?:[-+][\w.]+)?$`)

// Runtime is the path to print for this program in an entry that outlives the process.
type Runtime struct {
	Path string `json:"path"`
	// Pinned says no path without a version leads to the same file: the entry stops working when that
	// version is removed.
	Pinned bool `json:"pinned"`
}

// StableRuntime is the path to print for this binary in an entry that outlives this process: a schedule,
// a hook. Where the running file sits in a folder named after its version (a Homebrew Cellar, a version
// manager), a link named `latest` or `current` beside that folder, or the command found on the PATH, is
// used when it leads to the same file.
func StableRuntime(execPath, onPath string) Runtime {
	if execPath == "" {
		execPath, _ = os.Executable()
	}
	if onPath == "" {
		onPath, _ = exec.LookPath("librarian")
	}
	sep := string(filepath.Separator)
	hasVersion := func(p string) bool {
		for _, s := range strings.Split(p, sep) {
			if versionSegment.Test(s) {
				return true
			}
		}
		return false
	}
	if !hasVersion(execPath) {
		return Runtime{Path: execPath}
	}
	real := func(p string) string {
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			return ""
		}
		return r
	}
	target := real(execPath)
	parts := strings.Split(execPath, sep)
	i := 0
	for i = range parts {
		if versionSegment.Test(parts[i]) {
			break
		}
	}
	var candidates []string
	for _, name := range []string{"latest", "current"} {
		c := append(append(append([]string{}, parts[:i]...), name), parts[i+1:]...)
		candidates = append(candidates, strings.Join(c, sep))
	}
	if onPath != "" {
		candidates = append(candidates, onPath)
	}
	for _, c := range candidates {
		if !hasVersion(c) && target != "" && real(c) == target {
			return Runtime{Path: c}
		}
	}
	return Runtime{Path: execPath, Pinned: true}
}

// RuntimePinned is said next to a printed entry whose binary path will not survive an upgrade.
const RuntimePinned = "The binary's path names a version, and no path without one leads to the same file. " +
	"This entry stops working when that version is removed: print it again after an upgrade."

// Sha is a short content id: the first 12 hex digits of the SHA-1.
func Sha(s string) string {
	h := sha1.Sum([]byte(s)) //nolint:gosec // a short content id, not a security boundary
	return hex.EncodeToString(h[:])[:12]
}

// ISO formats a time the way JavaScript's toISOString does: UTC, milliseconds, a trailing Z. Every
// timestamp the kit stores uses this form, so they compare as strings.
func ISO(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// IsoDay is the UTC day of a time, YYYY-MM-DD.
func IsoDay(t time.Time) string { return t.UTC().Format("2006-01-02") }

// ParseTime reads the timestamps the kit and the harness write. ok is false for anything else.
func ParseTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z07:00", "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// MustTime is ParseTime that gives the zero time on failure.
func MustTime(s string) time.Time {
	t, _ := ParseTime(s)
	return t
}

// DaysBetween counts whole days from one time to another, rounding down as JavaScript's Math.floor does.
func DaysBetween(from, to time.Time) int {
	return int(math.Floor(float64(to.Sub(from).Milliseconds()) / 86_400_000))
}

func daysBetweenStr(from string, to time.Time) int { return DaysBetween(MustTime(from), to) }

func listDir(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func readText(p string) (string, error) {
	b, err := os.ReadFile(p) //nolint:gosec // reading the files the kit is pointed at is its job
	return string(b), err
}

// walk is a depth-limited walk that yields files matching match. Symlinked directories are followed.
func walk(root string, maxDepth int, match func(name, path string) bool) []string {
	type item struct {
		dir   string
		depth int
	}
	var out []string
	stack := []item{{root, 0}}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, name := range listDir(cur.dir) {
			if name == "node_modules" || name == ".git" {
				continue
			}
			p := filepath.Join(cur.dir, name)
			st, err := os.Stat(p)
			if err != nil {
				continue
			}
			if st.IsDir() {
				if cur.depth < maxDepth {
					stack = append(stack, item{p, cur.depth + 1})
				}
			} else if match(name, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

var stopWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("the and for that this with from have has had not are was were but you your our its into " +
		"than then they them their there here what when where which while will would can could should may might also just " +
		"only more most some any all each per via about over under after before been being does did done use used using new " +
		"old one two see etc non yes") {
		m[w] = true
	}
	return m
}()

var tokenRe = mustRe(`[a-z][a-z0-9_]{2,}(?:-[a-z0-9]+)*`)

// Tokens are the lowercased word tokens used for similarity. Identifiers and ticket-like tokens stay whole.
func Tokens(text string) []string {
	var out []string
	for _, m := range tokenRe.FindAllString(strings.ToLower(text)) {
		if !stopWords[m] {
			out = append(out, m)
		}
	}
	return out
}

// FmtBytes prints a size the way a person reads it.
func FmtBytes(n int64) string {
	f := float64(n)
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", f/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", f/(1024*1024))
	default:
		return fmt.Sprintf("%.1f GB", f/(1024*1024*1024))
	}
}

// CountBy counts items by a key, keeping the order in which keys were first seen.
func CountBy[T any](xs []T, key func(T) string) *Counts {
	c := &Counts{m: map[string]int{}}
	for _, x := range xs {
		c.Add(key(x), 1)
	}
	return c
}

// Counts is an insertion-ordered map from a key to a count. It marshals as a JSON object in that order.
type Counts struct {
	m    map[string]int
	keys []string
}

// NewCounts makes an empty Counts.
func NewCounts() *Counts { return &Counts{m: map[string]int{}} }

// Add adds n to key.
func (c *Counts) Add(key string, n int) {
	if c.m == nil {
		c.m = map[string]int{}
	}
	if _, ok := c.m[key]; !ok {
		c.keys = append(c.keys, key)
	}
	c.m[key] += n
}

// Get is the count of key.
func (c *Counts) Get(key string) int {
	if c == nil {
		return 0
	}
	return c.m[key]
}

// Keys are the keys in the order they were first added.
func (c *Counts) Keys() []string {
	if c == nil {
		return nil
	}
	return c.keys
}

// Len is the number of keys.
func (c *Counts) Len() int {
	if c == nil {
		return 0
	}
	return len(c.keys)
}

// SortByCount orders the keys by count, highest first, keeping ties in their order.
func (c *Counts) SortByCount() {
	sort.SliceStable(c.keys, func(i, j int) bool { return c.m[c.keys[i]] > c.m[c.keys[j]] })
}

// Join prints "3 a, 2 b".
func (c *Counts) Join() string {
	parts := make([]string, 0, c.Len())
	for _, k := range c.Keys() {
		parts = append(parts, fmt.Sprintf("%d %s", c.m[k], k))
	}
	return strings.Join(parts, ", ")
}

// MarshalJSON writes the counts as an object in key order.
func (c *Counts) MarshalJSON() ([]byte, error) {
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range c.Keys() {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(jsonString(k))
		fmt.Fprintf(&b, ":%d", c.m[k])
	}
	b.WriteByte('}')
	return []byte(b.String()), nil
}

// UnmarshalJSON reads an object of counts. Key order is not kept.
func (c *Counts) UnmarshalJSON(b []byte) error {
	var m map[string]int
	if err := jsonUnmarshal(b, &m); err != nil {
		return err
	}
	c.m = map[string]int{}
	c.keys = nil
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		c.Add(k, m[k])
	}
	return nil
}

// cut keeps the first n characters of s, counting runes so a character is never split.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos]
		}
		i++
	}
	return s
}

// oneLine collapses runs of white space into one space and trims the ends.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func uniqStrings(xs []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func roundTo(x float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(x*p) / p
}

// jsRound rounds half up, as JavaScript's Math.round does (Go's rounds half away from zero).
func jsRound(x float64) float64 { return math.Floor(x + 0.5) }
