# Executor

Status: Proposed for v0.1.0

Use `os/exec` in `internal/executor/` to run an executable directly with a context and an argument vector.

Capture bounded stdout and stderr separately for small command results such as device lists. Support independent output writers for large or binary data such as logs and screenshots. Preserve bytes and keep diagnostics separate from payloads. Each caller sets the limits it needs. A capture limit reached before completion is a failure.

Distinguish launch errors, nonzero process exits, deadline expiration, explicit cancellation, and writer failures. Retain the process exit code when available and any captured output, even on failure. A writer failure stops the run and must remain distinguishable from a process exit caused by stopping it. Reap started processes and ensure stream handling can terminate on failure or cancellation. Keep Android command construction and parsing in [ADB](adb.md).

Test exact argument boundaries, separate streams, nonzero exits, launch failures, deadlines, cancellation, and writer failures.
