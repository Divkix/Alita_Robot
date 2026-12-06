.PHONY: run tidy vendor build bump-version lint nilaway test test-postgres-integrity check-translations check-formal check-duplicates psql-migrate psql-status psql-reset generate-docs check-docs inventory docs-dev validate-db backup-db

GO_CMD = go
GORELEASER_CMD = goreleaser
GOLANGCI_LINT_CMD = golangci-lint
# Optional test selection and raw JSON capture; defaults keep the full local suite.
TEST_ARGS ?=
TEST_OUTPUT ?= /dev/null
# nilaway has no tagged releases; pinned to a pseudo-version so every run
# reports the same thing. Recheck when upstream tags a release or a new Go
# version breaks the analyzer.
NILAWAY_VERSION = v0.0.0-20260918162853-acb8859b9031

# PostgreSQL Migration Variables
PSQL_SCRIPT = scripts/migrate_psql.sh

run:
	$(GO_CMD) run main.go

tidy:
	$(GO_CMD) mod tidy

vendor:
	$(GO_CMD) mod vendor

build:
	$(GORELEASER_CMD) release --snapshot --skip=publish --clean --skip=sign

# Prepare version files on a PR branch; merge the reviewed PR before tagging.
bump-version:
	@if [ -z "$(TAG)" ]; then \
		echo "❌ Error: TAG is required, e.g. make bump-version TAG=v2.19.4"; \
		exit 1; \
	fi
	@bash scripts/bump_version.sh $(TAG)

lint:
	@which $(GOLANGCI_LINT_CMD) > /dev/null || (echo "golangci-lint not found, install it from https://golangci-lint.run/usage/install/" && exit 1)
	$(GOLANGCI_LINT_CMD) run

# Static nil-panic analysis of production code (golangci-lint ships no nilaway).
nilaway:
	$(GO_CMD) run go.uber.org/nilaway/cmd/nilaway@$(NILAWAY_VERSION) -include-pkgs=github.com/divkix/Alita_Robot -test=false ./...

test: SHELL := /bin/bash
test: .SHELLFLAGS := -o pipefail -c
test:
	$(GO_CMD) run ./scripts/check_cache_projections
	$(GO_CMD) test -tags testtools -json -race -count=1 -timeout 10m $(TEST_ARGS) ./... | tee "$(TEST_OUTPUT)" | $(GO_CMD) run ./scripts/check_test_results

# Postgres-only integrity tests, one alternation. go test passes when -run matches nothing, so a
# renamed test would silently drop out: the target first fails on any name no package lists.
# go test runs each binary in its package directory, where the root .env is not loaded, and config
# without BOT_TOKEN, OWNER_ID and MESSAGE_DUMP falls back to empty and drops AUTO_MIGRATE: the
# target sets CI's dummy values so the bot's migrations build the schema.
POSTGRES_INTEGRITY_TESTS = TestAllModulesRoundTripEveryMeaningfulField|TestImportChatDataRollsBackEarlierModules|TestImportChatDataSkipsMissingFederation|TestImportWarnsCreatesMissingParents|TestLegacyBackupPreservesFieldsThatVersionDidNotExport|TestDeleteCaptchaAttemptByIDAtomicSingleClaim|TestCreateMutedUserUpdatesExistingSchedule|TestCreateCaptchaAttemptReplacesExistingChallenge|TestCreateCaptchaAttemptIfEnabledRejectsDisabledChat|TestCaptchaSettersCreateMissingChat|TestCaptchaAttemptClaimsSchedulePermissionRestore|TestCaptchaAttemptCreationWaitsForTheMemberLock|TestIncrementCaptchaAttemptsRejectsRefreshedChallenge|TestUpdateChannelClearsAndReassignsNormalizedUsername|TestConnectChat|TestAddAndGetFiltersList|TestAddNotePreservesExistingUntilExplicitUpdate|TestReportSettingsCRUD|TestCreateDedupesSameReporterOnSameMessage|TestCreateRejectsUnknownStatus|TestDeleteExpiredBeforeDropsOldReports|TestConcurrentResolveHasOneWinner|TestConcurrentResolveAndSetAdminMessage|TestWarnUserCreatesMissingParentRows|TestWarnUserDropsExpiredWarns|TestConcurrentWarnAndRemovePreserveCount|TestWarnsImportAndClearWaitForTheChatLock|TestResetsWaitForTheChatLock|TestUpdateChat|TestListChatsWithUser|TestTableRowCountSurvivesStatsReset|TestPreparedSelectSurvivesAddedColumn|TestChatMembersBackfillFromLegacyJSONB|TestMigrationLockHeldByTheApplyingTransaction|TestRunMigrationsSerializesConcurrentRunners|TestMigrationLockReleasedAfterFailedMigration|TestMigrateScriptConcurrentRunsApplyEachFileOnce|TestMigrateScriptStoresTheBotsChecksum
POSTGRES_INTEGRITY_PKGS = ./alita/db ./alita/db/backup ./alita/db/captcha ./alita/db/channels ./alita/db/connections \
	./alita/db/filters ./alita/db/notes ./alita/db/reports ./alita/db/warns ./alita/db/chats ./alita/db/migrations

