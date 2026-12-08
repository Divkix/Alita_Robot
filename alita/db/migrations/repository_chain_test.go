package migrations

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// TestRepositoryMigrationsFitOneTransaction fails on a statement that cannot
// run inside the one transaction each migration file gets, in the bot's runner
// and in scripts/migrate_psql.sh alike. A top-level BEGIN or COMMIT is
// harmless: both appliers drop them.
func TestRepositoryMigrationsFitOneTransaction(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "migrations", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("list repository migrations: %v (found %d)", err, len(files))
	}
	runner := &MigrationRunner{}
	comments := regexp.MustCompile(`(?s)--[^\n]*|/\*.*?\*/`)
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		for _, stmt := range runner.splitSQLStatements(string(content)) {
			code := strings.ToUpper(strings.TrimSpace(comments.ReplaceAllString(stmt, "")))
			if strings.HasPrefix(code, "ROLLBACK") || strings.Contains(code, "CONCURRENTLY") {
				t.Errorf("%s: %q cannot run inside the file's transaction", filepath.Base(file), stmt)
			}
		}
	}
}

func TestRepositoryMigrationChain(t *testing.T) {
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("ALITA_TEST_MIGRATION_CHAIN")), "true") {
		t.Skip("set ALITA_TEST_MIGRATION_CHAIN=true to test the repository migrations against an empty PostgreSQL database")
	}

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Fatal("DATABASE_URL is required when ALITA_TEST_MIGRATION_CHAIN=true")
	}

	database, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open PostgreSQL: %v", err)
	}
	sqlDB, err := database.DB()
	if err != nil {
		t.Fatalf("get PostgreSQL handle: %v", err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("close PostgreSQL: %v", err)
		}
	})

	var relations int64
	if err := database.Raw(`
		SELECT COUNT(*)
		FROM pg_catalog.pg_class AS c
		JOIN pg_catalog.pg_namespace AS n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema()
		  AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')
	`).Scan(&relations).Error; err != nil {
		t.Fatalf("inspect PostgreSQL schema: %v", err)
	}
	if relations != 0 {
		t.Fatalf("refusing to run repository migrations against a nonempty current schema (%d relations)", relations)
	}

	migrationsPath, err := filepath.Abs(filepath.Join("..", "..", "..", "migrations"))
	if err != nil {
		t.Fatalf("resolve repository migrations path: %v", err)
	}
	runner := &MigrationRunner{db: database, migrationsPath: migrationsPath}
	files, err := runner.getMigrationFiles()
	if err != nil {
		t.Fatalf("list repository migrations: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("repository migrations directory contains no SQL files")
	}

	if err := runner.RunMigrations(); err != nil {
		t.Fatalf("apply repository migration chain: %v", err)
	}

	// Both checks run on every chain run, not only when a migration was newly
	// applied: the files are immutable, so drift only shows up in the schema.
	indexes, err := queryIndexCatalog(database)
	if err != nil {
		t.Fatalf("query migrated index catalog: %v", err)
	}
	if os.Getenv("UPDATE_INDEX_GOLDEN") == "1" {
		if err := os.WriteFile(expectedIndexesFile, []byte(formatGoldenIndexes(indexes)), 0o644); err != nil {
			t.Fatalf("rewrite %s: %v", expectedIndexesFile, err)
		}
		t.Logf("rewrote %s with %d indexes", expectedIndexesFile, len(indexes))
	} else {
		expected, err := parseGoldenIndexes(expectedIndexesGolden)
		if err != nil {
			t.Fatalf("parse embedded %s: %v", expectedIndexesFile, err)
		}
		if len(expected) == 0 {
			t.Fatalf("%s is empty; regenerate it with UPDATE_INDEX_GOLDEN=1", expectedIndexesFile)
		}
		for _, diff := range diffIndexes(expected, indexes) {
			t.Errorf("index golden: %s", diff)
		}
	}

	if err := assertForeignKeyCoverage(database); err != nil {
		t.Fatal(err)
	}

	var timezoneAwareCaptchaColumns int64
	if err := database.Raw(`
		SELECT COUNT(*)
		FROM information_schema.columns
		WHERE table_schema = current_schema()
		  AND table_name = 'captcha_attempts'
		  AND column_name IN ('created_at', 'updated_at', 'expires_at')
		  AND data_type = 'timestamp with time zone'
	`).Scan(&timezoneAwareCaptchaColumns).Error; err != nil {
		t.Fatalf("inspect captcha attempt timestamp types: %v", err)
	}
	if timezoneAwareCaptchaColumns != 3 {
		t.Fatalf("timezone-aware captcha attempt timestamp columns = %d, want 3", timezoneAwareCaptchaColumns)
	}

	assertBlacklistActionsAccepted(t, database)
	assertJoinRequestCaptchaMigrationIdempotent(t, database, migrationsPath)

	var records []SchemaMigration
	if err := database.Order("version").Find(&records).Error; err != nil {
		t.Fatalf("load applied migration records: %v", err)
	}
	if len(records) != len(files) {
		t.Fatalf("recorded migrations = %d, repository files = %d", len(records), len(files))
	}

	recorded := make(map[string]bool, len(records))
	for _, record := range records {
		recorded[record.Version] = true
		if record.Checksum == "" {
			t.Errorf("migration %s has an empty checksum", record.Version)
		}
	}
	for _, file := range files {
		version := filepath.Base(file)
		if !recorded[version] {
			t.Errorf("migration %s was not recorded", version)
		}
	}
}

