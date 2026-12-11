// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"bufio"
	"encoding/json"
	"os"
	"path"
	"strings"
)

// ToolStat is how often one tool key was called in a transcript.
type ToolStat struct {
	Calls  int    `json:"calls"`
	Errors int    `json:"errors"`
	Last   string `json:"last"`
}

// PromptRec is one prompt the user typed.
type PromptRec struct {
	TS string `json:"ts"`
	// Text is the first characters of what the user typed: enough to recognise the ask.
	Text string `json:"text"`
	// Correction: the user is correcting the agent.
	Correction bool `json:"correction"`
	// Durable: the user states something meant to hold beyond this task ("from now on", "remember").
	Durable bool `json:"durable"`
}

// MemoryWrite is a write to a memory note seen in a transcript.
type MemoryWrite struct {
	MemProject string `json:"memProject"`
	File       string `json:"file"`
	TS         string `json:"ts"`
	Op         string `json:"op"`
}

// DigestVersion is raised when a digest gains something an older one lacks. A transcript still on disk
// is then read again; one that is gone keeps the digest it has.
const DigestVersion = 2

// Digest is what survives of one transcript file after the harness deletes it.
type Digest struct {
	// V is the version of the reduction that made this digest. Absent on the first.
	V       int    `json:"v,omitempty"`
	Session string `json:"session"`
	// Agent is set for a subagent transcript: the agent id from its filename.
	Agent        string              `json:"agent,omitempty"`
	FirstTS      string              `json:"firstTs,omitempty"`
	LastTS       string              `json:"lastTs,omitempty"`
	Title        string              `json:"title,omitempty"`
	Cwd          string              `json:"cwd,omitempty"`
	Tools        map[string]ToolStat `json:"tools"`
	Prompts      []PromptRec         `json:"prompts"`
	MemoryWrites []MemoryWrite       `json:"memoryWrites"`
}

var (
	reCorrection = mustRei(
		`^(?:no[,.!\s]|nope\b|don'?t\b|do not\b|stop\b|wait\b|actually\b|instead\b|that'?s (?:wrong|not)\b|this is (?:wrong|not)\b|you (?:should|shouldn'?t|forgot|missed|didn'?t)\b|why (?:did|are|do) you\b|i (?:said|told you|asked)\b|not what i\b|wrong\b|revert\b|undo\b)`,
	)
	reDurable = mustRei(
		`\b(?:remember (?:that|this|to)|from now on|going forward|next time|in (?:the )?future|always\b|never\b|as a rule|every time)\b`,
	)
)

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var (
	shellWords = wordSet(
		"cd echo printf for do done if then elif else fi while until case esac in function export set unset true false test local return exit source eval read shift wait trap alias declare typeset let break continue pushd popd",
	)
	wrappers = wordSet("sudo time env command exec nohup xargs nice caffeinate")
	// Filters and viewers: their second word is an argument, not a subcommand.
	noSubcommand = wordSet(
		"grep rg cat head tail sed awk ls find wc sort uniq jq cut tr tee xargs python python3 node bun sh bash zsh rm cp mv mkdir touch chmod curl diff stat du df ps kill lsof open file which printf basename dirname realpath date sleep tar unzip zip sqlite3 perl ruby",
	)

	reHeredoc    = mustRe(`<<-?\s*(['"]?)(\w+)\1[\s\S]*?\n\s*\2\b`)
	reQuoted     = mustRe(`"(?:[^"\\]|\\.)*"|'[^']*'`)
	reSegmentSep = mustRe("&&|\\|\\||[;|\\n]|\\$\\(|`")
	reLeadParen  = mustRe(`^[({]\s*`)
	reAssign     = mustRe(`^[A-Za-z_]\w*=`)
	reStartDigit = mustRe(`^\d`)
	reHeadWord   = mustRe(`^[\w./~-]+$`)
	reHeadName   = mustRe(`^[A-Za-z][\w.-]*$`)
	reSubcommand = mustRe(`^[a-z][a-z0-9:-]{1,30}$`)
)

