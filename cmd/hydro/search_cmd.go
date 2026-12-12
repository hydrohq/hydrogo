package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

func searchCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "reindex" {
		return errors.New("search requires the reindex subcommand (hydro search reindex [--collection ID])")
	}
	flags := flag.NewFlagSet("search reindex", flag.ContinueOnError)
	flags.SetOutput(stderr)
	values := addRuntimeFlags(flags)
	collectionFilter := flags.String("collection", "", "Only reindex this collection ID (empty indexes all searchable collections)")
	jsonOutput := flags.Bool("json", false, "Print a machine-readable report")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}

	cfg, _, db, err := openJobsDatabase(flags, values)
	if err != nil {
		return err
	}
	defer db.Close()

	definitions, err := contenttypes.LoadDir(cfg.ContentTypesDir)
	if err != nil {
		return fmt.Errorf("load content types: %w", err)
	}

	filter := strings.TrimSpace(*collectionFilter)
	if filter != "" {
		found := false
		for _, def := range definitions {
			if def.ID == filter {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("unknown collection %q", filter)
		}
	}

	var tenantIDs []string
	if cfg.Tenancy.Enabled {
		seen := map[string]bool{}
		for _, tid := range cfg.Tenancy.Hosts {
			if tid != "" && !seen[tid] {
				seen[tid] = true
				tenantIDs = append(tenantIDs, tid)
			}
		}
		if govs, err := tenant.ListGovernances(context.Background(), db, string(cfg.Database.Dialect)); err == nil {
			for _, g := range govs {
				if g.TenantID != "" && !seen[g.TenantID] {
					seen[g.TenantID] = true
					tenantIDs = append(tenantIDs, g.TenantID)
				}
			}
		}
		sort.Strings(tenantIDs)
	}

	indexed, err := reindexCollections(context.Background(), db, cfg, definitions, filter, tenantIDs)
	if err != nil {
		return fmt.Errorf("search reindex: %w", err)
	}

	report := struct {
		Collection string `json:"collection,omitempty"`
		Indexed    int    `json:"indexed"`
	}{
		Collection: filter,
		Indexed:    indexed,
	}
	if *jsonOutput {
		encoded, err := json.Marshal(report)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, string(encoded))
		return err
	}
	_, err = fmt.Fprintf(stdout, "indexed %d collection search documents\n", indexed)
	return err
}
