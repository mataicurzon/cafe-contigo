DATABASE_URL ?= postgres://cafe_contigo:cafe_contigo@localhost:5432/cafe_contigo?sslmode=disable
DB_DRIVER ?= postgres
MIGRATIONS_DIR ?= db/migrations
GOOSE := CGO_ENABLED=0 go run -mod=mod \
	-tags='no_azuresql no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb' \
	github.com/pressly/goose/v3/cmd/goose@v3.28.0

.PHONY: generate test test-backend test-frontend migrate-up migrate-down migrate-status migrate-create verify-milestone-1 verify-milestone-2 verify-milestone-3 verify-milestone-4 verify-milestone-5 verify-milestone-6 verify-milestone-7 verify-milestone-8

generate:
	CGO_ENABLED=0 go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate

# Run every self-contained test, regardless of development milestone.
test: test-backend test-frontend

test-backend:
	TEST_DATABASE_URL= TEST_S3_BUCKET= go test ./...

test-frontend:
	npm --prefix frontend run test

verify-milestone-1:
	bash scripts/verify-milestone-1.sh

verify-milestone-2:
	bash scripts/verify-milestone-2.sh

verify-milestone-3:
	bash scripts/verify-milestone-3.sh

verify-milestone-4:
	bash scripts/verify-milestone-4.sh

verify-milestone-5:
	bash scripts/verify-milestone-5.sh

verify-milestone-6:
	bash scripts/verify-milestone-6.sh

verify-milestone-7:
	bash scripts/verify-milestone-7.sh

verify-milestone-8:
	bash scripts/verify-milestone-8.sh

migrate-up:
	$(GOOSE) -dir $(MIGRATIONS_DIR) $(DB_DRIVER) "$(DATABASE_URL)" up

migrate-down:
	$(GOOSE) -dir $(MIGRATIONS_DIR) $(DB_DRIVER) "$(DATABASE_URL)" down

migrate-status:
	$(GOOSE) -dir $(MIGRATIONS_DIR) $(DB_DRIVER) "$(DATABASE_URL)" status

migrate-create:
	@test -n "$(name)" || (echo "usage: make migrate-create name=add_feature"; exit 1)
	$(GOOSE) -dir $(MIGRATIONS_DIR) create "$(name)" sql
