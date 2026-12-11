// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

// The write-time hook: what the harness is told when a session writes a memory note. It advises and
// never decides. `librarian hook` is a shell around MemoryWriteAdvice, so the logic can be tested.

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// HookInput is the fields of the harness's PreToolUse input that the hook reads. Everything else is ignored.
type HookInput struct {
	ToolName  any            `json:"tool_name"`
	ToolInput map[string]any `json:"tool_input"`
}

// HookResult is the advice for one write.
type HookResult struct {
	// Verdict is a draft verdict, "no-index" or "skipped".
	Verdict string `json:"verdict"`
	// Project, File and Tool are set when the write is to a file in a memory folder: only those firings are logged.
	Project string `json:"project,omitempty"`
	File    string `json:"file,omitempty"`
	Tool    string `json:"tool,omitempty"`
	// Why says, for "skipped", why the check did not run.
	Why string `json:"why,omitempty"`
	// Notes are the notes the advice names.
	Notes []string `json:"notes"`
	// Context is what the agent is told. Empty when there is nothing to say.
	Context string `json:"context,omitempty"`
}

type hookAt struct{ project, file, tool string }

func skipped(why string, at hookAt) HookResult {
	return HookResult{Verdict: "skipped", Why: why, Notes: []string{}, Project: at.project, File: at.file, Tool: at.tool}
}

// withoutFlags is the lines of text, without flag lines and blank lines: what a flag-only change leaves untouched.
func withoutFlags(text string) string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" && !reFlagLine.Test(l) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// MemoryWriteAdvice checks a write the harness is about to make. A write to a memory note is checked
// against the notes on file; anything else is skipped.
func MemoryWriteAdvice(cfg Config, input HookInput, now time.Time) (HookResult, error) {
	tool, _ := input.ToolName.(string)
	ti := input.ToolInput
	filePath, ok := ti["file_path"].(string)
	if (tool != "Write" && tool != "Edit") || !ok {
		return skipped("not a file write", hookAt{}), nil
	}
	p, err := filepath.Abs(filePath)
	if err != nil {
		return skipped("not a file write", hookAt{}), nil //nolint:nilerr // an unreadable path is not ours to judge
	}
	root := ProjectsDir(cfg) + string(filepath.Separator)
	if !strings.HasPrefix(p, root) {
		return skipped("outside the memory folders", hookAt{}), nil
	}
	// <projects>/<project>/memory/<file>.md, and nothing deeper.
	parts := strings.Split(p[len(root):], string(filepath.Separator))
	if len(parts) != 3 || parts[1] != "memory" || !strings.HasSuffix(parts[2], ".md") {
		return skipped("outside the memory folders", hookAt{}), nil
	}
	project, file := parts[0], parts[2]
	at := hookAt{project, file, tool}
	if file == IndexFile || reIndexName.Test(file) {
		return skipped("an index, not a note", at), nil
	}

	before, readErr := readText(p)
	existed := readErr == nil
	var after string
	if tool == "Write" {
		content, ok := ti["content"].(string)
		if !ok {
			return skipped("no content", at), nil
		}
		after = content
	} else {
		oldS, ok1 := ti["old_string"].(string)
		newS, ok2 := ti["new_string"].(string)
		if !existed || !ok1 || !ok2 {
			return skipped("an edit of a file that cannot be read", at), nil
		}
		if oldS == "" || !strings.Contains(before, oldS) {
			return skipped("the edit does not apply to the file as it is", at), nil
		}
		if all, _ := ti["replace_all"].(bool); all {
			after = strings.ReplaceAll(before, oldS, newS)
		} else {
			after = strings.Replace(before, oldS, newS, 1)
		}
	}
	if existed && withoutFlags(before) == withoutFlags(after) {
		return skipped("only flag lines changed", at), nil
	}

	fm := ParseFrontmatter(after)
	draft := strings.TrimSpace(fm.Str("name") + " " + fm.Str("description") + "\n" + fm.Body)
	if draft == "" {
		return skipped("no text", at), nil
	}
	exclude := ""
	if existed {
		exclude = file
	}
	check, err := CheckDraft(cfg, draft, DraftOptions{Project: project, Exclude: exclude, Now: now})
	if errors.Is(err, ErrNotScanned) {
		return HookResult{
			Verdict: "no-index",
			Notes:   []string{},
			Project: project,
			File:    file,
			Tool:    tool,
			Context: fmt.Sprintf(
				"librarian: %s was not checked against the notes on file, because this machine has no index yet. Run `librarian scan`, then `librarian check %s` in the memory folder.",
				file,
				file,
			),
		}, nil
	}
	if err != nil {
		return HookResult{}, err
	}
	if check.Verdict == "clear" {
		return HookResult{Verdict: "clear", Notes: []string{}, Project: project, File: file, Tool: tool}, nil
	}

	var strong []DraftRelated
	for _, r := range check.Related {
		if containsStr(check.Existing, r.File) {
			strong = append(strong, r)
		}
	}
	strong = strong[:min(4, len(strong))]
	lines := make([]string, 0, len(strong))
	notes := make([]string, 0, len(strong))
	for _, r := range strong {
		flags := ""
		if len(r.Flags) > 0 {
			var kinds []string
			for _, f := range r.Flags {
				kinds = append(kinds, strings.Split(f, ":")[0])
			}
			flags = "; flagged " + strings.Join(kinds, ", ")
		}
		desc := deref(r.Description)
		if desc == "" {
			desc = deref(r.Name)
		}
		lines = append(
			lines,
			fmt.Sprintf(
				"- %s (%d days old, grade %s%s): %s [%s]",
				r.File,
				r.AgeDays,
				r.Grade,
				flags,
				desc,
				strings.Join(r.Why, "; "),
			),
		)
		notes = append(notes, r.File)
	}
	var head, next string
	if check.Verdict == "update-existing" {
		onFile := "is also on file"
		remove := ""
		if !existed {
			onFile = "was already on file"
			remove = " and remove the one just written"
		}
		head = fmt.Sprintf("librarian: a note on the subject of %s %s. The write was not blocked.", file, onFile)
		next = fmt.Sprintf(
			"Keep one note on the subject: put what is new into the older note%s, or say in each how they differ. If they disagree, do not let both stand unmarked: fix the one that is wrong and say what changed and why, or run `librarian decide <a.md> contradiction --with <b.md> --reason \"…\"`.",
			remove,
		)
	} else {
		head = fmt.Sprintf("librarian: notes on file may cover or contradict %s. The write was not blocked.", file)
		next = "Read them. If one covers the same subject, fold the new text into it. If one disagrees, fix the wrong one and say what changed and why, or flag the contradiction on both."
	}
	ctx := strings.Join(append(append([]string{head}, lines...), next), "\n")
	return HookResult{Verdict: check.Verdict, Notes: notes, Project: project, File: file, Tool: tool, Context: ctx}, nil
}

