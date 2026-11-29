# Roadmap

| Release | Scope |
| --- | --- |
| v0.1.0 | Executor, ADB, device selection, doctor, health checks, diagnostics, explicit ANR recovery, JSON, and binary distribution |
| v0.2.0 | SDK discovery, AVD lifecycle, locale, APK installation, and process management |
| v0.3.0 | Test commands, bounded conditional retries, Maestro and Appium adapters, and a possible maestro-playground integration |
| v0.4.0 | PATH-based plugin discovery, listing, conflict detection, and a plugin developer guide |
| v0.5.0+ | Multi-device operations, plugin distribution and updates, third-party integrations, and possible native Go ADB transport |

## Implementation order

1. Build the CLI, executor, ADB client, and device selector. Add `version` and `device list` and test them with fakes.
2. Add device information, doctor, health checks, and JSON rendering.
3. Collect diagnostics, then add ANR detection and explicit dismissal. Add read-only detection to health checks.
4. Add CI and GoReleaser configuration, then verify behavior on supported targets.

Before coding:

- Check if the project name is available.
- Pin the upstream commits used as references. Check licenses before reusing upstream material.
- Record the Go version, supported operating systems, CLI defaults, and exit codes in the relevant specs.

## v0.1.0 release checklist

- [ ] CLI, use cases, and infrastructure have distinct responsibilities.
- [ ] Executor, ADB client, and consumer-owned interfaces are in place.
- [ ] Device listing, selection, and information work for connected targets.
- [ ] Doctor, readiness checks, and bounded waiting report failures clearly.
- [ ] Diagnostics keep the files they saved if another step fails.
- [ ] ANR detection is read-only and explicit dismissal verifies the outcome.
- [ ] Text and basic JSON output are documented.
- [ ] Table-driven tests, fakes, and CLI integration tests cover normal and failure paths.
- [ ] Device ambiguity, timeouts, and cancellation are covered.
- [ ] `go test -race ./...`, `go vet ./...`, and lint pass in CI.
- [ ] Package specs, research references, ADRs, extension proposals, and README reflect the release.
- [ ] GitHub Actions and GoReleaser produce a single binary per supported target.
- [ ] Supported platforms, external ADB requirements, and the MIT license are documented.
