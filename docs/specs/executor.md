# Executor

Status: Implemented for v0.1.0 in [internal/executor](../../internal/executor/).

Use `os/exec` to run an executable directly with a context and an argument vector. Leave stdin closed to input.

Each request sets a positive byte limit that applies independently to stdout and stderr. Reject a nonpositive limit before launching the process. Capture a stream when its writer is nil. Otherwise, forward its bytes to the supplied writer. A stream can use its full budget. Extra output fails with `ErrOutputLimit` after forwarding or capturing the allowed prefix.

Supplied writers must return promptly and must follow the `io.Writer` contract. Writes are serialized so both streams may share a writer. The first output failure stops further writes and requests process termination. The other stream may have only partial output.

Report launch errors, nonzero exits, caller cancellation, deadlines, and writer errors through the Go error chain. If several causes are observed, preserve them together. Preserve captured bytes and the direct child's exit code on failure. Use -1 when no numeric exit code is available.

Reap the direct child. Bound the wait on inherited output pipes after the child exits or the context ends. A successful child exit with output pipes still open at that limit returns `exec.ErrWaitDelay`. Descendant processes remain outside the runner's supervision. The pipe wait limit depends on supplied writers returning promptly.

Keep Android command construction and parsing in [ADB](adb.md).
