include .env
export

# Defaults (prevents accidental full rollback if N is omitted)
MIGRATIONS_DIR ?= migrations
N ?= 1

# Prefer Neon's non-pooler DIRECT_DB_URL for migrations; fall back to DB_URL locally
MIGRATE_DB := $(if $(DIRECT_DB_URL),$(DIRECT_DB_URL),$(DB_URL))

.PHONY: migration migrate-up migrate-down migrate-force migration-version migrate-drop-all migrate-fresh

# Create a new sequential .up.sql and .down.sql pair
# Usage: make migration name=add_warehouses
migration:
	migrate create -ext sql -dir $(MIGRATIONS_DIR) -seq $(name)

# Apply all pending migrations
# Usage: make migrate-up
migrate-up:
	migrate -path $(MIGRATIONS_DIR) -database "$(MIGRATE_DB)" -verbose up

# Roll back the last N migrations (defaults to 1)
# Usage: make migrate-down  OR  make migrate-down N=2
migrate-down:
	migrate -path $(MIGRATIONS_DIR) -database "$(MIGRATE_DB)" -verbose down $(N)

# Clear a "dirty" migration state by forcing a specific version number
# Usage: make migrate-force V=7
migrate-force:
	migrate -path $(MIGRATIONS_DIR) -database "$(MIGRATE_DB)" force $(V)

# Check current migration version and whether the DB is dirty
# Usage: make migration-version
migration-version:
	@echo "Checking current migration version..."
	migrate -path $(MIGRATIONS_DIR) -database "$(MIGRATE_DB)" -verbose version

# DEV ONLY: Wipe every table, type, and schema_migrations row in the database
# Usage: make migrate-drop-all
migrate-drop-all:
	migrate -path $(MIGRATIONS_DIR) -database "$(MIGRATE_DB)" -verbose drop -f

# DEV ONLY: Full fresh reset (wipe everything, then apply all migrations from 000001)
# Usage: make migrate-fresh
migrate-fresh:
	migrate -path $(MIGRATIONS_DIR) -database "$(MIGRATE_DB)" -verbose drop -f
	migrate -path $(MIGRATIONS_DIR) -database "$(MIGRATE_DB)" -verbose up