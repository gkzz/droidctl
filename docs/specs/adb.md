# ADB client

Status: Proposed for v0.1.0

The client in `internal/adb/` calls the [executor](executor.md) through a `CommandRunner` interface defined in the ADB package.

Use the configured executable, optional server host and port, and selected serial where applicable. Document environment defaults and setting priority in the [CLI spec](cli.md).

- List devices and read device properties.
- Check readiness and read the UI hierarchy.
- Capture logcat and screenshots. Keep screenshot bytes intact.
- Send the UI action for supported dismissal. Limit which commands can reach the device shell and check their arguments.
- When an ADB response is invalid or a process fails, report which operation failed.

Test argument construction, different device states, malformed output, binary capture, and failures using a fake runner. See [Appium research](../research/appium.md) and the [ADB decision](../adr/0002-wrap-adb-executable.md).
