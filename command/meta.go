// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/hashicorp/cli"
	flags "github.com/jessevdk/go-flags"

	"github.com/blairham/agent-librarian/librarian"
)

// Meta is embedded in every command: the UI, the streams, and the general options every command takes.
type Meta struct {
	Ui cli.Ui

	// In is where a command reads a draft or a batch given as "-".
	In io.Reader

	// General options, set by Parse.
	json    bool
	project string

	cfg    librarian.Config
	loaded bool
}

// GeneralOptions are accepted by every command.
type GeneralOptions struct {
	JSON    bool   `long:"json"`
	Project string `long:"project"`
}

// generalOptionsUsage is the help block for the general options.
func generalOptionsUsage() string {
	return `
  -json
    Emit machine-readable JSON instead of text.

  -project=<key>
    The Claude project to act on: its key, or a unique part of it such as the
    repo name. Defaults to the project with the most notes.`
}

// Parse reads the general options and the command's own into opts (nil when it has none). It returns
// the positional arguments, and false when parsing failed and the error has been printed.
func (m *Meta) Parse(name string, opts any, args []string) ([]string, bool) {
	var general GeneralOptions
	p := flags.NewNamedParser("librarian "+name, flags.PassDoubleDash)
	if _, err := p.AddGroup("General Options", "", &general); err != nil {
		m.Ui.Error(err.Error())
		return nil, false
	}
	if opts != nil {
		if _, err := p.AddGroup("Options", "", opts); err != nil {
			m.Ui.Error(err.Error())
			return nil, false
		}
	}
	rest, err := p.ParseArgs(normaliseFlags(args))
	if err != nil {
		m.Ui.Error(fmt.Sprintf("Error parsing flags: %v", err))
		m.Ui.Error(fmt.Sprintf("Run 'librarian %s -help' for the options.", name))
		return nil, false
	}
	m.json, m.project = general.JSON, general.Project
	return rest, true
}

// normaliseFlags accepts Nomad's single-dash long options (-json, -project=x) as well as --json.
func normaliseFlags(args []string) []string {
	out := make([]string, 0, len(args))
	for i, a := range args {
		if a == "--" {
			return append(out, args[i:]...)
		}
		if len(a) > 2 && a[0] == '-' && a[1] != '-' {
			a = "-" + a
		}
		out = append(out, a)
	}
	return out
}

// Config loads the machine config once.
func (m *Meta) Config() (librarian.Config, error) {
	if !m.loaded {
		cfg, err := librarian.LoadConfig()
		if err != nil {
			return cfg, err
		}
		m.cfg, m.loaded = cfg, true
	}
	return m.cfg, nil
}

// Project resolves -project, or picks the project with the most notes.
func (m *Meta) Project() (string, error) {
	cfg, err := m.Config()
	if err != nil {
		return "", err
	}
	return librarian.DefaultProject(cfg, m.project)
}

// ProjectIfGiven resolves -project only when it was given.
func (m *Meta) ProjectIfGiven() (string, error) {
	if m.project == "" {
		return "", nil
	}
	return m.Project()
}

// fail prints an error the way every command does and returns the exit code.
func (m *Meta) fail(err error) int {
	m.Ui.Error("Error: " + err.Error())
	return 1
}

// usage prints a wrong-arguments error with the command's usage line.
func (m *Meta) usage(c cli.Command, msg string) int {
	m.Ui.Error(msg)
	m.Ui.Error(commandErrorText(c))
	return 1
}

// commandErrorText points at the help, as Nomad does.
func commandErrorText(c cli.Command) string {
	if n, ok := c.(interface{ Name() string }); ok {
		return fmt.Sprintf("For additional help try 'librarian %s -help'", n.Name())
	}
	return "For additional help try 'librarian -help'"
}

// out prints lines.
func (m *Meta) out(format string, a ...any) { m.Ui.Output(fmt.Sprintf(format, a...)) }

// emit prints v as indented JSON and returns the exit code.
func (m *Meta) emit(v any) int {
	m.Ui.Output(librarian.MarshalIndent(v))
	return 0
}

// readInput reads a file, or standard input for "-".
func (m *Meta) readInput(src string) (string, error) {
	if src == "-" {
		in := m.In
		if in == nil {
			in = os.Stdin
		}
		b, err := io.ReadAll(in)
		return string(b), err
	}
	b, err := os.ReadFile(src) //nolint:gosec // a file the user names
	return string(b), err
}

// errUsage marks wrong arguments.
var errUsage = errors.New("wrong arguments")

func pad(v any, n int) string {
	str := fmt.Sprint(v)
	if w := len([]rune(str)); w < n {
		return str + strings.Repeat(" ", n-w)
	}
	return str
}

func cut(str string, n int) string {
	r := []rune(str)
	if len(r) <= n {
		return str
	}
	return string(r[:n])
}

func stamp(str string) string { return strings.Replace(cut(str, 16), "T", " ", 1) }

func oneLine(str string) string { return strings.Join(strings.Fields(str), " ") }

func orDefault(str, d string) string {
	if str == "" {
		return d
	}
	return str
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func str(v any) string {
	if x, ok := v.(string); ok {
		return x
	}
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func itoa(n int) string { return fmt.Sprint(n) }
