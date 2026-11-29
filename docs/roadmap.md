# Roadmap

| Release | Scope |
| --- | --- |
| v0.1.0 | Executor, ADB, device selection, CI failure diagnostics, explicit recovery for one validated visible ANR dialog case, JSON, and binary distribution |
| v0.2.0 | Doctor, device information, readiness checks and waiting, SDK discovery, AVD lifecycle, locale, APK installation, and process management |
| v0.3.0 | Test commands, bounded conditional retries, Maestro and Appium adapters, and a possible maestro-playground integration |
| v0.4.0 | PATH-based plugin discovery, listing, conflict detection, and a plugin developer guide |
| v0.5.0+ | Multi-device operations, plugin distribution and updates, third-party integrations, and possible native Go ADB transport |

## Implementation order

1. Build the minimum CLI, executor, ADB client, and device selector. Add `version` and `device list` and test them with fakes.
2. Start with the [reported Pixel Launcher ANR in maestro-playground](research/maestro.md#first-validation-candidate). On the corresponding emulator image, check whether `uiautomator dump` provides enough evidence to identify the visible dialog and the intended dismissal control.
3. Implement diagnostics collection, ANR detection, and explicit dismissal as one workflow. Verify it on the emulator with a fresh hierarchy after dismissal.
4. Add CI and GoReleaser configuration, then verify behavior on supported targets.

Before coding:

- Check if the project name is available.
- Pin the upstream commits used as references. Check licenses before reusing upstream material.
- Record the Go version, supported operating systems, CLI defaults, and exit codes in the relevant specs.

## v0.1.0 release checklist

- [ ] CLI, use cases, and infrastructure have distinct responsibilities.
- [ ] Executor, ADB client, and consumer-owned interfaces are in place.
- [ ] Device listing and unambiguous target selection work.
- [ ] Diagnostics keep the files they saved if another step fails.
- [ ] For one reproduced maestro-playground case, record the emulator image/build, app, locale, and reproduction steps. Capture pre-dismissal evidence and confirm the dialog is gone in a fresh hierarchy after explicit dismissal.
- [ ] Detection reports an indeterminate result when the hierarchy is unusable. Dismissal reports an unverified outcome when post-action evidence is unusable.
- [ ] CI keeps the original failed test result and records diagnostics and recovery separately.
- [ ] Text and basic JSON output are documented.
- [ ] Table-driven tests, fakes, and CLI integration tests cover normal and failure paths.
- [ ] Device ambiguity, timeouts, and cancellation are covered.
- [ ] `go test -race ./...`, `go vet ./...`, and lint pass in CI.
- [ ] Package specs, research references, ADRs, extension proposals, and README reflect the release.
- [ ] GitHub Actions and GoReleaser produce a single binary per supported target.
- [ ] Supported platforms, external ADB requirements, and the MIT license are documented.