// assertBlacklistActionsAccepted writes every blacklist action the bot stores
// (the column default, the "warn" set by AddBlacklist and each /blaction
// option) into the migrated schema. All writes are rolled back.
func assertBlacklistActionsAccepted(t *testing.T, database *gorm.DB) {
	t.Helper()

	const chatID = int64(-1001234567890)
	tx := database.Begin()
	if tx.Error != nil {
		t.Fatalf("begin blacklist action check: %v", tx.Error)
	}
	defer tx.Rollback()

	if err := tx.Exec(`INSERT INTO chats (chat_id, chat_name) VALUES (?, 'blacklist action check')`, chatID).Error; err != nil {
		t.Fatalf("insert chat for blacklist action check: %v", err)
	}
	if err := tx.Exec(`INSERT INTO blacklists (chat_id, word) VALUES (?, 'default-action')`, chatID).Error; err != nil {
		t.Errorf("blacklist row with the column default action rejected: %v", err)
		return
	}

	for _, action := range []string{"warn", "mute", "kick", "ban", "none"} {
		savepoint := "blacklist_action_" + action
		if err := tx.SavePoint(savepoint).Error; err != nil {
			t.Fatalf("savepoint %s: %v", savepoint, err)
		}
		if err := tx.Exec(`INSERT INTO blacklists (chat_id, word, action) VALUES (?, ?, ?)`, chatID, "insert-"+action, action).Error; err != nil {
			t.Errorf("insert blacklist row with action %q rejected: %v", action, err)
		}
		if err := tx.RollbackTo(savepoint).Error; err != nil {
			t.Fatalf("rollback to %s: %v", savepoint, err)
		}

		if err := tx.SavePoint(savepoint).Error; err != nil {
			t.Fatalf("savepoint %s: %v", savepoint, err)
		}
		if err := tx.Exec(`UPDATE blacklists SET action = ? WHERE chat_id = ?`, action, chatID).Error; err != nil {
			t.Errorf("set blacklist action %q rejected: %v", action, err)
		}
		if err := tx.RollbackTo(savepoint).Error; err != nil {
			t.Fatalf("rollback to %s: %v", savepoint, err)
		}
	}
}