// CliHeads lists the head words (and one subcommand) of each command in a shell line. Arguments are
// dropped: they can hold secrets.
func CliHeads(command string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	noHeredoc := reHeredoc.ReplaceAllLiteral(command, " ")
	noQuoted := reQuoted.ReplaceAllLiteral(noHeredoc, `""`)
	for _, segment := range reSegmentSep.Split(noQuoted) {
		words := strings.Fields(reLeadParen.ReplaceAllLiteral(strings.TrimSpace(segment), ""))
		i := 0
		for i < len(words) && (reAssign.Test(words[i]) || wrappers[words[i]]) {
			i++
		}
		if i < len(words) && words[i] == "timeout" && i+1 < len(words) && reStartDigit.Test(words[i+1]) {
			i += 2
		}
		if i >= len(words) || !reHeadWord.Test(words[i]) {
			continue
		}
		head := path.Base(words[i])
		if !reHeadName.Test(head) || shellWords[head] {
			continue
		}
		add(head)
		if i+1 < len(words) && !noSubcommand[head] && reSubcommand.Test(words[i+1]) {
			add(head + " " + words[i+1])
		}
	}
	return out
}

func inputStr(input map[string]any, key string) string {
	if input == nil {
		return ""
	}
	if s, ok := input[key].(string); ok {
		return s
	}
	return ""
}

var reSkillRead = mustRe(`/skills/([^/]+)/SKILL\.md$`)

// ToolKeys are the catalog keys a single tool call counts toward.
func ToolKeys(name string, input map[string]any) []string {
	switch {
	case name == "Bash":
		out := []string{"tool:Bash"}
		for _, h := range CliHeads(inputStr(input, "command")) {
			out = append(out, "cli:"+h)
		}
		return out
	case name == "Skill":
		s := inputStr(input, "skill")
		if s == "" {
			s = inputStr(input, "name")
		}
		if s == "" {
			s = "?"
		}
		return []string{"tool:Skill", "skill:" + strings.TrimPrefix(s, "/")}
	case name == "Agent" || name == "Task":
		t := inputStr(input, "subagent_type")
		if t == "" {
			t = "default"
		}
		return []string{"tool:" + name, "agent:" + t}
	case strings.HasPrefix(name, "mcp__"):
		parts := strings.Split(name, "__")
		server := ""
		if len(parts) > 1 {
			server = parts[1]
		}
		rest := ""
		if len(parts) > 2 {
			rest = strings.Join(parts[2:], "__")
		}
		return []string{"mcp:" + server, "mcp:" + server + "/" + rest}
	case name == "Read":
		if m := reSkillRead.Find(inputStr(input, "file_path")); m != nil {
			return []string{"tool:Read", "skill:" + m[1]}
		}
	}
	return []string{"tool:" + name}
}

var reMemoryPath = mustRe(`/projects/([^/]+)/memory/([^/]+\.md)$`)

const shellTarget = "(\"[^\"\\n]+\"|'[^'\\n]+'|[^\\s\"'`;&|()<>,]+)"

// The ways a shell command writes a file: each pattern captures the file written.
var shellWrites = []*jsRe{
	// Redirection, but not of a numbered stream (`2>`) and not into one (`>&2`).
	mustRe(`(?<![<>&\d=-])>>?\s*` + shellTarget),
	mustRe(`\btee\s+(?:-a\s+)?` + shellTarget),
	// Copy and move: the last of two operands.
	mustRe(`\b(?:cp|mv)\s+(?:-\w+\s+)*(?:"[^"\n]+"|'[^'\n]+'|[^\s"';&|]+)\s+` + shellTarget),
	// An edit in place.
	mustRe(
		`\b(?:sed|perl)\s+(?:-[a-hj-oq-z]\w*\s+)*-p?i\S*(?:\s+(?:''|""))?(?:\s+-e)?\s+(?:'[^']*'|"[^"]*")\s+` + shellTarget,
	),
	// A file opened for writing or handed to a write call in an inline script.
	mustRe(`\bopen\(\s*` + shellTarget + `\s*,\s*["'][wa]`),
	mustRe(`\b(?:writeFileSync|appendFileSync|writeFile|appendFile|Bun\.write)\(\s*` + shellTarget),
}

