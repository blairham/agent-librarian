// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package librarian

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Usage is how often a tool was called, across sessions.
type Usage struct {
	Calls    int    `json:"calls"`
	Errors   int    `json:"errors"`
	Sessions int    `json:"sessions"`
	Last     string `json:"last,omitempty"`
}

// ToolEntry is one entry of the tool catalog.
type ToolEntry struct {
	ID string `json:"id"`
	// Kind is skill, mcp-server, cli, script, hook, rule, instructions, builtin or agent.
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Scope is where it is defined: "global", "project:<repo>", "plugin", or "observed" when only usage shows it.
	Scope       string   `json:"scope"`
	Description string   `json:"description,omitempty"`
	Locations   []string `json:"locations,omitempty"`
	Intent      string   `json:"intent"`
	Usage       Usage    `json:"usage"`
	Status      []string `json:"status"`
	// Invoke says how an agent calls it.
	Invoke string         `json:"invoke,omitempty"`
	Detail map[string]any `json:"detail,omitempty"`
}

func (e *ToolEntry) hasStatus(s string) bool { return containsStr(e.Status, s) }

type usageAgg struct {
	calls, errors int
	sessions      map[string]bool
	last          string
}

// UsageMap is tool key -> calls, errors, sessions and last use, summed over digests.
type UsageMap struct {
	m    map[string]*usageAgg
	keys []string
}

func (u *UsageMap) get(k string) *usageAgg { return u.m[k] }

// AggregateUsage sums tool usage over digests.
func AggregateUsage(digests []Digest) *UsageMap {
	out := &UsageMap{m: map[string]*usageAgg{}}
	for _, d := range digests {
		keys := make([]string, 0, len(d.Tools))
		for k := range d.Tools {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			s := d.Tools[k]
			cur := out.m[k]
			if cur == nil {
				cur = &usageAgg{sessions: map[string]bool{}}
				out.m[k] = cur
				out.keys = append(out.keys, k)
			}
			cur.calls += s.Calls
			cur.errors += s.Errors
			cur.sessions[d.Session] = true
			if cur.last == "" || s.Last > cur.last {
				cur.last = s.Last
			}
		}
	}
	return out
}

func usageOf(usage *UsageMap, keys ...string) Usage {
	var total Usage
	sessions := map[string]bool{}
	for _, k := range uniqStrings(keys) {
		u := usage.get(k)
		if u == nil {
			continue
		}
		total.Calls += u.calls
		total.Errors += u.errors
		for s := range u.sessions {
			sessions[s] = true
		}
		if u.last != "" && (total.Last == "" || u.last > total.Last) {
			total.Last = u.last
		}
	}
	total.Sessions = len(sessions)
	return total
}

var reNonAlnum = mustRe(`[^A-Za-z0-9]+`)

func norm(s string) string { return strings.ToLower(reNonAlnum.ReplaceAllLiteral(s, "_")) }

