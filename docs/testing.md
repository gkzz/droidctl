# Testing strategy

Use the [TDD workflow](tdd.md) to derive cases from specifications. See [Development and CI](development.md) for tool setup and commands.

The [architecture](architecture.md) describes the package and integration layout. Apply these expectations to features within the [release scope](roadmap.md).

## Unit tests

- Use Go's standard `testing` package. Put `*_test.go` files beside the implementation.
- Use table-driven tests and named subtests for related cases. Assert observable behavior with expected values derived from the contract.
- Define small interfaces where the consumer needs them and use deterministic fakes for external dependencies.
- Use `t.TempDir()` for temporary files and `testdata/` for fixtures when helpful. Keep fixtures synthetic or sanitized.
- Avoid real sleeps, mutable global hooks, external network calls, and installed ADB dependencies. Coordinate asynchronous work with explicit signals and bound waits so a failure cannot hang the suite.

## Executor tests

Use controlled local subprocesses to exercise the [executor contract](specs/executor.md). Have helpers report their received arguments, emit known byte sequences, and signal when work starts before testing cancellation of a live process.

- Check exact argument boundaries, separate stdout and stderr, and byte-for-byte preservation of binary output.
- Cover nonzero exits, launch failures, output limits, and writer failures. Check the original error, available exit status, and preserved output as the contract requires.
- Cover cancellation and expired deadlines. Verify started processes are reaped and stream handlers stop. Check that cleanup or a forced process exit preserves the failure that caused it.

## ADB client and device selection tests

Use fake runners and synthetic ADB output for the [ADB client](specs/adb.md) and [device selection](specs/device.md).

- Assert exact argument vectors. Cover invalid input and unsafe shell arguments. Verify that rejected input prevents the corresponding subprocess call.
- Cover empty lists, offline and unauthorized devices, mixed-state ambiguity, and exact serial matching. Verify that selection failure prevents all device-scoped operations.
- Simulate ADB server replacement, transport loss, and a new transport using the same serial. Verify that operations stop when the original identity can no longer be confirmed.
- Exercise timeouts, cancellation, subprocess failures, and cleanup failures. Check that cleanup uses the original transport when available and that a cleanup failure preserves the original error.

## CLI integration tests

The [architecture](architecture.md) proposes `tests/integration/` for tests of the built CLI. Use a controlled fake ADB executable. Pass its absolute path for explicit lookup. For lookup through `PATH`, restrict the child process's `PATH` to controlled directories so it cannot find an installed ADB.

- Assert commands, flags, argument validation, text and JSON output, stream separation, and exit codes against the [CLI contract](specs/cli.md).
- Exercise execution failures and cancellation. Check that help and version leave the fake ADB untouched.
- Verify that commands finish without reading stdin or prompting. Use a bounded subprocess context and an open input pipe with no input for cases that could otherwise block.

## Diagnostics and ANR recovery tests

Use sanitized XML and diagnostic fixtures with deterministic fakes. Follow the [diagnostics contract](specs/diagnostics.md), [ANR contract](specs/anr.md), and [explicit recovery decision](adr/0003-opt-in-recovery.md).

- Check partial collection and preservation of published evidence after later failures or interruption. Cover missing, malformed, and incomplete evidence and assert the specified unknown or failure outcomes.
- Check that diagnostics and detection issue no recovery actions. Require an explicit recovery command and reject unsupported or ambiguous dialogs without action.
- Verify transport and dialog revalidation and publication of pre-action evidence before input. Check that failed evidence publication blocks input and that recovery attempts at most one dismissal action.
- Require fresh post-action evidence for a verified recovery outcome. Cover unusable evidence and uncertain execution as unverified outcomes. Check that recovery preserves the original application or CI failure and reports its own result separately.

Use a controlled clock where needed to test evidence freshness, observation intervals and count, and verification deadlines without real sleeps. Take the timing limits and expected outcomes from the [ANR dismissal contract](specs/anr.md#dismissal).

Verify that stale pre-action evidence blocks input. Simulate an observation that would establish the outcome, then fail publication of that evidence and check that recovery reports an unverified outcome.

Use fakes to assert that diagnostics and recovery never request device or server resets, app termination, helper installation, or automatic end-to-end retries.

Enable ANR dismissal only after verifying the [recovery profile](specs/anr.md#recovery-profile) on the documented emulator. Use tests with fakes to check the contract on the host and use the emulator to verify the recovery profile.

## Verification levels

| Level | What the result can show |
| --- | --- |
| Unit test | Package behavior for the exercised inputs and controlled dependencies |
| CLI integration with fake ADB | CLI process behavior on the tested host, including arguments, streams, and exit status |
| Emulator | Behavior observed on a named Android image and emulator configuration |
| Real device | Behavior observed on the specific physical device and Android build |

Keep emulator and real-device verification separate from the default host suite. Keep `make test` and default CI independent of the Android SDK, ADB, and connected targets. Host tests alone cannot establish Android compatibility or successful ANR recovery.

For emulator verification, record the Android image and build, locale, device configuration, reproduction steps, and observed results. For a recovery case, include the app and the observations that support the outcome. Record the model and runtime configuration for real-device checks. Follow the [repository evidence rules](../AGENTS.md#security-and-verification) when recording or sharing results.
