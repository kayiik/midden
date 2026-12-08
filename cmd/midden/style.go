package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/kayiik/midden/internal/style"
)

func runStyle(args []string, out io.Writer) error {
	action := "show"
	if len(args) > 0 && (args[0] == "show" || args[0] == "init") {
		action = args[0]
		args = args[1:]
	}
	fs, service, asJSON := materialFlags("style " + action)
	file := fs.String("file", "", "explicit style file to read")
	destination := fs.String("out", style.Filename, "new style file for init")
	user := fs.Bool("user", false, "create user-level style in Midden's state folder")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: midden style show|init [flags]")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	if action == "init" {
		path := *destination
		if *user {
			path = filepath.Join(service.State, "style.md")
		}
		if err := style.Init(path, service.Roots); err != nil {
			return err
		}
		if *asJSON {
			return emitMaterial(out, true, map[string]any{"path": path, "created": true})
		}
		fmt.Fprintln(out, path)
		return nil
	}
	selected, err := style.Load(cwd, service.State, *file)
	if err != nil {
		return err
	}
	if *asJSON {
		return emitMaterial(out, true, selected)
	}
	fmt.Fprintln(out, selected.Text)
	return nil
}
