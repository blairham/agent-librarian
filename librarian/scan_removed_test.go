// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/blairham/agent-librarian/internal/testfixture"
	"github.com/blairham/agent-librarian/librarian"
)

func statusProjects(t *testing.T, cfg librarian.Config) map[string]bool {
	t.Helper()
	st, err := librarian.GetStatus(cfg, testfixture.Now)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, p := range st.Projects {
		out[p.Project] = true
	}
	return out
}

// A project whose folder is deleted must leave the index on the next scan, not linger in status.
func TestScanDropsRemovedProject(t *testing.T) {
	f := testfixture.Scanned(t)

	// Prove the instrument can fire: the project is listed before it is removed.
	if !statusProjects(t, f.Cfg)[testfixture.Project] {
		t.Fatalf("precondition: %s should be in status after the first scan", testfixture.Project)
	}

	if err := os.RemoveAll(filepath.Join(librarian.ProjectsDir(f.Cfg), testfixture.Project)); err != nil {
		t.Fatal(err)
	}
	if _, err := librarian.Scan(f.Cfg, librarian.ScanOptions{NoTranscripts: true, Now: testfixture.Now}); err != nil {
		t.Fatal(err)
	}
	if statusProjects(t, f.Cfg)[testfixture.Project] {
		t.Errorf("%s: folder removed, but status still lists it after a rescan", testfixture.Project)
	}
}
