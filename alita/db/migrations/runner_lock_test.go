package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const migrationLockTestFile = "20260101000000_lock_test.sql"

// Probes take the migration lock key at session level; it conflicts with the
// runner's transaction-scoped lock on the same key.
const (
	probeMigrationLockSQL   = "SELECT pg_try_advisory_lock(hashtextextended('alita:schema_migrations', 0))"
	probeMigrationUnlockSQL = "SELECT pg_advisory_unlock(hashtextextended('alita:schema_migrations', 0))"
)

// TestMigrationLockHeldByTheApplyingTransaction requires the migration lock to
// be held by the backend that runs the migration, inside its transaction, and
// by nothing else. Behind PgBouncer in transaction-pooling mode a lock held by
// a separate session lands on a server connection that other clients are then
// given, so it neither excludes them nor is reliably released.
func TestMigrationLockHeldByTheApplyingTransaction(t *testing.T) {
	skipIfNoDb(t)
	schema := newMigrationLockSchema(t)

	const marker = "migration-lock-holder"
	runner := &MigrationRunner{
		db:             openMigrationLockPool(t, schema),
		migrationsPath: newMigrationLockDir(t, "SELECT pg_sleep(1), '"+marker+"';\n"),
	}
	done := make(chan error, 1)
	go func() { done <- runner.RunMigrations() }()

	probe := openMigrationLockPool(t, schema)
	var applying, holders []int64
	for deadline := time.Now().Add(10 * time.Second); len(applying) == 0 && time.Now().Before(deadline); {
		if err := probe.Raw(`SELECT pid FROM pg_stat_activity
			WHERE state = 'active' AND pid <> pg_backend_pid() AND query LIKE '%' || ? || '%'`, marker).
			Scan(&applying).Error; err != nil {
			t.Fatalf("find the backend applying the migration: %v", err)
		}
		if len(applying) == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if err := probe.Raw(`SELECT l.pid FROM pg_locks l
		WHERE l.locktype = 'advisory' AND l.granted AND l.objsubid = 1
		  AND l.database = (SELECT oid FROM pg_database WHERE datname = current_database())
		  AND ((l.classid::bigint << 32) | l.objid::bigint) = hashtextextended('alita:schema_migrations', 0)`).
		Scan(&holders).Error; err != nil {
		t.Fatalf("find the migration lock holders: %v", err)
	}

	if err := <-done; err != nil {
		t.Fatalf("RunMigrations() error = %v", err)
	}
	if len(applying) != 1 {
		t.Fatalf("backends applying the migration = %v, want exactly one", applying)
	}
	if len(holders) != 1 || holders[0] != applying[0] {
		t.Fatalf("migration lock holders = %v while backend %d applied the migration, want only that backend",
			holders, applying[0])
	}
}

// TestRunMigrationsSerializesConcurrentRunners runs two runners against separate
// pools on one empty schema. The loser must wait for the winner and observe its
// applied migration instead of applying the same file a second time.
func TestRunMigrationsSerializesConcurrentRunners(t *testing.T) {
	skipIfNoDb(t)
	schema := newMigrationLockSchema(t)

	pools := []*gorm.DB{
		openMigrationLockPool(t, schema),
		openMigrationLockPool(t, schema),
	}
	migrationsPath := newMigrationLockDir(t,
		"SELECT pg_sleep(0.3);\nCREATE TABLE migration_lock_widgets (id BIGINT PRIMARY KEY);\n")

	runners := make([]*MigrationRunner, len(pools))
	for i, pool := range pools {
		runners[i] = &MigrationRunner{db: pool, migrationsPath: migrationsPath}
	}

	start := make(chan struct{})
	errs := make([]error, len(runners))
	var wg sync.WaitGroup
	for i, runner := range runners {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = runner.RunMigrations()
		}()
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent RunMigrations() call %d error = %v", i+1, err)
		}
	}

	var records []SchemaMigration
	if err := pools[1].Order("version").Find(&records).Error; err != nil {
		t.Fatalf("load applied migrations from the second pool: %v", err)
	}
	if len(records) != 1 || records[0].Version != migrationLockTestFile {
		t.Fatalf("applied migrations from the second pool = %+v, want exactly %s", records, migrationLockTestFile)
	}
}