func readJSON(path string) map[string]any {
	b, err := os.ReadFile(path) //nolint:gosec // harness config files
	if err != nil {
		return nil
	}
	var v map[string]any
	if json.Unmarshal(b, &v) != nil {
		return nil
	}
	return v
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// IntentOf sorts a tool into the first intent group whose rule matches.
func IntentOf(cfg Config, kind, name, text string) string {
	hay := name + " " + text
	for _, rule := range cfg.Intents {
		if rule.Kind != "" && rule.Kind != kind {
			continue
		}
		// A bad pattern in the machine config must not break the catalog.
		re, err := compileRei(rule.Match)
		if err != nil {
			continue
		}
		if re.Test(hay) {
			return rule.Intent
		}
	}
	return "uncategorized"
}

// Repo is a repo some project on this machine was opened in.
type Repo struct {
	Key   string `json:"key"`
	Path  string `json:"path"`
	Label string `json:"label"`
}

// KnownRepos lists the repos behind the harness's projects.
func KnownRepos(cfg Config) []Repo {
	seen := map[string]bool{}
	var out []Repo
	home := Home()
	for _, key := range ListProjects(cfg) {
		p := ProjectRepo(cfg, key)
		if p == "" || p == home || seen[p] {
			continue
		}
		// A project opened inside another repo's subfolder adds nothing: its skills belong to the outer repo.
		if !exists(filepath.Join(p, ".git")) && !isDir(filepath.Join(p, ".claude")) && !isDir(filepath.Join(p, ".agents")) {
			continue
		}
		seen[p] = true
		out = append(out, Repo{Key: key, Path: p, Label: filepath.Base(p)})
	}
	return out
}

type foundSkill struct {
	name, description, scope, real, hash string
	// links and paths are where the file sends its reader: relative markdown links resolved against
	// the file's folder, and code spans naming a skills folder, kept as written. A copy whose ref
	// lands on another copy of the same skill is a pointer to it, not a second version.
	links, paths []string
}

var (
	reSkillLink = mustRe(`\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)`)
	reCodeSpanP = mustRe("`([^`\\s]*skills/[^`\\s]+)`")
)

// skillRefs collects the links and code-span paths of a skill file; see foundSkill.
func skillRefs(file, text string) (links, paths []string) {
	dir := filepath.Dir(file)
	for _, m := range reSkillLink.FindAll(text) {
		target := m[1]
		if strings.Contains(target, "://") || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "mailto:") {
			continue
		}
		target, _, _ = strings.Cut(target, "#")
		if target == "" {
			continue
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		links = append(links, target)
	}
	for _, m := range reCodeSpanP.FindAll(text) {
		paths = append(paths, m[1])
	}
	return links, paths
}

// pointsAt says whether a skill copy's refs land on another copy: its SKILL.md or its folder.
func (f foundSkill) pointsAt(g foundSkill) bool {
	if f.real == g.real {
		return false
	}
	gDir := filepath.Dir(g.real)
	gFile, errF := os.Stat(g.real)
	gFolder, errD := os.Stat(gDir)
	for _, l := range f.links {
		st, err := os.Stat(l)
		if err != nil {
			continue
		}
		// SameFile, not a string compare: a link written as skill.md reaches SKILL.md on a
		// case-insensitive disk, and a symlinked folder reaches the same file by another name.
		if (errF == nil && os.SameFile(st, gFile)) || (errD == nil && os.SameFile(st, gFolder)) {
			return true
		}
	}
	// A code span such as `trading/.claude/skills/is-flat/` names a folder relative to some root the
	// reader knows, not to the file, so it is matched as a path suffix of the other copy's folder.
	for _, p := range f.paths {
		p = strings.TrimSuffix(filepath.ToSlash(p), "/")
		if strings.EqualFold(filepath.Base(p), "SKILL.md") {
			p = filepath.Dir(p)
		}
		p = strings.TrimPrefix(p, "./")
		if p == "" || p == "." || filepath.Base(p) != filepath.Base(gDir) {
			continue
		}
		if strings.HasSuffix(filepath.ToSlash(gDir), "/"+p) {
			return true
		}
	}
	return false
}

// pointerCopies marks the copies of one skill that only send the reader to another copy. When every
// copy points at another (a cycle), none is a pointer: there is no copy left to be the real one.
func pointerCopies(found []foundSkill) []bool {
	ptr := make([]bool, len(found))
	all := len(found) > 0
	for i := range found {
		for j := range found {
			if i != j && found[i].pointsAt(found[j]) {
				ptr[i] = true
				break
			}
		}
		all = all && ptr[i]
	}
	if all {
		return make([]bool, len(found))
	}
	return ptr
}

// installedPluginPaths lists the install folders in plugins/installed_plugins.json. ok is false when
// the file is missing or names none, so the caller can fall back to reading the whole cache.
func installedPluginPaths(claudeHome string) (paths []string, ok bool) {
	plugins := asMap(readJSON(filepath.Join(claudeHome, "plugins", "installed_plugins.json"))["plugins"])
	add := func(v any) {
		if p, _ := asMap(v)["installPath"].(string); p != "" {
			paths = append(paths, p)
		}
	}
	for _, key := range sortedKeys(plugins) {
		if list, isList := plugins[key].([]any); isList { // version 2: one install per scope
			for _, inst := range list {
				add(inst)
			}
		} else { // version 1: one install
			add(plugins[key])
		}
	}
	return uniqStrings(paths), len(paths) > 0
}

func discoverSkills(cfg Config, repos []Repo) (map[string][]foundSkill, []string) {
	home := Home()
	type root struct{ scope, dir string }
	roots := []root{
		{"global", filepath.Join(cfg.ClaudeHome, "skills")},
		{"global", filepath.Join(home, ".agents", "skills")},
		{"global", filepath.Join(home, ".codex", "skills")},
		{"global", filepath.Join(home, ".cursor", "skills")},
	}
	for _, r := range repos {
		for _, d := range []string{".claude/skills", ".agents/skills", ".cursor/skills", ".codex/skills"} {
			roots = append(roots, root{"project:" + r.Label, filepath.Join(r.Path, d)})
		}
	}
	byName := map[string][]foundSkill{}
	var order []string
	push := func(scope, file string) {
		real, err := filepath.EvalSymlinks(file)
		if err != nil {
			return
		}
		text, err := readText(real)
		if err != nil {
			return
		}
		fm := ParseFrontmatter(text)
		name := fm.Str("name")
		if name == "" {
			name = filepath.Base(filepath.Dir(file))
		}
		if _, ok := byName[name]; !ok {
			order = append(order, name)
		}
		links, paths := skillRefs(file, text)
		byName[name] = append(byName[name], foundSkill{name, fm.Str("description"), scope, real, Sha(text), links, paths})
	}
	for _, r := range roots {
		for _, child := range listDir(r.dir) {
			if strings.HasPrefix(child, ".") {
				continue
			}
			if f := filepath.Join(r.dir, child, "SKILL.md"); exists(f) {
				push(r.scope, f)
			}
		}
	}
	// The cache keeps every version a plugin has had, but only the installed one is loaded. Reading
	// the whole cache made each plugin skill look like two differing copies after any update.
	isSkill := func(n, _ string) bool { return n == "SKILL.md" }
	if installs, ok := installedPluginPaths(cfg.ClaudeHome); ok {
		for _, dir := range installs {
			for _, f := range walk(dir, 4, isSkill) {
				push("plugin", f)
			}
		}
	} else {
		for _, f := range walk(filepath.Join(cfg.ClaudeHome, "plugins", "cache"), 7, isSkill) {
			push("plugin", f)
		}
	}
	return byName, order
}

type mcpServer struct {
	scopes    map[string]bool
	transport string
	via       []string
}

var reCodexMcp = mustRem(`^\[mcp_servers\.("?)([^\]".]+)\1\]`)

func discoverMcp(repos []Repo) (map[string]*mcpServer, []string) {
	servers := map[string]*mcpServer{}
	var order []string
	add := func(name, scope string, def map[string]any, via string) {
		cur := servers[name]
		if cur == nil {
			cur = &mcpServer{scopes: map[string]bool{}}
			servers[name] = cur
			order = append(order, name)
		}
		cur.scopes[scope] = true
		if !containsStr(cur.via, via) {
			cur.via = append(cur.via, via)
		}
		// Record the transport only. Commands, URLs and env can hold credentials and never leave the config.
		if cur.transport == "" {
			switch {
			case str(def["type"]) != "":
				cur.transport = str(def["type"])
			case truthy(def["url"]):
				cur.transport = "http"
			case truthy(def["command"]):
				cur.transport = "stdio"
			}
		}
	}
	home := Home()
	claudeJSON := readJSON(filepath.Join(home, ".claude.json"))
	servers1 := asMap(claudeJSON["mcpServers"])
	for _, name := range sortedKeys(servers1) {
		add(name, "global", asMap(servers1[name]), "~/.claude.json")
	}
	projects := asMap(claudeJSON["projects"])
	for _, p := range sortedKeys(projects) {
		ms := asMap(asMap(projects[p])["mcpServers"])
		for _, name := range sortedKeys(ms) {
			add(name, "project:"+filepath.Base(p), asMap(ms[name]), "~/.claude.json")
		}
	}
	for _, r := range repos {
		ms := asMap(readJSON(filepath.Join(r.Path, ".mcp.json"))["mcpServers"])
		for _, name := range sortedKeys(ms) {
			add(name, "project:"+r.Label, asMap(ms[name]), ".mcp.json")
		}
	}
	ms := asMap(readJSON(filepath.Join(home, ".cursor", "mcp.json"))["mcpServers"])
	for _, name := range sortedKeys(ms) {
		add(name, "global", asMap(ms[name]), "~/.cursor/mcp.json")
	}
	if toml, err := readText(filepath.Join(home, ".codex", "config.toml")); err == nil {
		for _, m := range reCodexMcp.FindAll(toml) {
			add(m[2], "global", map[string]any{}, "~/.codex/config.toml")
		}
	}
	return servers, order
}

type hookDef struct{ scope, event, matcher, name, source string }

var reHookScript = mustRe(`[\w./~$"{}-]*/([\w.-]+\.(?:sh|py|ts|js|mjs))`)

func discoverHooks(cfg Config, repos []Repo) []hookDef {
	type file struct{ scope, path string }
	files := []file{{"global", filepath.Join(cfg.ClaudeHome, "settings.json")}}
	for _, r := range repos {
		for _, f := range []string{"settings.json", "settings.local.json"} {
			files = append(files, file{"project:" + r.Label, filepath.Join(r.Path, ".claude", f)})
		}
	}
	var out []hookDef
	for _, f := range files {
		hooks := asMap(readJSON(f.path)["hooks"])
		for _, event := range sortedKeys(hooks) {
			groups, _ := hooks[event].([]any)
			for _, g := range groups {
				gm := asMap(g)
				hs, _ := gm["hooks"].([]any)
				for _, h := range hs {
					cmd := str(asMap(h)["command"])
					script := ""
					if m := reHookScript.Find(cmd); m != nil {
						script = m[1]
					} else if fs := strings.Fields(cmd); len(fs) > 0 {
						script = fs[0]
					} else {
						script = "?"
					}
					out = append(out, hookDef{f.scope, event, str(gm["matcher"]), filepath.Base(script), Tildify(f.path)})
				}
			}
		}
	}
	return out
}

var (
	reMcpKey    = mustRe(`^mcp:([^/]+)(?:/(.+))?$`)
	reCliSubKey = mustRe(`^cli:(\S+) (.+)$`)
	reCliKey    = mustRe(`^cli:(\S+)$`)
	reHeading   = mustRe(`^#+\s*`)
	reClaudeAI  = mustRe(`^claude_ai_`)
)

type entryDraft struct {
	ToolEntry
	about    string
	hasAbout bool
}

type subUse struct {
	Sub    string `json:"sub"`
	Calls  int    `json:"calls"`
	Errors int    `json:"errors"`
}

// BuildCatalog lists every tool this machine has, with measured usage and status.
func BuildCatalog(cfg Config, usage *UsageMap) []ToolEntry {
	repos := KnownRepos(cfg)
	var entries []*ToolEntry
	// about is the text an intent rule may match besides the name. It defaults to the description;
	// entries whose description is generated (subcommand lists, config notes) pass their own.
	mk := func(d entryDraft) *ToolEntry {
		e := d.ToolEntry
		if e.Status == nil {
			e.Status = []string{}
		}
		about := e.Description
		if d.hasAbout {
			about = d.about
		}
		e.Intent = IntentOf(cfg, e.Kind, reClaudeAI.ReplaceAllLiteral(e.Name, ""), about)
		entries = append(entries, &e)
		return &e
	}

	addSkills(cfg, repos, usage, mk)
	addMcp(repos, usage, mk)

	// --- command-line tools, from use ---
	subs := map[string][]subUse{}
	for _, key := range usage.keys {
		if m := reCliSubKey.Find(key); m != nil {
			u := usage.get(key)
			subs[m[1]] = append(subs[m[1]], subUse{m[2], u.calls, u.errors})
		}
	}
	type script struct{ scope, path string }
	scriptNames := map[string]script{}
	var scriptOrder []string
	for _, dir := range cfg.ScriptDirs {
		for _, name := range listDir(dir.Path) {
			if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "__") {
				continue
			}
			if _, ok := scriptNames[name]; !ok {
				scriptOrder = append(scriptOrder, name)
			}
			scriptNames[name] = script{dir.Scope, filepath.Join(dir.Path, name)}
		}
	}
	for _, key := range usage.keys {
		m := reCliKey.Find(key)
		u := usage.get(key)
		// One-off commands and inline helper names are noise: keep what recurs across sessions.
		if m == nil || len(m[1]) < 2 || u.calls < 10 || len(u.sessions) < 3 {
			continue
		}
		if _, ok := scriptNames[m[1]]; ok {
			continue
		}
		top := append([]subUse{}, subs[m[1]]...)
		sort.SliceStable(top, func(i, j int) bool { return top[i].Calls > top[j].Calls })
		if len(top) > 10 {
			top = top[:10]
		}
		desc := ""
		if len(top) > 0 {
			parts := make([]string, len(top))
			for i, s := range top {
				parts[i] = fmt.Sprintf("%s (%d)", s.Sub, s.Calls)
			}
			desc = "subcommands used: " + strings.Join(parts, ", ")
		}
		mk(entryDraft{ToolEntry: ToolEntry{
			ID: "cli:" + m[1], Kind: "cli", Name: m[1], Scope: "observed", Description: desc,
			Usage: usageOf(usage, key), Invoke: m[1] + " … in the shell", Detail: map[string]any{"subcommands": top},
		}, hasAbout: true})
	}

	// --- local scripts ---
	for _, name := range scriptOrder {
		s := scriptNames[name]
		st, err := os.Stat(s.path)
		if err != nil {
			continue
		}
		var bytes int64
		if !st.IsDir() {
			bytes = st.Size()
		}
		mk(entryDraft{ToolEntry: ToolEntry{
			ID:        "script:" + name,
			Kind:      "script",
			Name:      name,
			Scope:     s.scope,
			Locations: []string{Tildify(s.path)},
			Usage: usageOf(
				usage,
				"cli:"+name,
			),
			Invoke: Tildify(s.path),
			Detail: map[string]any{detailBytes: bytes, "directory": st.IsDir()},
		}})
	}

	addConfigured(cfg, repos, mk)

	// --- built-in tools and subagent types, from use ---
	for _, key := range usage.keys {
		u := usage.get(key)
		if tool, ok := strings.CutPrefix(key, "tool:"); ok {
			mk(
				entryDraft{
					ToolEntry: ToolEntry{
						ID:     key,
						Kind:   kindBuiltin,
						Name:   tool,
						Scope:  "harness",
						Usage:  usageOf(usage, key),
						Invoke: "the " + tool + " tool",
					},
				},
			)
		}
		if agent, ok := strings.CutPrefix(key, "agent:"); ok && u.calls > 0 {
			mk(entryDraft{ToolEntry: ToolEntry{
				ID: key, Kind: "agent", Name: agent, Scope: "observed", Description: "subagent type", Usage: usageOf(usage, key),
				Invoke: fmt.Sprintf(`Agent tool with subagent_type %q`, agent),
			}})
		}
	}

	markStatus(entries)
	out := make([]ToolEntry, len(entries))
	for i, e := range entries {
		out[i] = *e
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Intent != b.Intent {
			return a.Intent < b.Intent
		}
		if a.Usage.Calls != b.Usage.Calls {
			return a.Usage.Calls > b.Usage.Calls
		}
		return a.Name < b.Name
	})
	return out
}

