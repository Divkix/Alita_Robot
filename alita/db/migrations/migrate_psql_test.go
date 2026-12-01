package migrations

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/divkix/Alita_Robot/alita/config"
)

// TestMigrateScriptConcurrentRunsApplyEachFileOnce starts two runs of
// scripts/migrate_psql.sh together on an empty schema. Both must succeed: the
// run that waits for the lock must find the file recorded and skip it, not run
// it a second time or fail on the duplicate schema_migrations row.
func TestMigrateScriptConcurrentRunsApplyEachFileOnce(t *testing.T) {
	skipIfNoDb(t)
	schema := newMigrationLockSchema(t)
	dir := newMigrationLockDir(t, `SELECT pg_sleep(1);
CREATE TABLE script_lock_items (id INTEGER PRIMARY KEY);
INSERT INTO script_lock_items (id) VALUES (1);
`)

	runs := []*exec.Cmd{migrateScriptCmd(t, schema, dir), migrateScriptCmd(t, schema, dir)}
	outputs := make([]bytes.Buffer, len(runs))
	for i, run := range runs {
		run.Stdout = &outputs[i]
		run.Stderr = &outputs[i]
		if err := run.Start(); err != nil {
			t.Fatalf("start migration script run %d: %v", i+1, err)
		}
	}
	for i, run := range runs {
		if err := run.Wait(); err != nil {
			t.Errorf("concurrent migration script run %d error = %v\n%s", i+1, err, outputs[i].String())
		}
	}

	database := openMigrationLockPool(t, schema)
	var records []SchemaMigration
	if err := database.Find(&records).Error; err != nil {
		t.Fatalf("load applied migrations: %v", err)
	}
	if len(records) != 1 || records[0].Version != migrationLockTestFile {
		t.Fatalf("applied migrations = %+v, want exactly %s", records, migrationLockTestFile)
	}
	var items int64
	if err := database.Table("script_lock_items").Count(&items).Error; err != nil {
		t.Fatalf("count script_lock_items: %v", err)
	}
	if items != 1 {
		t.Fatalf("script_lock_items rows = %d, want 1", items)
	}
}

// TestMigrateScriptStoresTheBotsChecksum points scripts/migrate_psql.sh's
// MIGRATIONS_DIR at a migrations directory the bot would read as
// MIGRATIONS_PATH. Its file only applies on plain PostgreSQL once cleaned, and
// cleaning changes its bytes; the bot must then accept what the script
// recorded, so the stored checksum must be the source file's.
func TestMigrateScriptStoresTheBotsChecksum(t *testing.T) {
	skipIfNoDb(t)
	previousConfig := config.AppConfig
	t.Cleanup(func() { config.AppConfig = previousConfig })
	config.AppConfig = &config.Config{AutoMigrateSilentFail: false}

	schema := newMigrationLockSchema(t)
	source := []byte(`create table script_parity_items (id integer primary key);
grant select on script_parity_items to anon;
`)
	dir := newMigrationLockDir(t, string(source))

	if output, err := migrateScriptCmd(t, schema, dir).CombinedOutput(); err != nil {
		t.Fatalf("migration script error = %v\n%s", err, output)
	}

	database := openMigrationLockPool(t, schema)
	var records []SchemaMigration
	if err := database.Find(&records).Error; err != nil {
		t.Fatalf("load applied migrations: %v", err)
	}
	sum := sha256.Sum256(source)
	if want := hex.EncodeToString(sum[:]); len(records) != 1 || records[0].Checksum != want {
		t.Fatalf("applied migrations = %+v, want one with the source checksum %s", records, want)
	}
	runner := &MigrationRunner{db: database, migrationsPath: dir}
	if err := runner.RunMigrations(); err != nil {
		t.Fatalf("bot RunMigrations() after the script error = %v", err)
	}
}

// migrateScriptCmd returns a scripts/migrate_psql.sh run against DATABASE_URL
// that applies migrationsDir and resolves unqualified names to schema.
func migrateScriptCmd(t *testing.T, schema, migrationsDir string) *exec.Cmd {
	t.Helper()
	if _, err := exec.LookPath("psql"); err != nil {
		t.Fatalf("scripts/migrate_psql.sh needs psql: %v", err)
	}
	cfg, err := pgconn.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatalf("parse DATABASE_URL: %v", err)
	}
	sslMode := "disable"
	if cfg.TLSConfig != nil {
		sslMode = "prefer"
	}

	cmd := exec.Command("bash", filepath.Join("..", "..", "..", "scripts", "migrate_psql.sh"))
	cmd.Env = append(os.Environ(),
		"PSQL_DB_HOST="+cfg.Host,
		"PSQL_DB_PORT="+strconv.Itoa(int(cfg.Port)),
		"PSQL_DB_NAME="+cfg.Database,
		"PSQL_DB_USER="+cfg.User,
		"PSQL_DB_PASSWORD="+cfg.Password,
		"PSQL_DB_SSLMODE="+sslMode,
		"MIGRATIONS_DIR="+migrationsDir,
		"PGOPTIONS=-c search_path="+schema,
	)
	return cmd
}
