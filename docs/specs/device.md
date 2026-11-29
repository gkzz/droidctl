# Device management

Status: Proposed for v0.1.0

Use the [ADB client](adb.md) in `internal/device/`.

- `device list` shows all devices, including offline and unauthorized ones.
- Starting in v0.2.0, `device info` shows the selected device's serial, connection state, and available properties.

| Situation | Behavior |
| --- | --- |
| The user gives a known serial | Select that device |
| The user gives an unknown serial | Report an error |
| One device and no serial | Select that device |
| No devices | Report that no device is available |
| More than one device and no serial | Ask the user to choose with `--serial` |

Dismissal requires an explicit serial even when only one device is connected.

Report the connection state if the selected device is unusable. Use the same serial for later operations.

Test empty lists, one usable target, several devices, exact serial selection, missing serials, offline and unauthorized targets, and ADB failures.