func addSkills(cfg Config, repos []Repo, usage *UsageMap, mk func(entryDraft) *ToolEntry) {
	byName, order := discoverSkills(cfg, repos)
	for _, name := range order {
		all := byName[name]
		ptr := pointerCopies(all)
		var reals []string
		var found []foundSkill // the copies that carry the skill; a pointer is listed, never compared
		hashes := map[string]bool{}
		scopeSet := map[string]bool{}
		realScopes := map[string]bool{}
		pointers := 0
		for i, f := range all {
			reals = append(reals, f.real)
			scopeSet[f.scope] = true
			if ptr[i] {
				pointers++
				continue
			}
			found = append(found, f)
			hashes[f.hash] = true
			realScopes[f.scope] = true
		}
		reals = uniqStrings(reals)
		scopes := sortedKeys(scopeSet)
		var status []string
		// The same name in two repos is two skills. A problem is two copies that one session can both
		// see: inside one scope, or a project copy shadowing a global one.
		visibleTogether := func(a, b string) bool { return a == b || a == "global" || b == "global" }
		copies, differ := false, false
		for i := range found {
			for j := i + 1; j < len(found); j++ {
				a, b := found[i], found[j]
				if a.real == b.real || !visibleTogether(a.scope, b.scope) {
					continue
				}
				if a.hash == b.hash {
					copies = true
				} else {
					differ = true
				}
			}
		}
		if differ {
			status = append(status, "diverged")
		} else if copies {
			status = append(status, "duplicate")
		}
		projectScopes := 0
		for s := range realScopes {
			if strings.HasPrefix(s, "project:") {
				projectScopes++
			}
		}
		if projectScopes > 1 && len(hashes) > 1 {
			status = append(status, "differs-across-repos")
		}
		desc := ""
		for _, f := range append(found, all...) { // a real copy's description before a pointer's
			if f.description != "" {
				desc = f.description
				break
			}
		}
		locations := make([]string, len(reals))
		for i, r := range reals {
			locations[i] = Tildify(r)
		}
		// A plugin's skill is called as "plugin:skill"; count that under the skill's own name too.
		keys := []string{"skill:" + name}
		for _, k := range usage.keys {
			if strings.HasPrefix(k, "skill:") && strings.HasSuffix(k, ":"+name) {
				keys = append(keys, k)
			}
		}
		mk(entryDraft{ToolEntry: ToolEntry{
			ID: "skill:" + name, Kind: "skill", Name: name, Scope: strings.Join(scopes, " + "), Description: desc,
			Locations: locations, Usage: usageOf(usage, keys...), Status: status, Invoke: "/" + name + " or the Skill tool",
			Detail: map[string]any{"copies": len(reals), "versions": len(hashes), "pointers": pointers},
		}})
	}
}

