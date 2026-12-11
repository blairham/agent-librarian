// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// NoteType is the kind of fact a note holds.
type NoteType = string

// The four note types.
const (
	TypeUser      NoteType = "user"
	TypeFeedback  NoteType = "feedback"
	TypeProject   NoteType = "project"
	TypeReference NoteType = "reference"
)

// NoteTypes lists the four types in their usual order.
var NoteTypes = []NoteType{TypeUser, TypeFeedback, TypeProject, TypeReference}

// IntentRule sorts a tool into an intent group. Match is a case-insensitive regex over "name description";
// Kind limits the rule to one kind of tool.
type IntentRule struct {
	Intent string `json:"intent"`
	Match  string `json:"match"`
	Kind   string `json:"kind,omitempty"`
}

const shellUtilities = `head|tail|grep|egrep|fgrep|sed|awk|cat|ls|cut|wc|sort|uniq|tr|tee|nl|paste|comm|cmp|diff|find|xargs|mkdir|rmdir|rm|cp|mv|ln|touch|chmod|chown|stat|du|df|date|sleep|seq|pwd|which|whereis|type|basename|dirname|realpath|readlink|base64|shasum|sha256sum|md5|md5sum|tar|gzip|gunzip|zip|unzip|ps|pgrep|pkill|kill|lsof|top|sysctl|uname|whoami|id|hostname|env|printenv|printf|bash|zsh|sh|perl|python|python3(?:\.\d+)?|ruby|open|file|less|more|column|fold|rev|tac|yes|true|false|test|time|mdfind|pmset|sw_vers|osascript|pbcopy|pbpaste|nc|dig|ping|say|uptime|od|strings|mktemp|patch|hexdump|xxd`

// DefaultIntents are the generic intent groups, first match wins. Org-specific tools belong in the
// machine config, not here.
var DefaultIntents = []IntentRule{
	{Intent: "shell-utility", Kind: "cli", Match: `^(?:` + shellUtilities + `)(?:\s|$)`},
	{Intent: "shell-utility", Kind: kindBuiltin, Match: `^Bash(?:\s|$)`},
	{Intent: "understand-code", Kind: kindBuiltin, Match: `^(?:Read|Grep|Glob|LSP)(?:\s|$)`},
	{Intent: "change-code", Kind: kindBuiltin, Match: `^(?:Edit|Write|MultiEdit|NotebookEdit)(?:\s|$)`},
	{Intent: "docs-lookup", Kind: kindBuiltin, Match: `^(?:WebFetch|WebSearch)(?:\s|$)`},
	{Intent: intentMetaAgent, Kind: kindBuiltin, Match: `.`},
	{Intent: intentMetaAgent, Kind: "agent", Match: `.`},
	{Intent: "memory-knowledge", Match: `librarian|\bmemory\b|handoff`},
	{Intent: "incident", Match: `incident|pagerduty|on-?call|postmortem`},
	{Intent: "browser", Match: `chrome|browser|playwright|puppeteer|selenium|webdriver|wdio`},
	{Intent: "flags-experiments", Match: `feature.?(?:flag|gate)|launchdarkly|experiment`},
	{
		Intent: "observe",
		Match:  `observab|grafana|\blogs?\b|\btraces?\b|\bmetrics?\b|\balerts?\b|sentry|datadog|telemetry|\bapm\b|dashboard`,
	},
	{Intent: "security", Match: `secur|supply.?chain|lockfile|vulnerab|\bcve\b|socket`},
	{Intent: "env-secrets", Match: `^(?:mise|asdf|nvm|fnm|direnv|doppler|op|vault|dotenv|brew)(?:\s|$)|secrets? manag`},
	{Intent: "perf", Match: `perf|bench|\bheap\b|profil|flame`},
	{
		Intent: "version-control",
		Match:  `^(?:git|gh|hub|glab)(?:\s|$)|pull request|\bprs?\b|pr-|commit|worktree|rebase|renovate|backport`,
	},
	{Intent: "data", Match: `prisma|migration|postgres|psql|\bsql\b|redis|database|sqlite`},
	{
		Intent: "deploy-cloud",
		Match:  `kubectl|kustomize|\bhelm\b|\baws\b|gcloud|terraform|deploy|rollout|\bcloud\b|docker|firebase`,
	},
	{
		Intent: "build-test",
		Match:  `jest|vitest|\btest|lint|eslint|prettier|typecheck|^tsc|\bnx\b|\bbuild\b|compile|^(?:yarn|pnpm|npm|npx|bun|bunx|node|deno|make|cargo|go|tsx|ts-node|shellcheck|shfmt)(?:\s|$)|upgrade|dependenc`,
	},
	{Intent: "docs-lookup", Match: `context7|ctx7|find-docs|\bdocs?\b|documentation`},
	{Intent: "understand-code", Match: `ast-grep|^(?:sg|rg|jq|yq|fd|tree|bat)(?:\s|$)|outline|explore`},
	{Intent: "plan-design", Match: `\bplan|\bdesign\b|openspec|\bspecs?\b|architect|standards|pattern|invariant`},
	{Intent: "comms-tracking", Match: `slack|linear|notion|gmail|calendar|drive|meeting|jira|asana|intercom|ticket`},
	{Intent: "ui-design", Match: `figma|framer|design-system|\bcomponents?\b|\bui\b`},
	{Intent: intentMetaAgent, Match: `skill|\bagents?\b|workflow|quota|\bllm\b|claude|codex|cursor|devin|\bmcp\b`},
	{Intent: "change-code", Match: `refactor|codemod`},
	{Intent: "network", Kind: "cli", Match: `^(?:curl|wget|http|ssh|scp|rsync)(?:\s|$)`},
	{Intent: "media", Kind: "cli", Match: `^(?:ffmpeg|ffprobe|sips|magick|convert|exiftool)(?:\s|$)`},
	{Intent: "project-rules", Kind: "rule", Match: `.`},
	{Intent: intentMetaAgent, Kind: "hook", Match: `.`},
}

