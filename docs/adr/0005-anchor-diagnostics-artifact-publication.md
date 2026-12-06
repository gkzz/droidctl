# Anchor diagnostics artifact publication to an open directory

## Context

Diagnostics can contain private data. The output path can change while capture is in progress. Consumers should see a final filename only after its contents pass validation and the file closes successfully.

## Decision

Open the existing parent with Go's `os.Root` on Linux and macOS. Use the host's normal parent path resolution so shared workspaces and symlinked paths such as macOS temporary paths can work. Create a new leaf and open it relative to the same parent. Reject an existing leaf.

Request creation modes `0700` and `0600` for the directory and staged files. Leave umask and access control lists to the host. The caller selects a location with suitable access controls and must trust users who can change entries in the parent.

Keep file operations relative to the open leaf. Publish each closed and validated file with `Root.Link` and then remove the temporary name.

## Alternatives

Path-based file opens can redirect later writes if the output directory is replaced. A manual Unix syscall walk can reject symlinks and restrict parent ownership or mode, but it can also reject legitimate temporary paths and shared CI directories. Ordinary rename can replace an existing destination.

## Consequences

Directory replacement after opening the leaf cannot redirect writes. Creation and opening are separate operations, so this design relies on the caller's trusted parent during that interval. Publication requires a filesystem with hard-link support.

A crash can leave a temporary entry. Atomic visibility provides no guarantee that data survives a crash or power loss.