type toolUse struct {
	Tool  string `json:"tool"`
	Calls int    `json:"calls"`
}

func addMcp(repos []Repo, usage *UsageMap, mk func(entryDraft) *ToolEntry) {
	configured, order := discoverMcp(repos)
	usedServers := map[string][]string{}
	var usedOrder []string
	for _, key := range usage.keys {
		m := reMcpKey.Find(key)
		if m == nil {
			continue
		}
		if _, ok := usedServers[m[1]]; !ok {
			usedOrder = append(usedOrder, m[1])
			usedServers[m[1]] = []string{}
		}
		if m[2] != "" {
			usedServers[m[1]] = append(usedServers[m[1]], m[2])
		}
	}
	matched := map[string]bool{}
	detail := func(server string) map[string]any {
		var list []toolUse
		for _, t := range usedServers[server] {
			c := 0
			if u := usage.get("mcp:" + server + "/" + t); u != nil {
				c = u.calls
			}
			list = append(list, toolUse{t, c})
		}
		sort.SliceStable(list, func(i, j int) bool { return list[i].Calls > list[j].Calls })
		if len(list) > 12 {
			list = list[:12]
		}
		if list == nil {
			list = []toolUse{}
		}
		return map[string]any{"toolsUsed": list}
	}
	for _, name := range order {
		def := configured[name]
		used := ""
		for _, u := range usedOrder {
			if norm(u) == norm(name) {
				used = u
				break
			}
		}
		e := ToolEntry{
			ID:    "mcp:" + name,
			Kind:  kindMCPServer,
			Name:  name,
			Scope: strings.Join(sortedKeys(def.scopes), " + "),
			Description: fmt.Sprintf(
				"MCP server (%s), configured in %s",
				orDefault(def.transport, "unknown transport"),
				strings.Join(def.via, ", "),
			),
		}
		about := ""
		if used != "" {
			matched[used] = true
			e.Usage = usageOf(usage, "mcp:"+used)
			e.Invoke = "tools named mcp__" + used + "__*"
			e.Detail = detail(used)
			about = strings.Join(usedServers[used], " ")
		} else {
			e.Invoke = "tools named mcp__" + norm(name) + "__*"
		}
		mk(entryDraft{ToolEntry: e, about: about, hasAbout: true})
	}
	for _, server := range usedOrder {
		if matched[server] {
			continue
		}
		mk(entryDraft{ToolEntry: ToolEntry{
			ID: "mcp:" + server, Kind: kindMCPServer, Name: server, Scope: "observed",
			Description: "MCP server seen in transcripts but in no local config file: an account connector or a plugin",
			Usage:       usageOf(usage, "mcp:"+server), Invoke: "tools named mcp__" + server + "__*", Detail: detail(server),
		}, about: strings.Join(usedServers[server], " "), hasAbout: true})
	}
}

