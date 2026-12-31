package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/hydrohq/hydrogo/internal/capacity"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"gopkg.in/yaml.v3"
)

var contentTypeID = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// contentTypeCommand implements `hydro content-type new|list|validate|apply|diff`.
func contentTypeCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: hydro content-type new|list|validate|apply|diff [options]")
	}

	switch args[0] {
	case "new":
		flags := flag.NewFlagSet("content-type new", flag.ContinueOnError)
		flags.SetOutput(stderr)
		dir := flags.String("dir", "content-types", "content types directory")

		var id string
		rest := args[1:]
		if len(rest) > 0 && len(rest[0]) > 0 && rest[0][0] != '-' {
			id, rest = rest[0], rest[1:]
		}
		if err := flags.Parse(rest); err != nil {
			return err
		}
		if id == "" && flags.NArg() == 1 {
			id = flags.Arg(0)
		} else if flags.NArg() != 0 {
			return errors.New("usage: hydro content-type new ID [--dir content-types]")
		}
		if !contentTypeID.MatchString(id) {
			return fmt.Errorf("content type id %q must be lowercase letters, digits and underscores, starting with a letter", id)
		}
		if err := os.MkdirAll(*dir, 0o750); err != nil { // #nosec G301
			return err
		}
		path := filepath.Join(*dir, id+".yaml")
		if _, err := os.Stat(path); err == nil { // #nosec G703 -- id validated by contentTypeID regex
			return fmt.Errorf("%s already exists", path)
		}
		skeleton := fmt.Sprintf(`# yaml-language-server: $schema=https://raw.githubusercontent.com/hydrohq/hydrogo/main/docs/schemas/content-type.schema.json
id: %s
label: %s
title_field: title
public: true
drafts: true
revisions: true
fields:
  - {id: title, label: Title, kind: text, required: true, list: true, searchable: true}
  - {id: body, label: Body, kind: richtext}
`, id, id)
		if err := os.WriteFile(path, []byte(skeleton), 0o600); err != nil { // #nosec G306 G703 -- id validated by contentTypeID regex
			return err
		}
		fmt.Fprintf(stdout, "Created %s. Restart hydro serve to see /admin/content/%s and /api/v1/content/%s.\n", path, id, id)
		return nil

	case "list":
		flags := flag.NewFlagSet("content-type list", flag.ContinueOnError)
		flags.SetOutput(stderr)
		dir := flags.String("dir", "content-types", "content types directory")
		jsonOutput := flags.Bool("json", false, "output JSON format")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}

		types, err := contenttypes.LoadDir(*dir)
		if err != nil {
			if *jsonOutput {
				_ = json.NewEncoder(stdout).Encode(map[string]any{"error": "load_failed", "details": err.Error()})
			}
			return err
		}

		if *jsonOutput {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(types)
		}

		for _, t := range types {
			fmt.Fprintf(stdout, "%-16s %-20s fields=%d public=%v drafts=%v\n", t.ID, t.Label, len(t.Fields), t.Public, t.Drafts)
		}
		return nil

	case "validate":
		flags := flag.NewFlagSet("content-type validate", flag.ContinueOnError)
		flags.SetOutput(stderr)
		dir := flags.String("dir", "content-types", "content types directory")
		jsonOutput := flags.Bool("json", false, "output JSON format")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}

		types, err := contenttypes.LoadDir(*dir)
		if err != nil {
			if *jsonOutput {
				enc := json.NewEncoder(stdout)
				enc.SetIndent("", "  ")
				_ = enc.Encode(map[string]any{
					"valid":   false,
					"error":   "validation_failed",
					"details": err.Error(),
				})
			}
			return err
		}

		if *jsonOutput {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(map[string]any{
				"valid":         true,
				"count":         len(types),
				"content_types": types,
			})
		}

		for _, t := range types {
			fmt.Fprintf(stdout, "ok  %s (%d fields)\n", t.ID, len(t.Fields))
		}
		fmt.Fprintf(stdout, "%d content types valid in %s\n", len(types), *dir)
		return nil

	case "apply":
		flags := flag.NewFlagSet("content-type apply", flag.ContinueOnError)
		flags.SetOutput(stderr)
		file := flags.String("file", "", "path to content type YAML file")
		dir := flags.String("dir", "content-types", "content types directory")
		dryRun := flags.Bool("dry-run", false, "preview changes without writing")
		jsonOutput := flags.Bool("json", false, "output JSON format")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}

		if *file == "" {
			return errors.New("usage: hydro content-type apply --file PATH [--dir content-types] [--dry-run] [--json]")
		}

		data, err := os.ReadFile(*file) // #nosec G304
		if err != nil {
			return fmt.Errorf("read file: %w", err)
		}

		var def contenttypes.Definition
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err := dec.Decode(&def); err != nil {
			return fmt.Errorf("parse definition: %w", err)
		}

		def.ID = strings.TrimSpace(strings.ToLower(def.ID))
		if !contentTypeID.MatchString(def.ID) {
			return fmt.Errorf("invalid content type id %q", def.ID)
		}

		if err := def.Validate(); err != nil {
			if *jsonOutput {
				enc := json.NewEncoder(stdout)
				enc.SetIndent("", "  ")
				_ = enc.Encode(map[string]any{
					"error":   "invalid_definition",
					"file":    *file,
					"details": err.Error(),
				})
			}
			return fmt.Errorf("validation failed: %w", err)
		}

		targetPath := filepath.Join(*dir, def.ID+".yaml")
		action := "create"
		if _, err := os.Stat(targetPath); err == nil {
			action = "update"
		}

		if *dryRun {
			if *jsonOutput {
				enc := json.NewEncoder(stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(map[string]any{
					"dry_run":      true,
					"action":       action,
					"content_type": def.ID,
					"target_file":  targetPath,
					"applied":      false,
				})
			}
			fmt.Fprintf(stdout, "[dry-run] Would apply %s to %s (action: %s)\n", def.ID, targetPath, action)
			return nil
		}

		if err := os.MkdirAll(*dir, 0o755); err != nil { // #nosec G301
			return err
		}

		yamlBytes, err := yaml.Marshal(&def)
		if err != nil {
			return fmt.Errorf("serialize definition: %w", err)
		}

		if err := os.WriteFile(targetPath, yamlBytes, 0o644); err != nil { // #nosec G306
			return fmt.Errorf("write target file: %w", err)
		}

		if *jsonOutput {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(map[string]any{
				"dry_run":      false,
				"action":       action,
				"content_type": def.ID,
				"target_file":  targetPath,
				"applied":      true,
			})
		}

		fmt.Fprintf(stdout, "Applied %s to %s (action: %s)\n", def.ID, targetPath, action)
		return nil

	case "diff":
		flags := flag.NewFlagSet("content-type diff", flag.ContinueOnError)
		flags.SetOutput(stderr)
		dir := flags.String("dir", "content-types", "content types directory")
		against := flags.String("against", "", "baseline content types directory to diff against")
		jsonOutput := flags.Bool("json", false, "output JSON format")
		values := addRuntimeFlags(flags)
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		return runContentTypeDiff(flags, values, *dir, *against, *jsonOutput, stdout)

	default:
		return fmt.Errorf("unknown content-type command %q (use new, list, validate, apply, or diff)", args[0])
	}
}

