package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/capacity"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/erasure"
)

func privacyCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("privacy command requires a subcommand (retention, dsar, or mask)")
	}
	switch args[0] {
	case "retention":
		return privacyRetentionCommand(args[1:], stdout, stderr)
	case "dsar":
		return privacyDSARCommand(args[1:], stdout, stderr)
	case "mask":
		return privacyMaskCommand(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown privacy subcommand %q (expected retention, dsar, or mask)", args[0])
	}
}

func privacyRetentionCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("privacy retention", flag.ContinueOnError)
	flags.SetOutput(stderr)
	values := addRuntimeFlags(flags)
	tenantID := flags.String("tenant", "default", "Tenant ID scope")
	mode := flags.String("mode", string(erasure.RetentionAnonymize), "Retention mode: anonymize or delete")
	dryRun := flags.Bool("dry-run", false, "Report matching records without mutating the database")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	cfg, err := loadMaintenanceConfig(flags, values)
	if err != nil {
		return err
	}
	defs, err := contenttypes.LoadDir(cfg.ContentTypesDir)
	if err != nil {
		return err
	}
	budget, err := capacity.Defaults(cfg.Profile)
	if err != nil {
		return err
	}
	ctx := context.Background()
	db, err := database.OpenWithOptions(ctx, cfg.Database.Dialect, cfg.Database.DSN, profileDatabaseOptions(budget, cfg.Profile))
	if err != nil {
		return err
	}
	defer db.Close()

	now := time.Now().UTC()
	var reports []erasure.RetentionReport
	for _, def := range defs {
		if def.RetentionDays <= 0 {
			continue
		}
		var pii []string
		for _, field := range def.Fields {
			if field.PII {
				pii = append(pii, field.ID)
			}
		}
		report, err := erasure.ApplyRetention(ctx, db, cfg.Database.Dialect, *tenantID, erasure.RetentionPolicy{
			CollectionID:   def.ID,
			RetentionDays:  def.RetentionDays,
			LegalHold:      def.LegalHold,
			LegalHoldField: def.LegalHoldField,
			PIIFields:      pii,
			Mode:           erasure.RetentionMode(strings.ToLower(strings.TrimSpace(*mode))),
		}, now, *dryRun)
		if err != nil {
			return err
		}
		reports = append(reports, report)
	}
	return json.NewEncoder(stdout).Encode(map[string]any{
		"tenant_id": *tenantID,
		"dry_run":   *dryRun,
		"reports":   reports,
	})
}

func privacyDSARCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("privacy dsar", flag.ContinueOnError)
	flags.SetOutput(stderr)
	values := addRuntimeFlags(flags)
	tenantID := flags.String("tenant", "default", "Tenant ID scope")
	subject := flags.String("subject", "", "Data subject identifier (e.g. email or ID)")
	outPath := flags.String("out", "", "Optional output file path (defaults to stdout)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if strings.TrimSpace(*subject) == "" {
		return errors.New("--subject is required")
	}
	cfg, err := loadMaintenanceConfig(flags, values)
	if err != nil {
		return err
	}
	defs, err := contenttypes.LoadDir(cfg.ContentTypesDir)
	if err != nil {
		return err
	}
	budget, err := capacity.Defaults(cfg.Profile)
	if err != nil {
		return err
	}
	ctx := context.Background()
	db, err := database.OpenWithOptions(ctx, cfg.Database.Dialect, cfg.Database.DSN, profileDatabaseOptions(budget, cfg.Profile))
	if err != nil {
		return err
	}
	defer db.Close()

	specs := make([]erasure.DSARSpec, 0, len(defs))
	for _, def := range defs {
		fieldSet := map[string]struct{}{}
		if strings.TrimSpace(def.OwnerField) != "" {
			fieldSet[def.OwnerField] = struct{}{}
		}
		for _, field := range def.Fields {
			if field.PII || field.ID == "email" || field.Kind == "email" {
				fieldSet[field.ID] = struct{}{}
			}
		}
		if len(fieldSet) == 0 {
			continue
		}
		fields := make([]string, 0, len(fieldSet))
		for k := range fieldSet {
			fields = append(fields, k)
		}
		specs = append(specs, erasure.DSARSpec{CollectionID: def.ID, SubjectFields: fields})
	}
	keyProvider, err := fieldEncryptionKeyProvider()
	if err != nil {
		return err
	}
	bundle, err := erasure.ExportDSARBundle(ctx, db, cfg.Database.Dialect, *tenantID, *subject, specs, keyProvider)
	if err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	if strings.TrimSpace(*outPath) != "" {
		cleanPath := filepath.Clean(*outPath)
		return os.WriteFile(cleanPath, encoded, 0o600) // #nosec G703 -- operator-supplied DSAR export file path
	}
	_, err = stdout.Write(encoded)
	return err
}

func privacyMaskCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("privacy mask", flag.ContinueOnError)
	flags.SetOutput(stderr)
	values := addRuntimeFlags(flags)
	tenantID := flags.String("tenant", "default", "Tenant ID scope")
	salt := flags.String("salt", "hydro-nonprod-mask", "Pseudonymization salt for deterministic masking")
	confirmNonProd := flags.Bool("confirm-non-prod", false, "Confirm this database is a non-production copy")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if !*confirmNonProd {
		return erasure.ErrProductionMaskingBlocked
	}
	cfg, err := loadMaintenanceConfig(flags, values)
	if err != nil {
		return err
	}
	defs, err := contenttypes.LoadDir(cfg.ContentTypesDir)
	if err != nil {
		return err
	}
	budget, err := capacity.Defaults(cfg.Profile)
	if err != nil {
		return err
	}
	ctx := context.Background()
	db, err := database.OpenWithOptions(ctx, cfg.Database.Dialect, cfg.Database.DSN, profileDatabaseOptions(budget, cfg.Profile))
	if err != nil {
		return err
	}
	defer db.Close()

	rules := make([]erasure.MaskingRule, 0, len(defs))
	for _, def := range defs {
		pii := map[string]string{}
		for _, field := range def.Fields {
			if field.PII {
				maskKind := field.Kind
				lowerID := strings.ToLower(field.ID)
				if strings.Contains(lowerID, "email") {
					maskKind = "email"
				} else if strings.Contains(lowerID, "phone") || strings.Contains(lowerID, "tel") {
					maskKind = "phone"
				}
				pii[field.ID] = maskKind
			}
		}
		if len(pii) > 0 {
			rules = append(rules, erasure.MaskingRule{CollectionID: def.ID, PIIFields: pii})
		}
	}
	masked, err := erasure.MaskCollectionSnapshot(ctx, db, cfg.Database.Dialect, *tenantID, rules, *salt, *confirmNonProd)
	if err != nil {
		return err
	}
	return json.NewEncoder(stdout).Encode(map[string]any{
		"tenant_id":      *tenantID,
		"masked_records": masked,
	})
}
