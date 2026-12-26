package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/observability"
	"github.com/hydrohq/hydrogo/internal/pathguard"
)

const maxPostgresCommandOutput = 64 << 10

type boundedCommandOutput struct {
	buffer    bytes.Buffer
	remaining int
	truncated bool
}

func (o *boundedCommandOutput) Write(p []byte) (int, error) {
	if o.remaining <= 0 {
		o.truncated = true
		return len(p), nil
	}
	if len(p) > o.remaining {
		_, _ = o.buffer.Write(p[:o.remaining])
		o.remaining = 0
		o.truncated = true
		return len(p), nil
	}
	_, _ = o.buffer.Write(p)
	o.remaining -= len(p)
	return len(p), nil
}

func (o *boundedCommandOutput) String() string {
	if o == nil {
		return ""
	}
	result := o.buffer.String()
	if o.truncated {
		result += "\n[postgres command output truncated]"
	}
	return result
}

type PostgresTools struct {
	DumpBinary    string
	RestoreBinary string
	// PrivilegedRole is an optional operator-supplied role used with --role.
	// It must be granted explicitly by the deployment; HydroGo never embeds
	// credentials or silently escalates a database user.
	PrivilegedRole string
}

// SnapshotPostgres creates a custom-format database dump and copies immutable
// media into the same manifest root. The destination must not already exist.
func SnapshotPostgres(ctx context.Context, tools PostgresTools, dsn, mediaDir, destination string) (Manifest, error) {
	return snapshotDatabase(ctx, tools, "postgres", dsn, mediaDir, destination)
}

func snapshotDatabase(ctx context.Context, tools interface {
	Dump(context.Context, string, string) error
}, dialect, dsn, mediaDir, destination string) (Manifest, error) {
	ctx, span := observability.StartComponentSpan(ctx, "backup", "snapshot."+dialect)
	defer span.End()
	if strings.TrimSpace(destination) == "" || strings.TrimSpace(mediaDir) == "" {
		return Manifest{}, errors.New("media directory and destination are required")
	}
	mediaDir, err := filepath.Abs(mediaDir)
	if err != nil {
		return Manifest{}, err
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		return Manifest{}, err
	}
	if err := pathguard.RejectSymlinkComponents(filepath.Dir(destination)); err != nil {
		return Manifest{}, err
	}
	if _, err := os.Lstat(destination); err == nil {
		return Manifest{}, fmt.Errorf("destination already exists: %s", destination)
	} else if !errors.Is(err, os.ErrNotExist) {
		return Manifest{}, err
	}
	if err := os.MkdirAll(destination, 0o750); err != nil {
		return Manifest{}, err
	}
	cleanup := func() { _ = os.RemoveAll(destination) }
	databasePath := filepath.Join(destination, "database")
	if err := tools.Dump(ctx, dsn, databasePath); err != nil {
		cleanup()
		return Manifest{}, err
	}
	databaseDigest, err := digestFile(databasePath, "database")
	if err != nil {
		cleanup()
		return Manifest{}, err
	}
	media, err := digestTree(mediaDir)
	if err != nil {
		cleanup()
		return Manifest{}, err
	}
	for _, file := range media {
		target := filepath.Join(destination, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			cleanup()
			return Manifest{}, err
		}
		if err := copyFile(filepath.Join(mediaDir, filepath.FromSlash(strings.TrimPrefix(file.Path, "media/"))), target); err != nil {
			cleanup()
			return Manifest{}, err
		}
	}
	manifest := withOperationalMetadata(Manifest{Version: 1, CreatedAt: time.Now().UTC(), Database: databaseDigest, Media: media})
	if err := WriteManifest(filepath.Join(destination, "manifest.json"), manifest); err != nil {
		cleanup()
		return Manifest{}, err
	}
	if err := Verify(destination, manifest); err != nil {
		cleanup()
		return Manifest{}, fmt.Errorf("verify snapshot: %w", err)
	}
	return manifest, nil
}