test-postgres-integrity: SHELL := /bin/bash
test-postgres-integrity: .SHELLFLAGS := -o pipefail -c
test-postgres-integrity:
	@if [ "$${ALITA_TEST_DATABASE:-}" != "true" ]; then echo "test-postgres-integrity: set ALITA_TEST_DATABASE=true to run the PostgreSQL tests" >&2; exit 1; fi
	@if [ -z "$${DATABASE_URL:-}" ]; then echo "test-postgres-integrity: DATABASE_URL must point at a disposable PostgreSQL database" >&2; exit 1; fi
	@missing=$$(comm -23 <(tr '|' '\n' <<< '$(POSTGRES_INTEGRITY_TESTS)' | sort -u) \
		<($(GO_CMD) test -tags testtools -list . $(POSTGRES_INTEGRITY_PKGS) | grep '^Test' | sort -u)) || exit 1; \
	if [ -n "$$missing" ]; then echo "test-postgres-integrity: no test named $$missing" | paste -sd' ' - >&2; exit 1; fi
	BOT_TOKEN=test-token OWNER_ID=1 MESSAGE_DUMP=1 MIGRATIONS_PATH=$(CURDIR)/migrations AUTO_MIGRATE=true \
		$(GO_CMD) test -tags testtools -v -race -p 1 -count=1 -timeout 10m \
		-run '^($(POSTGRES_INTEGRITY_TESTS))$$' $(POSTGRES_INTEGRITY_PKGS)

check-translations:
	@echo "🔍 Checking for missing translations..."
	@cd scripts/check_translations && $(GO_CMD) mod tidy -diff && $(GO_CMD) run main.go

check-formal:
	@echo "🔍 Model-checking formal specs..."
	@scripts/check_formal.sh

check-duplicates:
	@echo "🔍 Checking for duplicate code..."
	@which $(GOLANGCI_LINT_CMD) > /dev/null || (echo "golangci-lint not found, install it from https://golangci-lint.run/usage/install/" && exit 1)
	$(GOLANGCI_LINT_CMD) run --enable dupl

# PostgreSQL Migration Targets
psql-migrate:
	@echo "🚀 Applying PostgreSQL migrations..."
	@bash $(PSQL_SCRIPT)

psql-status:
	@echo "📊 PostgreSQL Migration Status"
	@if [ -z "$${PSQL_DB_HOST:-}" ] || [ -z "$${PSQL_DB_NAME:-}" ] || [ -z "$${PSQL_DB_USER:-}" ]; then \
		echo "❌ Error: Required environment variables not set"; \
		echo "   Please set: PSQL_DB_HOST, PSQL_DB_NAME, PSQL_DB_USER"; \
		exit 1; \
	fi
	@echo "🔍 Checking migration status..."
	@PGPASSWORD="$${PSQL_DB_PASSWORD:-}" PGSSLMODE="$${PSQL_DB_SSLMODE:-prefer}" psql -h "$$PSQL_DB_HOST" -p "$${PSQL_DB_PORT:-5432}" -U "$$PSQL_DB_USER" -d "$$PSQL_DB_NAME" -c \
		"SELECT version, executed_at FROM schema_migrations ORDER BY executed_at DESC;"

