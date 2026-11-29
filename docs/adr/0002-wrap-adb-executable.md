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

## References

[ADB specification](../specs/adb.md)
