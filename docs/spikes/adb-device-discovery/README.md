# ADB device discovery spike

This spike evaluates process execution, ADB device discovery, target selection, and a small CLI for droidctl v0.1.0. The base is main at `4dfa13d463cfafeb94550c0b05f7f6a8f26178c9`. [Draft PR #7](https://github.com/gkzz/droidctl/pull/7) tracks the spike.

The design and CI foundation came from [PR #1](https://github.com/gkzz/droidctl/pull/1) and [PR #4](https://github.com/gkzz/droidctl/pull/4). Keep this branch out of main. Start implementation from a fresh main branch and use the findings as input.

## Findings

- [Executor](executor.md) verifies direct-child supervision with bounded streams and identifies the limits of writer cancellation.
- [ADB](adb.md) verifies the argument and parsing contract with fakes and traces server lifecycle behavior in ADB source.
- [Device selection](device.md) verifies selection from a single snapshot and explains why a shared server endpoint cannot prove target continuity.
- [CLI](cli.md) exercises help, version, text, JSON, and failure statuses using the standard library.
- [Upstream references](upstream-references.md) records the inspected source revisions and issues.
- [Recommendations](recommendations.md) gives the implementation order, acceptance criteria, and follow-up prompt.

## Reproduce the prototype

Run from the repository root with the [development toolchain](../../development.md). These examples use a synthetic executable. The fixture prints a mixed-state snapshot and a separate warning.

```sh
spike_dir=$(mktemp -d)
go build -o "$spike_dir/droidctl" ./cmd/droidctl
cat > "$spike_dir/fake-adb" <<'SH'
#!/bin/sh
echo 'synthetic ADB warning' >&2
printf 'List of devices attached\nsynthetic-1\tdevice transport_id:7\nsynthetic-2\toffline\n'
SH
chmod +x "$spike_dir/fake-adb"
"$spike_dir/droidctl" --help
"$spike_dir/droidctl" version
"$spike_dir/droidctl" --adb-path "$spike_dir/fake-adb" device list
"$spike_dir/droidctl" --adb-path "$spike_dir/fake-adb" \
  --adb-host localhost --adb-port 5037 device list --output json --timeout 10s
```

The JSON example returns:

```json
{"schema_version":1,"status":"success","devices":[{"serial":"synthetic-1","state":"device","transport_id":7},{"serial":"synthetic-2","state":"offline"}]}
```

## Verification record

The host was Linux x86-64 under WSL2 with kernel 6.18.58.1, Go 1.27.4, and mise 2026.11.9. `adb version` identified ADB 1.0.41 and Platform-Tools 37.0.1-15733141. Device enumeration, ADB server connections, and emulator and hardware runs were deferred.

| Check | Result |
| --- | --- |
| `make versions` | Go 1.27.4, golangci-lint 2.14.0, Node.js 24.22.3, and pnpm 12.21.0. |
| `make check` | Lint, vet, tests, race detection, and build passed. Go and lint caches used writable temporary directories. |
| `go test -count=1 -v ./internal/... ./tests/integration` | Unit and integration experiments passed with the test cache bypassed. |
| `make go-audit` | No findings after rerunning with access to the Go proxy and vulnerability database. The restricted run could not resolve the proxy. |
| README commands | Help, version, and both output formats ran with synthetic ADB. JSON matched the example. |

The process tests use real child processes. Client tests use a fake runner. The CLI test builds and executes the CLI with a local synthetic ADB executable. macOS process behavior and installed ADB lifecycle behavior remain open.
