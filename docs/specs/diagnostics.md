# Diagnostics

Status: Proposed for v0.1.0

`diagnostics collect --dir DIR` selects one device and saves a bounded snapshot in the caller-selected local directory.

| Filename | Contents | Limit |
| --- | --- | --- |
| `logcat.txt` | Latest up to 2,000 entries from the default logcat buffers | 8 MiB |
| `hierarchy.xml` | Complete UI hierarchy XML from this invocation | 4 MiB |
| `screenshot.png` | Complete PNG screenshot from this invocation | 32 MiB |
| `manifest.json` | Collection result and per-artifact outcomes | One JSON object |

Allow up to 15 seconds per artifact, within the [command deadline](cli.md). Stream large payloads and stop at the byte limit. A step that hits a limit or produces invalid or incomplete data fails. Log collection does not clear buffers or follow the live stream.

## Device identity

Require the [original ADB transport](device.md) before reserving the output directory. If discovery selects a usable device without a transport ID, return `adb_failed` (exit 3) before starting collection.

Before each artifact, confirm that the original transport is still usable on the original server. If a device operation fails, recheck the transport to determine whether collection can continue. If the original transport is lost or its identity cannot be confirmed, stop collection. Mark any interrupted artifact `failed` and all unattempted artifacts `skipped`, with `adb_failed` for transport loss. Apply the CLI's timeout and cancellation precedence when relevant. Discard the interrupted artifact's temporary file when possible, preserve all published artifacts, and publish the manifest with `partial` if any artifact was published or `failed` otherwise.

## Output directory and files

Both collection and [dismissal](anr.md) require a new leaf directory under an existing parent. Reserve it exclusively before collecting artifacts or attempting recovery. Reject any existing leaf, including an empty directory or dangling symlink (exit 2). Reject symlinked path components and keep writes anchored to the reserved directory so concurrent path replacement cannot redirect them. Use owner-only access where supported.

Write to exclusively created temporary files inside the reserved directory. Publish complete, validated files atomically under their documented names without replacing an existing entry. Remove incomplete temporary files when possible. Leftover temporary files use a `.partial` suffix and are never included as usable evidence. Preserve all published files on later errors or interruption.

## Collection result

Attempt each artifact independently while the command remains active. Each gets a stable `name` (`logcat`, `hierarchy`, or `screenshot`) and `status` of `success`, `failed`, or `skipped`. Include a relative `path` only for a published file and an `error` object with a code and message for failed or skipped items. Use `timeout`, `cancelled`, `size_limit`, `invalid_artifact`, `adb_failed`, or `io_failed` as applicable. An item skipped due to command interruption records the interruption reason.

Publish `manifest.json` using the same file rules and report the result through the [CLI](cli.md). The manifest includes `schema_version`, `serial`, `status`, and `artifacts`. Use `success` if every artifact is published, `partial` if some are published, and `failed` if none are published. Publish the manifest on a bounded best-effort basis when interrupted. If the manifest write fails, keep the artifacts, omit the manifest path from the CLI result, and report an I/O error with the per-artifact outcomes. Use `partial` if any artifact was published and `failed` otherwise.

Artifacts can contain credentials or personal data. Keep them local, and exclude their contents from application logs and command result summaries. The caller controls any subsequent sharing.

## Testing

Test binary preservation, partial collection, bounds, invalid and unwritable destinations, concurrent collisions, symlinks, writer failures, and cancellation. Test missing transport IDs, disconnects during capture, and a replacement device with the same serial. Verify that all device commands use the original transport ID and that the manifest retains previously published artifacts.

Test manifest publication failures independently of artifact collection failures. Exercise a manifest failure after all artifacts were published and verify that the CLI retains the artifact outcomes, omits the manifest path, and reports an I/O error.
