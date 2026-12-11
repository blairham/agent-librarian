// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// DecisionLogCommand logs a reader's ruling on a note.
type DecisionLogCommand struct{ Meta }

// DecisionLogOptions are decision log's own options.
type DecisionLogOptions struct {
	Reason      string   `long:"reason"`
	Evidence    string   `long:"evidence"`
	Into        string   `long:"into"`
	With        string   `long:"with"`
	Lessons     string   `long:"lessons"`
	Stale       []string `long:"stale"`
	Until       string   `long:"until"`
	IndexLine   string   `long:"index-line"`
	Description string   `long:"description"`
	Confidence  string   `long:"confidence"`
	FalseAlarm  []string `long:"false-alarm"`
	Batch       string   `long:"batch"`
	By          string   `long:"by"          default:"librarian"`
}

func (c *DecisionLogCommand) Name() string     { return "decision log" }
func (c *DecisionLogCommand) Synopsis() string { return "Log a ruling on a note, with its reason" }

func (c *DecisionLogCommand) Help() string {
	return helpText(`
Usage: librarian decision log [options] <file> <action>
       librarian decision log [options] -batch=<verdicts.json>

  Log a reader's ruling on a note. <action> is one of keep, refresh, merge,
  distill, demote, archive, contradiction, defer, relabel. Every ruling needs
  -reason: it is the provenance of the change. A refresh with -stale and a
  contradiction also write a flag line into the note (a contradiction into
  both notes, so name them in the reason), and a defer writes its date into
  the note's review_after at once.

{{general}}

Log Options:

  -reason=<text>
    Why. Required.

  -evidence=<text>
    What was checked to reach the ruling: a path, a PR, a query.

  -into=<note.md>, -with=<note.md>
    The other note: where a merge or distill puts the lessons, or the note a
    contradiction is with.

  -lessons=<file>
    What survives a merge or distill: a JSON array of strings or of
    {text, alreadyIn}, or plain text with one lesson per line.

  -stale=<claim>
    For refresh: a claim that no longer holds. Repeat for each.

  -until=<YYYY-MM-DD>
    For defer: the work is still in flight; look at the note again on this
    date. Written into the note's review_after.

  -index-line=<text>
    For relabel: the new text of the index line that points at the note, for
    a line that caches a status. It must still link to the note.

  -description=<text>
    For distill: the one-line description the short note should carry.

  -confidence=<high|medium|low>
    How sure the reader is.

  -false-alarm=<check,...>
    Checks that fired on the note and were wrong. Repeatable.

  -batch=<file | ->
    Log a reader's verdicts in one go: a JSON array or one object per line,
    each with file, action, reason (format: methods/M06). "-" reads them from
    standard input.

  -by=<name>
    Who ruled. Defaults to "librarian".
`)
}

func (c *DecisionLogCommand) Run(args []string) int {
	var opts DecisionLogOptions
	rest, ok := c.Parse(c.Name(), &opts, args)
	if !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	project, err := c.Project()
	if err != nil {
		return c.fail(err)
	}
	if opts.Batch != "" {
		text, err := c.readInput(opts.Batch)
		if err != nil {
			return c.fail(err)
		}
		where := opts.Batch
		if where == "-" {
			where = "standard input"
		}
		verdicts, err := readVerdicts(text, where, project, opts.By)
		if err != nil {
			return c.fail(err)
		}
		var logged []librarian.LedgerEvent
		for _, v := range verdicts {
			e, err := c.record(cfg, project, v)
			if err != nil {
				return c.fail(fmt.Errorf("%s: %w", v.File, err))
			}
			logged = append(logged, e)
		}
		if c.json {
			return c.emit(logged)
		}
		wrong := 0
		for _, d := range logged {
			wrong += len(d.FalseAlarms)
		}
		alarms := ""
		if wrong > 0 {
			alarms = fmt.Sprintf(" %d finding(s) named as false alarms.", wrong)
		}
		c.out(
			"Logged %d decision(s): %s.%s",
			len(logged),
			librarian.CountBy(logged, func(d librarian.LedgerEvent) string { return d.Action }).Join(),
			alarms,
		)
		if n := len(librarian.PendingDecisions(cfg, project)); n > 0 {
			c.out("%d wait for 'librarian decision apply' (try -dry-run first).", n)
		}
		return 0
	}
	if len(rest) != 2 {
		return c.usage(c, "This command takes two arguments: <file> <action>, or -batch=<file>")
	}
	d := librarian.DecisionInput{
		Project:  project,
		File:     rest[0],
		Action:   rest[1],
		Reason:   opts.Reason,
		Evidence: opts.Evidence,
		Other: orDefault(
			opts.Into,
			opts.With,
		),
		StaleClaims: opts.Stale,
		Description: opts.Description,
		Confidence:  opts.Confidence,
		By:          opts.By,
		Until:       opts.Until,
		IndexLine:   opts.IndexLine,
	}
	if opts.Lessons != "" {
		if d.Lessons, err = readLessons(opts.Lessons); err != nil {
			return c.fail(err)
		}
	}
	for _, v := range opts.FalseAlarm {
		for _, x := range strings.Split(v, ",") {
			if x = strings.TrimSpace(x); x != "" {
				d.FalseAlarms = append(d.FalseAlarms, x)
			}
		}
	}
	e, err := c.record(cfg, project, d)
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(e)
	}
	next := ""
	if librarian.IsExecuted(e.Action) {
		next = " Run 'librarian decision apply' to carry it out."
	}
	c.out("Logged %s for %s (%s).%s", styles.accent.Render(e.Action), e.File, styles.muted.Render(e.ID), next)
	return 0
}

