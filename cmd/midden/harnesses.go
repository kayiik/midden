package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/harness"
	"github.com/kayiik/midden/internal/index"
)

func cmdHarnesses(args []string) error {
	fs := flag.NewFlagSet("harnesses", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	list := harness.All()
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		roots := adapter.EnvironmentRoots()
		sourceEnvironment := adapter.EffectiveSourceEnvironment(roots)
		harnessDir, err := adapter.ResolveExplicitRoot(os.Getenv("MIDDEN_HARNESS_DIR"))
		if err != nil {
			return err
		}
		state, err := adapter.ResolveExplicitRoot(index.Dir())
		if err != nil {
			return err
		}
		return enc.Encode(map[string]any{
			"schema":             harness.Schema,
			"profiles":           list,
			"harness_dir":        harnessDir,
			"state_dir":          state,
			"source_environment": sourceEnvironment,
		})
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "TOOL\tDRIVER\tTESTED VERSIONS\tSOURCE\tDEFAULT ROOT")
	for _, p := range list {
		vers := "-"
		if p.TestedVersions[0] != "" && p.TestedVersions[1] != "" {
			vers = p.TestedVersions[0] + " .. " + p.TestedVersions[1]
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", p.Tool, p.Driver, vers, p.Source, p.Discovery.DefaultRoot)
	}
	return w.Flush()
}
