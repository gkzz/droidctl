# Wrap the ADB executable

## Context

Android Platform-Tools already implements the transport and device commands needed for v0.1.0.

## Decision

Invoke `adb` through a reusable executor and isolate its arguments and output parsing in the ADB client.

Address diagnostics collection and dismissal by the transport ID returned by the original ADB server. A replacement device can reuse a serial during collection. Stop when the original transport can no longer be confirmed and preserve evidence already published.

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
Consider an isolated, managed server or a protocol path that avoids automatic lifecycle changes and binds execution to the original identity.

## References

[ADB specification](../specs/adb.md)

[AOSP ADB client source](https://android.googlesource.com/platform/packages/modules/adb/+/1cf2f017d312f73b3dc53bda85ef2610e35a80e9/client/adb_client.cpp)