var (
	reCdMemory  = mustRe(`\bcd\s+["']?[^\s"';&|]*/projects/([^/\s"']+)/memory/?["']?(?=\s|$|;|&)`)
	reVarMemory = mustRe(`(?<![\w$])([A-Za-z_]\w*)=["']?[^\s"';&|]*/projects/([^/\s"']+)/memory/?["']?(?=\s|$|;|&)`)
	reQuoteEdge = mustRe(`^["']|["']$`)
	reViaVar    = mustRe(`^\$\{?([A-Za-z_]\w*)\}?/([\w.-]+\.md)$`)
	reBareMd    = mustRe(`^[\w.-]+\.md$`)
)

// ShellMemoryWrites lists the memory notes a shell command writes. A guess that errs toward silence: the
// command has to name the note itself as the target of a write: by its path in a memory folder, by a bare
// file name after `cd` into one, or through a shell variable set to one. A note named only inside a
// script's own variable or written in a loop is not seen, and a command that only reads a note never counts.
func ShellMemoryWrites(command string) []MemoryWrite {
	if !strings.Contains(command, "/memory") {
		return nil
	}
	cd := ""
	if m := reCdMemory.Find(command); m != nil {
		cd = m[1]
	}
	vars := map[string]string{}
	for _, m := range reVarMemory.FindAll(command) {
		vars[m[1]] = m[2]
	}
	var out []MemoryWrite
	seen := map[string]bool{}
	for _, re := range shellWrites {
		for _, m := range re.FindAll(command) {
			target := reQuoteEdge.ReplaceAllLiteral(m[1], "")
			var hit *MemoryWrite
			if full := reMemoryPath.Find(target); full != nil {
				hit = &MemoryWrite{MemProject: full[1], File: full[2]}
			} else if v := reViaVar.Find(target); v != nil && vars[v[1]] != "" {
				hit = &MemoryWrite{MemProject: vars[v[1]], File: v[2]}
			} else if cd != "" && reBareMd.Test(target) {
				hit = &MemoryWrite{MemProject: cd, File: target}
			}
			if hit != nil && !seen[hit.MemProject+"/"+hit.File] {
				seen[hit.MemProject+"/"+hit.File] = true
				out = append(out, *hit)
			}
		}
	}
	return out
}

type contentBlock struct {
	Type      string         `json:"type"`
	Text      *string        `json:"text"`
	Name      *string        `json:"name"`
	ID        string         `json:"id"`
	Input     map[string]any `json:"input"`
	ToolUseID string         `json:"tool_use_id"`
	IsError   bool           `json:"is_error"`
}

type transcriptLine struct {
	Type        string `json:"type"`
	AiTitle     any    `json:"aiTitle"`
	CustomTitle any    `json:"customTitle"`
	Timestamp   string `json:"timestamp"`
	IsSidechain bool   `json:"isSidechain"`
	IsMeta      bool   `json:"isMeta"`
	Cwd         string `json:"cwd"`
	Message     *struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// promptText is the text a user turn carries, or "" for a tool result or anything else.
func promptText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []contentBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var texts []string
	for _, b := range blocks {
		if b.Type == "tool_result" {
			return ""
		}
		if b.Type == "text" && b.Text != nil {
			texts = append(texts, *b.Text)
		}
	}
	return strings.Join(texts, "\n")
}

func titleText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil, bool:
		return ""
	default:
		return MarshalJS(x)
	}
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	case float64:
		return x != 0
	default:
		return true
	}
}

var reMemoryWriteTool = mustRe(`^(Write|Edit|MultiEdit|NotebookEdit)$`)

// DigestTranscript reduces a transcript to the facts the ledger needs. Only lines that can matter are
// parsed: transcripts also carry request copies that repeat every message, and those are skipped by type.
func DigestTranscript(file, session, agent string) (Digest, error) {
	d := Digest{
		V:            DigestVersion,
		Session:      session,
		Agent:        agent,
		Tools:        map[string]ToolStat{},
		Prompts:      []PromptRec{},
		MemoryWrites: []MemoryWrite{},
	}
	f, err := os.Open(file) //nolint:gosec // the harness's own transcript
	if err != nil {
		return d, err
	}
	defer func() { _ = f.Close() }()
	pending := map[string][]string{}
	bump := func(key, ts string, isError bool) {
		s, ok := d.Tools[key]
		if !ok {
			s = ToolStat{Last: ts}
		}
		if isError {
			s.Errors++
		} else {
			s.Calls++
		}
		if ts > s.Last {
			s.Last = ts
		}
		d.Tools[key] = s
	}
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadString('\n')
		if line != "" {
			digestLine(&d, strings.TrimSuffix(line, "\n"), agent, pending, bump)
		}
		if err != nil {
			break
		}
	}
	return d, nil
}