// addConfigured lists hooks, rules and instruction files.
func addConfigured(cfg Config, repos []Repo, mk func(entryDraft) *ToolEntry) {
	for _, h := range discoverHooks(cfg, repos) {
		desc := h.event + " hook, set in " + h.source
		if h.matcher != "" {
			desc = h.event + " on " + h.matcher + " hook, set in " + h.source
		}
		mk(entryDraft{ToolEntry: ToolEntry{
			ID: "hook:" + h.event + ":" + h.name + "@" + h.scope, Kind: "hook", Name: h.name, Scope: h.scope,
			Description: desc, Invoke: "runs by itself",
		}, about: h.name, hasAbout: true})
	}
	type dir struct{ scope, dir string }
	ruleDirs := []dir{{"global", filepath.Join(cfg.ClaudeHome, "rules")}}
	for _, r := range repos {
		ruleDirs = append(ruleDirs, dir{"project:" + r.Label, filepath.Join(r.Path, ".claude", "rules")})
	}
	for _, d := range ruleDirs {
		for _, f := range listDir(d.dir) {
			if !strings.HasSuffix(f, ".md") {
				continue
			}
			text, err := readText(filepath.Join(d.dir, f))
			if err != nil {
				continue
			}
			fm := ParseFrontmatter(text)
			desc := fm.Str("description")
			if desc == "" {
				for _, l := range strings.Split(fm.Body, "\n") {
					if strings.TrimSpace(l) != "" {
						desc = cut(reHeading.ReplaceAllLiteral(l, ""), 160)
						break
					}
				}
			}
			detail := map[string]any{detailBytes: len(text)}
			if p, ok := fm.Data["paths"]; ok {
				detail["paths"] = p
			}
			mk(entryDraft{ToolEntry: ToolEntry{
				ID:          "rule:" + f + "@" + d.scope,
				Kind:        "rule",
				Name:        strings.TrimSuffix(f, ".md"),
				Scope:       d.scope,
				Description: desc,
				Locations:   []string{Tildify(filepath.Join(d.dir, f))},
				Invoke:      "loaded by the harness",
				Detail:      detail,
			}})
		}
	}
	type file struct{ scope, path string }
	home := Home()
	files := []file{
		{"global", filepath.Join(cfg.ClaudeHome, "CLAUDE.md")},
		{"global", filepath.Join(home, ".codex", "AGENTS.md")},
		{"global", filepath.Join(home, ".config", "opencode", "AGENTS.md")},
	}
	for _, r := range repos {
		for _, f := range []string{"CLAUDE.md", "AGENTS.md"} {
			files = append(files, file{"project:" + r.Label, filepath.Join(r.Path, f)})
		}
	}
	for _, f := range files {
		text, err := readText(f.path)
		if err != nil {
			continue
		}
		mk(entryDraft{ToolEntry: ToolEntry{
			ID:    "instructions:" + Tildify(f.path),
			Kind:  kindInstructions,
			Name:  filepath.Base(f.path),
			Scope: f.scope,
			Description: fmt.Sprintf(
				"%d bytes, %d lines, loaded into every session in scope",
				len(text),
				len(strings.Split(text, "\n")),
			),
			Locations: []string{Tildify(f.path)},
			Invoke:    "loaded by the harness",
			Detail:    map[string]any{detailBytes: len(text)},
		}})
	}
}

