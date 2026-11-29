# droidctl

Manage, diagnose, and recover Android devices.

droidctl is a proposed Go CLI for Android devices and emulators in local and CI environments. The first release will provide a single droidctl binary and use Android SDK Platform-Tools for `adb`.

## Planned features

- List connected devices and inspect a selected target.
- Check host setup and Android readiness.
- Collect logcat, a UI hierarchy, and a screenshot.
- Detect application not responding (ANR) dialogs and dismiss supported dialogs on request.

## Planned usage

```sh
droidctl doctor
droidctl device list
droidctl --serial emulator-5554 health check --output json
droidctl diagnostics collect --dir ./artifacts
droidctl anr detect
droidctl anr dismiss
```

The CLI is in the design stage. See the [documentation](docs/README.md) for the v0.1.0 specification and implementation plan.

## License

[MIT License](LICENSE)
