// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"strings"
	"time"
)

// WriteRec is one write to a note that a transcript shows.
type WriteRec struct {
	Session string `json:"session"`
	Agent   string `json:"agent,omitempty"`
	TS      string `json:"ts"`
	Op      string `json:"op"`
}

// PromptRow is one prompt on record.
type PromptRow struct {
	Session     string `json:"session"`
	ProjectPath string `json:"project_path"`
	TS          string `json:"ts"`
	Text        string `json:"text"`
}

// Origin is which session first wrote a note, and how that is known.
type Origin struct {
	Session string `json:"session"`
	// Source is "frontmatter", "transcript" or "history".
	Source string `json:"source"`
	// Confidence is "recorded" or "inferred".
	Confidence string `json:"confidence"`
}

// Trigger is what the user had asked just before a note was written.
type Trigger struct {
	TS   string `json:"ts"`
	Text string `json:"text"`
}

// Evidence counts what a note cites.
type Evidence struct {
	PRs     int  `json:"prs"`
	Tickets int  `json:"tickets"`
	Commits int  `json:"commits"`
	Paths   int  `json:"paths"`
	URLs    int  `json:"urls"`
	Dates   int  `json:"dates"`
	Why     bool `json:"why"`
}

// Provenance is where a note came from and what it rests on.
type Provenance struct {
	Origin       *Origin  `json:"origin,omitempty"`
	SessionTitle string   `json:"sessionTitle,omitempty"`
	Trigger      *Trigger `json:"trigger,omitempty"`
	// Writes are every write to the note that a transcript still shows.
	Writes   []WriteRec `json:"writes"`
	Evidence Evidence   `json:"evidence"`
	// LastDated is the latest absolute date the note itself states, capped at today; else the day it
	// was last touched.
	LastDated string `json:"lastDated"`
	// Grade A: origin, evidence and a date. B: two of them. C: one. D: none: a claim nobody can trace.
	Grade string `json:"grade"`
	// Refs is stored beside the provenance in the index.
	Refs *Refs `json:"refs,omitempty"`
}

// ProvenanceSources is what a scan knows that provenance is built from.
type ProvenanceSources struct {
	// Writes maps a file to the writes seen in transcripts, oldest first.
	Writes        map[string][]WriteRec
	SessionTitles map[string]string
	// PromptsBySession are the prompts of one session, oldest first.
	PromptsBySession func(session string) []PromptRow
	// PromptBefore is the last prompt in this project's folder at or before ts, within hours.
	PromptBefore func(ts string, hours int) *PromptRow
	// Accepted maps a file to the prompt a note came from, for a note written by accepting a proposal.
	Accepted map[string]Trigger
}

var reWhy = mustRei(`\*\*Why:?\*\*`)

// BuildProvenance joins what is known about a note's origin and evidence, and grades it.
func BuildProvenance(n Note, src ProvenanceSources, now time.Time) Provenance {
	writes := src.Writes[n.File]
	if writes == nil {
		writes = []WriteRec{}
	}
	var origin *Origin
	switch {
	case n.OriginSessionID != "":
		origin = &Origin{Session: n.OriginSessionID, Source: "frontmatter", Confidence: "recorded"}
	case len(writes) > 0:
		origin = &Origin{Session: writes[0].Session, Source: "transcript", Confidence: "recorded"}
	default:
		if src.PromptBefore != nil {
			if near := src.PromptBefore(n.Birthtime, 6); near != nil {
				origin = &Origin{Session: near.Session, Source: "history", Confidence: "inferred"}
			}
		}
	}

	// A proposal is accepted long after its session, and the session may have gone on since: the write
	// says nothing about what was asked. The decision log holds the prompt the proposal came from.
	var trigger *Trigger
	if t, ok := src.Accepted[n.File]; ok {
		trigger = &t
	}
	if origin != nil && trigger == nil && src.PromptsBySession != nil {
		prompts := src.PromptsBySession(origin.Session)
		anchor := n.Birthtime
		if len(writes) > 0 {
			anchor = writes[0].TS
		}
		var before []PromptRow
		for _, p := range prompts {
			if p.TS <= anchor {
				before = append(before, p)
			}
		}
		// Slash commands say nothing about why a note exists; take the last real ask.
		var ask *PromptRow
		for i := len(before) - 1; i >= 0; i-- {
			if !strings.HasPrefix(before[i].Text, "/") {
				ask = &before[i]
				break
			}
		}
		if ask == nil && len(before) > 0 {
			ask = &before[len(before)-1]
		}
		if ask != nil {
			trigger = &Trigger{TS: ask.TS, Text: cut(ask.Text, 240)}
		}
	}

	today := IsoDay(now)
	r := n.Refs
	ev := Evidence{
		PRs: len(
			r.PRs,
		),
		Tickets: len(r.Tickets),
		Commits: len(r.SHAs),
		Paths:   len(r.Paths),
		URLs:    len(r.URLs),
		Dates:   len(r.Dates),
		Why:     reWhy.Test(n.Body),
	}
	hasEvidence := ev.PRs+ev.Tickets+ev.Commits+ev.Paths+ev.URLs > 0 || ev.Why
	var stated []string
	for _, d := range r.Dates {
		if d <= today {
			stated = append(stated, d)
		}
	}
	dated := len(stated) > 0 || n.Modified != ""
	points := 0
	if origin != nil && origin.Confidence == "recorded" {
		points++
	}
	if hasEvidence {
		points++
	}
	if dated {
		points++
	}
	lastDated := IsoDay(MustTime(LastTouched(n)))
	if len(stated) > 0 {
		lastDated = stated[len(stated)-1]
	}
	p := Provenance{
		Origin: origin, Trigger: trigger, Writes: writes, Evidence: ev, LastDated: lastDated,
		Grade: []string{"D", "C", "B", "A"}[points],
	}
	if origin != nil {
		p.SessionTitle = src.SessionTitles[origin.Session]
	}
	return p
}