// ProjectConfig names the repo a Claude project folder belongs to.
type ProjectConfig struct {
	Repo string `json:"repo,omitempty"`
}

// ScriptDir is a folder of executables to list in the tool catalog.
type ScriptDir struct {
	Scope string `json:"scope"`
	Path  string `json:"path"`
}

// IndexBudget is the limit of the injected index (MEMORY.md): what the harness loads at session start.
type IndexBudget struct {
	Bytes int `json:"bytes"`
	Lines int `json:"lines"`
	// LineChars is the longest MEMORY.md line worth leaving as it is.
	LineChars int `json:"lineChars,omitempty"`
	// LayerBytes, when set, budgets MEMORY.md and every sub-index together: moving lines out of
	// MEMORY.md into a sub-index satisfies a budget on MEMORY.md alone without retiring anything.
	LayerBytes int `json:"layerBytes,omitempty"`
}

// StringList is a JSON value that may be one string or a list of them.
type StringList []string

// UnmarshalJSON accepts "a" as well as ["a", "b"].
func (s *StringList) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*s = []string{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*s = many
	return nil
}

// Config is the machine configuration, merged over the defaults.
type Config struct {
	// DataDir holds machine-local output: index, session digests, decision log, reports, archive.
	// It holds private content.
	DataDir    string `json:"dataDir"`
	ClaudeHome string `json:"claudeHome"`
	// Projects maps a Claude project key (folder name under <claudeHome>/projects) to its repo root.
	// Resolved from the folder name when absent.
	Projects map[string]ProjectConfig `json:"projects"`
	// ScriptDirs are extra folders of executables to list in the tool catalog.
	ScriptDirs []ScriptDir `json:"scriptDirs"`
	// LocalDirs are folders inside a repo that hold machine-local files kept out of git, relative to
	// the repo root.
	LocalDirs []string `json:"localDirs"`
	// StaleDays: a note older than this many days since its last touch is due for review, by type
	// ("default" for an untyped note).
	StaleDays   map[string]int `json:"staleDays"`
	IndexBudget IndexBudget    `json:"indexBudget"`
	// OversizedBytes: notes larger than this are flagged as candidates to split or distil.
	OversizedBytes int `json:"oversizedBytes"`
	// Intents are ordered, first match wins. Rules from the machine config run before the built-in ones.
	Intents []IntentRule `json:"intents"`
	// NearDuplicate is the cosine similarity at or above which two notes count as near-duplicates.
	NearDuplicate float64 `json:"nearDuplicate"`
	// ToolHelp maps a tool name to the command, or commands, that print its help. Options a note quotes
	// for the tool are checked against that text. Each command is split on spaces and run without a shell.
	ToolHelp map[string]StringList `json:"toolHelp"`
	// TicketCommand prints the state of one ticket on its first line of output. `{id}` is replaced by the
	// ticket's id; without it the id is added as the last argument. Run only by `scan --tickets`.
	TicketCommand string `json:"ticketCommand"`
	// TicketClosed is a case-insensitive regex over that state: a match means the ticket is closed.
	TicketClosed string `json:"ticketClosed"`
}

