// Copyright 2026 Tamás Gulácsi.
//
// SPDX-License-Identifier: AGPL-3.0

// grasp is a stdio Model Context Protocol server exposing durable memory in
// the spirit of lemma: fragments with confidence that evolves through use,
// relations, guides with practice records, and prompt-ready injection.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/UNO-SOFT/grasp/internal/mcpserver"
	"github.com/UNO-SOFT/grasp/internal/memory"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("grasp: %v", err)
	}
}

func run() error {
	cwd := flag.String("cwd", ".", "project directory (project memory lives in <cwd>/.grasp/memory.json)")
	globalPath := flag.String("global", "", "global memory file (default $XDG_DATA_HOME/grasp/memory.json)")
	projectPath := flag.String("project", "", "project memory file (default <cwd>/.grasp/memory.json)")
	decay := flag.String("decay", string(memory.DecayLinear), "decay model: linear or ebbinghaus")
	flag.Parse()

	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flag.Arg(0))
	}
	model := memory.DecayModel(*decay)
	if model != memory.DecayLinear && model != memory.DecayEbbinghaus {
		return fmt.Errorf("invalid decay model %q (want linear or ebbinghaus)", *decay)
	}

	store, err := memory.NewStore(*cwd)
	if err != nil {
		return err
	}
	if *globalPath != "" || *projectPath != "" {
		g, p := store.GlobalPath(), store.ProjectPath()
		if *globalPath != "" {
			g = *globalPath
		}
		if *projectPath != "" {
			p = *projectPath
		}
		store = memory.NewStoreFiles(g, p)
	}
	store.SetDecayModel(model)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := mcpserver.New(store)
	if err := srv.Run(ctx, &mcp.StdioTransport{}); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}
