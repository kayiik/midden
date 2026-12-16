package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/kayiik/midden/internal/material"
)

var errReceiptInvalid = errors.New("artifact receipt did not verify")

func runReceipt(args []string, out io.Writer) error {
	verify := len(args) > 0 && args[0] == "verify"
	if verify {
		args = args[1:]
	}
	fs, service, asJSON := materialFlags("receipt")
	sources := fs.String("sources", "", "verified collection shared by these deliverables")
	destination := fs.String("out", "", "new receipt sidecar path")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("receipt requires one artifact, or receipt verify requires one sidecar")
	}
	if verify {
		report, err := material.VerifyReceipt(fs.Arg(0))
		if err != nil {
			return err
		}
		if err := emitMaterial(out, *asJSON, report); err != nil {
			return err
		}
		if !report.Valid {
			return errReceiptInvalid
		}
		return nil
	}
	if *sources == "" {
		return fmt.Errorf("receipt requires --sources COLLECTION")
	}
	base := filepath.Dir(fs.Arg(0))
	if *destination != "" {
		base = filepath.Dir(*destination)
		if err := service.CheckDestination(*destination); err != nil {
			return err
		}
	}
	receipt, err := material.CreateReceipt(fs.Arg(0), *sources, base)
	if err != nil {
		return err
	}
	if *destination != "" {
		raw, err := json.MarshalIndent(receipt, "", "  ")
		if err != nil {
			return err
		}
		if err := writeCLIFile(*destination, append(raw, '\n')); err != nil {
			return err
		}
	}
	return emitMaterial(out, *asJSON, receipt)
}
