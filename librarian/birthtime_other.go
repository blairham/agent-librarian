//go:build !darwin

package librarian

import (
	"os"
	"time"
)

// birthTime is when the file was created. Not every platform says, so this falls back to the mtime.
func birthTime(st os.FileInfo) time.Time { return st.ModTime() }
