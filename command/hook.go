// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"encoding/json"
	"io"
	"os"
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// HookCommand is the write-time hook the harness runs before it writes a file.
type HookCommand struct{ Meta }

func (c *HookCommand) Name() string { return "hook" }
func (c *HookCommand) Synopsis() string {
	return "The write-time hook: advice on a memory write, never a block"
}

func (c *HookCommand) Help() string {
	return helpText(`
Usage: librarian hook < <PreToolUse event>

  Run by the harness before it writes a file (a PreToolUse hook on Write and
  Edit). When the file is a memory note, the draft check runs on the new text
  and its advice is handed back as added context. It never blocks: the exit
  code is always 0, and on any error it prints nothing. 'librarian install'
  prints the settings entry that registers it.
`)
}

// Run never fails a write: any error is swallowed and the exit code is 0.
func (c *HookCommand) Run([]string) int {
	started := time.Now()
	defer func() { _ = recover() }() // Advice that cannot be given is not given.
	in := c.In
	if in == nil {
		in = os.Stdin
	}
	cfg, err := c.Config()
	if err != nil {
		return 0
	}
	b, err := io.ReadAll(in)
	if err != nil {
		return 0
	}
	var input librarian.HookInput
	if json.Unmarshal(b, &input) != nil {
		return 0
	}
	res, err := librarian.MemoryWriteAdvice(cfg, input, time.Now())
	if err != nil {
		return 0
	}
	_ = librarian.LogFiring(cfg, res, time.Since(started), time.Now())
	if out := librarian.HookOutput(res); out != "" {
		c.Ui.Output(out)
	}
	return 0
}
