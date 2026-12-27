.PHONY: run
run:
	go run .

.PHONY: test
test:
	go test ./...

.PHONY: arch-check
arch-check:
	go run ../../harness/tools/archcheck

.PHONY: check
check: arch-check test

.PHONY: tidy
tidy:
	go mod tidy

.PHONY: fmt
fmt:
	gofmt -w .

.PHONY: gorm-gen
gorm-gen:
	@test -n "$$MEDIA_MATERIALS_DB_DSN" || { echo "usage: MEDIA_MATERIALS_DB_DSN=postgres://media_auth:media_auth@127.0.0.1:5432/media-materials?sslmode=disable make gorm-gen"; exit 1; }
	go run tools/gormgen/main.go

.PHONY: hz-model hz-client hz-update hz-gen swagger-gen
hz-model hz-client hz-update hz-gen swagger-gen:
	$(MAKE) -C ../.. $@ SERVICE=assets

.PHONY: migrate-new
migrate-new:
	@test -n "$(NAME)" || { echo "usage: make migrate-new NAME=add_xxx"; exit 1; }
	migrate create -ext sql -dir migrations -seq $(NAME)

.PHONY: migrate-up
migrate-up:
	migrate -path migrations -database "$$PG_DSN" up

.PHONY: migrate-down
migrate-down:
	migrate -path migrations -database "$$PG_DSN" down 1

.PHONY: lefthook-install
lefthook-install:
	go install github.com/evilmartians/lefthook@latest
	lefthook install
