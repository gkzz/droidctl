# Diagnostics

Status: Proposed for v0.1.0

`diagnostics collect --dir DIR` selects one device and saves a bounded snapshot in the caller-selected local directory.

| Filename | Contents | Limit |
| --- | --- | --- |
| `logcat.txt` | Latest up to 2,000 entries from the default logcat buffers | 8 MiB |
| `hierarchy.xml` | Complete UI hierarchy XML from this invocation | 4 MiB |
| `screenshot.png` | Complete PNG screenshot from this invocation | 32 MiB |
| `manifest.json` | Collection result and per-artifact outcomes | One JSON object |

Allow up to 15 seconds per artifact, within the [command deadline](cli.md). Stream large payloads and stop at the byte limit. Accept complete artifacts at the byte limit. A step fails if the source exceeds the limit or produces invalid or incomplete data. Log collection does not clear buffers or follow the live stream.

## Device identity

Require the [original ADB transport](device.md) before reserving the output directory. If discovery selects a usable device without a transport ID, return `adb_failed` (exit 3) before starting collection.

Before each artifact, confirm that the original transport is still usable on the original server. If a device operation fails, recheck the transport to determine whether collection can continue.

If the original transport is lost or its identity cannot be confirmed, stop collection. Mark any interrupted artifact `failed` and all unattempted artifacts `skipped`, with `adb_failed` for transport loss. Apply the CLI's timeout and cancellation precedence when relevant. If only the artifact deadline expires and the source also reports transport loss or uncertainty, mark that artifact `timeout`. Stop the command and skip later artifacts with `adb_failed`.

Discard the interrupted artifact's temporary file when possible, preserve all published artifacts, and publish the manifest with `partial` if any artifact was published or `failed` otherwise.

## Output directory and files

Both collection and [dismissal](anr.md) require a new leaf directory under an existing parent. Reserve the directory for this invocation alone before collecting artifacts or attempting recovery. Reject any existing leaf, including an empty directory or dangling symlink (exit 2). Resolve parent paths using the operating system, including symlink components. The caller needs read, write, and search access to the immediate parent. After opening the new directory, anchor writes there so later path replacement cannot redirect them.

Request mode `0700` for the new directory and `0600` for each staged file. The operating system applies its permission rules, including applicable access control lists (ACLs). The caller must select a location with suitable access controls for private evidence. Use a parent whose entries can be changed only by trusted users or workloads.

Create each temporary file inside the reserved directory and fail if its name already exists. Publish complete, validated files atomically under their documented names without replacing an existing entry. Remove incomplete temporary files when possible. Leftover temporary files use a `.partial` suffix and are never included as usable evidence. Preserve all published files on later errors or interruption. For host file errors, report the operation and operating system reason without the local paths.

## Collection result

Attempt each artifact independently while the command remains active. Each gets a stable `name` (`logcat`, `hierarchy`, or `screenshot`) and `status` of `success`, `failed`, or `skipped`. Include a relative `path` only for a published file and an `error` object with a code and message for failed or skipped items. Use `timeout`, `cancelled`, `size_limit`, `invalid_artifact`, `adb_failed`, or `io_failed` as applicable. An item skipped due to command interruption records the interruption reason.

Publish `manifest.json` using the same file rules and report the result through the [CLI](cli.md). The manifest includes integer `schema_version` (1), `serial`, `status`, and `artifacts`. Use `success` if every artifact is published, `partial` if some are published, and `failed` if none are published. If cancellation or deadline expiry occurs before reservation starts, return without creating the directory. Once the directory is reserved and open, attempt to publish the manifest even if the command is interrupted.

The collector reports artifact outcomes separately from the command-level error. The command-level error can be nil when the status is `partial` or `failed`. CLI integration must return exit 3 for either status unless a more specific exit rule applies.

If the manifest write fails, keep the artifacts, omit the manifest path from the CLI result, and report an I/O error with the per-artifact outcomes. Preserve any command interruption or transport failure as the primary error. Use `partial` if any artifact was published and `failed` otherwise.

Artifacts can contain credentials or personal data. Keep them local, and exclude their contents from application logs and command result summaries. The caller controls any later sharing.

Test binary preservation, partial collection, bounds, invalid and unwritable destinations, concurrent collisions, symlinks, writer failures, and cancellation. Test missing transport IDs, disconnects during capture, and a replacement device with the same serial. Verify that all device commands use the original transport ID and that the manifest lists artifacts published before the failure.

## Host-side implementation

The internal collector accepts a source bound to a selected session and streams each artifact into a private temporary file. The source must stop on context cancellation or a write error and release any open capture resources. A source can report transport loss or uncertain identity. The collector stops further captures in either case.

The store opens the existing parent with Go's `os.Root`. It creates the new leaf and opens it relative to that parent. Creation and opening are separate operations. The caller's trusted parent must protect the new entry during that interval.

The store links each closed file to its final name before removing its temporary name. The filesystem must support hard links. This makes complete files visible atomically. It provides no crash durability guarantee.

The collector accepts a complete XML document with a `hierarchy` root. It checks PNG dimensions before decoding with the Go standard library and rejects data after the PNG image. PNGs can have up to 16,384 pixels per side and 16,777,216 pixels total.

The collector always gives manifest publication a fresh two-second context. This budget is independent of the command deadline and can extend past it. The command still reports timeout or cancellation if its context ends before collection returns. A blocking filesystem call can outlast its context. The manifest records published filenames relative to the capture directory. Omit the manifest path if the output path no longer refers to the reserved directory or the collector cannot verify it. Report the host error if the verification fails.

The host collector has no public command or ADB source. Device selection, continuity checks, capture, logcat entry limits, and device-side hierarchy cleanup still require integration.
