# Device discovery and selection

## Research question and hypothesis

Can inventory preserve the full ADB snapshot while selection refuses ambiguous targets? Can transport IDs keep a target fixed if the server changes? See the [device specification](../../specs/device.md) and [ADB wrapper ADR](../../adr/0002-wrap-adb-executable.md).

## Alternatives and prototype

Inventory lists every parsed state. [Select](../../../internal/device/selector.go) is a pure function over that snapshot. Without a serial, it requires a single row, a usable state, and a serial. With an explicit serial it requires one exact match in state `device`. A caller can require an explicit serial for recovery.

Choosing the only ready device from a mixed list would make the target depend on momentary connection state. Choosing the first row would also make list order affect device selection. Both policies would weaken the proposed ambiguity rule.

## Verification and observed results

[Selection tests](../../../internal/device/selector_test.go) cover empty, offline, unauthorized, mixed, explicit, missing, duplicate, and changed snapshots. A fresh snapshot can select a reconnected serial with its new ID. An existing operation's bound target must keep the original ID and stop when its identity becomes uncertain.

ADB long-list output appends a transport ID. `-s` selects by serial. `-t` uses the numeric ID on the responding server. The server's lookup compares the ID to the registered transports, and an unavailable ID can fail without falling back to a serial. The CLI prototype only lists devices and does not issue target operations.

In the inspected source, each new transport calls `NextTransportId`. It increments a process-local counter starting at one. A replacement server can reuse the same number. An internal reconnect can also retain a transport object, so a transport ID is not a claim about the device session.

## Risks and recommendation

A repeated list can catch changed IDs, missing rows, and unusable states. It cannot distinguish a replacement server that exposes the same serial and numeric ID. Separate ADB invocations allow server replacement between revalidation and action. The endpoint and protocol version can both remain the same.

Consider a controlled server instance for workflows that need continuity. Another follow-up could assess keeping validated selection and the operation on one connection. Both would need lifecycle and disconnect tests. Local process or socket metadata could provide a check in controlled setups. It offers no general identity proof for remote servers.

Keep discovery independent from selection. Require explicit serials for future dismissal and use the original transport ID only when its server identity can be established within the supported operating model. Stop when the evidence is insufficient. See [pinned ADB sources](upstream-references.md#android-adb).
