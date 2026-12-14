# CLI

Status: Internal device selection and error rendering are implemented for parsed flags. The CLI implements `device list`. Other commands remain proposed for v0.1.0.

Run `droidctl device list --help` to see the available options. Options can precede `device list` or follow it.
Both `-output json` and `--output=json` request JSON, including on argument errors.
Text output prints one row per device in ADB order, with a tab between the serial and state.
An empty list produces no text and an empty `devices` array in JSON. Listing does not select a target or establish transport continuity.

The CLI can check parsed selection flags and render argument errors before starting ADB.
The selection helper accepts a discovery source and returns a selected row or renders an error.
Future device-scoped commands must supply managed discovery and enforce transport continuity before sending any device service.
Fake-runner tests exercise selection and error rendering with successful, failed, and malformed device list results.
Device list execution errors include captured ADB stderr in the message when it contains text.
The CLI quotes the diagnostic to escape control characters.

Parse arguments and render results in `internal/cli/`. Wire dependencies in `cmd/droidctl/main.go`.

| Command | Result fields in JSON | Status and exit code |
| --- | --- | --- |
| `version` | `version` (string) | `success` (0) |
| `device list` | `devices` (array of objects with `serial` and `state` strings) | `success` (0), including an empty list |
| `diagnostics collect --dir DIR` | `serial`, `manifest` (path when saved), `artifacts` (array, see [diagnostics](diagnostics.md)) | `success` (0), `partial` or `failed` (3) |
| `anr detect` | `serial`, `anr` (object with `visible` and `supported` booleans, plus `target` string when identified) | `not_detected` (0), `detected` (1), `indeterminate` (3, 124 or 130) |
| `anr dismiss --dir DIR` | `serial`, `action_attempted` (boolean), `result` (path when saved) | `dismissed` (0), `not_detected` (1), `unsupported` (1), `still_present` (4), `unverified` (4, 124 or 130) |

The dismissal command also requires `--serial`. See the [ANR specification](anr.md) for pre-action failures and the evidence contract. Doctor, device information, and health commands are planned for v0.2.0.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Successful operation or completed check with no visible ANR |
| 1 | ANR detected, or dismissal skipped because the dialog is absent or unsupported |
| 2 | Invalid arguments, device selection failure, or output directory collision |
| 3 | ADB, I/O, or other execution failure, including indeterminate results and partial collection |
| 4 | Recovery was attempted and the dialog remains visible or the outcome could not be verified |
| 124 | Command deadline exceeded |
| 130 | SIGINT or explicit cancellation |

Zero follows shell success convention, and 2 follows common CLI usage for invalid invocation. Code 124 follows [POSIX timeout](https://pubs.opengroup.org/onlinepubs/9799919799/utilities/timeout.html), and 130 is the conventional shell status for SIGINT. Codes 1, 3, and 4 let CI distinguish a check finding from an execution failure or an unsuccessful recovery.

A command deadline or explicit cancellation takes precedence over an ordinary failure when it ends the operation. Preserve the applicable result state and available evidence. A per-artifact or verification step limit reached while the command remains active is reported under that step's ordinary failure contract.

## Output

Default to text. A recognized `--output json` request gets one JSON object on stdout followed by a newline, including on argument, selection, timeout, and execution errors. Explicit help uses plain text. If the output option itself is invalid or stdout cannot be written, report the failure on stderr. A stdout write failure, including a broken Unix pipe, returns 3 unless a command deadline or cancellation already determined the exit code.

Every JSON object includes integer `schema_version` (1) and string `status`. Report `serial` once selected. Omit unavailable observations and paths, including `anr` for an indeterminate observation.

An operational error includes an `error` object with a stable string `code` and a human-readable `message`. Use `status: "error"` for failures outside the command-specific result states. Error codes include `invalid_arguments`, `no_devices`, `ambiguous_device`, `unknown_serial`, `unusable_device`, `directory_exists`, `adb_failed`, `io_failed`, `hierarchy_unavailable`, `hierarchy_invalid`, `stale_evidence`, `partial_collection`, `verification_failed`, `timeout`, and `cancelled`.

An `ambiguous_device` error includes a sorted `error.serials` array with one entry per [candidate row](device.md). Preserve duplicate entries and the display placeholder for missing serials.

Callers should branch on status, error code, or exit code. Logs, warnings, usage errors in text mode, and verbose output go to stderr.

## Configuration

| Flag | Precedence and defaults |
| --- | --- |
| `--serial` | Explicit serial or the [selection rules](device.md). Ignore `ANDROID_SERIAL` so inherited settings cannot select a recovery target. |
| `--adb-path` | Explicit executable path, otherwise `adb` on PATH. SDK discovery belongs to v0.2.0. |
| `--adb-host`, `--adb-port` | For `device list` only. Explicit options, then `ANDROID_ADB_SERVER_ADDRESS` and `ANDROID_ADB_SERVER_PORT` respectively, then `localhost` and `5037`. |
| `--timeout` | Positive Go duration. Defaults to 30 seconds for device list and detection, and 60 seconds for collection and dismissal. |
| `--output` | `text` or `json`. |
| `--verbose` | Enable additional stderr diagnostics. |

For `device list`, check the effective server address and port before launching ADB and pass both values explicitly.
For `diagnostics collect`, `anr detect`, and `anr dismiss`, reject either server flag with `invalid_arguments` and exit code 2 before starting ADB or discovering devices.
These commands will use the [managed local server](adb.md#managed-server) and ignore inherited `ADB_SERVER_SOCKET`, `ANDROID_ADB_SERVER_ADDRESS`, and `ANDROID_ADB_SERVER_PORT` when choosing a server.
Remove those three variables and `ANDROID_SERIAL` from the environment of all ADB subprocesses.

A command deadline covers discovery, subprocesses, file I/O, and verification, with shorter limits where specified. [Diagnostics manifest publication](diagnostics.md#host-side-implementation) has its own two-second budget and can extend past the command deadline. An expired command deadline still takes precedence in the exit status.
On interruption, stop new work and make a bounded best effort to close resources and report results.
Version and help require no ADB access. Commands never prompt or read stdin for decisions.

Test flag and configuration precedence, response shapes, stream separation, statuses, and cancellation. See [kubectl research](../research/kubectl.md) for command layout references.
