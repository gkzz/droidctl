# ANR detection and recovery

Status: Proposed for v0.1.0

ANR means “application not responding.” Detection and recovery live in `internal/anr/`. Call them from `internal/cli/` and use the selected device's [ADB UI hierarchy](adb.md).

| Command | Behavior |
| --- | --- |
| `anr detect` | Read the UI hierarchy and report evidence of an ANR |
| `anr dismiss` | Dismiss a supported dialog and verify that it is gone |

## Dismissal steps

1. Select one device. Read a valid UI hierarchy and identify the current dialog and dismissal action.
2. Act only on a clear match. The first release supports Pixel Launcher and System UI dialogs in English and Japanese.
3. Read a fresh, valid hierarchy to check that the dialog is gone. Limit the number of checks and honor the deadline and cancellation.

Keep evidence on failure. If reading or parsing the hierarchy fails during verification, report the outcome as unverified. General app termination, crash-dialog handling, and test retries are out of scope.

## Tests

Keep sample UI hierarchies in `internal/anr/testdata/`. Cover:

- A normal window and all four supported app and language pairs.
- Unsupported apps and stale or ambiguous controls.
- Invalid XML and ADB errors.
- A dialog that stays open, a timeout, and cancellation during verification.

See [Appium research](../research/appium.md) and [maestro-playground research](../research/maestro.md).
