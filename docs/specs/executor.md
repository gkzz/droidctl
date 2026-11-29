# Executor

Status: Proposed for v0.1.0

Use `os/exec` in `internal/executor/`.

- Input: a context, an executable name, and a list of arguments.
- Result: stdout, stderr, and the exit code if the process exits.
- Errors: distinguish a nonzero exit code, failure to start, and cancellation. Keep any output available after a failure.

Run executables directly. Let the diagnostics collector send large output to a writer. Keep Android-specific arguments and parsing in [ADB](adb.md).

Test exact argument boundaries, separate streams, nonzero exits, launch failures, timeouts, cancellation, and writer failures.