// Overrides are the parts of a Config to set on top of the machine config. Nil or zero fields leave it be.
type Overrides struct {
	DataDir        *string                  `json:"dataDir,omitempty"`
	ClaudeHome     *string                  `json:"claudeHome,omitempty"`
	Projects       map[string]ProjectConfig `json:"projects,omitempty"`
	ScriptDirs     []ScriptDir              `json:"scriptDirs,omitempty"`
	LocalDirs      *[]string                `json:"localDirs,omitempty"`
	StaleDays      map[string]int           `json:"staleDays,omitempty"`
	IndexBudget    *IndexBudget             `json:"indexBudget,omitempty"`
	OversizedBytes *int                     `json:"oversizedBytes,omitempty"`
	Intents        []IntentRule             `json:"intents,omitempty"`
	NearDuplicate  *float64                 `json:"nearDuplicate,omitempty"`
	ToolHelp       map[string]StringList    `json:"toolHelp,omitempty"`
	TicketCommand  *string                  `json:"ticketCommand,omitempty"`
	TicketClosed   *string                  `json:"ticketClosed,omitempty"`
}

// fileConfig is the machine config as written: every field optional.
type fileConfig struct {
	DataDir        *string                  `json:"dataDir"`
	ClaudeHome     *string                  `json:"claudeHome"`
	Projects       map[string]ProjectConfig `json:"projects"`
	ScriptDirs     []ScriptDir              `json:"scriptDirs"`
	LocalDirs      *[]string                `json:"localDirs"`
	StaleDays      map[string]int           `json:"staleDays"`
	IndexBudget    map[string]int           `json:"indexBudget"`
	OversizedBytes *int                     `json:"oversizedBytes"`
	Intents        []IntentRule             `json:"intents"`
	NearDuplicate  *float64                 `json:"nearDuplicate"`
	ToolHelp       map[string]StringList    `json:"toolHelp"`
	TicketCommand  *string                  `json:"ticketCommand"`
	TicketClosed   *string                  `json:"ticketClosed"`
}

// Defaults is the configuration before the machine config is read.
func Defaults() Config {
	return Config{
		DataDir:        "~/.local/share/agent-librarian",
		ClaudeHome:     "~/.claude",
		Projects:       map[string]ProjectConfig{},
		ScriptDirs:     []ScriptDir{},
		LocalDirs:      []string{},
		StaleDays:      map[string]int{"project": 45, "reference": 180, "feedback": 365, "user": 365, "default": 180},
		IndexBudget:    IndexBudget{Bytes: 25_000, Lines: 200, LineChars: 1500},
		OversizedBytes: 12_000,
		Intents:        []IntentRule{},
		NearDuplicate:  0.6,
		ToolHelp:       map[string]StringList{},
		TicketClosed:   `^(?:done|closed|resolved|completed?|cancell?ed|shipped|released|merged|duplicate|won'?t[ -]?(?:do|fix)|rejected|obsolete)\b`,
	}
}