// RestorePostgresToStaging restores a dump into an already-created empty
// PostgreSQL database and copies manifest-verified media into a new inactive
// staging root. Activation remains the caller's responsibility after applying
// restore controls and running smoke checks.
func RestorePostgresToStaging(ctx context.Context, tools PostgresTools, dsn, source, destination string, manifest Manifest, controls RestoreControls) error {
	return restoreDatabaseToStaging(ctx, tools, "postgres", dsn, source, destination, manifest, controls)
}

func restoreDatabaseToStaging(ctx context.Context, tools interface {
	Restore(context.Context, string, string) error
}, dialect, dsn, source, destination string, manifest Manifest, controls RestoreControls) error {
	ctx, span := observability.StartComponentSpan(ctx, "backup", "restore."+dialect)
	defer span.End()
	if !controls.SessionsRevoked || !controls.EgressQuarantined || !controls.OldWritesBlocked {
		return errors.New("restore controls are incomplete")
	}
	if strings.TrimSpace(source) == "" || strings.TrimSpace(destination) == "" {
		return errors.New("restore source and destination are required")
	}
	source, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		return err
	}
	if err := validateRestorePaths(source, destination); err != nil {
		return err
	}
	if _, err := os.Stat(destination); err == nil {
		return fmt.Errorf("restore destination already exists: %s", destination)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := Verify(source, manifest); err != nil {
		return fmt.Errorf("verify restore source: %w", err)
	}
	if err := copyTree(source, destination); err != nil {
		_ = os.RemoveAll(destination)
		return err
	}
	if err := tools.Restore(ctx, dsn, filepath.Join(source, manifest.Database.Path)); err != nil {
		_ = os.RemoveAll(destination)
		return err
	}
	marker := RestoreMarker{ManifestVersion: manifest.Version, VerifiedAt: time.Now().UTC(), Controls: controls}
	data, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		_ = os.RemoveAll(destination)
		return err
	}
	if err := os.WriteFile(filepath.Join(destination, "RESTORE_QUARANTINED.json"), append(data, '\n'), 0o600); err != nil {
		_ = os.RemoveAll(destination)
		return err
	}
	return nil
}

func LocatePostgresTools() (PostgresTools, error) {
	dump := os.Getenv("HYDRO_PG_DUMP")
	if dump == "" {
		var err error
		dump, err = exec.LookPath("pg_dump")
		if err != nil {
			return PostgresTools{}, fmt.Errorf("pg_dump is required: %w", err)
		}
	}
	restore := os.Getenv("HYDRO_PG_RESTORE")
	if restore == "" {
		var err error
		restore, err = exec.LookPath("pg_restore")
		if err != nil {
			return PostgresTools{}, fmt.Errorf("pg_restore is required: %w", err)
		}
	}
	for name, path := range map[string]string{"pg_dump": dump, "pg_restore": restore} {
		if _, err := os.Stat(path); err != nil {
			return PostgresTools{}, fmt.Errorf("%s binary %q: %w", name, path, err)
		}
	}
	return PostgresTools{DumpBinary: dump, RestoreBinary: restore, PrivilegedRole: strings.TrimSpace(os.Getenv("HYDRO_PG_PRIVILEGED_ROLE"))}, nil
}

func (t PostgresTools) Dump(ctx context.Context, dsn, destination string) error {
	if t.DumpBinary == "" {
		return errors.New("pg_dump binary is required")
	}
	return t.run(ctx, t.DumpBinary, "dump", dsn, destination)
}

func (t PostgresTools) Restore(ctx context.Context, dsn, source string) error {
	if t.RestoreBinary == "" {
		return errors.New("pg_restore binary is required")
	}
	return t.run(ctx, t.RestoreBinary, "restore", dsn, source)
}

