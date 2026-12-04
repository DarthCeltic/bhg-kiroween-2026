package main

import (
	"context"
	"errors"
	"os"
	"os/signal"

	"github.com/DarthCeltic/brain-housing-group/internal/mcp"
)

func runMCPCommand() error {
	listenAddress := os.Getenv("BHG_LISTEN_ADDR")
	if listenAddress == "" {
		listenAddress = "127.0.0.1:8787"
	}
	core, err := mcp.NewCoreAPI(listenAddress)
	if err != nil {
		return err
	}
	defer core.Close()
	projectRoot := os.Getenv("BHG_PROJECT_ROOT")
	if projectRoot == "" {
		workingDirectory, err := os.Getwd()
		if err != nil {
			return errors.New("could not determine BHG MCP project directory")
		}
		projectRoot, err = mcp.DiscoverProjectRoot(workingDirectory)
		if err != nil {
			return err
		}
	}
	documents, err := mcp.NewProjectDocuments(projectRoot)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return mcp.Serve(ctx, core, documents, os.Stdin, os.Stdout)
}
