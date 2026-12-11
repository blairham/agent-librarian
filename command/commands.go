// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package command is the librarian command line, laid out as Nomad's is: one type per command, each
// embedding Meta, gathered by Commands into a hashicorp/cli factory. Commands are `noun verb`; a bare
// noun prints the help of its verbs. The flat names of the original kit (decide, flag, recall, …) are
// gone; a plural noun ("tools list") is read as the singular.
package command

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/hashicorp/cli"
)

// Command names that other code refers to by value.
const (
	nounNote   = "note"
	nounStatus = "status"
)

// Version is stamped via -ldflags at build time.
var Version = "dev"

// Commands returns every command by name.
func Commands(meta Meta) map[string]cli.CommandFactory {
	m := func() Meta { return meta }
	all := map[string]cli.CommandFactory{
		// Top level: the things done most.
		nounStatus: func() (cli.Command, error) { return &StatusCommand{Meta: m()}, nil },
		"scan":     func() (cli.Command, error) { return &ScanCommand{Meta: m()}, nil },
		"audit":    func() (cli.Command, error) { return &AuditCommand{Meta: m()}, nil },
		"sources":  func() (cli.Command, error) { return &SourcesCommand{Meta: m()}, nil },
		"schedule": func() (cli.Command, error) { return &ScheduleCommand{Meta: m()}, nil },
		"tui":      func() (cli.Command, error) { return &TUICommand{Meta: m()}, nil },
		"doctor":   func() (cli.Command, error) { return &DoctorCommand{Meta: m()}, nil },
		"install":  func() (cli.Command, error) { return &InstallCommand{Meta: m()}, nil },
		"mcp":      func() (cli.Command, error) { return &MCPCommand{Meta: m()}, nil },
		"hook":     func() (cli.Command, error) { return &HookCommand{Meta: m()}, nil },
		"version":  func() (cli.Command, error) { return &VersionCommand{Meta: m()}, nil },

		nounNote:       func() (cli.Command, error) { return &NoteCommand{Meta: m()}, nil },
		"note list":    func() (cli.Command, error) { return &NoteListCommand{Meta: m()}, nil },
		"note show":    func() (cli.Command, error) { return &NoteShowCommand{Meta: m()}, nil },
		"note search":  func() (cli.Command, error) { return &NoteSearchCommand{Meta: m()}, nil },
		"note check":   func() (cli.Command, error) { return &NoteCheckCommand{Meta: m()}, nil },
		"note flag":    func() (cli.Command, error) { return &NoteFlagCommand{Meta: m()}, nil },
		"note unflag":  func() (cli.Command, error) { return &NoteUnflagCommand{Meta: m()}, nil },
		"note restore": func() (cli.Command, error) { return &NoteRestoreCommand{Meta: m()}, nil },
		"note relink":  func() (cli.Command, error) { return &NoteRelinkCommand{Meta: m()}, nil },

		"memory":        func() (cli.Command, error) { return &MemoryCommand{Meta: m()}, nil },
		"memory backup": func() (cli.Command, error) { return &MemoryBackupCommand{Meta: m()}, nil },

		"decision":           func() (cli.Command, error) { return &DecisionCommand{Meta: m()}, nil },
		"decision log":       func() (cli.Command, error) { return &DecisionLogCommand{Meta: m()}, nil },
		"decision pending":   func() (cli.Command, error) { return &DecisionPendingCommand{Meta: m()}, nil },
		"decision apply":     func() (cli.Command, error) { return &DecisionApplyCommand{Meta: m()}, nil },
		"decision backfill":  func() (cli.Command, error) { return &DecisionBackfillCommand{Meta: m()}, nil },
		"decision precision": func() (cli.Command, error) { return &DecisionPrecisionCommand{Meta: m()}, nil },

		"proposal":            func() (cli.Command, error) { return &ProposalCommand{Meta: m()}, nil },
		"proposal candidates": func() (cli.Command, error) { return &ProposalCandidatesCommand{Meta: m()}, nil },
		"proposal stage":      func() (cli.Command, error) { return &ProposalStageCommand{Meta: m()}, nil },
		"proposal list":       func() (cli.Command, error) { return &ProposalListCommand{Meta: m()}, nil },
		"proposal accept":     func() (cli.Command, error) { return &ProposalAcceptCommand{Meta: m()}, nil },
		"proposal reject":     func() (cli.Command, error) { return &ProposalRejectCommand{Meta: m()}, nil },

		"session":         func() (cli.Command, error) { return &SessionCommand{Meta: m()}, nil },
		"session search":  func() (cli.Command, error) { return &SessionSearchCommand{Meta: m()}, nil },
		"session unsaved": func() (cli.Command, error) { return &SessionUnsavedCommand{Meta: m()}, nil },

		"tool":         func() (cli.Command, error) { return &ToolCommand{Meta: m()}, nil },
		"tool list":    func() (cli.Command, error) { return &ToolListCommand{Meta: m()}, nil },
		"tool summary": func() (cli.Command, error) { return &ToolSummaryCommand{Meta: m()}, nil },
	}
	return all
}