// record logs a decision. One that names what is wrong is also written into the note, where the next
// reader will see it.
func (c *DecisionLogCommand) record(
	cfg librarian.Config,
	project string,
	d librarian.DecisionInput,
) (librarian.LedgerEvent, error) {
	e, err := librarian.Decide(cfg, d)
	if err != nil {
		return e, err
	}
	flag := func(file, kind, text string) error {
		_, _, err := librarian.FlagNote(cfg, project, file, kind, text, time.Time{})
		return err
	}
	if e.Action == "contradiction" && e.Other != "" {
		if err := flag(e.File, "contradiction", fmt.Sprintf("disagrees with %s: %s", e.Other, e.Reason)); err != nil {
			return e, err
		}
		if err := flag(e.Other, "contradiction", fmt.Sprintf("disagrees with %s: %s", e.File, e.Reason)); err != nil {
			return e, err
		}
	}
	if e.Action == "defer" {
		if err := librarian.SetReviewAfter(cfg, project, e.File, e.Until); err != nil {
			return e, err
		}
	}
	if e.Action == "refresh" {
		for _, claim := range e.StaleClaims {
			if err := flag(e.File, "stale", claim); err != nil {
				return e, err
			}
		}
	}
	// Said on the error stream, so a file of verdicts can be logged in one go and its JSON stays clean.
	for _, x := range d.FalseAlarms {
		found := false
		for _, y := range e.FalseAlarms {
			found = found || x == y
		}
		if !found {
			c.Ui.Warn(fmt.Sprintf("Left out: %s had no finding on %s, so it cannot be a false alarm there.", x, e.File))
		}
	}
	return e, nil
}

func lessonsFrom(raw any) []librarian.Lesson {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	var out []librarian.Lesson
	for _, l := range list {
		if t, ok := l.(string); ok {
			out = append(out, librarian.Lesson{Text: t})
			continue
		}
		m, _ := l.(map[string]any)
		out = append(
			out,
			librarian.Lesson{Text: str(m["text"]), AlreadyIn: orDefault(str(m["alreadyIn"]), str(m["already_in"]))},
		)
	}
	return out
}

// readLessons reads lessons: a JSON array of strings or {text, alreadyIn}, or one lesson per line.
func readLessons(path string) ([]librarian.Lesson, error) {
	b, err := os.ReadFile(path) //nolint:gosec // a file the user names
	if err != nil {
		return nil, err
	}
	text := string(b)
	if !strings.HasPrefix(strings.TrimSpace(text), "[") {
		var out []librarian.Lesson
		for _, l := range strings.Split(text, "\n") {
			if t := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-* ")); t != "" {
				out = append(out, librarian.Lesson{Text: t})
			}
		}
		return out, nil
	}
	var raw any
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	return lessonsFrom(raw), nil
}

func strList(v any) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, x := range list {
		out = append(out, str(x))
	}
	return out
}

// readVerdicts reads a reader's verdicts. Snake-case keys from an agent's report are accepted.
func readVerdicts(text, path, project, by string) ([]librarian.DecisionInput, error) {
	rows, err := readRows(text, path)
	if err != nil {
		return nil, err
	}
	out := make([]librarian.DecisionInput, 0, len(rows))
	for i, row := range rows {
		action := orDefault(str(row["action"]), str(row["verdict"]))
		if str(row["file"]) == "" || action == "" {
			return nil, fmt.Errorf(`verdict %d in %s needs "file" and "action"`, i+1, path)
		}
		stale := strList(row["staleClaims"])
		if stale == nil {
			stale = strList(row["stale_claims"])
		}
		wrong := strList(row["falseAlarms"])
		if wrong == nil {
			wrong = strList(row["false_alarms"])
		}
		out = append(out, librarian.DecisionInput{
			Project:     project,
			File:        str(row["file"]),
			Action:      action,
			Reason:      str(row["reason"]),
			Evidence:    str(row["evidence"]),
			Other:       str(row["other"]),
			Lessons:     lessonsFrom(row["lessons"]),
			StaleClaims: stale,
			FalseAlarms: wrong,
			Confidence:  str(row["confidence"]),
			Description: str(row["description"]),
			By:          orDefault(str(row["by"]), by),
			Until: orDefault(
				str(row["until"]),
				str(row["review_after"]),
			),
			IndexLine: orDefault(str(row["indexLine"]), str(row["index_line"])),
		})
	}
	return out, nil
}

// readRows reads a JSON array, or one JSON object per line.
func readRows(text, where string) ([]map[string]any, error) {
	t := strings.TrimSpace(text)
	var rows []map[string]any
	if strings.HasPrefix(t, "[") {
		if err := json.Unmarshal([]byte(t), &rows); err != nil {
			return nil, fmt.Errorf("%s: %w", where, err)
		}
		return rows, nil
	}
	for i, l := range strings.Split(t, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			return nil, fmt.Errorf("%s line %d: %w", where, i+1, err)
		}
		rows = append(rows, m)
	}
	return rows, nil
}
