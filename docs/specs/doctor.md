# Doctor

Status: Proposed for v0.1.0

`droidctl doctor` runs host checks in `internal/doctor/` and reports:

- Which ADB executable it found and its version.
- Where it found the Android SDK and which Android environment settings apply.
- How to fix missing or broken prerequisites.

A working ADB executable may be enough when an SDK environment variable is unset.

Use the [check result model](health.md) in text and JSON. Test configured and PATH-resolved ADB, missing executables, unset or conflicting SDK settings, nonzero version commands, and cancellation. See [Appium research](../research/appium.md).
