# CLI architecture

## Research question and hypothesis

Can the standard library support the [CLI specification](../../specs/cli.md) while command count remains small? The spike tests this with one device command and version.

## Alternatives and prototype

| Topic | Standard library | Cobra and kubectl |
| --- | --- | --- |
| Commands | A small dispatch switch and one `FlagSet` per command | A registered command tree with `AddCommand` |
| Flag scope | Parsing stops at the first positional argument. Each scope has a fixed position. | Persistent flags flow to subcommands. The command tree and pflag resolve arguments. |
| Help and version | Render help and version explicitly. | Cobra provides help and an optional version flag. A version subcommand remains a project decision. |
| Errors and JSON | The entry point maps application errors and writes the result envelope. | Use `RunE` and configure error and usage behavior. The project still owns JSON and exit codes. |
| Tests | Pass arguments, writers, context, and a typed listing function. | Set arguments and streams on a new command tree. kubectl also injects factories and streams. |
| Dependencies | No added module. | Cobra adds modules such as pflag. kubectl's API clients and command factory address its own requirements. |
| Plugins | A later dispatcher could resolve explicitly eligible commands on PATH. | kubectl adds its own plugin discovery and conflict rules around Cobra. |

The [entry point](../../../cmd/droidctl/main.go) wires Ctrl-C, writers, and the listing function. [The CLI package](../../../internal/cli/root.go) owns parsing and formatting. Root ADB flags precede `device list`. The list command accepts `--output` and a positive `--timeout`.

## Verification and observed results

The [integration test](../../../tests/integration/cli_test.go) builds the binary and uses a fake ADB in a path with a space. Help and version require no ADB call. Text shows serial and state. JSON carries a versioned envelope and an optional numeric transport ID. An empty list yields `devices: []`. Operational errors go to the JSON envelope when requested. ADB warnings stay on stderr.

The tests exercise exit codes 0, 2, 3, and 124. A [unit test](../../../internal/cli/root_test.go) verifies code 130 when the JSON writer also fails.

## Risks and recommendation

The prototype handles JSON usage errors once the list parser has parsed the output option. It can fall back to text on earlier parser errors. The version command uses a development label and text only. Invalid endpoint values currently surface as execution errors. Resolve all three gaps before treating the CLI specification as implemented.

Use scoped standard-library flags while the tree stays small. Specify the supported flag positions and error precedence. Decide whether JSON exposes transport IDs. Large 64-bit IDs exceed the integer precision of some JSON consumers. Consider omission or decimal strings if a consumer needs them. Revisit Cobra when shared flags, help, or completion become harder to maintain. See [kubectl](upstream-references.md#kubectl) and [Cobra](upstream-references.md#go-and-cobra).
