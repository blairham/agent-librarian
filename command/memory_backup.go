// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"time"

	"github.com/blairham/agent-librarian/librarian"
)

// MemoryBackupCommand tars a project's memory folder.
type MemoryBackupCommand struct{ Meta }

func (c *MemoryBackupCommand) Name() string { return "memory backup" }
func (c *MemoryBackupCommand) Synopsis() string {
	return "Tar the project's memory folder into the data folder"
}

func (c *MemoryBackupCommand) Help() string {
	return helpText(`
Usage: librarian memory backup [options]

  Write a dated .tgz of the project's memory folder to backups/ in the data
  folder. 'decision apply' and 'proposal accept' take one by themselves.

{{general}}
`)
}

func (c *MemoryBackupCommand) Run(args []string) int {
	if _, ok := c.Parse(c.Name(), nil, args); !ok {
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
	b, err := librarian.BackupMemory(cfg, p, time.Time{})
	if err != nil {
		return c.fail(err)
	}
	if c.json {
		return c.emit(map[string]string{"backup": b})
	}
	c.out("Backup: %s", librarian.Tildify(b))
	return 0
}
