package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/kayiik/midden/internal/adapter"
	middenbundle "github.com/kayiik/midden/internal/bundle"
)

func checkBundleDestination(collection, out string) error {
	if err := adapter.CheckDestination(out, adapter.EnvironmentRoots()); err != nil {
		return err
	}
	return adapter.CheckDestination(out, adapter.Roots{Claude: collection, Strict: true})
}

func runBundle(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: midden skill bundle|flow bundle|corpus export")
	}
	switch args[0] {
	case "skill":
		if len(args) < 2 || args[1] != "bundle" {
			return fmt.Errorf("usage: midden skill bundle --name NAME --collection COLLECTION --out DIR [--skills DIR]")
		}
		return runSkillBundle(args[2:], out)
	case "flow":
		if len(args) < 2 || args[1] != "bundle" {
			return fmt.Errorf("usage: midden flow bundle INTENT.json --collection COLLECTION --out DIR")
		}
		return runFlowBundle(args[2:], out)
	case "corpus":
		if len(args) < 2 || args[1] != "export" {
			return fmt.Errorf("usage: midden corpus export --collection COLLECTION --out DIR")
		}
		return runCorpusExport(args[2:], out)
	default:
		return fmt.Errorf("unknown bundle operation %q", args[0])
	}
}

func runSkillBundle(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("skill bundle", flag.ContinueOnError)
	name := fs.String("name", "", "skill folder name")
	collection := fs.String("collection", "", "verified source collection")
	destination := fs.String("out", "", "new bundle directory")
	skills := fs.String("skills", "", "explicit source skill folders")
	asJSON := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	explicitSkills := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "skills" {
			explicitSkills = true
		}
	})
	if fs.NArg() != 0 || *name == "" || *collection == "" || *destination == "" {
		return fmt.Errorf("usage: midden skill bundle --name NAME --collection COLLECTION --out DIR [--skills DIR]")
	}
	if explicitSkills && strings.TrimSpace(*skills) == "" {
		return fmt.Errorf("skill source root is required")
	}
	if err := checkBundleDestination(*collection, *destination); err != nil {
		return err
	}
	result, err := middenbundle.CreateSkillBundle(*skills, *name, *collection, *destination)
	if err != nil {
		return err
	}
	return emitMaterial(out, *asJSON, result)
}

func runFlowBundle(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("flow bundle", flag.ContinueOnError)
	collection := fs.String("collection", "", "verified source collection")
	destination := fs.String("out", "", "new flow bundle directory")
	asJSON := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() != 1 || *collection == "" || *destination == "" {
		return fmt.Errorf("usage: midden flow bundle INTENT.json --collection COLLECTION --out DIR")
	}
	if err := checkBundleDestination(*collection, *destination); err != nil {
		return err
	}
	result, err := middenbundle.CreateFlowBundle(fs.Arg(0), *collection, *destination)
	if err != nil {
		return err
	}
	return emitMaterial(out, *asJSON, result)
}

func runCorpusExport(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("corpus export", flag.ContinueOnError)
	collection := fs.String("collection", "", "verified source collection")
	destination := fs.String("out", "", "new corpus directory")
	privacy := fs.String("privacy", "private", "privacy tier: public, team or private")
	seed := fs.Int64("seed", 0, "deterministic split seed")
	asJSON := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() != 0 || *collection == "" || *destination == "" {
		return fmt.Errorf("usage: midden corpus export --collection COLLECTION --out DIR")
	}
	if err := checkBundleDestination(*collection, *destination); err != nil {
		return err
	}
	result, err := middenbundle.CreateCorpus(*collection, *destination, *privacy, *seed)
	if err != nil {
		return err
	}
	return emitMaterial(out, *asJSON, result)
}
