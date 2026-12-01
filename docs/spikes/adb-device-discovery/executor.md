# Executor

## Research question and hypothesis

Can a small `os/exec` wrapper bound capture, propagate stream errors, and reap the process it starts? The [executor specification](../../specs/executor.md) proposes those guarantees for both capture and streaming.

## Alternatives and prototype

[Run](../../../internal/executor/executor.go) passes an argument vector directly to `exec.CommandContext`. It attaches separate writers and uses `Cmd.Run`, which calls `Start` followed by `Wait`. Use explicit start and wait only if a future caller needs access to the live process or owns pipe readers.

Each output stream has a byte budget. A nil writer captures that stream. A stream with a writer forwards bytes directly. The wrapper cancels the child context on the first limit or writer error, including a short write. It returns any bytes it has captured and joins the stream error, process error, and applicable caller context error. The process exit code remains available separately.

A custom `Cmd.Cancel` could send a graceful signal before escalation. The prototype uses the default process kill to keep cancellation behavior small. Its 250 ms `WaitDelay` bounds waiting on inherited pipes after the child exits or the context ends. A process group could cover some descendants on Unix. It needs platform-specific tests and an explicit policy for long-lived helpers.

## Verification and observed results

[Process tests](../../../internal/executor/executor_test.go) check launch errors, nonzero exit codes, binary bytes, literal arguments, separate streams, timeout, and cancellation. The limit and writer failure tests use a child that sleeps after writing. Returning before the caller deadline demonstrates that the runner interrupts that child.

A helper descendant inherits the output pipes. The direct child exits and the wrapper returns `exec.ErrWaitDelay`, with the direct child's exit code still zero. The observation is consistent with pipe closure while the descendant retains its descriptors.

A controlled writer blocks after the child reaches it. Cancellation and a wait longer than `WaitDelay` leave `Run` waiting. Releasing the writer lets `Run` return the cancellation error. This falsifies a general promise to stop arbitrary stream handling.

## Risks and recommendation

Guarantee reaping of the direct child when the process and operating system respond to termination and supplied writers return promptly. The caller owns writer deadlines and cleanup of partially written files. The prototype serializes writes and stops both streams on the first failure. Treat cross-stream output after that point as best effort.

Go provides comparable APIs on Linux and macOS. The Linux tests establish the observed behavior. Repeat them on macOS before committing to identical process, signal, and inherited descriptor behavior. Keep process tree management separate from a generic runner. In particular, killing a client may leave a daemon it started alive.

See [pinned Go references](upstream-references.md#go-and-cobra).