func (t PostgresTools) run(ctx context.Context, binary, operation, dsn, path string) error {
	if strings.TrimSpace(dsn) == "" || strings.TrimSpace(path) == "" {
		return errors.New("PostgreSQL DSN and backup path are required")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.Scheme != "postgres" && parsed.Scheme != "postgresql" || parsed.User == nil {
		return errors.New("PostgreSQL DSN must be a URL with a user")
	}
	password, hasPassword := parsed.User.Password()
	username := parsed.User.Username()
	parsed.User = url.User(username)
	redactedDSN := parsed.String()
	passFile, err := os.CreateTemp("", "hydro-pgpass-*")
	if err != nil {
		return err
	}
	passPath := passFile.Name()
	defer os.Remove(passPath)
	if err := passFile.Chmod(0o600); err != nil {
		_ = passFile.Close()
		return err
	}
	if hasPassword {
		host := parsed.Hostname()
		port := parsed.Port()
		if port == "" {
			port = "5432"
		}
		database := strings.TrimPrefix(parsed.Path, "/")
		fields := []string{host, port, database, username, password}
		for i, field := range fields {
			escaped, err := escapePGPassField(field)
			if err != nil {
				_ = passFile.Close()
				return err
			}
			fields[i] = escaped
		}
		line := strings.Join(fields, ":") + "\n"
		if _, err := passFile.WriteString(line); err != nil {
			_ = passFile.Close()
			return err
		}
	}
	if err := passFile.Close(); err != nil {
		return err
	}
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	var args []string
	if operation == "dump" {
		if _, err := os.Stat(absolutePath); err == nil {
			return fmt.Errorf("backup destination already exists: %s", absolutePath)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		args = []string{"--format=custom", "--no-owner", "--file", absolutePath}
		if strings.TrimSpace(t.PrivilegedRole) != "" {
			args = append(args, "--role="+t.PrivilegedRole)
		}
		args = append(args, redactedDSN)
	} else {
		if _, err := os.Stat(absolutePath); err != nil {
			return fmt.Errorf("backup source: %w", err)
		}
		args = []string{"--exit-on-error", "--no-owner"}
		if strings.TrimSpace(t.PrivilegedRole) != "" {
			args = append(args, "--role="+t.PrivilegedRole)
		}
		args = append(args, "--dbname", redactedDSN, absolutePath)
	}
	command := exec.CommandContext(ctx, binary, args...) // #nosec G204 -- binary is the PostgreSQL tool located by LocatePostgresTools (HYDRO_PG_DUMP / HYDRO_PG_RESTORE override); arguments are built here, no shell
	command.Env = append(os.Environ(), "PGPASSFILE="+passPath)
	var output boundedCommandOutput
	output.remaining = maxPostgresCommandOutput
	command.Stdout = &output
	command.Stderr = &output
	err = command.Run()
	if err != nil {
		return fmt.Errorf("%s failed: %w: %s%s", operation, err, strings.TrimSpace(output.String()), privilegeHint(output.String(), t.PrivilegedRole))
	}
	return nil
}

// privilegeHint explains the usual cause when pg_dump or pg_restore is refused:
// the audit tables use forced row-level security, so a plain application role
// can neither dump nor restore them.
func privilegeHint(output, role string) string {
	if strings.TrimSpace(role) != "" {
		return ""
	}
	lower := strings.ToLower(output)
	if !strings.Contains(lower, "row-level security") && !strings.Contains(lower, "permission denied") {
		return ""
	}
	return "\nhint: set HYDRO_PG_PRIVILEGED_ROLE to a role the database user may SET ROLE to, one that bypasses row-level security and can read (backup) or create and write (restore) every table, e.g. a role with BYPASSRLS plus pg_read_all_data for backups"
}

func escapePGPassField(field string) (string, error) {
	if strings.ContainsAny(field, "\r\n") {
		return "", errors.New("PostgreSQL DSN contains a newline that cannot be represented in PGPASSFILE")
	}
	field = strings.ReplaceAll(field, `\`, `\\`)
	field = strings.ReplaceAll(field, ":", `\:`)
	return field, nil
}

func postgresAdminDSN(dsn string) (string, error) {
	parsed, err := url.Parse(dsn)
	if err != nil || parsed.User == nil {
		return "", errors.New("PostgreSQL DSN must be a URL with a user")
	}
	parsed.Path = "/postgres"
	return parsed.String(), nil
}