// markStatus adds the statuses that need the whole list.
func markStatus(entries []*ToolEntry) {
	for _, kind := range []string{"skill", "cli", kindMCPServer} {
		var ranked []*ToolEntry
		for _, e := range entries {
			if e.Kind == kind && e.Usage.Calls >= 20 {
				ranked = append(ranked, e)
			}
		}
		sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].Usage.Calls > ranked[j].Usage.Calls })
		n := int(math.Max(1, math.Ceil(float64(len(ranked))/10)))
		for i := 0; i < n && i < len(ranked); i++ {
			ranked[i].Status = append(ranked[i].Status, "hot")
		}
	}
	for _, e := range entries {
		if (e.Kind == "skill" || e.Kind == kindMCPServer || e.Kind == "script") && e.Usage.Calls == 0 {
			e.Status = append(e.Status, "unused")
		}
		if e.Usage.Calls >= 10 && float64(e.Usage.Errors)/float64(e.Usage.Calls) >= 0.2 {
			e.Status = append(e.Status, "error-prone")
		}
	}
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// Window is the span of sessions the usage counts come from.
type Window struct {
	From        string `json:"from,omitempty"`
	To          string `json:"to,omitempty"`
	Sessions    int    `json:"sessions"`
	Transcripts int    `json:"transcripts"`
	Deleted     int    `json:"deleted"`
}

