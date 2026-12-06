# Anchor diagnostics artifact publication to an open directory

## Context

Diagnostics can contain private data. The output path can change while capture is in progress. Consumers should see a final filename only after its contents pass validation and the file closes successfully.

## Decision

Use descriptor-relative directory and file operations on Linux and macOS. Walk components with `openat` and `O_NOFOLLOW`. Require the parent ownership and permissions described in the [diagnostics specification](../specs/diagnostics.md#host-side-implementation) to protect the handoff from `mkdirat` to `openat`.

Request mode `0700` for the capture directory and `0600` for staged files because evidence can contain credentials or personal data. Leave permission handling to the host at creation time. The store leaves umask, existing permissions, and access control lists as configured.

Stage each file in the reserved directory and publish it with `linkat`. Remove the temporary name after publication. Use `golang.org/x/sys/unix` for the shared syscall wrappers.

## Alternatives

Path checks followed by path-based opens leave a window for a directory swap. Go's `os.Root` anchors operations and permits in-tree symlinks by design. Ordinary rename can replace an existing destination.

## Consequences

Directory replacement after reservation cannot redirect writes. Publication requires a filesystem with hard-link support and Unix directory permissions. The design assumes trusted root and same-user processes, and relies on the parent permissions to prevent other users from replacing the new entry. This can reject shared workspaces whose immediate parent belongs to another account or permits group writes without the sticky bit. Paths with symlink components also require a different destination.

A crash can leave a temporary entry. Atomic visibility provides no guarantee that data survives a crash or power loss.
