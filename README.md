# droidctl

Manage, diagnose, and recover Android devices.

droidctl is a proposed Go CLI for Android devices and emulators in local and CI environments. The first release will provide a single droidctl binary and use Android SDK Platform-Tools for `adb`.

## Development

See [Development and CI](docs/development.md) for tools and setup. After installation, run `make check` to lint, test, and build the Go module.

## v0.1.0 focus

Collect evidence after Android test failures and explicitly recover from supported ANR dialogs.

- List connected devices and select the emulator to inspect.
- Collect logcat, a UI hierarchy, and a screenshot.
- Detect application not responding (ANR) dialogs and dismiss supported dialogs on request.

## Planned usage

Use a new directory for each collection or dismissal. The parent directory must already exist.

```sh
droidctl device list
droidctl --serial emulator-5554 diagnostics collect --dir ./artifacts
droidctl --serial emulator-5554 anr detect
droidctl --serial emulator-5554 anr dismiss --dir ./recovery
```

Run diagnostics before the CI job stops the emulator. Keep the failed test result and record the dismissal outcome separately.

The CLI is in the design stage. See the [documentation](docs/README.md) for the v0.1.0 specification and implementation plan.

## License

[MIT License](LICENSE)
