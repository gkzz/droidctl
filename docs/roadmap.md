# Roadmap

| Release | Scope |
| --- | --- |
| v0.1.0 | Executor, ADB, device selection, CI failure diagnostics, explicit recovery for one validated visible ANR dialog case, JSON, and binary distribution |
| v0.2.0 | Doctor, device information, readiness checks and waiting, SDK discovery, AVD lifecycle, locale, APK installation, and process management |
| v0.3.0 | Test commands, bounded conditional retries, Maestro and Appium adapters, and a possible maestro-playground integration |
| v0.4.0 | PATH-based plugin discovery, listing, conflict detection, and a plugin developer guide |
| v0.5.0+ | Multi-device operations, plugin distribution and updates, third-party integrations, and possible native Go ADB transport |

Doctor, Device Info, Health Check, and Health Wait move to v0.2.0 so v0.1.0 can focus on saving evidence from failed CI tests and validating explicit recovery for one reproduced visible ANR case.

Linux and macOS are the initial candidates for v0.1.0 binary distribution, in line with the [supported development environments](development.md#setup).

## Implementation order

1. Bootstrap the Go module and CLI with help, version, CI, and lint.
2. Build the executor, typed ADB client, device listing, and selection. Test them with fakes.
3. Check whether ANR recovery can work on the emulator for the [reported Pixel Launcher case](research/maestro.md#first-validation-candidate). Check dialog and control identification, transport pinning, and verification of disappearance before building detection and recovery.
4. Build diagnostics collection and the manifest.
5. Build ANR detection using sanitized fixtures from the emulator checks.
6. Build explicit recovery and verify pre-action and post-action evidence on the documented emulator.
7. Prepare binary distribution with GoReleaser and verify supported targets.

Check project name availability. Record the Go version and supported operating systems during bootstrap. Pin upstream reference commits and check their licenses before reuse.

## Notes for future PRs

Use these open questions as a guide when building each feature. They do not need answers before PR #1 can merge.

- **ADB client** — The installed client can replace a server during [device listing](specs/adb.md#list-devices). Resolve how device operations can stay bound to the original server and transport before enabling diagnostics or dismissal.
- **ANR recovery** — How recent is the UI hierarchy when droidctl taps? Consider the time it takes to capture, transfer, and save it.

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
