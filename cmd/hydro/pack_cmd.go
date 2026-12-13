package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/pack"
)

func packCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: hydro pack <validate|apply> [flags] <path-or-url>")
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "validate":
		return packValidateCommand(rest, stdout, stderr)
	case "apply":
		return packApplyCommand(rest, stdout, stderr)
	default:
		return fmt.Errorf("unknown pack subcommand %q (expected validate or apply)", sub)
	}
}

func packValidateCommand(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("pack validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: hydro pack validate [--json] <dir>")
	}
	manifest, files, err := pack.ValidateDir(fs.Arg(0))
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(stdout).Encode(map[string]any{
			"manifest": manifest,
			"files":    files,
		})
	}
	_, _ = fmt.Fprintf(stdout, "pack %s (%s) valid: %d files\n", manifest.ID, manifest.Version, len(files))
	return nil
}

func packApplyCommand(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("pack apply", flag.ContinueOnError)
	fs.SetOutput(stderr)
	target := fs.String("target", ".", "target project directory")
	dryRun := fs.Bool("dry-run", false, "preview files without writing")
	force := fs.Bool("force", false, "overwrite existing files")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: hydro pack apply [--target DIR] [--dry-run] [--force] [--json] <dir-or-url>")
	}

	source := strings.TrimSpace(fs.Arg(0))
	srcDir := source
	if strings.HasPrefix(source, "https://") || strings.HasPrefix(source, "http://") {
		tmp, err := os.MkdirTemp("", "hydro-pack-*")
		if err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := pack.FetchRemote(ctx, source, tmp); err != nil {
			return err
		}
		srcDir = tmp
	}

	report, err := pack.Apply(srcDir, *target, pack.ApplyOptions{DryRun: *dryRun, Force: *force})
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(stdout).Encode(report)
	}
	verb := "applied"
	if report.DryRun {
		verb = "would apply"
	}
	_, _ = fmt.Fprintf(stdout, "pack %s (%s): %s %d file(s)\n", report.Manifest.ID, report.Manifest.Version, verb, len(report.Applied))
	for _, f := range report.Applied {
		_, _ = fmt.Fprintf(stdout, "  - %s\n", f)
	}
	return nil
}
