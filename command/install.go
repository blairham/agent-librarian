// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	agentlibrarian "github.com/blairham/agent-librarian"
	"github.com/blairham/agent-librarian/librarian"
)

// InstallCommand puts the kit to work on this machine.
type InstallCommand struct{ Meta }

// InstallOptions are install's own options.
type InstallOptions struct {
	DryRun    bool `long:"dry-run"`
	Uninstall bool `long:"uninstall"`
}

func (c *InstallCommand) Name() string { return "install" }
func (c *InstallCommand) Synopsis() string {
	return "Put the skill in place; print the hook and MCP settings"
}

func (c *InstallCommand) Help() string {
	return helpText(`
Usage: librarian install [options]

  Safe to run twice. Writes into the harness's folder and registers nothing:
  the librarian skill, the librarian-reader subagent and the /librarian-pass
  command, and an empty machine config if there is none. A file already there
  that this kit did not write is left alone. The MCP server, the write-time hook and the schedule change the
  harness or the machine, so the entries to add are printed, not written.

Install Options:

  -dry-run
    Say what would be written and write nothing.

  -uninstall
    Remove the skill, subagent and command if they are this version's.
    Settings and data are kept.
`)
}

func (c *InstallCommand) Run(args []string) int {
	var opts InstallOptions
	if _, ok := c.Parse(c.Name(), &opts, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	if err := c.install(cfg, opts); err != nil {
		return c.fail(err)
	}
	return 0
}

func (c *InstallCommand) say(markText, text string) {
	m := pad(markText, 7)
	switch markText {
	case "done", "ok":
		m = styles.good.Render(m)
	case "STOP":
		m = styles.bad.Render(m)
	case "would", "skip", nounNote, "kept":
		m = styles.muted.Render(m)
	}
	c.out("%s %s", m, text)
}

func (c *InstallCommand) act(dry bool, text string, fn func() error) error {
	if dry {
		c.say("would", text)
		return nil
	}
	if err := fn(); err != nil {
		return err
	}
	c.say("done", text)
	return nil
}

func (c *InstallCommand) install(cfg librarian.Config, opts InstallOptions) error {
	if err := c.installAssets(cfg, opts); err != nil {
		return err
	}
	config := librarian.ConfigPath()
	if opts.Uninstall {
		c.say(
			"kept",
			librarian.Tildify(
				config,
			)+" and "+librarian.Tildify(
				cfg.DataDir,
			)+" hold your settings and data; delete them yourself if you mean to",
		)
		c.say(
			nounNote,
			"if you added the write-time hook or the schedule, remove them yourself: the hook entries that run 'librarian hook' in "+
				librarian.Tildify(
					filepath.Join(cfg.ClaudeHome, "settings.json"),
				)+", and the entry from 'librarian schedule'",
		)
		return nil
	}
	if _, err := os.Stat(config); err == nil {
		c.say("ok", "machine config at "+librarian.Tildify(config))
	} else if err := c.act(opts.DryRun, "write an empty machine config at "+librarian.Tildify(config), func() error {
		if err := os.MkdirAll(filepath.Dir(config), 0o750); err != nil {
			return err
		}
		empty := librarian.MarshalIndent(
			map[string]any{"projects": map[string]any{}, "scriptDirs": []any{}, "intents": []any{}},
		)
		return os.WriteFile(config, []byte(empty+"\n"), 0o600)
	}); err != nil {
		return err
	}
	c.printNext(cfg)
	return nil
}

// installAssets writes the skill, the reader subagent and the slash command. A file that is already this
// version is left alone, an older copy of it is updated, and anything else at that path is not touched.
func (c *InstallCommand) installAssets(cfg librarian.Config, opts InstallOptions) error {
	for _, a := range agentlibrarian.Installed {
		if err := c.installAsset(cfg, opts, a); err != nil {
			return err
		}
	}
	return nil
}

func (c *InstallCommand) installAsset(cfg librarian.Config, opts InstallOptions, a agentlibrarian.Asset) error {
	want, err := fs.ReadFile(agentlibrarian.Assets, a.Source)
	if err != nil {
		return err
	}
	target := filepath.Join(cfg.ClaudeHome, a.Target)
	// The skill is a folder of its own; the subagent and the command are single files.
	owned := target
	if filepath.Base(target) == "SKILL.md" {
		owned = filepath.Dir(target)
	}
	have, readErr := os.ReadFile(target) //nolint:gosec // the harness's own folder
	_, ownedErr := os.Lstat(owned)
	ours := readErr == nil && bytes.Equal(have, want)
	write := func() error {
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return err
		}
		return os.WriteFile(target, want, 0o600)
	}
	shown := librarian.Tildify(target)
	switch {
	case opts.Uninstall && ours:
		return c.act(opts.DryRun, "remove "+librarian.Tildify(owned), func() error { return os.RemoveAll(owned) })
	case opts.Uninstall:
		c.say("skip", librarian.Tildify(owned)+" is not this version's; left as it is")
	case ours:
		c.say("ok", shown+" is up to date")
	case readErr == nil && strings.Contains(string(have), a.Marker):
		// An older copy of this kit's file: refresh it.
		return c.act(opts.DryRun, "update "+shown, write)
	case ownedErr == nil || !errors.Is(ownedErr, os.ErrNotExist):
		c.say("STOP", librarian.Tildify(owned)+" exists and is not this kit's. Move it away and run again.")
	default:
		return c.act(opts.DryRun, "write "+shown, write)
	}
	return nil
}

func (c *InstallCommand) printNext(cfg librarian.Config) {
	rt := librarian.StableRuntime("", "")
	if _, err := exec.LookPath("librarian"); err != nil {
		c.say(nounNote, "'librarian' is not on your PATH; the entries below use the full path to this binary")
	}
	var hook []string
	for _, l := range strings.Split(librarian.MarshalIndent(librarian.HookConfig(cfg, rt.Path)), "\n") {
		hook = append(hook, "  "+l)
	}
	h := styles.heading.Render
	c.out("\n%s", h("Next:"))
	c.out("  librarian doctor            check the setup")
	c.out("  librarian scan -gh          build the index (-gh looks up pull-request states; leave it out to stay offline)")
	c.out("  librarian audit             write the first report")
	c.out(
		"  /librarian-pass [project]   in a Claude session: read the reading list, rule on each note, stop before any change",
	)
	c.out("\n%s For harnesses that cannot run shell commands, this registers the read-only MCP server for", h("Optional:"))
	c.out("your user. It is printed and not run, because it changes your harness configuration:")
	c.out("  claude mcp add --scope user librarian -- %s mcp", rt.Path)
	c.out("\n%s Check every memory note against the notes on file at the moment a session writes it. The", h("Optional:"))
	c.out("hook only advises, never blocks a write, and starts only for files in a memory folder. Merge this")
	c.out(
		"into the \"hooks\" object of %s (printed, not written):",
		librarian.Tildify(filepath.Join(cfg.ClaudeHome, "settings.json")),
	)
	c.out("%s", strings.Join(hook, "\n"))
	if rt.Pinned {
		c.out("%s", styles.warn.Render(librarian.RuntimePinned))
	}
	c.out(
		"\n%s Let the machine scan every day, so session evidence is digested before the harness deletes it:",
		h("Optional:"),
	)
	c.out("  librarian schedule")
}