// ConfigPath is where the machine config lives. AGENT_LIBRARIAN_CONFIG overrides it.
func ConfigPath() string {
	if p := os.Getenv("AGENT_LIBRARIAN_CONFIG"); p != "" {
		return ExpandHome(p)
	}
	return ExpandHome("~/.config/agent-librarian/config.json")
}

// LoadConfig reads the machine config, if there is one, and merges it over the defaults, with
// overrides on top. The environment variables AGENT_LIBRARIAN_DATA and AGENT_LIBRARIAN_CLAUDE_HOME
// win over both.
func LoadConfig(overrides ...Overrides) (Config, error) {
	cfg := Defaults()
	p := ConfigPath()
	if b, err := os.ReadFile(p); err == nil { //nolint:gosec // the user's own config file
		var f fileConfig
		if err := json.Unmarshal(b, &f); err != nil {
			return cfg, fmt.Errorf("cannot parse config at %s: %w", p, err)
		}
		applyFile(&cfg, f)
	}
	var o Overrides
	if len(overrides) > 0 {
		o = overrides[0]
	}
	applyOverrides(&cfg, o)
	// Machine rules run first so they can claim org-specific names before the generic ones.
	cfg.Intents = append(cfg.Intents, DefaultIntents...)
	if v := os.Getenv("AGENT_LIBRARIAN_DATA"); v != "" {
		cfg.DataDir = v
	}
	if v := os.Getenv("AGENT_LIBRARIAN_CLAUDE_HOME"); v != "" {
		cfg.ClaudeHome = v
	}
	cfg.DataDir = ExpandHome(cfg.DataDir)
	cfg.ClaudeHome = ExpandHome(cfg.ClaudeHome)
	for i := range cfg.ScriptDirs {
		cfg.ScriptDirs[i].Path = ExpandHome(cfg.ScriptDirs[i].Path)
	}
	for k, v := range cfg.Projects {
		if v.Repo != "" {
			cfg.Projects[k] = ProjectConfig{Repo: ExpandHome(v.Repo)}
		}
	}
	return cfg, nil
}

func applyFile(cfg *Config, f fileConfig) {
	if f.DataDir != nil {
		cfg.DataDir = *f.DataDir
	}
	if f.ClaudeHome != nil {
		cfg.ClaudeHome = *f.ClaudeHome
	}
	for k, v := range f.Projects {
		cfg.Projects[k] = v
	}
	cfg.ScriptDirs = append(cfg.ScriptDirs, f.ScriptDirs...)
	if f.LocalDirs != nil {
		cfg.LocalDirs = *f.LocalDirs
	}
	for k, v := range f.StaleDays {
		cfg.StaleDays[k] = v
	}
	if v, ok := f.IndexBudget[detailBytes]; ok {
		cfg.IndexBudget.Bytes = v
	}
	if v, ok := f.IndexBudget["lines"]; ok {
		cfg.IndexBudget.Lines = v
	}
	if v, ok := f.IndexBudget["lineChars"]; ok {
		cfg.IndexBudget.LineChars = v
	}
	if v, ok := f.IndexBudget["layerBytes"]; ok {
		cfg.IndexBudget.LayerBytes = v
	}
	if f.OversizedBytes != nil {
		cfg.OversizedBytes = *f.OversizedBytes
	}
	cfg.Intents = append(cfg.Intents, f.Intents...)
	if f.NearDuplicate != nil {
		cfg.NearDuplicate = *f.NearDuplicate
	}
	for k, v := range f.ToolHelp {
		cfg.ToolHelp[k] = v
	}
	if f.TicketCommand != nil {
		cfg.TicketCommand = *f.TicketCommand
	}
	if f.TicketClosed != nil {
		cfg.TicketClosed = *f.TicketClosed
	}
}

