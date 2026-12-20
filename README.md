# droidctl

Manage, diagnose, and recover Android devices.

droidctl is a Go command-line tool for Android devices and emulators. Use it to list devices with Android SDK Platform-Tools for the Android Debug Bridge (`adb`).

## List devices

From the repository root, use the [Go setup](docs/development.md#setup) and put `adb` on your PATH.

```sh
go run ./cmd/droidctl device list
go run ./cmd/droidctl device list --output json
```

The list includes offline and unauthorized devices. An empty list is a successful result.
Use [server options](docs/specs/cli.md#configuration) to choose the endpoint. The installed ADB client can start a local server or replace an incompatible one.

## Check one device in GitHub Actions

After starting the emulator on a Linux runner, use the [check-device action](.github/actions/check-device/action.yml).
Replace `<commit-sha>` with the full droidctl commit ID you reviewed.

```yaml
- uses: gkzz/droidctl/.github/actions/check-device@<commit-sha>
  with:
    serial: emulator-5554
```

The action builds the CLI from that revision. Provide Go with automatic toolchain selection, Bash, jq and the same adb executable that started the server.
The check queries `127.0.0.1:5037` once and requires exactly one device with the requested serial in state `device`.
It does not wait for Android to finish booting or guarantee that later commands reach the same connection.

## Development

- See the [contribution guide](CONTRIBUTING.md) to report an issue or submit a change.
- See [Development and CI](docs/development.md) for tool setup and commands.

## v0.1.0 focus

The first release will help you investigate Android test failures.

- List connected devices and select the emulator to inspect.
- Save device logs, the user interface (UI) hierarchy, and a screenshot.
- Find application not responding (ANR) dialogs. Dismiss a supported dialog only on request.

## Planned usage

The examples show planned commands. Use a new directory for each collection or dismissal. Create its parent directory first.

```sh
droidctl --serial emulator-5554 diagnostics collect --dir ./artifacts
droidctl --serial emulator-5554 anr detect
droidctl --serial emulator-5554 anr dismiss --dir ./recovery
```

In continuous integration (CI), collect evidence before the job stops the emulator. Keep the failed test result and record the dismissal outcome separately.

See the [documentation index](docs/README.md) for specifications and the roadmap.

## License

[MIT License](LICENSE)
