// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/blairham/agent-librarian/librarian"
)

// TUICommand browses the reading list in the terminal.
type TUICommand struct{ Meta }

// TUIOptions are tui's own options.
type TUIOptions struct {
	Top int `long:"top" default:"200"`
}

func (c *TUICommand) Name() string     { return "tui" }
func (c *TUICommand) Synopsis() string { return "Browse the reading list in the terminal" }

func (c *TUICommand) Help() string {
	return helpText(`
Usage: librarian tui [options]

  Browse the reading list: the notes on the left, most suspect first, and the
  selected note with everything known about it on the right. Read-only; rule
  on a note with 'librarian decision log'.

  Keys: up/down or j/k move, pgup/pgdn page, enter shows the note's text,
  q quits.

{{general}}

TUI Options:

  -top=<n>
    How many notes to load. Defaults to 200.
`)
}

func (c *TUICommand) Run(args []string) int {
	var opts TUIOptions
	if _, ok := c.Parse(c.Name(), &opts, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	p, err := c.Project()
	if err != nil {
		return c.fail(err)
	}
	items, err := librarian.Queue(cfg, librarian.QueueOptions{Project: p, Top: opts.Top})
	if err != nil {
		return c.fail(err)
	}
	if len(items) == 0 {
		c.out("The reading list of %s is empty.", p)
		return 0
	}
	m := &browser{cfg: cfg, project: p, items: items, notes: map[string]*librarian.NoteInfo{}}
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		return c.fail(err)
	}
	return 0
}

// browser is the bubbletea model: a list of queue items and the selected note's details.
type browser struct {
	cfg      librarian.Config
	project  string
	items    []librarian.QueueItem
	notes    map[string]*librarian.NoteInfo
	cursor   int
	offset   int
	showBody bool
	scroll   int
	width    int
	height   int
	err      error
}

func (b *browser) Init() tea.Cmd { return nil }

func (b *browser) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		b.width, b.height = msg.Width, msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c", "esc":
			return b, tea.Quit
		case "up", "k":
			b.move(-1)
		case "down", "j":
			b.move(1)
		case "pgup":
			b.move(-b.listHeight())
		case "pgdown":
			b.move(b.listHeight())
		case "home", "g":
			b.move(-len(b.items))
		case "end", "G":
			b.move(len(b.items))
		case "enter", " ":
			b.showBody = !b.showBody
			b.scroll = 0
		case "J", "ctrl+d":
			b.scroll += 5
		case "K", "ctrl+u":
			b.scroll = max(0, b.scroll-5)
		}
	}
	return b, nil
}

func (b *browser) move(d int) {
	b.cursor = max(0, min(len(b.items)-1, b.cursor+d))
	h := b.listHeight()
	if b.cursor < b.offset {
		b.offset = b.cursor
	}
	if b.cursor >= b.offset+h {
		b.offset = b.cursor - h + 1
	}
	b.scroll = 0
}

func (b *browser) listHeight() int { return max(1, b.height-4) }

func (b *browser) note() *librarian.NoteInfo {
	it := b.items[b.cursor]
	if n, ok := b.notes[it.File]; ok {
		return n
	}
	n, err := librarian.GetNoteInfo(b.cfg, it.File, it.Project, time.Time{})
	if err != nil {
		b.err = err
	}
	b.notes[it.File] = n
	return n
}

func (b *browser) View() string {
	if b.width == 0 {
		return "loading…"
	}
	listWidth := min(48, b.width/3)
	detailWidth := b.width - listWidth - 3
	h := b.listHeight()

	var rows []string
	for i := b.offset; i < len(b.items) && i < b.offset+h; i++ {
		it := b.items[i]
		line := fmt.Sprintf("%s %s", score(it.Score, 4), cut(it.File, listWidth-6))
		if i == b.cursor {
			line = lipgloss.NewStyle().
				Reverse(true).
				Width(listWidth).
				Render(fmt.Sprintf("%-4v %s", it.Score, cut(it.File, listWidth-6)))
		}
		rows = append(rows, line)
	}
	list := lipgloss.NewStyle().Width(listWidth).Height(h).Render(strings.Join(rows, "\n"))

	detail := ""
	if n := b.note(); n != nil {
		detail = renderNote(n, b.showBody)
	} else if b.err != nil {
		detail = styles.bad.Render(b.err.Error())
	}
	lines := strings.Split(lipgloss.NewStyle().Width(detailWidth).Render(detail), "\n")
	start := min(b.scroll, max(0, len(lines)-1))
	lines = lines[start:min(len(lines), start+h)]
	right := lipgloss.NewStyle().Width(detailWidth).Height(h).Render(strings.Join(lines, "\n"))

	border := lipgloss.NewStyle().Foreground(colMuted).Render(strings.TrimRight(strings.Repeat("│\n", h), "\n"))
	header := styles.title.Render(
		"librarian",
	) + styles.muted.Render(
		fmt.Sprintf("  %s · %d notes on the reading list", b.project, len(b.items)),
	)
	footer := styles.muted.Render("↑/↓ j/k move · enter text · J/K scroll · q quit")
	return lipgloss.JoinVertical(
		lipgloss.Left,
		header,
		"",
		lipgloss.JoinHorizontal(lipgloss.Top, list, " ", border, " ", right),
		footer,
	)
}
