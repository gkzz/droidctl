.DEFAULT_GOAL := help

MISE := mise
TOOLS := go golangci-lint node pnpm
TASKS := versions go-fmt go-lint go-vet go-test go-test-race go-build go-audit docs-lint lint test check

.PHONY: help install install-apply tasks tools-ready $(TASKS)

help:
	@printf '%s\n' \
	  'make install        Preview locked tool and dependency installation' \
	  'make install-apply  Install locked tools and dependencies' \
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

tasks:
	$(MISE) tasks

tools-ready:
	@set -e; for tool in $(TOOLS); do \
	  $(MISE) which "$$tool" >/dev/null || { \
	    printf '%s\n' 'Run make install-apply to install the locked toolchain.' >&2; exit 1; \
	  }; \
	done

$(TASKS): tools-ready
	$(MISE) run $@
