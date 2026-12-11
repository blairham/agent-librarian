// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// The palette. lipgloss drops the colour by itself when the output is not a terminal (a pipe, a file,
// an agent reading it) or NO_COLOR is set, so what scripts and agents parse stays plain.
var (
	colAccent = lipgloss.AdaptiveColor{Light: "#5A56E0", Dark: "#7D79F2"}
	colGood   = lipgloss.AdaptiveColor{Light: "#1F7A3E", Dark: "#4FC27A"}
	colWarn   = lipgloss.AdaptiveColor{Light: "#A15C00", Dark: "#E5A33A"}
	colBad    = lipgloss.AdaptiveColor{Light: "#B3261E", Dark: "#F26B5B"}
	colMuted  = lipgloss.AdaptiveColor{Light: "#6B6B76", Dark: "#8A8A96"}
)

var styles = struct {
	title, heading, accent, muted, good, warn, bad, bold lipgloss.Style
}{
	title:   lipgloss.NewStyle().Bold(true).Foreground(colAccent),
	heading: lipgloss.NewStyle().Bold(true),
	accent:  lipgloss.NewStyle().Foreground(colAccent),
	muted:   lipgloss.NewStyle().Foreground(colMuted),
	good:    lipgloss.NewStyle().Foreground(colGood),
	warn:    lipgloss.NewStyle().Foreground(colWarn),
	bad:     lipgloss.NewStyle().Foreground(colBad).Bold(true),
	bold:    lipgloss.NewStyle().Bold(true),
}

// severity colours a finding's severity, padded first so columns line up.
func severity(sev string, width int) string {
	p := pad(sev, width)
	switch sev {
	case "high":
		return styles.bad.Render(p)
	case "warn":
		return styles.warn.Render(p)
	default:
		return styles.muted.Render(p)
	}
}

// grade colours a provenance grade: A and B can be traced, D cannot.
func grade(g string) string {
	switch g {
	case "A", "B":
		return styles.good.Render(g)
	case "C":
		return styles.warn.Render(g)
	case "D":
		return styles.bad.Render(g)
	default:
		return g
	}
}

// score colours a queue score: 6 and up is read first, 4 and up is on the reading list.
func score(v float64, width int) string {
	p := pad(fmt.Sprint(v), width)
	switch {
	case v >= 6:
		return styles.bad.Render(p)
	case v >= 4:
		return styles.warn.Render(p)
	default:
		return p
	}
}

// verdict colours a draft check's verdict.
func verdict(v string, width int) string {
	p := pad(v, width)
	switch v {
	case "clear":
		return styles.good.Render(p)
	case "update-existing":
		return styles.warn.Render(p)
	case "read-first":
		return styles.accent.Render(p)
	default:
		return p
	}
}

// mark is the doctor's ok / !! column.
func mark(ok bool) string {
	if ok {
		return styles.good.Render("ok  ")
	}
	return styles.bad.Render("!!  ")
}

// renderLines styles each line of s on its own. lipgloss pads every line of a multi-line block to the
// widest one, so a long line (a PATH in a launchd plist) would trail hundreds of spaces on the rest.
func renderLines(style lipgloss.Style, s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = style.Render(l)
	}
	return strings.Join(lines, "\n")
}
