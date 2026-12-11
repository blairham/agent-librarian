// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"os"
	"syscall"
	"time"
)

// birthTime is when the file was created, or its mtime where the filesystem does not say.
func birthTime(st os.FileInfo) time.Time {
	if s, ok := st.Sys().(*syscall.Stat_t); ok && s.Birthtimespec.Sec > 0 {
		return time.Unix(s.Birthtimespec.Sec, s.Birthtimespec.Nsec)
	}
	return st.ModTime()
}
