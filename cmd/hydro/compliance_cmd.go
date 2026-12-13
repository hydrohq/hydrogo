package main

import (
	"bytes"
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/audit"
	auditstore "github.com/hydrohq/hydrogo/internal/audit/sqlstore"
	"github.com/hydrohq/hydrogo/internal/capacity"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
)

//go:embed compliance_report.html
var complianceReportHTMLTemplate string

var complianceTmpl = template.Must(template.New("compliance_report").Parse(complianceReportHTMLTemplate))

type complianceReport struct {
	GeneratedAt string                 `json:"generated_at"`
	TenantID    string                 `json:"tenant_id"`
	Version     string                 `json:"version"`
	Residency   config.ResidencyConfig `json:"residency"`
	Database    complianceDatabase     `json:"database"`
	Security    complianceSecurity     `json:"security"`
	Audit       complianceAudit        `json:"audit"`
	Schemas     complianceSchemas      `json:"schemas"`
}

type complianceDatabase struct {
	Dialect     string `json:"dialect"`
	RLSEnforced bool   `json:"rls_enforced"`
}

type complianceSecurity struct {
	EgressMode     string   `json:"egress_mode"`
	AdminCIDRs     []string `json:"admin_allowed_cidrs,omitempty"`
	AdminCountries []string `json:"admin_allowed_countries,omitempty"`
	SecureCookies  bool     `json:"secure_cookies"`
	HSTSEnabled    bool     `json:"hsts_enabled"`
}

type complianceAudit struct {
	ChainEnabled bool     `json:"chain_enabled"`
	Valid        bool     `json:"valid"`
	TotalLinks   int64    `json:"total_links"`
	HeadSeq      int64    `json:"head_seq"`
	HeadHash     string   `json:"head_hash,omitempty"`
	Problems     []string `json:"problems,omitempty"`
}

type complianceSchemas struct {
	TotalCollections     int `json:"total_collections"`
	EncryptedFields      int `json:"encrypted_fields"`
	PIIFields            int `json:"pii_fields"`
	RetentionCollections int `json:"retention_collections"`
	LegalHoldCollections int `json:"legal_hold_collections"`
}

func effectiveResidency(cfg config.Config) config.ResidencyConfig {
	res := cfg.Residency
	if res.NodeID == "" {
		res.NodeID = cfg.Security.NodeID
	}
	if res.Region == "" {
		res.Region = cfg.Security.Region
	}
	return res
}

func complianceCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "report" {
		return errors.New("usage: hydro compliance report [--format json|html] [--tenant ID] [--out PATH] [runtime flags]")
	}
	flags := flag.NewFlagSet("compliance report", flag.ContinueOnError)
	flags.SetOutput(stderr)
	values := addRuntimeFlags(flags)
	format := flags.String("format", "json", "Output format: json or html")
	tenantID := flags.String("tenant", "default", "Tenant ID scope")
	outPath := flags.String("out", "", "Optional output file path (defaults to stdout)")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	cleanFormat := strings.ToLower(strings.TrimSpace(*format))
	if cleanFormat != "json" && cleanFormat != "html" {
		return fmt.Errorf("unsupported --format %q (use json or html)", *format)
	}
	cfg, err := loadMaintenanceConfig(flags, values)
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

	report, err := buildComplianceReport(ctx, cfg, db, *tenantID)
	if err != nil {
		return err
	}

	var rendered []byte
	if cleanFormat == "html" {
		var buf bytes.Buffer
		if err := complianceTmpl.Execute(&buf, report); err != nil {
			return err
		}
		rendered = buf.Bytes()
	} else {
		encoded, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		rendered = append(encoded, '\n')
	}

	if strings.TrimSpace(*outPath) != "" {
		return os.WriteFile(filepath.Clean(*outPath), rendered, 0o600) // #nosec G703 -- operator-supplied report output file path
	}
	_, err = stdout.Write(rendered)
	return err
}

func buildComplianceReport(ctx context.Context, cfg config.Config, db *sql.DB, tenantID string) (complianceReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cleanTenant := strings.TrimSpace(tenantID)
	if cleanTenant == "" {
		cleanTenant = "default"
	}
	egressMode := strings.ToLower(strings.TrimSpace(cfg.Security.Egress.Mode))
	if egressMode == "" {
		egressMode = "open"
	}

	rlsEnforced := false
	if cfg.Database.Dialect == database.Postgres && db != nil {
		var enforced bool
		if err := db.QueryRowContext(ctx, `SELECT NOT rolsuper AND NOT rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&enforced); err == nil {
			rlsEnforced = enforced
		}
	}

	auditTenant := ""
	if cfg.Tenancy.Enabled {
		auditTenant = cleanTenant
	}
	auditSvc := audit.Service{
		Store:   auditstore.Store{Dialect: cfg.Database.Dialect, RequireTenantScope: cfg.Tenancy.Enabled},
		DB:      db,
		Dialect: cfg.Database.Dialect,
	}
	auditRes, err := auditSvc.VerifyAuditChain(ctx, auditTenant)
	if err != nil {
		return complianceReport{}, err
	}

	var schemas complianceSchemas
	if strings.TrimSpace(cfg.ContentTypesDir) != "" {
		if defs, loadErr := contenttypes.LoadDir(cfg.ContentTypesDir); loadErr == nil {
			schemas.TotalCollections = len(defs)
			for _, def := range defs {
				if def.RetentionDays > 0 {
					schemas.RetentionCollections++
				}
				if def.LegalHold {
					schemas.LegalHoldCollections++
				}
				for _, field := range def.Fields {
					if field.Encrypted {
						schemas.EncryptedFields++
					}
					if field.PII {
						schemas.PIIFields++
					}
				}
			}
		}
	}

	return complianceReport{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		TenantID:    cleanTenant,
		Version:     version,
		Residency:   effectiveResidency(cfg),
		Database: complianceDatabase{
			Dialect:     string(cfg.Database.Dialect),
			RLSEnforced: rlsEnforced,
		},
		Security: complianceSecurity{
			EgressMode:     egressMode,
			AdminCIDRs:     append([]string(nil), cfg.Security.AdminAllowedCIDRs...),
			AdminCountries: append([]string(nil), cfg.Security.AdminAllowedCountries...),
			SecureCookies:  cfg.Security.SecureCookies,
			HSTSEnabled:    cfg.Security.EnableHSTS,
		},
		Audit: complianceAudit{
			ChainEnabled: auditstore.ChainEnabled() || cfg.Audit.Chain,
			Valid:        auditRes.Valid,
			TotalLinks:   auditRes.TotalLinks,
			HeadSeq:      auditRes.HeadSeq,
			HeadHash:     auditRes.HeadHash,
			Problems:     auditRes.Problems,
		},
		Schemas: schemas,
	}, nil
}