// CatalogSummary counts the catalog and says what to do about it.
type CatalogSummary struct {
	Window          Window   `json:"window"`
	Total           int      `json:"total"`
	ByKind          *Counts  `json:"byKind"`
	ByIntent        *Counts  `json:"byIntent"`
	Recommendations []string `json:"recommendations"`
}

// SummarizeCatalog counts the catalog by kind and intent and writes the recommendations.
func SummarizeCatalog(entries []ToolEntry, window Window) CatalogSummary {
	var skills, servers []ToolEntry
	for _, e := range entries {
		switch e.Kind {
		case "skill":
			skills = append(skills, e)
		case kindMCPServer:
			servers = append(servers, e)
		}
	}
	filter := func(xs []ToolEntry, f func(ToolEntry) bool) []ToolEntry {
		var out []ToolEntry
		for _, x := range xs {
			if f(x) {
				out = append(out, x)
			}
		}
		return out
	}
	names := func(xs []ToolEntry, n int) string {
		var parts []string
		for i, e := range xs {
			if i >= n {
				break
			}
			parts = append(parts, e.Name)
		}
		s := strings.Join(parts, ", ")
		if len(xs) > n {
			s += fmt.Sprintf(", and %d more", len(xs)-n)
		}
		return s
	}
	has := func(s string) func(ToolEntry) bool { return func(e ToolEntry) bool { return e.hasStatus(s) } }
	mine := func(e ToolEntry) bool { return e.Scope != "plugin" }
	span := "no sessions scanned"
	if window.From != "" && window.To != "" {
		span = fmt.Sprintf("%s to %s, %d sessions", cut(window.From, 10), cut(window.To, 10), window.Sessions)
	}
	var rec []string
	if d := filter(skills, has("diverged")); len(d) > 0 {
		rec = append(
			rec,
			fmt.Sprintf(
				"%d skill(s) have copies with different content that one session can see at once, so which one runs depends on load order: %s. Keep one copy and link the others to it.",
				len(d),
				names(d, 12),
			),
		)
	}
	if d := filter(skills, has("duplicate")); len(d) > 0 {
		rec = append(
			rec,
			fmt.Sprintf(
				"%d skill(s) are identical copies in several places: %s. Replace the copies with links so they cannot drift.",
				len(d),
				names(d, 12),
			),
		)
	}
	if d := filter(skills, has("differs-across-repos")); len(d) > 0 {
		rec = append(
			rec,
			fmt.Sprintf(
				"%d skill(s) exist in more than one repo with different content: %s. That is fine if each repo needs its own; if they are meant to be the same, one of them is behind.",
				len(d),
				names(d, 12),
			),
		)
	}
	unusedSkills := filter(skills, func(e ToolEntry) bool { return e.hasStatus("unused") && mine(e) })
	usedSkills := filter(skills, func(e ToolEntry) bool { return !e.hasStatus("unused") })
	if len(unusedSkills) > 0 {
		rec = append(
			rec,
			fmt.Sprintf(
				"%d of %d skills you own were never loaded in the window (%s): %s. Either the task never came up or the description does not trigger: check each before deleting.",
				len(unusedSkills),
				len(filter(skills, mine)),
				span,
				names(unusedSkills, 40),
			),
		)
	}
	if d := filter(skills, func(e ToolEntry) bool { return e.hasStatus("unused") && !mine(e) }); len(d) > 0 {
		rec = append(
			rec,
			fmt.Sprintf(
				"%d plugin-provided skill(s) were never loaded: %s. If the plugin is only there for its other features, nothing to do.",
				len(d),
				names(d, 12),
			),
		)
	}
	if d := filter(servers, has("unused")); len(d) > 0 {
		rec = append(
			rec,
			fmt.Sprintf(
				"%d configured MCP server(s) were never called in the window: %s. Each one still costs a connection and tool definitions.",
				len(d),
				names(d, 12),
			),
		)
	}
	if d := filter(entries, has("error-prone")); len(d) > 0 {
		sort.SliceStable(d, func(i, j int) bool { return d[i].Usage.Errors > d[j].Usage.Errors })
		var parts []string
		for i, e := range d {
			if i >= 10 {
				break
			}
			parts = append(parts, fmt.Sprintf("%s %d/%d", e.Name, e.Usage.Errors, e.Usage.Calls))
		}
		rec = append(
			rec,
			fmt.Sprintf(
				"High error rate (20%% or more of calls fail): %s. A failing call that repeats is a missing instruction: put the fix in the tool's own error text or in a skill.",
				strings.Join(parts, ", "),
			),
		)
	}
	allSkills := append(append([]ToolEntry{}, usedSkills...), unusedSkills...)
	mentioned := func(cli string) bool {
		re := mustRei(`(?:^|[^a-z0-9])` + escapeRe(cli) + `(?:[^a-z0-9]|$)`)
		for _, s := range allSkills {
			if re.Test(s.Name + " " + s.Description) {
				return true
			}
		}
		return false
	}
	uncovered := filter(entries, func(e ToolEntry) bool {
		return e.Kind == "cli" && e.Intent != "shell-utility" && e.Usage.Calls >= 100 && !mentioned(e.Name)
	})
	sort.SliceStable(uncovered, func(i, j int) bool { return uncovered[i].Usage.Calls > uncovered[j].Usage.Calls })
	if len(uncovered) > 12 {
		uncovered = uncovered[:12]
	}
	if len(uncovered) > 0 {
		var parts []string
		for _, e := range uncovered {
			parts = append(parts, fmt.Sprintf("%s (%d)", e.Name, e.Usage.Calls))
		}
		rec = append(
			rec,
			fmt.Sprintf(
				"Heavily used command-line tools that no skill mentions: %s. Where their use follows a routine, write the routine down once as a skill or a script.",
				strings.Join(parts, ", "),
			),
		)
	}
	callsOf := func(id string) int {
		for _, e := range entries {
			if e.ID == id {
				return e.Usage.Calls
			}
		}
		return 0
	}
	bash, read := callsOf("tool:Bash"), callsOf("tool:Read")
	shellReads := callsOf("cli:head") + callsOf("cli:cat") + callsOf("cli:sed") + callsOf("cli:tail")
	if bash > 5*max(1, read) && shellReads > read {
		rec = append(
			rec,
			fmt.Sprintf(
				"The shell does most of the reading: %d shell calls against %d calls to the file-read tool, and head, cat, sed and tail appear %d times in those shell calls. Shell pipelines compose several steps in one call, which is the pattern the code-as-action research favors; the cost is that their output is not tracked as file reads by the harness.",
				bash,
				read,
				shellReads,
			),
		)
	}
	if d := filter(entries, func(e ToolEntry) bool { return e.Intent == "uncategorized" }); len(d) > 0 {
		rec = append(
			rec,
			fmt.Sprintf(
				`%d tool(s) match no intent rule: %s. Add a rule to the machine config so "which tool for X" can reach them.`,
				len(d),
				names(d, 25),
			),
		)
	}
	if rec == nil {
		rec = []string{}
	}
	return CatalogSummary{
		Window: window, Total: len(entries),
		ByKind:          CountBy(entries, func(e ToolEntry) string { return e.Kind }),
		ByIntent:        CountBy(entries, func(e ToolEntry) string { return e.Intent }),
		Recommendations: rec,
	}
}
