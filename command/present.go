// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"

	"github.com/blairham/agent-librarian/librarian"
)

// projectLabels names each project by its repo rather than by the harness's folder key
// ("-Users-me-code-acme-api" becomes "acme/api"). The folder every repo shares is left out, so the
// labels are as short as they can be and still tell projects apart. A project whose repo cannot be
// found keeps its key, less the home folder.
func projectLabels(cfg librarian.Config, keys []string) map[string]string {
	paths := map[string]string{}
	for _, k := range keys {
		if repo := librarian.ProjectRepo(cfg, k); repo != "" {
			paths[k] = repo
		}
	}
	common := ""
	first := true
	for _, p := range paths {
		dir := filepath.Dir(p)
		if first {
			common, first = dir, false
			continue
		}
		for common != "/" && common != "." && !strings.HasPrefix(p+"/", common+"/") {
			common = filepath.Dir(common)
		}
	}
	// A project with no repo on disk is named from its key, less the part every repo shares.
	keyPrefix := keyOf(librarian.Home()) + "-"
	if len(paths) > 1 && common != "/" && common != "." {
		keyPrefix = keyOf(common) + "-"
	}
	labels := map[string]string{}
	for _, k := range keys {
		p, ok := paths[k]
		switch {
		case !ok:
			labels[k] = strings.TrimPrefix(k, keyPrefix)
		case len(paths) == 1 || common == "/" || common == ".":
			labels[k] = librarian.Tildify(p)
		default:
			labels[k] = strings.TrimPrefix(p, common+"/")
		}
		if labels[k] == "" {
			labels[k] = k
		}
	}
	return labels
}

// keyOf is the harness's folder key for a path: every "/" and "." turned into "-".
func keyOf(path string) string { return strings.NewReplacer("/", "-", ".", "-").Replace(path) }

// grid is a borderless table with a rule under its header. Columns listed in right are right-aligned.
// lipgloss measures cells without their colour codes, so styled cells still line up.
func grid(headers []string, rows [][]string, right ...int) string {
	alignRight := map[int]bool{}
	for _, c := range right {
		alignRight[c] = true
	}
	t := table.New().
		Border(lipgloss.NormalBorder()).
		BorderTop(false).BorderBottom(false).BorderLeft(false).BorderRight(false).
		BorderColumn(false).BorderHeader(true).
		BorderStyle(styles.muted).
		Headers(headers...).
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			s := lipgloss.NewStyle()
			if col < len(headers)-1 {
				s = s.PaddingRight(2)
			}
			if row == table.HeaderRow {
				s = s.Bold(true).Foreground(colMuted)
			}
			if alignRight[col] {
				s = s.Align(lipgloss.Right)
			}
			return s
		})
	// The last column is padded to its widest cell; drop that, so a line ends where its text does.
	lines := strings.Split(t.Render(), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
}

// num writes a count with thousands separators.
func num(n int) string {
	s := fmt.Sprint(n)
	if n < 0 {
		return "-" + num(-n)
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// plural writes "1 note" and "2 notes".
func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return num(n) + " " + one + "s"
}

// dimZero greys out a zero, so the numbers that matter stand out.
func dimZero(n int) string {
	if n == 0 {
		return styles.muted.Render("0")
	}
	return num(n)
}

// checkStyle colours a check by how much it counts: on trial or context is muted, heavy checks warn.
func checkStyle(check string) lipgloss.Style {
	switch {
	case librarian.OnTrial[check]:
		return styles.muted
	case librarian.FixedWeights[check] >= 2:
		return styles.warn
	default:
		return lipgloss.NewStyle()
	}
}