// Reapply both the SQL consumed by psql and the runner's cleaned statements.
// All DDL and applicant writes are rolled back after checking the trigger.
func assertJoinRequestCaptchaMigrationIdempotent(t *testing.T, database *gorm.DB, migrationsPath string) {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(migrationsPath, "20261103120000_add_join_request_captcha.sql"))
	if err != nil {
		t.Fatalf("read join-request captcha migration: %v", err)
	}
	tx := database.Begin()
	if tx.Error != nil {
		t.Fatalf("begin join-request captcha migration check: %v", tx.Error)
	}
	defer tx.Rollback()

	runner := &MigrationRunner{}
	for _, sql := range []string{string(content), cleanSupabaseSQL(string(content))} {
		for _, statement := range runner.splitSQLStatements(sql) {
			if err := tx.Exec(statement).Error; err != nil {
				t.Fatalf("reapply join-request captcha migration: %v", err)
			}
		}
	}

	const chatID = int64(-1001234567891)
	const firstName = "Applicant <b>名</b>"
	if err := tx.Exec(`INSERT INTO chats (chat_id, chat_name) VALUES (?, 'join-request captcha migration check')`, chatID).Error; err != nil {
		t.Fatalf("insert chat for join-request captcha migration check: %v", err)
	}
	if err := tx.Exec(`
		INSERT INTO join_request_captchas
			(chat_id, user_id, user_chat_id, first_name, answer, created_at, updated_at, expires_at)
		VALUES (?, 1, 2, ?, '42', CURRENT_TIMESTAMP - INTERVAL '1 minute',
			CURRENT_TIMESTAMP - INTERVAL '1 minute', CURRENT_TIMESTAMP + INTERVAL '4 minutes')
	`, chatID, firstName).Error; err != nil {
		t.Fatalf("insert applicant challenge: %v", err)
	}
	var stored struct {
		FirstName      string
		TriggerUpdated bool
	}
	if err := tx.Raw(`
		UPDATE join_request_captchas SET message_id = 123 WHERE chat_id = ?
		RETURNING first_name, updated_at > created_at AS trigger_updated
	`, chatID).Scan(&stored).Error; err != nil {
		t.Fatalf("update applicant challenge after migration reapplication: %v", err)
	}
	if stored.FirstName != firstName || !stored.TriggerUpdated {
		t.Fatalf("reapplied migration persisted %+v, want first name %q and updated timestamp", stored, firstName)
	}
}

// formatGoldenIndexes renders indexes as expected_indexes.txt, sorted by
// table and index name, for UPDATE_INDEX_GOLDEN=1 to write.
func formatGoldenIndexes(indexes []goldenIndex) string {
	sorted := slices.Clone(indexes)
	slices.SortFunc(sorted, func(a, b goldenIndex) int {
		if n := strings.Compare(a.Table, b.Table); n != 0 {
			return n
		}
		return strings.Compare(a.Name, b.Name)
	})

	var builder strings.Builder
	for _, index := range sorted {
		builder.WriteString(index.Table)
		builder.WriteByte('|')
		builder.WriteString(index.Name)
		builder.WriteByte('|')
		builder.WriteString(index.Def)
		builder.WriteByte('\n')
	}
	return builder.String()
}

// foreignKeyCoverageSQL lists foreign keys that no valid, non-partial index
// leads with. int2vector is zero-based, so [0:n-1] is the first n index
// columns; the containment test accepts any column order among them.
const foreignKeyCoverageSQL = `
SELECT c.relname AS table_name,
       con.conname AS constraint_name
FROM pg_constraint con
JOIN pg_class c ON c.oid = con.conrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE con.contype = 'f'
  AND n.nspname = 'public'
  AND NOT EXISTS (
      SELECT 1
      FROM pg_index i
      WHERE i.indrelid = con.conrelid
        AND i.indisvalid
        AND i.indisready
        AND i.indpred IS NULL
        AND i.indnkeyatts >= cardinality(con.conkey)
        AND (i.indkey::int2[])[0:cardinality(con.conkey) - 1] @> con.conkey
  )
ORDER BY c.relname, con.conname
`

type foreignKeyWithoutIndex struct {
	Table      string `gorm:"column:table_name"`
	Constraint string `gorm:"column:constraint_name"`
}

// assertForeignKeyCoverage guards the indexes that FK enforcement needs.
// PostgreSQL does not create them, and the ones dropped as "unused" had to be
// restored: the chain test fails with the table and constraint names instead.
func assertForeignKeyCoverage(tx *gorm.DB) error {
	var missing []foreignKeyWithoutIndex
	if err := tx.Raw(foreignKeyCoverageSQL).Scan(&missing).Error; err != nil {
		return fmt.Errorf("query foreign key index coverage: %w", err)
	}
	if len(missing) == 0 {
		return nil
	}

	names := make([]string, len(missing))
	for i, fk := range missing {
		names[i] = fk.Table + "." + fk.Constraint
	}
	return fmt.Errorf("%d foreign keys have no covering index: %s", len(missing), strings.Join(names, ", "))
}
