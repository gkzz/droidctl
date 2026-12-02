# droidctl

Manage, diagnose, and recover Android devices.

droidctl is a Go command-line tool for Android devices and emulators. Today it prints a usage line. The first release will use Android SDK Platform-Tools for the Android Debug Bridge (`adb`).

## Development

- Follow the [setup steps](docs/development.md#setup).
- Run `make check` to check the docs, lint and test the Go code, and build it.
- See the [writing guide](docs/writing.md) when editing docs.

## v0.1.0 focus

The first release will help you investigate Android test failures.
It will provide binaries for Linux and macOS.

- List connected devices and select the emulator to inspect.
- Save device logs, the user interface (UI) hierarchy, and a screenshot.
- Find application not responding (ANR) dialogs. Dismiss a supported dialog only on request.

## Planned usage

The examples show planned commands. Use a new directory for each collection or dismissal. Create its parent directory first.

```sh
droidctl device list
droidctl --serial emulator-5554 diagnostics collect --dir ./artifacts
droidctl --serial emulator-5554 anr detect
droidctl --serial emulator-5554 anr dismiss --dir ./recovery
```

In continuous integration (CI), collect evidence before the job stops the emulator. Keep the failed test result and record the dismissal outcome separately.

See the [documentation index](docs/README.md) for specifications and the roadmap.

## License

[MIT License](LICENSE)