psql-reset:
	@if [ -z "$${PSQL_DB_HOST:-}" ] || [ -z "$${PSQL_DB_NAME:-}" ] || [ -z "$${PSQL_DB_USER:-}" ]; then \
		echo "❌ Error: Required environment variables not set"; \
		echo "   Please set: PSQL_DB_HOST, PSQL_DB_NAME, PSQL_DB_USER"; \
		exit 1; \
	fi
	@echo "🔥 WARNING: This will DROP ALL TABLES in the database!"
	@echo "   Database: $$PSQL_DB_NAME on $$PSQL_DB_HOST"
	@echo "   Type 'yes' to confirm: " && read confirm && [ "$$confirm" = "yes" ] || (echo "Cancelled" && exit 1)
	@echo "💣 Resetting database..."
	@PGPASSWORD="$${PSQL_DB_PASSWORD:-}" PGSSLMODE="$${PSQL_DB_SSLMODE:-prefer}" psql -h "$$PSQL_DB_HOST" -p "$${PSQL_DB_PORT:-5432}" -U "$$PSQL_DB_USER" -d "$$PSQL_DB_NAME" -c \
		"DROP SCHEMA public CASCADE; CREATE SCHEMA public;"
	@echo "✅ Database reset complete"

# Documentation Targets
generate-docs:
	@echo "📚 Generating documentation..."
	@cd scripts/generate_docs && $(GO_CMD) run .
	@echo "✅ Documentation generated in docs/src/content/docs/"

check-docs:
	@echo "🔍 Checking docs generation for drift..."
	@set -e; \
	TMP=$$(mktemp -d "$${TMPDIR:-/tmp}/alita-docs-check.XXXXXX"); \
	trap 'rm -rf "$$TMP"' EXIT; \
	ROOT=$$(pwd); \
	echo "  Generating docs into a fresh tree and checking hand-written coverage..."; \
	cd scripts/generate_docs && $(GO_CMD) run . -output "$$TMP" -check-command-coverage >/dev/null; \
	cd "$$ROOT"; \
	echo "  Comparing every generated file against docs/src/content/docs..."; \
	files=$$(cd "$$TMP" && find . -type f | sort); \
	if [ -z "$$files" ]; then \
		echo "❌ Generator wrote no files."; \
		exit 1; \
	fi; \
	count=$$(printf '%s\n' "$$files" | wc -l | tr -d ' '); \
	drift=0; \
	for f in $$files; do \
		rel=$${f#./}; \
		target="docs/src/content/docs/$$rel"; \
		if [ ! -f "$$target" ]; then \
			echo "  ❌ generated but missing in docs: $$target"; \
			drift=1; \
		elif ! cmp -s "$$TMP/$$rel" "$$target"; then \
			echo "  ❌ differs: $$target"; \
			drift=1; \
		fi; \
	done; \
	if [ "$$drift" -ne 0 ]; then \
		echo ""; \
		echo "❌ Docs drift detected across $$count generated file(s)."; \
		echo "   Run 'make generate-docs' to refresh non-allowlisted pages, then rerun make check-docs."; \
		exit 1; \
	fi; \
	echo "✅ No drift detected — $$count generated file(s) match docs."

inventory:
	@echo "Generating canonical command inventory..."
	@cd scripts/generate_docs && $(GO_CMD) run . -inventory
	@echo "Inventory written to .planning/INVENTORY.json and .planning/INVENTORY.md"

docs-dev:
	@echo "🚀 Starting Blume dev server..."
	@cd docs && bun run dev

# Database validation and backup
validate-db:
	@echo "🔍 Validating database for orphaned records..."
	@go run scripts/validate_orphaned_data.go

backup-db:
	@echo "💾 Creating database backup..."
	@./scripts/backup_database.sh
