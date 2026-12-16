package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/kayiik/midden/internal/mcp"
)

type mcpBuffer struct{ bytes.Buffer }

func (b *mcpBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 1<<20 {
		return 0, errors.New("Core output exceeds MCP limit")
	}
	return b.Buffer.Write(p)
}

func cmdMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	timeout := fs.Duration("timeout", 2*time.Minute, "deadline for each deterministic tool call")
	skills := fs.String("skills", "", "installed skill directory for skill bundles")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *timeout <= 0 || *timeout > 10*time.Minute {
		return fmt.Errorf("mcp accepts stdio and a timeout from 0 to 10 minutes")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { <-ctx.Done(); os.Stdin.Close() }()
	run := func(ctx context.Context, args []string) ([]byte, error) {
		if *skills != "" && len(args) >= 2 && args[0] == "skill" && args[1] == "bundle" {
			args = append(args, "--skills="+*skills)
		}
		command := exec.CommandContext(ctx, self, args...)
		var output, diagnostics mcpBuffer
		command.Stdout, command.Stderr = &output, &diagnostics
		err := command.Run()
		if err != nil {
			return output.Bytes(), fmt.Errorf("Core call failed: %s", diagnostics.String())
		}
		return output.Bytes(), nil
	}
	return mcp.Serve(ctx, os.Stdin, os.Stdout, run, version, *timeout)
}
