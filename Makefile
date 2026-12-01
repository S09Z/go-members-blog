SHELL := /bin/bash
export GOTOOLCHAIN ?= auto

# Pinned Tailwind standalone CLI (no Node). Bump deliberately.
TAILWIND_VERSION := v4.3.5
TAILWIND := ./bin/tailwindcss
CSS_IN  := internal/delivery/http/static/input.css
CSS_OUT := internal/delivery/http/static/app.css

UNAME_S := $(shell uname -s)
UNAME_M := $(shell uname -m)
ifeq ($(UNAME_S),Darwin)
  TW_OS := macos
else
  TW_OS := linux
endif
ifneq ($(filter arm64 aarch64,$(UNAME_M)),)
  TW_ARCH := arm64
else
  TW_ARCH := x64
endif

.PHONY: dev generate check-generated migrate lint test vuln tailwind

$(TAILWIND):
	@mkdir -p bin
	curl -sSL -o $(TAILWIND) https://github.com/tailwindlabs/tailwindcss/releases/download/$(TAILWIND_VERSION)/tailwindcss-$(TW_OS)-$(TW_ARCH)
	chmod +x $(TAILWIND)

tailwind: $(TAILWIND)

dev: ## local dependencies + live reload (air)
	docker compose up -d postgres mailpit
	go run github.com/air-verse/air@latest

generate: $(TAILWIND) ## templ + sqlc + tailwind (generated code is committed)
	go tool templ generate
	@if [ -f sqlc.yaml ]; then go tool sqlc generate; fi
	@if [ -f $(CSS_IN) ]; then $(TAILWIND) -i $(CSS_IN) -o $(CSS_OUT) --minify; fi

check-generated: generate ## fail if committed generated files are stale
	git diff --exit-code
	@test -z "$$(git ls-files --others --exclude-standard)" || { echo "untracked generated files:"; git ls-files --others --exclude-standard; exit 1; }

migrate: ## apply migrations to $$DATABASE_URL
	go tool goose -dir db/migrations postgres "$$DATABASE_URL" up

lint:
	go tool golangci-lint run ./...

test:
	go test -race ./...

vuln:
	go tool govulncheck ./...