// HookOutput is what the hook prints for the harness: the advice as added context, and no permission
// decision. It is "" when there is nothing to say.
func HookOutput(r HookResult) string {
	if r.Context == "" {
		return ""
	}
	return MarshalJS(
		map[string]any{
			"hookSpecificOutput": map[string]any{"hookEventName": "PreToolUse", "additionalContext": cut(r.Context, 9_000)},
		},
	)
}

// HookLogEntry is one firing on a file in a memory folder. The note's text is never logged.
type HookLogEntry struct {
	TS      string   `json:"ts"`
	Project string   `json:"project"`
	File    string   `json:"file"`
	Tool    string   `json:"tool"`
	Verdict string   `json:"verdict"`
	Why     string   `json:"why,omitempty"`
	Notes   []string `json:"notes"`
	Ms      int64    `json:"ms"`
}

// LogFiring records a firing on a file in a memory folder.
func LogFiring(cfg Config, r HookResult, elapsed time.Duration, now time.Time) error {
	if r.Project == "" || r.File == "" {
		return nil
	}
	e := HookLogEntry{
		TS:      ISO(now),
		Project: r.Project,
		File:    r.File,
		Tool:    r.Tool,
		Verdict: r.Verdict,
		Why:     r.Why,
		Notes:   r.Notes,
		Ms:      elapsed.Milliseconds(),
	}
	return appendLine(filepath.Join(cfg.DataDir, "hook.jsonl"), MarshalJS(e))
}

// ReadHookLog reads every logged firing.
func ReadHookLog(cfg Config) []HookLogEntry {
	text, err := readText(filepath.Join(cfg.DataDir, "hook.jsonl"))
	if err != nil {
		return nil
	}
	var out []HookLogEntry
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		var e HookLogEntry
		if jsonUnmarshal([]byte(l), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

// HookHandler is one entry under a PreToolUse matcher.
type HookHandler struct {
	Type    string `json:"type"`
	If      string `json:"if"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

// HookGroup is a matcher with its handlers.
type HookGroup struct {
	Matcher string        `json:"matcher"`
	Hooks   []HookHandler `json:"hooks"`
}

// HookSettings is what to add under "hooks" in the harness settings.
type HookSettings struct {
	PreToolUse []HookGroup `json:"PreToolUse"`
}

var reCmdSafe = mustRe(`^[\w@%+=:,./-]+$`)

// HookConfig is the entries to add under "hooks" in the harness settings. Two handlers, because a filter
// names one tool; each is limited to files in a memory folder, so the binary is not started for any other write.
func HookConfig(cfg Config, binary string) HookSettings {
	quote := func(s string) string {
		if reCmdSafe.Test(s) {
			return s
		}
		return `"` + mustRe("([\"\\\\$`])").ReplaceAll(s, func(m []string) string { return `\` + m[1] }) + `"`
	}
	if binary == "" {
		binary = StableRuntime("", "").Path
	}
	command := quote(binary) + " hook"
	home := Home()
	if !strings.HasSuffix(home, string(filepath.Separator)) {
		home += string(filepath.Separator)
	}
	// In a permission rule "~/" is the home folder and "//" starts an absolute path.
	folder := "/" + cfg.ClaudeHome
	if strings.HasPrefix(cfg.ClaudeHome, home) {
		folder = "~/" + cfg.ClaudeHome[len(home):]
	}
	files := filepath.ToSlash(folder) + "/projects/*/memory/*.md"
	var hooks []HookHandler
	for _, tool := range []string{"Write", "Edit"} {
		hooks = append(hooks, HookHandler{Type: "command", If: tool + "(" + files + ")", Command: command, Timeout: 10})
	}
	return HookSettings{PreToolUse: []HookGroup{{Matcher: "Write|Edit", Hooks: hooks}}}
}
