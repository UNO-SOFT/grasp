// Copyright 2026 Tamás Gulácsi.
//
// SPDX-License-Identifier: AGPL-3.0

// Package mcpserver exposes the grasp memory store over the Model Context
// Protocol using the official Go SDK (github.com/modelcontextprotocol/go-sdk).
//
// The tool surface mirrors the memory tools of fred: save, search, read,
// delete, link, practice and feedback, plus inject for rendering the
// system-prompt memory block. Every tool call is serialized because the
// underlying JSON store is load-modify-save without its own lock.
package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/UNO-SOFT/grasp/internal/memory"
)

// Version is the implementation version advertised in the MCP handshake.
const Version = "0.1.0"

// instructions are sent to the client during initialization.
const instructions = "Use memory_search before starting work and memory_save for durable knowledge (facts, patterns, lessons, warnings, context, guides). Trust remembered fragments but verify anything that touches the current code."

// New builds an MCP server backed by store.
func New(store *memory.Store) *mcp.Server {
	t := &memoryTools{store: store}
	s := mcp.NewServer(&mcp.Implementation{Name: "grasp", Version: Version}, &mcp.ServerOptions{
		Instructions: instructions,
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "memory_save",
		Description: "Save a durable memory fragment for future sessions. Use \"project\" for facts about this repository and \"global\" for general knowledge. Types: fact, pattern, lesson, warning, context, guide. Keep the title short and the content self-contained; do not save transient task state.",
		InputSchema: schema(`{"type":"object","properties":{"scope":{"type":"string","enum":["global","project"],"description":"where to store it (default project)"},"type":{"type":"string","enum":["fact","pattern","lesson","warning","context","guide"],"description":"fragment type (default fact)"},"title":{"type":"string","description":"short one-line title"},"content":{"type":"string","description":"the durable knowledge, with concrete identifiers"},"tags":{"type":"array","items":{"type":"string"},"description":"optional search tags"}},"required":["title","content"]}`),
	}, t.save)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "memory_search",
		Description: "Search durable memory before starting a task, and to recall earlier lessons, warnings and guides. Matches title, content and tags across the project and global memory files.",
		InputSchema: schema(`{"type":"object","properties":{"query":{"type":"string","description":"words to match (empty lists the newest fragments)"},"scope":{"type":"string","enum":["all","global","project"],"description":"default all"},"limit":{"type":"integer","description":"maximum results (default 10, max 50)"}}}`),
	}, t.search)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "memory_read",
		Description: "Read one memory fragment by id, including its relations.",
		InputSchema: schema(`{"type":"object","properties":{"id":{"type":"string"},"scope":{"type":"string","enum":["all","global","project"],"description":"default all"}},"required":["id"]}`),
	}, t.read)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "memory_delete",
		Description: "Delete a memory fragment that is wrong, obsolete or superseded.",
		InputSchema: schema(`{"type":"object","properties":{"id":{"type":"string"},"scope":{"type":"string","enum":["all","global","project"],"description":"default all"}},"required":["id"]}`),
	}, t.remove)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "memory_link",
		Description: "Relate two memory fragments: supports, contradicts, supersedes or related_to.",
		InputSchema: schema(`{"type":"object","properties":{"from":{"type":"string"},"relation":{"type":"string","enum":["supports","contradicts","supersedes","related_to"]},"to":{"type":"string"},"scope":{"type":"string","enum":["all","global","project"],"description":"default all"}},"required":["from","relation","to"]}`),
	}, t.link)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "memory_practice",
		Description: "Record that a guide (or other fragment) was used after applying it, and whether it worked. This tracks its success rate.",
		InputSchema: schema(`{"type":"object","properties":{"id":{"type":"string"},"success":{"type":"boolean"},"scope":{"type":"string","enum":["all","global","project"],"description":"default all"}},"required":["id"]}`),
	}, t.practice)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "memory_feedback",
		Description: "Record a verdict on one memory fragment: useful=true when it turned out correct and helped, useful=false when it was wrong, stale or misleading. Negative feedback lowers its confidence so it stops being offered.",
		InputSchema: schema(`{"type":"object","properties":{"id":{"type":"string"},"useful":{"type":"boolean"},"scope":{"type":"string","enum":["all","global","project"],"description":"default all"}},"required":["id","useful"]}`),
	}, t.feedback)

	mcp.AddTool(s, &mcp.Tool{
		Name:        "memory_inject",
		Description: "Render the durable-memory block for a system prompt: the most valuable fragments in full, an index of the next tier, and guides with their usage record, fitted to token budgets. Returns an empty string when memory is empty.",
		InputSchema: schema(`{"type":"object","properties":{"full_tokens":{"type":"integer","description":"token budget for full fragments (default 800, negative disables)"},"summary_tokens":{"type":"integer","description":"token budget for the index (default 300, negative disables)"},"guide_tokens":{"type":"integer","description":"token budget for guides (default 300, negative disables)"},"full_count":{"type":"integer","description":"maximum full fragments (default 8)"},"summary_count":{"type":"integer","description":"maximum index lines (default 20)"},"guide_count":{"type":"integer","description":"maximum guide lines (default 6)"},"max_learnings":{"type":"integer","description":"maximum tags shown per guide (default 2)"},"count_impressions":{"type":"boolean","description":"record that the shown fragments were offered (default false)"}}}`),
	}, t.inject)

	return s
}

func schema(s string) json.RawMessage { return json.RawMessage(s) }