func digestLine(d *Digest, line, agent string, pending map[string][]string, bump func(key, ts string, isError bool)) {
	isTitle := strings.Contains(line, `"aiTitle"`) || strings.Contains(line, `"customTitle"`)
	if !isTitle && !strings.Contains(line, `"type":"assistant"`) && !strings.Contains(line, `"type":"user"`) {
		return
	}
	var o transcriptLine
	if json.Unmarshal([]byte(line), &o) != nil {
		return
	}
	if o.Type == "ai-title" && truthy(o.AiTitle) && d.Title == "" {
		d.Title = cut(titleText(o.AiTitle), 160)
	}
	if o.Type == "custom-title" && truthy(o.CustomTitle) {
		d.Title = cut(titleText(o.CustomTitle), 160)
	}
	if o.Type != "assistant" && o.Type != "user" {
		return
	}
	ts := o.Timestamp
	if ts == "" {
		return
	}
	if d.FirstTS == "" || ts < d.FirstTS {
		d.FirstTS = ts
	}
	if d.LastTS == "" || ts > d.LastTS {
		d.LastTS = ts
	}
	if agent == "" && !o.IsSidechain && o.Cwd != "" && d.Cwd == "" {
		d.Cwd = o.Cwd
	}
	var content json.RawMessage
	if o.Message != nil {
		content = o.Message.Content
	}
	var blocks []contentBlock
	isArray := len(content) > 0 && content[0] == '[' && json.Unmarshal(content, &blocks) == nil

	if o.Type == "assistant" {
		if !isArray {
			return
		}
		for _, b := range blocks {
			if b.Type != "tool_use" || b.Name == nil {
				continue
			}
			name := *b.Name
			keys := ToolKeys(name, b.Input)
			for _, k := range keys {
				bump(k, ts, false)
			}
			if b.ID != "" {
				pending[b.ID] = keys
			}
			if fp := inputStr(b.Input, "file_path"); fp != "" && reMemoryWriteTool.Test(name) {
				if m := reMemoryPath.Find(fp); m != nil {
					d.MemoryWrites = append(d.MemoryWrites, MemoryWrite{MemProject: m[1], File: m[2], TS: ts, Op: name})
				}
			}
			// The file tools are not the only way to write a note: a heredoc or a script does it too.
			if name == "Bash" {
				if cmd := inputStr(b.Input, "command"); cmd != "" {
					for _, w := range ShellMemoryWrites(cmd) {
						w.TS, w.Op = ts, "Bash"
						d.MemoryWrites = append(d.MemoryWrites, w)
					}
				}
			}
		}
		return
	}
	if isArray {
		for _, b := range blocks {
			if keys, ok := pending[b.ToolUseID]; ok && b.Type == "tool_result" && b.IsError {
				for _, k := range keys {
					bump(k, ts, true)
				}
			}
		}
	}
	if agent != "" || o.IsSidechain || o.IsMeta {
		return
	}
	text := strings.TrimSpace(promptText(content))
	// Harness-injected turns (reminders, command echoes, hand-backs) start with a tag.
	if text != "" && !strings.HasPrefix(text, "<") && !strings.HasPrefix(text, "[") {
		d.Prompts = append(
			d.Prompts,
			PromptRec{TS: ts, Text: cut(text, 400), Correction: reCorrection.Test(text), Durable: reDurable.Test(text)},
		)
	}
}

// ClassifyPrompt says whether a prompt reads as a correction or as a standing rule.
func ClassifyPrompt(text string) (correction, durable bool) {
	return reCorrection.Test(strings.TrimSpace(text)), reDurable.Test(text)
}
