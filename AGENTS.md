# Agent instructions

droidctl is a Go CLI for Android device and emulator management, diagnostics, and recovery.

## Development

- Read [the architecture](docs/architecture.md) and the relevant [specification](docs/README.md) before changing behavior.
- Keep the entry point thin. Separate CLI parsing, use cases, and process execution.
- Define small interfaces at the point of use. Add abstractions when the implementation needs them.
- Keep framework-specific logic outside the core. Require an explicit command for recovery and preserve diagnostics when recovery fails.
- Preserve application and test failures. Automatic E2E retries belong to a future release.
- Update the feature specification when observable behavior changes. Record significant decisions in [ADRs](docs/adr/README.md).
- Distinguish upstream findings from proposed droidctl behavior. Verify source commits and licenses before relying on or copying upstream code.

## Testing

- Use Go's testing package, table-driven cases, and fakes for external dependencies.
- Keep unit tests independent of Android hardware. Separate CLI integration tests from emulator-dependent tests.
- Cover subprocess failures, cancellation, timeouts, and ambiguous device selection.

## Scope

- Follow the [v0.1.0 scope](docs/roadmap.md). Adapters, plugin management, and distributed device management require a separate request.
- Keep changes within droidctl. Use Appium, kubectl, and maestro-playground as references.
- Obtain explicit authorization before pushing commits, publishing repositories, or creating public releases.
