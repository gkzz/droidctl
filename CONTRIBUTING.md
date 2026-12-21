# Contributing to droidctl

You can report a bug, suggest an improvement, or submit a change to the code, tests, or documentation.

## Report an issue

Search the [existing issues](https://github.com/gkzz/droidctl/issues) before opening a new one. For a feature proposal or a large change, follow the [discussion guide](docs/discussions.md) to agree on scope before opening an implementation issue. See the [roadmap](docs/roadmap.md) for the first release.

For a bug report, include the revision you tested, your operating system, the steps to reproduce the issue, and the expected and actual results. For a device issue, include the Android image, build, locale, and device configuration when available. Use synthetic or sanitized examples for logs and screenshots. Keep secrets and personal data out of issues and pull requests.

## Prepare and verify a change

1. Fork the repository, clone your fork, and create a branch from `main`.
2. For code changes, [set up both toolchains](docs/development.md#set-up-both-toolchains). For documentation-only changes, [set up the documentation tools](docs/development.md#set-up-documentation-tools).
3. Keep the change focused. For behavior changes, read the [architecture](docs/architecture.md) and [feature specification](docs/README.md#specifications), then follow the [TDD workflow](docs/tdd.md). Update the specification and tests as needed. For documentation, follow the [writing guide](docs/writing.md).
4. From the repository root, run `make check` for code changes or `make docs-lint` for documentation-only changes. See the [testing strategy](docs/testing.md) for Android device and emulator checks.

## Commit messages

Write commit messages in English and follow [Conventional Commits 1.0.0](https://www.conventionalcommits.org/en/v1.0.0/).

```text
<type>[(<scope>)][!]: <description>
```

- Use `feat` for a new feature and `fix` for a bug fix. Use a type such as `docs`, `test`, `refactor`, or `ci` for other changes.
- Add a scope such as `adb` or `cli` when it helps identify the affected area. Start the description with a verb and keep it short.
- Add an optional body after a blank line to explain why the change is needed. Separate any footers from the preceding text with a blank line.
- Mark a breaking change with `!` before the colon or a `BREAKING CHANGE:` footer. Explain what breaks and how to migrate.

```text
docs: document the contribution workflow
fix(adb): preserve stderr when a command fails
```

## Open a pull request

Push your branch to your fork and open a pull request against `main`. Write the title and description in English. Use the [pull request template](.github/pull_request_template.md) to explain the motivation, describe the change, and report local and CI results. Mention checks you did not run and link any related discussion or issue.
