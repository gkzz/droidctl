.DEFAULT_GOAL := help

MISE := mise
TOOLS := go golangci-lint
TASKS := versions go-fmt go-lint go-vet go-test go-test-race go-build go-audit lint test check

.PHONY: help install install-apply tasks tools-ready $(TASKS)

help:
	@printf '%s\n' \
	  'make install        Preview locked tool and module installation' \
	  'make install-apply  Install locked tools and download Go modules' \
	  'make tasks          List available mise tasks' \
	  'make versions       Show development tool versions' \
	  'make go-fmt         Format Go source' \
	  'make go-lint        Check formatting and run golangci-lint' \
	  'make go-vet         Run go vet' \
	  'make go-test        Run Go tests' \
	  'make go-test-race   Run Go tests with the race detector' \
	  'make go-build       Build Go packages' \
	  'make go-audit       Scan for known Go vulnerabilities' \
	  'make lint           Run formatting checks, static analysis, and vet' \
	  'make test           Run Go tests' \
	  'make check          Run lint, tests, race detection, and build'

install:
	$(MISE) install --locked --dry-run $(TOOLS)
	@printf '%s\n' 'Would run: mise run install-deps (go mod download)'

install-apply:
	$(MISE) install --locked $(TOOLS)
	$(MISE) run install-deps

tasks:
	$(MISE) tasks

tools-ready:
	@$(MISE) which go >/dev/null && $(MISE) which golangci-lint >/dev/null || { \
	  printf '%s\n' 'Run make install-apply to install the locked toolchain.' >&2; exit 1; \
	}

$(TASKS): tools-ready
	$(MISE) run $@
