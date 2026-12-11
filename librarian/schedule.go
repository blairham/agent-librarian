// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// ScheduleLabel is the name the schedule entry is registered under. One per machine and user.
const ScheduleLabel = "agent-librarian.scan"

// ScheduleOptions shapes the printed schedule entry.
type ScheduleOptions struct {
	// At is the local time of day, "HH:MM".
	At string
	// Format is "launchd" or "cron"; by default launchd on macOS and cron elsewhere.
	Format string
	// Binary, Platform and Env are overridable so the output can be tested.
	Binary   string
	Platform string
	Env      map[string]string
}

// Schedule is an entry that runs an offline scan every day.
type Schedule struct {
	Format string `json:"format"`
	// Entry is the text to install: a property list, or one crontab line.
	Entry string `json:"entry"`
	// Log is where the scheduled scan's own output goes.
	Log string `json:"log"`
	// RuntimePinned: the binary's path names a version and no lasting path leads to the same file; the
	// entry stops working when that version is removed.
	RuntimePinned bool     `json:"runtimePinned"`
	Install       []string `json:"install"`
	Remove        []string `json:"remove"`
}

var (
	reClock   = mustRe(`^([01]?\d|2[0-3]):([0-5]\d)$`)
	reShSafe  = mustRe(`^[\w@%+=:,./-]+$`)
	xmlEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
)

func shQuote(s string) string {
	if reShSafe.Test(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func environ() map[string]string {
	out := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			out[k] = v
		}
	}
	return out
}

type envVar struct{ k, v string }

// jobEnv: a scheduler starts jobs with almost no environment. The scan calls `git`, so it gets the
// folders of the shell this was printed from, and the kit's own overrides if any are set.
func jobEnv(env map[string]string, binary string) []envVar {
	path := env["PATH"]
	if path == "" {
		path = "/usr/local/bin:/usr/bin:/bin"
	}
	dirs := append([]string{filepath.Dir(binary)}, filepath.SplitList(path)...)
	var kept []string
	for _, d := range uniqStrings(dirs) {
		if d != "" && !strings.Contains(d, "node_modules") && exists(d) {
			kept = append(kept, d)
		}
	}
	out := []envVar{{"PATH", strings.Join(kept, string(os.PathListSeparator))}}
	var keys []string
	for k, v := range env {
		if strings.HasPrefix(k, "AGENT_LIBRARIAN_") && v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, envVar{k, env[k]})
	}
	return out
}

// ScheduleEntry prints the entry that runs an offline, incremental scan once a day. It is printed,
// never installed.
func ScheduleEntry(cfg Config, opts ScheduleOptions) (Schedule, error) {
	at := orDefault(opts.At, "12:30")
	m := reClock.Find(at)
	if m == nil {
		return Schedule{}, fmt.Errorf(`cannot read the time "%s"; give it as HH:MM, for example 12:30`, at)
	}
	var hour, minute int
	_, _ = fmt.Sscan(m[1], &hour)
	_, _ = fmt.Sscan(m[2], &minute)
	rt := Runtime{Path: opts.Binary}
	if opts.Binary == "" {
		rt = StableRuntime("", "")
	}
	platform := orDefault(opts.Platform, runtime.GOOS)
	format := opts.Format
	if format == "" {
		format = "cron"
		if platform == "darwin" {
			format = "launchd"
		}
	}
	if format != "launchd" && format != "cron" {
		return Schedule{}, fmt.Errorf(`unknown schedule format "%s"; use launchd or cron`, format)
	}
	env := opts.Env
	if env == nil {
		env = environ()
	}
	vars := jobEnv(env, rt.Path)
	log := filepath.Join(cfg.DataDir, "scan-schedule.log")
	args := []string{rt.Path, "scan", "--scheduled"}

	if format == "cron" {
		var vs, as []string
		for _, v := range vars {
			vs = append(vs, v.k+"="+shQuote(v.v))
		}
		for _, a := range args {
			as = append(as, shQuote(a))
		}
		// In a crontab a bare percent sign ends the command.
		line := strings.ReplaceAll(
			fmt.Sprintf(
				"%d %d * * * %s %s >> %s 2>&1",
				minute,
				hour,
				strings.Join(vs, " "),
				strings.Join(as, " "),
				shQuote(log),
			),
			"%",
			`\%`,
		)
		return Schedule{
			Format: format, Entry: line, Log: log, RuntimePinned: rt.Pinned,
			Install: []string{"(crontab -l 2>/dev/null; librarian schedule --print --format cron) | crontab -"},
			Remove:  []string{"crontab -e    # and delete the line that ends in `scan --scheduled …`"},
		}, nil
	}

	plist := "~/Library/LaunchAgents/" + ScheduleLabel + ".plist"
	var argLines, envLines []string
	for _, a := range args {
		argLines = append(argLines, "    <string>"+xmlEscape.Replace(a)+"</string>")
	}
	for _, v := range vars {
		envLines = append(
			envLines,
			"    <key>"+xmlEscape.Replace(v.k)+"</key>\n    <string>"+xmlEscape.Replace(v.v)+"</string>",
		)
	}
	entry := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>` + ScheduleLabel + `</string>
  <key>ProgramArguments</key>
  <array>
` + strings.Join(argLines, "\n") + `
  </array>
  <key>StartCalendarInterval</key>
  <dict>
    <key>Hour</key>
    <integer>` + fmt.Sprint(hour) + `</integer>
    <key>Minute</key>
    <integer>` + fmt.Sprint(minute) + `</integer>
  </dict>
  <key>EnvironmentVariables</key>
  <dict>
` + strings.Join(envLines, "\n") + `
  </dict>
  <key>StandardOutPath</key>
  <string>` + xmlEscape.Replace(log) + `</string>
  <key>StandardErrorPath</key>
  <string>` + xmlEscape.Replace(log) + `</string>
  <key>ProcessType</key>
  <string>Background</string>
</dict>
</plist>`
	return Schedule{
		Format: format, Entry: entry, Log: log, RuntimePinned: rt.Pinned,
		Install: []string{
			"librarian schedule --print > " + plist,
			"launchctl bootstrap gui/$(id -u) " + plist,
			"launchctl kickstart gui/$(id -u)/" + ScheduleLabel + "    # optional: run it once now",
		},
		Remove: []string{"launchctl bootout gui/$(id -u)/" + ScheduleLabel, "rm " + plist},
	}, nil
}
