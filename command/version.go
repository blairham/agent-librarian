// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

// VersionCommand prints the version.
type VersionCommand struct{ Meta }

func (c *VersionCommand) Name() string     { return "version" }
func (c *VersionCommand) Synopsis() string { return "Print the version" }
func (c *VersionCommand) Help() string     { return "Usage: librarian version" }

func (c *VersionCommand) Run([]string) int {
	c.Ui.Output("librarian " + Version)
	return 0
}