func runContentTypeDiff(flags *flag.FlagSet, values runtimeFlags, dir, against string, jsonOutput bool, stdout io.Writer) error {
	types, err := contenttypes.LoadDir(dir)
	if err != nil {
		if jsonOutput {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"error": "load_failed", "details": err.Error()})
		}
		return err
	}

	type fieldDiff struct {
		Field    string `json:"field"`
		Change   string `json:"change"`
		Baseline string `json:"baseline,omitempty"`
		Current  string `json:"current,omitempty"`
	}
	type typeDiff struct {
		ID     string      `json:"id"`
		Fields []fieldDiff `json:"fields"`
	}
	type Summary struct {
		ID     string   `json:"id"`
		Label  string   `json:"label"`
		Fields []string `json:"fields"`
	}

	summaries := make([]Summary, 0, len(types))
	targetMap := make(map[string]map[string]string, len(types))
	for _, t := range types {
		fieldNames := make([]string, 0, len(t.Fields))
		fMap := make(map[string]string, len(t.Fields))
		for _, f := range t.Fields {
			fieldNames = append(fieldNames, f.ID)
			fMap[f.ID] = f.Kind
		}
		summaries = append(summaries, Summary{ID: t.ID, Label: t.Label, Fields: fieldNames})
		targetMap[t.ID] = fMap
	}

	baseline := "none"
	baseMap := map[string]map[string]string{}
	if strings.TrimSpace(against) != "" {
		baseTypes, err := contenttypes.LoadDir(against)
		if err != nil {
			return fmt.Errorf("load baseline %s: %w", against, err)
		}
		baseline = against
		for _, t := range baseTypes {
			fMap := make(map[string]string, len(t.Fields))
			for _, f := range t.Fields {
				fMap[f.ID] = f.Kind
			}
			baseMap[t.ID] = fMap
		}
	} else {
		_, configExists := os.Stat("config.yaml")
		if strings.TrimSpace(*values.configPath) != "" || strings.TrimSpace(*values.databaseDSN) != "" || configExists == nil {
			if cfg, cfgErr := loadMaintenanceConfig(flags, values); cfgErr == nil {
				if budget, bErr := capacity.Defaults(cfg.Profile); bErr == nil {
					if db, dbErr := database.OpenWithOptions(context.Background(), cfg.Database.Dialect, cfg.Database.DSN, profileDatabaseOptions(budget, cfg.Profile)); dbErr == nil {
						defer db.Close()
						rows, qErr := db.QueryContext(context.Background(), "SELECT id, schema_json FROM hydro_collections")
						if qErr == nil {
							defer rows.Close()
							baseline = "database"
							for rows.Next() {
								var id, raw string
								if sErr := rows.Scan(&id, &raw); sErr != nil {
									return sErr
								}
								var schema struct {
									Fields []struct {
										ID   string `json:"id"`
										Kind string `json:"kind"`
									} `json:"fields"`
								}
								fMap := map[string]string{}
								if json.Unmarshal([]byte(raw), &schema) == nil {
									for _, f := range schema.Fields {
										fMap[f.ID] = f.Kind
									}
								}
								baseMap[id] = fMap
							}
							if rErr := rows.Err(); rErr != nil {
								return rErr
							}
						}
					}
				}
			}
		}
	}

	var added, removed []string
	var changed []typeDiff
	if baseline != "none" {
		for id := range targetMap {
			if _, ok := baseMap[id]; !ok {
				added = append(added, id)
			}
		}
		for id := range baseMap {
			if _, ok := targetMap[id]; !ok {
				removed = append(removed, id)
			}
		}
		sort.Strings(added)
		sort.Strings(removed)
		var common []string
		for id := range targetMap {
			if _, ok := baseMap[id]; ok {
				common = append(common, id)
			}
		}
		sort.Strings(common)
		for _, id := range common {
			bFields, tFields := baseMap[id], targetMap[id]
			var diffs []fieldDiff
			for fID, tKind := range tFields {
				if bKind, ok := bFields[fID]; !ok {
					diffs = append(diffs, fieldDiff{Field: fID, Change: "added", Current: tKind})
				} else if bKind != tKind {
					diffs = append(diffs, fieldDiff{Field: fID, Change: "kind_changed", Baseline: bKind, Current: tKind})
				}
			}
			for fID, bKind := range bFields {
				if _, ok := tFields[fID]; !ok {
					diffs = append(diffs, fieldDiff{Field: fID, Change: "removed", Baseline: bKind})
				}
			}
			sort.Slice(diffs, func(i, j int) bool { return diffs[i].Field < diffs[j].Field })
			if len(diffs) > 0 {
				changed = append(changed, typeDiff{ID: id, Fields: diffs})
			}
		}
	}
	drift := len(added) > 0 || len(removed) > 0 || len(changed) > 0

	if jsonOutput {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"baseline":      baseline,
			"drift":         drift,
			"added":         added,
			"removed":       removed,
			"changed":       changed,
			"content_types": summaries,
		})
	} else if !drift {
		if baseline == "none" {
			fmt.Fprintf(stdout, "Checked %d content types in %s (no baseline configured). No drift detected.\n", len(types), dir)
		} else {
			fmt.Fprintf(stdout, "Checked %d content types in %s against %s. No drift detected.\n", len(types), dir, baseline)
		}
	} else {
		for _, id := range added {
			fmt.Fprintf(stdout, "+ content-type %s\n", id)
		}
		for _, id := range removed {
			fmt.Fprintf(stdout, "- content-type %s\n", id)
		}
		for _, td := range changed {
			for _, fd := range td.Fields {
				switch fd.Change {
				case "added":
					fmt.Fprintf(stdout, "~ %s.%s added (%s)\n", td.ID, fd.Field, fd.Current)
				case "removed":
					fmt.Fprintf(stdout, "~ %s.%s removed (%s)\n", td.ID, fd.Field, fd.Baseline)
				case "kind_changed":
					fmt.Fprintf(stdout, "~ %s.%s kind changed (%s -> %s)\n", td.ID, fd.Field, fd.Baseline, fd.Current)
				}
			}
		}
	}
	if drift {
		return errors.New("content type drift detected")
	}
	return nil
}
