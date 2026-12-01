# ADB client

Status: Proposed for v0.1.0

The client in `internal/adb/` calls the [executor](executor.md) through a small consumer-defined interface. Use the [configured binary and server](cli.md) and pin the [selected target](device.md).

| Typed operation | Allowed ADB behavior |
| --- | --- |
| List devices | `devices -l`, including transport IDs when provided |
| Dump hierarchy | Use fixed `mkdir`, `uiautomator dump`, `cat`, `rm`, and `rmdir` templates for the owned temporary directory and its XML file |
| Capture logs | Use `logcat -t 2000 *:V` for a bounded snapshot of the default buffers |
| Capture screenshot | Stream PNG bytes using `exec-out screencap -p` |
| Tap a dismissal control | Send at most one `input tap` on the pinned transport after [revalidation](anr.md) |

Keep the generic execution helper internal. Use fixed command templates and typed arguments. Pass host arguments directly to the executable. Use non-interactive shell invocations with stdin closed and no pseudo-terminal. Remote shell arguments are interpreted on Android, so build them only from fixed tokens, internally generated safe paths, and validated decimal coordinates. Reject caller-supplied shell fragments, paths, or switches. Reject out-of-bounds coordinates and ambiguous controls.

Pass serials as separate host-side arguments and require an exact match from discovery.

For diagnostics collection and dismissal, address every device operation, including hierarchy retrieval and cleanup, with `-t TRANSPORT_ID` from the original discovery. Stop if the original ADB server is lost or replaced, since transport IDs are scoped to a server instance. Use the serial only for discovery and reporting in these commands. See the [ADB manual](https://android.googlesource.com/platform/packages/modules/adb/+/refs/heads/main/docs/user/adb.1.md).

Create a unique temporary directory under a fixed device location such as `/data/local/tmp`. Reserve that directory for this invocation alone. Use only internally generated ASCII alphanumeric suffixes and fixed filenames. Fail closed if the directory cannot be reserved.

Cap hierarchy reads at 4 MiB for all callers. Retrieve only the file produced by that invocation and clean up only the owned file and directory.

On timeout or cancellation, stop subprocesses and attempt bounded cleanup if the original transport is still available. Use that transport for cleanup. A cleanup failure must be reported and must not replace the original error.

ADB may start its local server as part of a normal invocation. droidctl never requests a server restart or reconnect, reboots a device, force-stops an app, installs helper APKs, or offers a generic shell command. Only explicit dismissal can send UI input. Device property and readiness APIs belong to later releases. Pass the context through each operation and never retry a tap, including after an uncertain process result.

Test exact argument vectors, validation of shell inputs, binary output, temporary path collisions, cleanup, and subprocess failures with a fake runner. See [Appium research](../research/appium.md) and the [ADB decision](../adr/0002-wrap-adb-executable.md).
