// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/blairham/agent-librarian/librarian"
)

// Every parser here reads text some session or person wrote: a note's frontmatter and body, a shell
// command from a transcript, a prompt. None may panic on any input.

func FuzzParseFrontmatter(f *testing.F) {
	for _, s := range []string{
		"---\nname: a\ndescription: b\nmetadata:\n  type: feedback\n---\nbody\n",
		"---\ndescription: >-\n  folded\n  text\n---\n",
		"---\nname: |\n  literal\n---",
		"---\n---\n",
		"no frontmatter at all",
		"---\nname: \"unterminated\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, text string) {
		_ = librarian.ParseFrontmatter(text)
	})
}

func FuzzExtractRefs(f *testing.F) {
	for _, s := range []string{
		"See #12 and owner/repo#34, `src/x.go:10`, [note](other.md) and [[wiki-link]].",
		"PR https://github.com/o/r/pull/5 merged; ~/path/to/file and /tmp/x",
		"[](",
		"[[",
	} {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, body string) {
		_ = librarian.ExtractRefs(body)
		_, _ = librarian.ExtractLinks(body)
		_ = librarian.Slug(body)
	})
}

func FuzzShellCommand(f *testing.F) {
	for _, s := range []string{
		`cat > ~/.claude/projects/-x/memory/note.md <<'EOF'` + "\nhello\nEOF",
		`sed -i '' 's/a/b/' ~/.claude/projects/p/memory/a.md && gh pr list | jq .`,
		`FOO=1 go test ./... ; echo "$(date)"`,
		`'unterminated`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, command string) {
		_ = librarian.CliHeads(command)
		_ = librarian.ShellMemoryWrites(command)
		_, _ = librarian.ClassifyPrompt(command)
	})
}

// A transcript is one JSON object per line, written by the harness; a torn or foreign line must be
// skipped, not crash the scan.
func FuzzDigestTranscript(f *testing.F) {
	for _, s := range []string{
		`{"type":"user","sessionId":"s","timestamp":"2026-01-01T00:00:00.000Z","message":{"role":"user","content":"always run the tests"}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"ls"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Write","input":{"file_path":"/h/.claude/projects/p/memory/n.md","content":"x"}}]}}`,
		`{"truncated":`,
		``,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		file := filepath.Join(t.TempDir(), "s.jsonl")
		if err := os.WriteFile(file, []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _ = librarian.DigestTranscript(file, "s", "")
	})
}

// An empty frontmatter block panicked the parser (and with it a whole scan) before the fuzz target found it.
func TestParseFrontmatterEmptyBlock(t *testing.T) {
	fm := librarian.ParseFrontmatter("---\n---\nbody\n")
	if len(fm.Data) != 0 || fm.Body != "body\n" {
		t.Errorf("got data %v body %q; want no fields and body %q", fm.Data, fm.Body, "body\n")
	}
}
