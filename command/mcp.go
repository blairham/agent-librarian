// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/blairham/agent-librarian/librarian"
)

// The MCP server: five read-only tools, grouped by what the agent is trying to do, not by data source.
// Anything that changes memory (decide, flag, apply) stays in the CLI, behind the harness's own
// permission checks. Errors come back as text the model can act on.

type recallIn struct {
	Query    string `json:"query"`
	Project  string `json:"project,omitempty"  jsonschema:"Claude project key or a unique part of it, e.g. the repo name. Default: the project with the most notes."`
	K        int    `json:"k,omitempty"        jsonschema:"how many hits, 1 to 30"`
	Sessions bool   `json:"sessions,omitempty" jsonschema:"search what the user asked in past sessions instead of notes"`
}

type noteIn struct {
	Ref     string `json:"ref"               jsonschema:"File name, note name, or a distinctive part of either."`
	Project string `json:"project,omitempty" jsonschema:"Claude project key or a unique part of it, e.g. the repo name. Default: the project with the most notes."`
}

type draftIn struct {
	Draft   string `json:"draft"`
	Project string `json:"project,omitempty" jsonschema:"Claude project key or a unique part of it, e.g. the repo name. Default: the project with the most notes."`
}

type findToolIn struct {
	Query  string `json:"query,omitempty"`
	Intent string `json:"intent,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Status string `json:"status,omitempty"`
	K      int    `json:"k,omitempty"      jsonschema:"how many results, 1 to 60"`
}

type statusIn struct {
	Project string `json:"project,omitempty" jsonschema:"Claude project key or a unique part of it, e.g. the repo name. Default: the project with the most notes."`
	Top     int    `json:"top,omitempty"     jsonschema:"how many queue items, 0 to 50"`
}

func reply(v any, err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		msg := err.Error()
		if errors.Is(err, librarian.ErrNotScanned) {
			msg += " Run it in a shell: librarian scan"
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: msg}}, IsError: true}, nil, nil
	}
	text, ok := v.(string)
	if !ok {
		text = librarian.MarshalIndent(v)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
}

func clamp(n, lo, hi, def int) int {
	if n == 0 {
		return def
	}
	return max(lo, min(hi, n))
}

// NewMCPServer builds the server with its five tools.
func NewMCPServer(cfg librarian.Config) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "librarian", Version: Version}, nil)
	pick := func(p string) (string, error) {
		if p == "" {
			return "", nil
		}
		return librarian.DefaultProject(cfg, p)
	}

	mcp.AddTool(
		s,
		&mcp.Tool{
			Name:        "recall",
			Description: "Search saved memory notes by topic. Each hit carries its age in days, a provenance grade (A = traceable origin, evidence and date; D = nothing to trace) and cautions (stale references, possible contradictions, flags). Treat a hit with cautions as a lead to verify, not as a fact. Set sessions=true to search what the user asked in past sessions instead.",
		},
		func(_ context.Context, _ *mcp.CallToolRequest, in recallIn) (*mcp.CallToolResult, any, error) {
			if in.Sessions {
				return reply(librarian.RecallPrompts(cfg, in.Query, clamp(in.K, 1, 30, 10)))
			}
			p, err := pick(in.Project)
			if err != nil {
				return reply(nil, err)
			}
			return reply(librarian.Recall(cfg, in.Query, librarian.RecallOptions{Project: p, K: clamp(in.K, 1, 30, 8)}))
		},
	)

	mcp.AddTool(
		s,
		&mcp.Tool{
			Name:        nounNote,
			Description: "Read one memory note with everything known about it: full text, which session wrote it and what the user had asked, the evidence it cites, findings from the last audit, warning flags, and past librarian decisions.",
		},
		func(_ context.Context, _ *mcp.CallToolRequest, in noteIn) (*mcp.CallToolResult, any, error) {
			p, err := pick(in.Project)
			if err != nil {
				return reply(nil, err)
			}
			n, err := librarian.GetNoteInfo(cfg, in.Ref, p, time.Time{})
			if err == nil && n == nil {
				return reply(fmt.Sprintf("No note matches %q. Try recall with a topic.", in.Ref), nil)
			}
			return reply(n, err)
		},
	)

	mcp.AddTool(
		s,
		&mcp.Tool{
			Name:        "check_before_write",
			Description: "Call before saving a new memory note. Give the draft text; get back the existing notes it overlaps or may contradict, and advice: update the old note, link to it, or flag a contradiction. Never write a second note that disagrees with an existing one without doing this.",
		},
		func(_ context.Context, _ *mcp.CallToolRequest, in draftIn) (*mcp.CallToolResult, any, error) {
			p, err := librarian.DefaultProject(cfg, in.Project)
			if err != nil {
				return reply(nil, err)
			}
			return reply(librarian.CheckDraft(cfg, in.Draft, librarian.DraftOptions{Project: p}))
		},
	)

	mcp.AddTool(
		s,
		&mcp.Tool{
			Name:        "find_tool",
			Description: "Which tool for this job? Search the catalog of skills, MCP servers, command-line tools, scripts and hooks on this machine by task or keyword, optionally within an intent group (observe, build-test, version-control, deploy-cloud, perf, security, docs-lookup, plan-design, comms-tracking, memory-knowledge, …). Results show how to call each tool, how often it has actually been used, and status such as unused, duplicate, diverged or error-prone.",
		},
		func(_ context.Context, _ *mcp.CallToolRequest, in findToolIn) (*mcp.CallToolResult, any, error) {
			list, err := librarian.Tools(
				cfg,
				librarian.ToolFilter{
					Query:  in.Query,
					Intent: in.Intent,
					Kind:   in.Kind,
					Status: in.Status,
					K:      clamp(in.K, 1, 60, 12),
				},
			)
			if err != nil {
				return reply(nil, err)
			}
			out := make([]map[string]any, 0, len(list))
			for _, e := range list {
				out = append(
					out,
					map[string]any{
						"name":        e.Name,
						"kind":        e.Kind,
						"intent":      e.Intent,
						"scope":       e.Scope,
						"call":        e.Invoke,
						"description": e.Description,
						"calls":       e.Usage.Calls,
						"errors":      e.Usage.Errors,
						"lastUsed":    cut(e.Usage.Last, 10),
						"status":      e.Status,
					},
				)
			}
			return reply(out, nil)
		},
	)

	mcp.AddTool(
		s,
		&mcp.Tool{
			Name:        "library_status",
			Description: "State of the memory library: note counts by type, provenance grades, how full the injected index is, findings by check, and the top of the review queue (the notes most likely to be stale, duplicated or contradicted, with a suggested action for each). Use it to decide whether a librarian pass is due.",
		},
		func(_ context.Context, _ *mcp.CallToolRequest, in statusIn) (*mcp.CallToolResult, any, error) {
			chosen, err := librarian.DefaultProject(cfg, in.Project)
			if err != nil {
				return reply(nil, err)
			}
			st, err := librarian.GetStatus(cfg, time.Time{})
			if err != nil {
				return reply(nil, err)
			}
			top := 10
			if in.Top > 0 {
				top = min(in.Top, 50)
			}
			four := 4.0
			q, err := librarian.Queue(cfg, librarian.QueueOptions{Project: chosen, Top: top, MinScore: &four})
			if err != nil {
				return reply(nil, err)
			}
			var project any
			others := []map[string]any{}
			for _, p := range st.Projects {
				if p.Project == chosen {
					project = p
				} else {
					others = append(others, map[string]any{"project": p.Project, "notes": p.Notes})
				}
			}
			queue := []map[string]any{}
			for _, i := range q {
				why := []string{}
				for _, f := range i.Findings {
					if f.Severity != "info" {
						why = append(why, f.Detail)
					}
				}
				queue = append(
					queue,
					map[string]any{
						"file":     i.File,
						"score":    i.Score,
						"consider": i.Action,
						"type":     i.Type,
						"ageDays":  i.AgeDays,
						"grade":    i.Provenance.Grade,
						"why":      why,
					},
				)
			}
			out := map[string]any{
				"lastScan":      st.LastScan,
				"window":        st.Window,
				"project":       project,
				"otherProjects": others,
				"queue":         queue,
			}
			// Present only when the last scan is late and session evidence is at risk.
			if st.Scan.Warning != "" {
				out["scanWarning"] = st.Scan.Warning
			}
			return reply(out, nil)
		},
	)
	return s
}

// MCPCommand runs the read-only MCP server on stdio.
type MCPCommand struct{ Meta }

func (c *MCPCommand) Name() string     { return "mcp" }
func (c *MCPCommand) Synopsis() string { return "Run the read-only MCP server on stdio" }

func (c *MCPCommand) Help() string {
	return helpText(`
Usage: librarian mcp

  Serve five read-only tools over MCP on stdio: recall, note,
  check_before_write, find_tool and library_status. It is for harnesses that
  cannot run shell commands; with a shell, the command line composes better
  and adds no tool definitions to the context. Anything that changes memory
  stays in the command line. Register it with:

    claude mcp add --scope user librarian -- librarian mcp
`)
}

func (c *MCPCommand) Run(args []string) int {
	if _, ok := c.Parse(c.Name(), nil, args); !ok {
		return 1
	}
	cfg, err := c.Config()
	if err != nil {
		return c.fail(err)
	}
	if err := NewMCPServer(cfg).Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		return c.fail(err)
	}
	return 0
}