func parseScope(s string) memory.Scope {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "all":
		return memory.All
	case "global":
		return memory.Global
	case "project":
		return memory.Project
	default:
		return memory.Scope(strings.ToLower(strings.TrimSpace(s)))
	}
}

type memoryTools struct {
	mu    sync.Mutex
	store *memory.Store
}

func text(s string) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}, nil, nil
}

type saveInput struct {
	Scope   string   `json:"scope"`
	Type    string   `json:"type"`
	Title   string   `json:"title"`
	Content string   `json:"content"`
	Tags    []string `json:"tags"`
}

func (t *memoryTools) save(_ context.Context, _ *mcp.CallToolRequest, in saveInput) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	scope := parseScope(in.Scope)
	if scope == memory.All {
		scope = memory.Project
	}
	f, err := t.store.Add(scope, memory.Fragment{
		Type: in.Type, Title: in.Title, Content: in.Content, Tags: in.Tags,
	})
	if err != nil {
		return nil, nil, err
	}
	return text(fmt.Sprintf("saved %s [%s] %s", f.ID, f.Type, f.Title))
}

type searchInput struct {
	Query string `json:"query"`
	Scope string `json:"scope"`
	Limit int    `json:"limit"`
}

func (t *memoryTools) search(_ context.Context, _ *mcp.CallToolRequest, in searchInput) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	fs, err := t.store.Search(parseScope(in.Scope), in.Query, in.Limit)
	if err != nil {
		return nil, nil, err
	}
	// Reading a fragment is the strongest positive signal memory has, so a
	// result the model is handed counts as a use.
	for _, f := range fs {
		if f.Scope != "" {
			_, _ = t.store.Access(f.Scope, f.ID)
		}
	}
	return text(memory.FormatFull(fs))
}

type readInput struct {
	ID    string `json:"id"`
	Scope string `json:"scope"`
}

func (t *memoryTools) read(_ context.Context, _ *mcp.CallToolRequest, in readInput) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	scope := parseScope(in.Scope)
	f, err := t.store.Get(scope, in.ID)
	if err != nil {
		return nil, nil, err
	}
	if f.Scope != "" {
		_, _ = t.store.Access(f.Scope, in.ID)
	}
	rels, err := t.store.Relations(scope, in.ID)
	if err != nil {
		return nil, nil, err
	}
	return text(memory.FormatFull([]memory.Fragment{f}) + memory.FormatRelations(rels))
}

func (t *memoryTools) remove(_ context.Context, _ *mcp.CallToolRequest, in readInput) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.store.Delete(parseScope(in.Scope), in.ID); err != nil {
		return nil, nil, err
	}
	return text("deleted " + in.ID)
}

type linkInput struct {
	From     string `json:"from"`
	Relation string `json:"relation"`
	To       string `json:"to"`
	Scope    string `json:"scope"`
}

func (t *memoryTools) link(_ context.Context, _ *mcp.CallToolRequest, in linkInput) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.store.Link(parseScope(in.Scope), in.From, in.Relation, in.To); err != nil {
		return nil, nil, err
	}
	return text(fmt.Sprintf("linked %s --%s--> %s", in.From, in.Relation, in.To))
}

type practiceInput struct {
	ID      string `json:"id"`
	Success bool   `json:"success"`
	Scope   string `json:"scope"`
}

func (t *memoryTools) practice(_ context.Context, _ *mcp.CallToolRequest, in practiceInput) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := t.store.Practice(parseScope(in.Scope), in.ID, in.Success)
	if err != nil {
		return nil, nil, err
	}
	return text(fmt.Sprintf("recorded use of %s (uses=%d successes=%d failures=%d)",
		f.ID, f.Uses, f.Successes, f.Failures))
}

type feedbackInput struct {
	ID     string `json:"id"`
	Useful bool   `json:"useful"`
	Scope  string `json:"scope"`
}

func (t *memoryTools) feedback(_ context.Context, _ *mcp.CallToolRequest, in feedbackInput) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, err := t.store.Feedback(parseScope(in.Scope), in.ID, in.Useful)
	if err != nil {
		return nil, nil, err
	}
	verdict := "useful"
	if !in.Useful {
		verdict = "not useful"
	}
	return text(fmt.Sprintf("%s %s: %s (confidence %.2f, %s)", f.ID, verdict, f.Title,
		f.Confidence, memory.ConfidenceBand(f.Confidence)))
}

type injectInput struct {
	FullTokens       int  `json:"full_tokens"`
	SummaryTokens    int  `json:"summary_tokens"`
	GuideTokens      int  `json:"guide_tokens"`
	FullCount        int  `json:"full_count"`
	SummaryCount     int  `json:"summary_count"`
	GuideCount       int  `json:"guide_count"`
	MaxLearnings     int  `json:"max_learnings"`
	CountImpressions bool `json:"count_impressions"`
}

func (t *memoryTools) inject(_ context.Context, _ *mcp.CallToolRequest, in injectInput) (*mcp.CallToolResult, any, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	cfg := memory.InjectConfig{
		FullTokens:       in.FullTokens,
		SummaryTokens:    in.SummaryTokens,
		GuideTokens:      in.GuideTokens,
		FullCount:        in.FullCount,
		SummaryCount:     in.SummaryCount,
		GuideCount:       in.GuideCount,
		MaxLearnings:     in.MaxLearnings,
		CountImpressions: in.CountImpressions,
	}
	block, _, err := t.store.Inject(cfg)
	if err != nil {
		return nil, nil, err
	}
	return text(block)
}
