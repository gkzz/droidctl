# Agent instructions

droidctl is a Go CLI for Android device and emulator management, diagnostics, and recovery.

## Development

- Read [the architecture](docs/architecture.md) and the relevant [specification](docs/README.md#specifications) before changing behavior.
- Use the [TDD skill](.agents/skills/tdd/SKILL.md) when implementing features, fixing bugs, or reviewing specifications and tests.
- Follow the [design principles](docs/design-principles.md) when changing or reviewing behavior. Justify deviations from environment defaults with concrete requirements.
- Keep the entry point thin. Separate CLI parsing, use cases, and process execution.
- Define small interfaces at the point of use. Add abstractions when the implementation needs them.
- Keep framework-specific logic outside the core. Require an explicit command for recovery and preserve diagnostics when recovery fails.
- Preserve application and test failures. Automatic E2E retries belong to a future release.
- Update the feature specification when observable behavior changes. Record significant decisions in [ADRs](docs/adr/README.md).
- Distinguish upstream findings from proposed droidctl behavior. Verify source commits and licenses before relying on or copying upstream code.

## Documentation

- Follow the [writing guide](docs/writing.md) and use the [docs-writing skill](.agents/skills/docs-writing/SKILL.md) when writing or reviewing documentation.

## Testing

- Use the shared [development commands](docs/development.md). Run `make check` for lint, tests, race detection, and build.
- Follow the [testing strategy](docs/testing.md) for Go test conventions, host and device verification, and feature coverage.

## Scope

- Follow the [v0.1.0 scope](docs/roadmap.md). Adapters, plugin management, and distributed device management require a separate request.
- Keep changes within droidctl. Use Appium, kubectl, and maestro-playground as references.

## Security and verification

- Keep secrets, personal data, and unsanitized diagnostics out of Git. Use synthetic or sanitized fixtures and get explicit authorization before uploading any diagnostic evidence.
- Require explicit recovery. Keep device or server resets, app termination, and helper installation out of diagnostic workflows. Treat incomplete evidence as unknown.
- Distinguish proposed, implemented, and verified behavior. Record the Android image, build, locale, and device configuration for emulator tests. Claim device verification only after running it.

## Git workflow

- Preserve existing user changes and keep pull requests focused.
- Get explicit authorization before pushing, opening or merging pull requests, rewriting remote history, creating release tags, or publishing repositories and releases.