// TestMigrationLockReleasedAfterFailedMigration ensures the deferred unlock runs
// when migration work fails, so the next runner is not stuck behind a dead one.
func TestMigrationLockReleasedAfterFailedMigration(t *testing.T) {
	skipIfNoDb(t)
	schema := newMigrationLockSchema(t)

	database := openMigrationLockPool(t, schema)
	runner := &MigrationRunner{
		db:             database,
		migrationsPath: newMigrationLockDir(t, "SELECT * FROM migration_lock_missing_table;\n"),
	}

	if err := runner.RunMigrations(); err == nil {
		t.Fatal("RunMigrations() with a failing migration returned a nil error")
	}

	// Probe from a separate pool so the assertion cannot accidentally reuse the
	// session that ran RunMigrations.
	probe := openMigrationLockPool(t, schema)
	probeConn := pinMigrationLockConn(t, probe)
	defer func() { _ = probeConn.Close() }()

	if !tryMigrationLock(t, probeConn) {
		t.Fatal("migration lock is still held after a failed migration")
	}
	if !unlockMigrationLock(t, probeConn) {
		t.Fatal("probe session did not release the migration lock it acquired")
	}
}

// newMigrationLockSchema creates an empty schema for one test and drops it,
// with its objects, when the test finishes.
func newMigrationLockSchema(t *testing.T) string {
	t.Helper()
	schema := fmt.Sprintf("migration_lock_%d", time.Now().UnixNano())
	if err := getTestDB().Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	t.Cleanup(func() {
		if err := getTestDB().Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Errorf("drop test schema %s: %v", schema, err)
		}
	})
	return schema
}

// openMigrationLockPool opens an independent pool whose sessions resolve
// unqualified names to the given schema.
func openMigrationLockPool(t *testing.T, schema string) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if strings.Contains(dsn, "://") {
		parsed, err := url.Parse(dsn)
		if err != nil {
			t.Fatalf("parse DATABASE_URL: %v", err)
		}
		query := parsed.Query()
		query.Set("search_path", schema)
		parsed.RawQuery = query.Encode()
		dsn = parsed.String()
	} else {
		dsn += " search_path=" + schema
	}

	database, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open PostgreSQL pool for schema %s: %v", schema, err)
	}
	sqlDB, err := database.DB()
	if err != nil {
		t.Fatalf("get PostgreSQL handle for schema %s: %v", schema, err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return database
}

func pinMigrationLockConn(t *testing.T, database *gorm.DB) *sql.Conn {
	t.Helper()
	sqlDB, err := database.DB()
	if err != nil {
		t.Fatalf("get database handle: %v", err)
	}
	conn, err := sqlDB.Conn(context.Background())
	if err != nil {
		t.Fatalf("pin migration lock connection: %v", err)
	}
	return conn
}

func newMigrationLockDir(t *testing.T, statements string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, migrationLockTestFile), []byte(statements), 0o600); err != nil {
		t.Fatalf("write test migration: %v", err)
	}
	return dir
}

func tryMigrationLock(t *testing.T, conn *sql.Conn) bool {
	t.Helper()
	var locked bool
	if err := conn.QueryRowContext(context.Background(), probeMigrationLockSQL).Scan(&locked); err != nil {
		t.Fatalf("try migration lock: %v", err)
	}
	return locked
}

func unlockMigrationLock(t *testing.T, conn *sql.Conn) bool {
	t.Helper()
	var unlocked bool
	if err := conn.QueryRowContext(context.Background(), probeMigrationUnlockSQL).Scan(&unlocked); err != nil {
		t.Fatalf("unlock migration lock: %v", err)
	}
	return unlocked
}
