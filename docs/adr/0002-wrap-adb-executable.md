# Wrap the ADB executable

## Context

Android Platform-Tools already implements the transport and device commands needed for v0.1.0.

## Decision

Invoke `adb` through a reusable executor and isolate its arguments and output parsing in the ADB client.

Address diagnostics collection and dismissal by the transport ID returned by the original ADB server. A replacement device can reuse a serial during collection. Stop when the original transport can no longer be confirmed and preserve evidence already published.

For v0.1.0, diagnostics and ANR operations will use an isolated local ADB server managed by droidctl.
Support for running these operations against an existing server configured with `--adb-host` or `--adb-port` is out of scope.
Device listing retains its current server configuration.
See [issue #15](https://github.com/gkzz/droidctl/issues/15) for implementation tracking.

## Alternatives

Write an ADB protocol client in Go.

## Consequences

Users need Platform-Tools. Tests can substitute a runner. A native transport can be evaluated later.

ADB checks the server protocol version before it queries the device list. On a mismatch, it can send `host:kill` and try to start a replacement.
This behavior comes from the installed ADB client. The listing command itself requests discovery.
The source reference below is from AOSP commit `1cf2f017d312f73b3dc53bda85ef2610e35a80e9` and carries an Apache License 2.0 header.

Before enabling pinned device operations, establish that each operation reaches the same server instance and transport as discovery.
The mechanism must bind identity to the operation itself or prevent server replacement across the interval.
A separate version probe, matching host and port, or an equal transport ID cannot establish continuity.
Stop on transport loss, server replacement, or uncertainty, including during cleanup.
The managed server design must bind each operation to the original server and transport, even if the server exits between operations.

The managed client creates a Unix socket in a private directory and passes its listening descriptor to one foreground ADB server with `acceptfd`.
It keeps the listener reserved and checks the socket identity before sending a request.
The private directory assumes that processes running as the same local user are trusted.
Discovery and transport checks use the ADB server protocol so they can stop without invoking the ADB CLI's server startup logic.
The existing device list continues to use the ADB executable.
The managed child uses a separate process group so a terminal interrupt leaves it available for bounded cleanup.
A startup probe confirms the server responds before the caller uses it for discovery.
The private socket leaves USB and emulator access subject to the [managed server requirements](../specs/adb.md#managed-server).

## Host verification

Platform-Tools 37.0.1 on Linux x86-64 (WSL2) was tested with two foreground ADB servers started in sequence on a private Unix socket.
The first server returned an empty device list and closed the discovery connection after its response.
A second connection opened to the first server returned EOF after that server stopped.
After the replacement started, a new connection through the same socket path returned its device list.

The socket path can refer to a replacement server while an existing connection stays bound to the original server.
Discovery closes its connection, so a later operation needs a separate way to establish that it reached the same server.
This check used no Android devices and leaves disconnect, reconnect, and transport ID reuse on a device unverified.

The [transport continuity probe](../research/adb-transport-continuity.md) observed ID retention during TCP reconnection to a synthetic peer.
ID retention keeps the transport's ID during reconnection. ID reuse assigns an earlier numeric ID to a different transport, such as after a server restart.
Selecting the original ID on a new smart socket reached the second connection.
Keep device services disabled until the client can bind discovery and each service to the original transport connection.

## References

[ADB specification](../specs/adb.md)

[AOSP ADB client source](https://android.googlesource.com/platform/packages/modules/adb/+/1cf2f017d312f73b3dc53bda85ef2610e35a80e9/client/adb_client.cpp)

[AOSP socket activation and host services at commit f4ba8d7](https://android.googlesource.com/platform/packages/modules/adb/+/f4ba8d73079b99532069dbe888a58167b8723d6c/)
