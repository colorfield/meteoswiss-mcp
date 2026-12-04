// Command meteoswiss-mcp is an MCP server that answers weather questions
// about Swiss places from MeteoSwiss open data. It speaks MCP over stdio:
// an MCP client (Claude Code, Claude Desktop…) starts it as a subprocess.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/colorfield/meteoswiss-mcp/internal/meteoswiss"
	"github.com/colorfield/meteoswiss-mcp/internal/server"
)

// version is set at build time: go build -ldflags "-X main.version=1.0.0".
var version = "dev"

func main() {
	logLevel := flag.String("log-level", "info", "log level: debug, info, warn or error")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}

	var level slog.Level
	if err := level.UnmarshalText([]byte(*logLevel)); err != nil {
		fmt.Fprintf(os.Stderr, "invalid -log-level %q: %v\n", *logLevel, err)
		os.Exit(2)
	}
	// stdout carries the MCP protocol: logs must go to stderr only.
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	service := meteoswiss.NewService(meteoswiss.NewClient(version), time.Now)
	slog.Info("starting meteoswiss-mcp", "version", version, "transport", "stdio")
	return server.New(service, version).Run(ctx, &mcp.StdioTransport{})
}
