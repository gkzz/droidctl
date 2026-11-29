# Device management

Status: Proposed for v0.1.0

Use the [ADB client](adb.md) in `internal/device/`. Device listing reports every row and its connection state, including offline and unauthorized devices. Device information is planned for v0.2.0.

| Situation | Detect and collect | Dismiss |
| --- | --- | --- |
| Explicit serial matching a device in ADB state `device` | Select that device | Select that device |
| Explicit unknown serial or unusable state | Selection error | Selection error |
| No serial and exactly one device in state `device` | Select that device | Missing argument |
| No serial and exactly one offline, unauthorized, or otherwise unusable device | Selection error | Missing argument |
| No serial and zero devices | Selection error | Missing argument |
| No serial and multiple devices in any combination of states | Ambiguity error | Missing argument |

Selection is non-interactive. For ambiguity, report every listed serial and direct the caller to `--serial`. Use exit 2 and perform no device-scoped operations after a selection error. Report an unusable device's state. Treat discovery execution or parse failures as execution errors.

Pin the selected serial and ADB server for the whole command. For diagnostics collection and dismissal, also require the transport ID from the original discovery. Stop if the original transport disconnects, becomes unusable, or can no longer be identified on the original server. A device with the same serial and a different transport ID is a different target. For dismissal, revalidate the original transport on the same server before sending input. If the target disconnects, becomes unusable, or its transport changes, stop recovery. Never fall back to another device or reconnect automatically.

Test empty lists, mixed-state ambiguity, exact serial matching, missing serials, disconnects, changed transports, and failed discovery.
