.DEFAULT_GOAL := help

MISE := mise
GO_TOOLS := go golangci-lint
DOCS_TOOLS := node pnpm
TOOLS := $(GO_TOOLS) $(DOCS_TOOLS)
GO_TASKS := go-fmt go-vet go-test go-test-race go-build go-audit test
TASKS := $(GO_TASKS) go-lint docs-lint versions lint check

.PHONY: help install install-apply install-go-apply install-docs-apply tasks go-ready go-lint-ready docs-ready $(TASKS)

help:
	@printf '%s\n' \
	  'make install        Preview locked tool and dependency installation' \
	  'make install-apply  Install locked tools and dependencies' \
	  'make install-go-apply    Install locked Go tools and Go modules' \
	  'make install-docs-apply  Install locked documentation tools and dependencies' \
	  'make tasks          List available mise tasks' \
	  'make versions       Show development tool versions' \
	  'make go-fmt         Format Go source' \
	  'make go-lint        Check formatting and run golangci-lint' \
	  'make go-vet         Run go vet' \
	  'make go-test        Run Go tests' \
	  'make go-test-race   Run Go tests with the race detector' \
	  'make go-build       Build Go packages' \
	  'make go-audit       Scan for known Go vulnerabilities' \
	  'make docs-lint      Check English documentation with textlint' \
	  'make lint           Run Go and documentation lint checks' \
	  'make test           Run Go tests' \
	  'make check          Run lint, tests, race detection, and build'

install:
	$(MISE) install --locked --dry-run $(TOOLS)
	@printf '%s\n' 'Would run: mise run install-deps (go mod download, pnpm install --frozen-lockfile)'

install-apply:
	$(MISE) install --locked $(TOOLS)
	$(MISE) run install-deps

install-go-apply:
	$(MISE) install --locked $(GO_TOOLS)
	$(MISE) run install-go-deps

install-docs-apply:
	$(MISE) install --locked $(DOCS_TOOLS)
	$(MISE) run install-docs-deps

tasks:
	$(MISE) tasks

go-ready: REQUIRED_TOOLS := go
go-lint-ready: REQUIRED_TOOLS := golangci-lint
docs-ready: REQUIRED_TOOLS := $(DOCS_TOOLS)
go-ready go-lint-ready: SETUP_TARGET := install-go-apply
docs-ready: SETUP_TARGET := install-docs-apply

go-ready go-lint-ready docs-ready:
	@set -e; for tool in $(REQUIRED_TOOLS); do \
	  $(MISE) which "$$tool" >/dev/null || { \
	    printf '%s\n' 'Run make $(SETUP_TARGET) to install the locked tools.' >&2; exit 1; \
	  }; \
	done

$(GO_TASKS): go-ready
go-lint: go-ready go-lint-ready
docs-lint: docs-ready
versions lint check: go-ready go-lint-ready docs-ready

$(TASKS):
	$(MISE) run $@