// Run runs the command line with the process's streams and returns the exit code.
func Run(args []string) int { return RunCustom(args, os.Stdin, os.Stdout, os.Stderr) }

// RunCustom runs the command line with the given streams. Tests use it.
func RunCustom(args []string, in io.Reader, out, errOut io.Writer) int {
	meta := Meta{Ui: &cli.BasicUi{Reader: in, Writer: out, ErrorWriter: errOut}, In: in}
	commands := Commands(meta)
	args = pluralNoun(args, commands)
	c := &cli.CLI{
		Name:        "librarian",
		Version:     Version,
		Args:        args,
		Commands:    commands,
		HelpFunc:    helpFunc(),
		HelpWriter:  out,
		ErrorWriter: errOut,
	}
	code, err := c.Run()
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "Error executing CLI: %s\n", err)
		return 1
	}
	return code
}

var commonCommands = []string{nounStatus, "scan", "audit", nounNote, "decision", "proposal", "tool", "tui"}

// helpFunc lists the common commands first, then the rest, as Nomad does. Subcommands show in their
// parent's help.
func helpFunc() cli.HelpFunc {
	return func(commands map[string]cli.CommandFactory) string {
		var b strings.Builder
		b.WriteString("Usage: librarian [-version] [-help] <command> [args]\n\n")
		b.WriteString(styles.title.Render("librarian") + ": memory hygiene and a tool catalog for coding agents.\n")
		list := func(title string, names []string) {
			b.WriteString("\n" + styles.heading.Render(title) + ":\n")
			width := 0
			for _, n := range names {
				width = max(width, len(n))
			}
			for _, n := range names {
				f, ok := commands[n]
				if !ok {
					continue
				}
				c, err := f()
				if err != nil {
					continue
				}
				fmt.Fprintf(&b, "    %s    %s\n", styles.accent.Render(pad(n, width)), c.Synopsis())
			}
		}
		common := map[string]bool{}
		for _, n := range commonCommands {
			common[n] = true
		}
		var other []string
		for n := range commands {
			if !common[n] && !strings.Contains(n, " ") {
				other = append(other, n)
			}
		}
		sort.Strings(other)
		list("Common commands", commonCommands)
		list("Other commands", other)
		b.WriteString("\nEvery command takes -json and -project=<key>; 'librarian <command> -help' shows its options.\n")
		return b.String()
	}
}

// helpText trims a command's help and adds the general options block where the text asks for it.
func helpText(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "{{general}}", "General Options:\n"+generalOptionsUsage()))
}

// pluralNoun reads a plural noun as the singular: "tools list" is "tool list", "notes" is "note".
func pluralNoun(args []string, commands map[string]cli.CommandFactory) []string {
	if len(args) == 0 || !strings.HasSuffix(args[0], "s") {
		return args
	}
	noun := strings.TrimSuffix(args[0], "s")
	if _, ok := commands[noun]; !ok {
		return args
	}
	if _, isCommand := commands[args[0]]; isCommand {
		return args
	}
	return append([]string{noun}, args[1:]...)
}
