package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/kayiik/midden/internal/contextpack"
)

func runContext(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "pack" {
		return fmt.Errorf("usage: midden context pack --collection COLLECTION --budget TOKENS --out FILE")
	}
	fs := flag.NewFlagSet("context pack", flag.ContinueOnError)
	collection := fs.String("collection", "", "verified source collection")
	budget := fs.Int64("budget", 4000, "estimated token budget")
	privacy := fs.String("privacy", "private", "privacy tier: public, team or private")
	destination := fs.String("out", "", "new context pack JSON file")
	summary := fs.Bool("summary", false, "return counts and the repeat key without the packed texts")
	asJSON := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(reorderArgs(fs, args[1:])); err != nil {
		return err
	}
	if fs.NArg() != 0 || *collection == "" || *destination == "" {
		return fmt.Errorf("usage: midden context pack --collection COLLECTION --budget TOKENS --out FILE")
	}
	if err := checkBundleDestination(*collection, *destination); err != nil {
		return err
	}
	manifest, err := contextpack.Create(*collection, *destination, *privacy, *budget)
	if err != nil {
		return err
	}
	if *summary {
		return emitMaterial(out, *asJSON, map[string]any{
			"path": *destination, "repeat_key": manifest.RepeatKey, "collection_digest": manifest.CollectionDigest,
			"records_selected": manifest.RecordsSelected, "records_excluded": manifest.RecordsExcluded,
			"privacy_excluded": manifest.PrivacyExcluded, "estimated_tokens": manifest.EstimatedTokens,
			"token_budget": manifest.TokenBudget, "privacy_tier": manifest.PrivacyTier,
		})
	}
	return emitMaterial(out, *asJSON, manifest)
}
