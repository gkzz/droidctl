# droidctl

Manage, diagnose, and recover Android devices.

droidctl is a Go CLI for Android devices and emulators in local and CI environments. The first release will provide a single droidctl binary and use Android SDK Platform-Tools for `adb`.

## Build and run

Go 1.27.4 or newer is required. The bootstrap provides help and version commands.

```sh
go build ./cmd/droidctl
./droidctl --help
./droidctl version
./droidctl version --output json
```

On Windows, run `./droidctl.exe`. See [CONTRIBUTING.md](CONTRIBUTING.md) for build and test environments.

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

See the [documentation](docs/README.md) for the v0.1.0 specification and implementation plan.

## License

[MIT License](LICENSE)
