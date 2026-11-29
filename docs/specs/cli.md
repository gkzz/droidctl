# CLI

Status: Help and version implemented. Android commands are proposed for v0.1.0.

Parse arguments and render results in `internal/cli/`. Wire dependencies in `cmd/droidctl/main.go`.

## Bootstrap commands

Run `droidctl`, `droidctl help`, or `droidctl --help` for root help. Use `droidctl help version` or `droidctl version --help` for version help. `-h` is an alias for `--help`. Help writes plain text to stdout and exits 0.

`droidctl version` prints `droidctl version VERSION` followed by a newline. It uses the embedded Go module version when present and falls back to `devel` when the build has no module version. Version JSON contains `schema_version`, `status`, and `version`.

Specify `--output text|json` or `--output=text|json` before or after the command. The last valid occurrence selects the format. Any missing or invalid value produces a text usage error on stderr and exits 2. A standalone `--` ends option parsing. Unknown commands, flags, extra arguments, and invalid help topics return 2 even when a help flag is present. In JSON mode those errors use `status: "error"` and `error.code: "invalid_arguments"`. A stdout write failure returns 3 and reports the failure on stderr.

## Command results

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

Zero follows shell success convention, and 2 follows common CLI usage for invalid invocation. Code 124 follows [POSIX timeout](https://pubs.opengroup.org/onlinepubs/9799919799/utilities/timeout.html), and 130 is the conventional shell status for SIGINT. Codes 1, 3, and 4 let CI distinguish a check finding from an execution failure or an unsuccessful recovery. A command deadline or explicit cancellation takes precedence over an ordinary failure when it ends the operation. Preserve the applicable result state and available evidence. A per-artifact or verification step limit reached while the command remains active is reported under that step's ordinary failure contract.

## Output

Default to text. A recognized `--output json` request gets one JSON object on stdout followed by a newline, including on argument, selection, timeout, and execution errors. Explicit help uses plain text. If the output option itself is invalid or stdout cannot be written, report the failure on stderr. A stdout write failure returns 3 unless a command deadline or cancellation already determined the exit code.

Every JSON object includes integer `schema_version` (1) and string `status`. Report `serial` once selected. Omit unavailable observations and paths, including `anr` for an indeterminate observation. An operational error includes an `error` object with a stable string `code` and a human-readable `message`. Use `status: "error"` for failures outside the command-specific result states. Error codes include `invalid_arguments`, `no_devices`, `ambiguous_device`, `unknown_serial`, `unusable_device`, `directory_exists`, `adb_failed`, `io_failed`, `hierarchy_unavailable`, `hierarchy_invalid`, `stale_evidence`, `partial_collection`, `verification_failed`, `timeout`, and `cancelled`. Ambiguity errors also include a sorted `error.serials` array. Callers should branch on status, error code, or exit code. Logs, warnings, usage errors in text mode, and verbose output go to stderr.

## Configuration

The bootstrap accepts `--output`. Android-specific flags become available with their commands.

| Flag | Precedence and defaults |
| --- | --- |
| `--serial` | Explicit serial or the [selection rules](device.md). Ignore `ANDROID_SERIAL` so inherited settings cannot select a recovery target. |
| `--adb-path` | Explicit executable path, otherwise `adb` on PATH. SDK discovery belongs to v0.2.0. |
| `--adb-host`, `--adb-port` | Explicit options, then `ANDROID_ADB_SERVER_ADDRESS` and `ANDROID_ADB_SERVER_PORT` respectively, then `localhost` and `5037`. |
| `--timeout` | Positive Go duration. Defaults to 30 seconds for device list and detection, and 60 seconds for collection and dismissal. |
| `--output` | `text` or `json`. |
| `--verbose` | Enable additional stderr diagnostics. |

Validate the effective server address and port before launching ADB. Pass the resulting host and port explicitly. Remove inherited `ADB_SERVER_SOCKET`, `ANDROID_ADB_SERVER_ADDRESS`, `ANDROID_ADB_SERVER_PORT`, and `ANDROID_SERIAL` from the child environment. A command deadline covers discovery, subprocesses, file I/O, and verification, with shorter limits where specified. On interruption, stop new work and make a bounded best effort to close resources and report results. Version and help require no ADB access. Commands never prompt or read stdin for decisions.

Test flag and configuration precedence, response shapes, stream separation, statuses, and cancellation. See [kubectl research](../research/kubectl.md) for command layout references.