func applyOverrides(cfg *Config, o Overrides) {
	if o.DataDir != nil {
		cfg.DataDir = *o.DataDir
	}
	if o.ClaudeHome != nil {
		cfg.ClaudeHome = *o.ClaudeHome
	}
	for k, v := range o.Projects {
		cfg.Projects[k] = v
	}
	cfg.ScriptDirs = append(cfg.ScriptDirs, o.ScriptDirs...)
	if o.LocalDirs != nil {
		cfg.LocalDirs = *o.LocalDirs
	}
	for k, v := range o.StaleDays {
		cfg.StaleDays[k] = v
	}
	if o.IndexBudget != nil {
		cfg.IndexBudget = *o.IndexBudget
	}
	if o.OversizedBytes != nil {
		cfg.OversizedBytes = *o.OversizedBytes
	}
	// Override rules come before the machine config's.
	cfg.Intents = append(append([]IntentRule{}, o.Intents...), cfg.Intents...)
	if o.NearDuplicate != nil {
		cfg.NearDuplicate = *o.NearDuplicate
	}
	for k, v := range o.ToolHelp {
		cfg.ToolHelp[k] = v
	}
	if o.TicketCommand != nil {
		cfg.TicketCommand = *o.TicketCommand
	}
	if o.TicketClosed != nil {
		cfg.TicketClosed = *o.TicketClosed
	}
}

// staleLimit is the review age for a note type.
func (c Config) staleLimit(t string) int {
	if t == "" {
		t = "default"
	}
	if v, ok := c.StaleDays[t]; ok {
		return v
	}
	return c.StaleDays["default"]
}

// EnsureDataDir creates the data folder and returns it.
func EnsureDataDir(cfg Config) (string, error) {
	return cfg.DataDir, os.MkdirAll(cfg.DataDir, 0o750)
}

// ProjectsDir is the harness's folder of projects.
func ProjectsDir(cfg Config) string { return filepath.Join(cfg.ClaudeHome, "projects") }

// MemoryDir is one project's memory folder.
func MemoryDir(cfg Config, project string) string {
	return filepath.Join(ProjectsDir(cfg), project, "memory")
}

// ResolveProjectPath finds the folder a project key was named after. Claude names a project folder
// after its working directory with every "/" and "." turned into "-". That is lossy, so this walks the
// filesystem and takes the first path whose segments rebuild the key.
func ResolveProjectPath(key, root string) string {
	if root == "" {
		root = "/"
	}
	parts := strings.Split(strings.TrimPrefix(key, "-"), "-")
	seen := map[string]bool{}
	var visit func(dir string, i int) string
	visit = func(dir string, i int) string {
		if i >= len(parts) {
			return dir
		}
		memo := fmt.Sprintf("%s|%d", dir, i)
		if seen[memo] {
			return ""
		}
		seen[memo] = true
		entries := map[string]bool{}
		for _, n := range listDir(dir) {
			entries[n] = true
		}
		for j := len(parts); j > i; j-- {
			joined := parts[i:j]
			candidates := uniqStrings([]string{strings.Join(joined, "-"), strings.Join(joined, "."), strings.Join(joined, "_")})
			// An empty segment comes from a leading dot: "/.config" becomes "--config".
			if joined[0] == "" && len(joined) > 1 {
				candidates = uniqStrings(append(candidates, "."+strings.Join(joined[1:], "-")))
			}
			for _, name := range candidates {
				if name == "" || !entries[name] {
					continue
				}
				next := filepath.Join(dir, name)
				if !isDir(next) {
					continue
				}
				if hit := visit(next, j); hit != "" {
					return hit
				}
			}
		}
		return ""
	}
	return visit(root, 0)
}

// ProjectRepo is the repo root of a project: the configured one when it exists, else the one its key names.
func ProjectRepo(cfg Config, project string) string {
	if c, ok := cfg.Projects[project]; ok && c.Repo != "" {
		if isDir(c.Repo) {
			return c.Repo
		}
		return ""
	}
	return ResolveProjectPath(project, "/")
}

// ListProjects lists the harness's project folders.
func ListProjects(cfg Config) []string {
	var out []string
	for _, n := range listDir(ProjectsDir(cfg)) {
		if isDir(filepath.Join(ProjectsDir(cfg), n)) {
			out = append(out, n)
		}
	}
	return out
}
