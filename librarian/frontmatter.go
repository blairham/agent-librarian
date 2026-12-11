// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import "strings"

// Frontmatter is the parsed head of a memory or skill file.
type Frontmatter struct {
	Has bool
	// Data holds string values, and map[string]string for one level of nesting.
	Data map[string]any
	Body string
	// BodyOffset is the byte offset in the original text where the body starts. It lets callers insert
	// right after the frontmatter.
	BodyOffset int
}

// Str is the string value of a top-level key, or "".
func (f Frontmatter) Str(key string) string {
	s, _ := f.Data[key].(string)
	return s
}

// Map is the nested map under a top-level key, or an empty one.
func (f Frontmatter) Map(key string) map[string]string {
	if m, ok := f.Data[key].(map[string]string); ok {
		return m
	}
	return map[string]string{}
}

func unquote(v string) string {
	if len(v) >= 2 &&
		((strings.HasPrefix(v, `"`) && strings.HasSuffix(v, `"`)) || (strings.HasPrefix(v, "'") && strings.HasSuffix(v, "'"))) {
		inner := v[1 : len(v)-1]
		if v[0] == '"' {
			return strings.ReplaceAll(strings.ReplaceAll(inner, `\"`, `"`), `\\`, `\`)
		}
		return strings.ReplaceAll(inner, "''", "'")
	}
	return v
}

var (
	fmKeyLine    = mustRe(`^(\s*)([A-Za-z_][\w-]*):(?:\s+(.*)|\s*)$`)
	fmBlockStart = mustRe(`^[>|][+-]?$`)
	fmIndented   = mustRe(`^\s+`)
	fmLeadingWS  = mustRe(`^\s*`)
	fmOpensMap   = mustRe(`^\s+\S`)
)

// ParseFrontmatter reads the small YAML subset that memory and skill files use: scalar keys, one level
// of nesting, and folded or literal block scalars. Anything richer is ignored, never an error: a note
// with odd frontmatter must still be audited.
func ParseFrontmatter(text string) Frontmatter {
	none := Frontmatter{Data: map[string]any{}, Body: text}
	if !strings.HasPrefix(text, "---") {
		return none
	}
	firstNl := strings.Index(text, "\n")
	if firstNl < 0 || strings.TrimSpace(text[:firstNl]) != "---" {
		return none
	}
	closeAt := strings.Index(text[firstNl:], "\n---")
	if closeAt < 0 {
		return none
	}
	closeAt += firstNl
	bodyOffset := len(text)
	if after := strings.Index(text[closeAt+1:], "\n"); after >= 0 {
		bodyOffset = closeAt + 1 + after + 1
	}
	// An empty block ("---\n---") closes on the opening line's own newline, so closeAt == firstNl.
	// JavaScript's slice returns "" for a reversed range; Go's panics.
	block := ""
	if closeAt > firstNl {
		block = text[firstNl+1 : closeAt]
	}
	raw := strings.Split(block, "\n")
	lines := make([]string, len(raw))
	for i, l := range raw {
		lines[i] = strings.TrimSuffix(l, "\r")
	}

	data := map[string]any{}
	parent := ""
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") {
			continue
		}
		m := fmKeyLine.Find(line)
		if m == nil {
			continue
		}
		indent := len(m[1])
		key := m[2]
		value := strings.TrimSpace(m[3])

		if fmBlockStart.Test(value) {
			folded := strings.HasPrefix(value, ">")
			var block []string
			for i+1 < len(lines) && (strings.TrimSpace(lines[i+1]) == "" || fmIndented.Test(lines[i+1])) {
				next := lines[i+1]
				if strings.TrimSpace(next) != "" && len(fmLeadingWS.FindString(next)) <= indent {
					break
				}
				block = append(block, strings.TrimSpace(next))
				i++
			}
			sep := "\n"
			if folded {
				sep = " "
			}
			value = strings.TrimSpace(strings.Join(block, sep))
		} else {
			value = unquote(value)
		}

		if indent == 0 {
			// A key with no value opens a map when the next line is indented under it. Trailing spaces
			// or a carriage return after the colon are common and must not hide the map.
			next, found := "", false
			for _, l := range lines[i+1:] {
				if strings.TrimSpace(l) != "" {
					next, found = l, true
					break
				}
			}
			if value == "" && found && fmOpensMap.Test(next) {
				data[key] = map[string]string{}
				parent = key
			} else {
				data[key] = value
				parent = ""
			}
		} else if parent != "" {
			if mp, ok := data[parent].(map[string]string); ok {
				mp[key] = value
			}
		}
	}
	return Frontmatter{Has: true, Data: data, Body: text[bodyOffset:], BodyOffset: bodyOffset}
}
