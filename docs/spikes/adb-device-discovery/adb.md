# ADB client

## Research question and hypothesis

Can the installed ADB executable provide usable inventory with predictable endpoint configuration? The [ADB](../../specs/adb.md) and [CLI](../../specs/cli.md) specifications propose an explicit executable and server endpoint, with selected environment overrides.

## Alternatives and prototype

The [client](../../../internal/adb/client.go) accepts a runner at the point of use. It resolves an explicit executable with `LookPath`, or searches PATH for `adb`. It sets both `-H` and `-P` before `devices -l` and removes the four variables below from the child.

| Variable | Observed ADB source | Prototype policy |
| --- | --- | --- |
| `ANDROID_SERIAL` | A default selector when no serial or transport type selector takes precedence. The connection code checks an ID first. | Ignore. Discovery asks for all rows. Future target commands require a selection policy. |
| `ANDROID_ADB_SERVER_ADDRESS` | Fills an unspecified host when there is no effective socket string. | Explicit host, then nonempty environment host, then `localhost`. |
| `ANDROID_ADB_SERVER_PORT` | Fills an unspecified port when there is no effective socket string. | Explicit port, then nonempty environment port, then `5037`. |
| `ADB_SERVER_SOCKET` | Used when `-H`, `-P`, and `-L` are absent. An explicit `-L` conflicts with `-H` or `-P`. | Ignore. Use only the resolved TCP endpoint. |

The ADB parser comment suggests host or port flags ignore environment settings. Its fallback still fills an unspecified field from the environment. Passing both values and removing the inherited settings makes the contract independent of that detail.

Possible alternatives are delegating precedence to ADB or adding native host protocol support. Delegation leaves compatibility tied to platform-tools versions. Native support would require a separate design for lifecycle, compatibility, and transport binding.

## Output and verification

The [parser](../../../internal/adb/devices.go) requires a header, rejects malformed rows and IDs, and preserves order, unknown states, and unusable transports. It normalizes the source-defined missing serial placeholder and the permissions state. The client keeps stderr separate and retains the exit code in process errors. Lists have a prototype budget of 1 MiB per stream. Use byte streams for future binary operations.

The fake runner checks precedence for each field and whether the environment is stripped. The fake executable checks the full argument vector and reports both payload and warnings. Table tests cover CRLF, no devices, mixed states, invalid UTF-8, and malformed IDs. These test the wrapper contract.

## Lifecycle and limitations

The inspected `devices -l` path checks server version before printing the header. ADB uses `host:version` and can launch a server on an endpoint it considers local. The inspected TCP predicate treats an empty host or literal `localhost` as local. A missing remote server instead causes an error.

On mismatch, the source can send `host:kill` and attempt launch. That branch can reach the kill request for remote endpoints as well. Linux first tries to run the server's executable in a specific newer-local-server case. Verify this path against the supported Platform-Tools releases before promising lifecycle behavior.

Separate stdout and stderr for inventory. ADB writes the listing to stdout and lifecycle messages to stderr in the inspected paths. A stderr warning alone cannot identify a server generation or prove that the request left the server running unchanged. Other ADB commands can have different stream contracts.

The spike does not connect to a real local or remote server. The host validation covers a DNS-name-shaped string or IPv4 spelling. IPv6, Unix sockets, and differing ADB versions need an explicit compatibility policy. Free-form permission text and unknown row formats can still be ambiguous.

## Recommendation

Keep the typed inventory call and make the resolved configuration immutable across the command. Document ADB's lifecycle side effects and require a dedicated server where the workflow needs tighter control. Do not infer a safe no-restart mode from a successful list, a quiet stderr, or a version preflight. See [pinned ADB sources](upstream-references.md#android-adb).
