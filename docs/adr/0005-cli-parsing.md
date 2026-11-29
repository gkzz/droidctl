# Use the standard library for bootstrap CLI parsing

## Context

The bootstrap exposes help and version. The CLI contract requires a valid `--output json` request to apply to usage errors even when an invalid argument appears earlier.

## Decision

Use a small argument parser built with the Go standard library. It scans options around positional arguments and retains the requested output format for rendering. Keep parsing and rendering in `internal/cli`.

## Alternatives

Go's [flag package](https://pkg.go.dev/flag) provides option definitions, value parsing, and help generation. It stops at the first positional argument or parse error. Supporting flags on either side of the command and preserving the output format for errors would require additional argument handling.

[Cobra](https://github.com/spf13/cobra/blob/main/site/content/user_guide.md) provides nested commands, persistent flags, generated help, and completion. The bootstrap would still need custom error rendering and logic to recognize a valid output flag after an earlier argument error.

## Consequences

The bootstrap has no third-party runtime dependencies. Option handling and help text are maintained in the CLI package. Revisit the parser when the Android command tree needs shared and command-specific flags.
