package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/hydrohq/hydrogo/internal/scaffold"
)

// agentsCommand implements `hydro agents init [--dir DIR] [--preset NAME] [--force]`.
func agentsCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: hydro agents init [--dir DIR] [--preset NAME] [--force]")
	}
	sub := args[0]
	switch sub {
	case "init":
		flags := flag.NewFlagSet("agents init", flag.ContinueOnError)
		flags.SetOutput(stderr)
		dir := flags.String("dir", ".", "project workspace directory")
		preset := flags.String("preset", "minimal", "preset name used for AGENTS.md context: "+presetNames())
		force := flags.Bool("force", false, "overwrite existing AGENTS.md, CLAUDE.md, .mcp.json, and .agents/skills/ files")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New("usage: hydro agents init [--dir DIR] [--preset NAME] [--force]")
		}
		written, err := scaffold.InitAgentWorkspace(*dir, *preset, *force)
		if err != nil {
			return err
		}
		if len(written) == 0 {
			fmt.Fprintln(stdout, "All coding-agent files already exist (pass --force to refresh).")
			return nil
		}
		fmt.Fprintf(stdout, "Initialized %d coding-agent file(s):\n", len(written))
		for _, rel := range written {
			fmt.Fprintf(stdout, "  %s\n", rel)
		}
		return nil
	default:
		return fmt.Errorf("unknown agents subcommand %q (expected: init)", sub)
	}
}
