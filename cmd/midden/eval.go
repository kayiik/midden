package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/kayiik/midden/internal/eval"
	"github.com/kayiik/midden/internal/index"
)

func runEval(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: midden eval add|run")
	}
	switch args[0] {
	case "add":
		return runEvalAdd(args[1:], out)
	case "run":
		return runEvalRun(args[1:], out)
	default:
		return fmt.Errorf("unknown eval operation %q", args[0])
	}
}

func runEvalAdd(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("eval add", flag.ContinueOnError)
	dir := fs.String("dir", filepath.Join(index.Dir(), "eval"), "eval fixture directory")
	name := fs.String("name", "", "fixture name")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("eval add requires one fixture JSON file")
	}
	raw, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	path, err := eval.Add(*dir, *name, raw)
	if err != nil {
		return err
	}
	return emitMaterial(out, false, map[string]any{"path": path})
}

func runEvalRun(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("eval run", flag.ContinueOnError)
	dir := fs.String("dir", filepath.Join(index.Dir(), "eval"), "eval fixture directory")
	asJSON := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("eval run accepts no positional arguments")
	}
	report, runErr := eval.Run(*dir)
	if *asJSON {
		if err := emitMaterial(out, true, report); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(out, "eval tests=%d passed=%d failed=%d valid=%t\n",
			report.Tests, report.Passed, report.Failed, report.Valid)
		for _, failure := range report.Failures {
			fmt.Fprintf(out, "FAIL %s: %s\n", failure.Fixture, failure.Reason)
		}
	}
	if runErr != nil {
		return runErr
	}
	return nil
}
