// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// DoctorCommand checks the setup.
type DoctorCommand struct{ Meta }

func (c *DoctorCommand) Name() string     { return "doctor" }
func (c *DoctorCommand) Synopsis() string { return "Check the setup" }

func (c *DoctorCommand) Help() string {
	return helpText(`
Usage: librarian doctor

  Check what the kit needs: git and gh on the PATH, the harness's folder and
  prompt history, the machine config, the index, whether the last scan is
  late against the transcript retention, the schedule, and each project's repo.
`)
}

func (c *DoctorCommand) Run(args []string) int {
	if _, ok := c.Parse(c.Name(), nil, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	onPath := func(name string) bool { _, err := exec.LookPath(name); return err == nil }
	have := func(p string) bool { _, err := os.Stat(p); return err == nil }
	check := func(ok bool, yes, no string) {
		if ok {
			c.out("%s %s", mark(true), yes)
		} else {
			c.out("%s %s", mark(false), no)
		}
	}
	c.out("%s librarian %s", mark(true), Version)
	check(onPath("git"), "git on PATH", "git not on PATH: path and symbol checks cannot run")
	check(onPath("gh"), "gh on PATH (needed only for scan -gh)", "gh not on PATH: scan -gh will find nothing")
	check(
		have(cfg.ClaudeHome),
		"Claude home at "+librarian.Tildify(cfg.ClaudeHome),
		"no Claude home at "+librarian.Tildify(cfg.ClaudeHome),
	)
	check(
		have(filepath.Join(cfg.ClaudeHome, "history.jsonl")),
		"prompt history present",
		"no prompt history: provenance can only come from transcripts",
	)
	check(
		have(librarian.ConfigPath()),
		"machine config at "+librarian.Tildify(librarian.ConfigPath()),
		"no machine config at "+librarian.Tildify(librarian.ConfigPath())+" (optional: defaults are used)",
	)
	check(have(librarian.IndexPath(cfg)), "index at "+librarian.Tildify(cfg.DataDir), "no index yet: run 'librarian scan'")
	h := librarian.GetScanHealth(cfg, time.Now())
	c.out(
		"%s transcripts are kept %d days; scan at least that often, or session digests are lost with them",
		styles.muted.Render(nounNote),
		h.RetentionDays,
	)
	if h.LastScan != "" {
		check(
			!h.Late,
			fmt.Sprintf("last scan %d day(s) ago; %d transcript(s) not digested yet", *h.AgeDays, h.Undigested),
			h.Warning,
		)
	} else if h.Warning != "" {
		check(false, "", h.Warning)
	}
	check(
		h.LastScheduled != "",
		"a scheduled scan last ran "+stamp(h.LastScheduled)+" UTC",
		"no scheduled scan on record: 'librarian schedule' prints an entry that runs one daily",
	)
	if st, err := librarian.GetStatus(cfg, time.Time{}); err == nil {
		for _, p := range st.Projects {
			repo := librarian.ProjectRepo(cfg, p.Project)
			check(
				repo != "",
				p.Project+" -> "+repo,
				p.Project+" -> repo not found; set projects[key].repo in the machine config",
			)
		}
	}
	return 0
}
