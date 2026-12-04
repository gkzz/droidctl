# Device management

Selection from a discovery result is implemented in [internal/device](../../internal/device/). Device commands and transport pinning are proposed for v0.1.0.

Use the [ADB client](adb.md) in `internal/device/`. Device listing reports every row and its connection state, including offline and unauthorized devices. Device information is planned for v0.2.0.

| Situation | Detect and collect | Dismiss |
| --- | --- | --- |
| Explicit empty serial or `(no serial number)` | `invalid_arguments` | `invalid_arguments` |
| Explicit serial matching no rows | `unknown_serial` | `unknown_serial` |
| Explicit serial matching multiple rows | `ambiguous_device` | `ambiguous_device` |
| Explicit serial matching one row in ADB state `device` | Select that row | Select that row |
| Explicit serial matching one row in any other state | `unusable_device` | `unusable_device` |
| No serial and exactly one row with a real serial in state `device` | Select that row | `invalid_arguments` |
| No serial and exactly one row with a missing serial or any other state | `unusable_device` | `invalid_arguments` |
| No serial and zero rows | `no_devices` | `invalid_arguments` |
| No serial and multiple rows | `ambiguous_device` | `invalid_arguments` |

Selection is non-interactive and works on the result of a successful discovery. Match explicit serials exactly, preserving case, Unicode representation, and whitespace. Count all candidate rows, regardless of state. Keep `(no serial number)` for display and include those rows when counting candidates for implicit selection.

For ambiguity, report one serial per candidate row, including duplicates and any display placeholders, in ascending string order. Use every row for implicit selection and matching rows for explicit selection. Suggest `--serial` for implicit ambiguity. For explicit ambiguity, explain that the serial cannot identify one device.

Report an unusable device's state and whether its serial is missing. Return no selected device on error and leave the input list unchanged. The CLI uses exit 2 for selection errors. Treat discovery execution or parse failures as execution errors and apply the [CLI deadline and cancellation rules](cli.md#exit-codes).

Selection preserves the chosen row's serial, state, and optional transport ID. Copy the transport ID value when present. A successful selection identifies a row from discovery. Device operations also require the identity checks below.

Pin the selected serial and ADB server for the whole command. Diagnostics collection, ANR detection, and ANR dismissal also require the transport ID from the original discovery. Stop if the original transport disconnects, becomes unusable, or can no longer be identified on the original server. A device with the same serial and a different transport ID is a different target. For dismissal, revalidate the original transport on the same server before sending input. If the target disconnects, becomes unusable, or its transport changes, stop recovery. Never fall back to another device or reconnect automatically.

Test empty lists, mixed-state ambiguity, exact serial matching, missing serials, disconnects, changed transports, and failed discovery.
