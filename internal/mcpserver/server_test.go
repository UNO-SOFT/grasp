// Copyright 2026 Tamás Gulácsi.
//
// SPDX-License-Identifier: AGPL-3.0

package mcpserver

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/UNO-SOFT/grasp/internal/memory"
)

func testStore(t *testing.T) *memory.Store {
	t.Helper()
	dir := t.TempDir()
	return memory.NewStoreFiles(
		filepath.Join(dir, "global", "memory.json"),
		filepath.Join(dir, "project", ".grasp", "memory.json"),
	)
}

func connect(t *testing.T, store *memory.Store) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	t1, t2 := mcp.NewInMemoryTransports()
	ss, err := New(store).Connect(ctx, t1, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	if res.IsError {
		t.Fatalf("call %s returned error: %v", name, res.Content)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestToolsListed(t *testing.T) {
	cs := connect(t, testStore(t))
	want := map[string]bool{
		"memory_save": true, "memory_search": true, "memory_read": true,
		"memory_delete": true, "memory_link": true, "memory_practice": true,
		"memory_feedback": true, "memory_inject": true,
	}
	for tool, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatalf("list tools: %v", err)
		}
		delete(want, tool.Name)
	}
	if len(want) != 0 {
		t.Errorf("missing tools: %v", want)
	}
}

func TestSaveSearchReadAndFeedback(t *testing.T) {
	cs := connect(t, testStore(t))

	out := call(t, cs, "memory_save", map[string]any{
		"scope": "project", "type": "fact", "title": "Build uses make",
		"content": "Run make check before committing.", "tags": []string{"build", "go"},
	})
	if !strings.HasPrefix(out, "saved ") {
		t.Fatalf("save output = %q", out)
	}
	id := strings.Fields(out)[1]

	out = call(t, cs, "memory_search", map[string]any{"query": "make"})
	if !strings.Contains(out, id) || !strings.Contains(out, "Run make check") {
		t.Errorf("search output = %q", out)
	}

	out = call(t, cs, "memory_read", map[string]any{"id": id})
	if !strings.Contains(out, "Build uses make") || !strings.Contains(out, "tags: build, go") {
		t.Errorf("read output = %q", out)
	}

	out = call(t, cs, "memory_feedback", map[string]any{"id": id, "useful": false})
	if !strings.Contains(out, "not useful") || !strings.Contains(out, "confidence") {
		t.Errorf("feedback output = %q", out)
	}

	if out = call(t, cs, "memory_delete", map[string]any{"id": id}); out != "deleted "+id {
		t.Errorf("delete output = %q", out)
	}
}

func TestLinkPracticeInject(t *testing.T) {
	cs := connect(t, testStore(t))
	first := strings.Fields(call(t, cs, "memory_save", map[string]any{
		"type": "fact", "title": "one", "content": "first fragment",
	}))[1]
	second := strings.Fields(call(t, cs, "memory_save", map[string]any{
		"scope": "global", "type": "guide", "title": "Deploy", "content": "1. test\n2. ship",
	}))[1]

	if out := call(t, cs, "memory_link", map[string]any{"from": first, "relation": "supports", "to": second}); !strings.Contains(out, "supports") {
		t.Errorf("link output = %q", out)
	}
	if out := call(t, cs, "memory_read", map[string]any{"id": first}); !strings.Contains(out, "supports") {
		t.Errorf("read after link = %q", out)
	}
	if out := call(t, cs, "memory_practice", map[string]any{"id": second, "success": true}); !strings.Contains(out, "uses=1 successes=1") {
		t.Errorf("practice output = %q", out)
	}
	out := call(t, cs, "memory_inject", map[string]any{})
	for _, want := range []string{"## Durable memory", "first fragment", "Deploy", "used 1x"} {
		if !strings.Contains(out, want) {
			t.Errorf("inject output missing %q:\n%s", want, out)
		}
	}
}

func TestToolErrorIsReported(t *testing.T) {
	cs := connect(t, testStore(t))
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "memory_read", Arguments: map[string]any{"id": "missing"},
	})
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if !res.IsError {
		t.Errorf("missing fragment did not produce a tool error: %v", res.Content)
	}
}
