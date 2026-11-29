# ANR detection and recovery

Status: Proposed for v0.1.0

ANR means “application not responding.” Detection and recovery live in `internal/anr/`. The commands inspect visible dialogs. Android can raise ANRs without displaying a dialog. Call them from `internal/cli/` and use the selected device's [ADB UI hierarchy](adb.md).

| Command | Behavior |
| --- | --- |
| `anr detect` | Read the UI hierarchy and report evidence of a visible ANR dialog |
| `anr dismiss` | Dismiss a supported dialog and verify that it is gone |

## Dismissal steps

1. Require an explicit `--serial`. Read a fresh UI hierarchy from the selected emulator and identify the current dialog and dismissal action.
2. Preserve the pre-action hierarchy and act only when the dialog and dismissal control are unambiguous. Start with one reproduced Pixel Launcher or System UI case on a documented emulator image and locale.
3. Read a fresh, valid hierarchy to check that the dialog is gone. Limit the number of checks and honor the deadline and cancellation.

Report detection as indeterminate if the hierarchy cannot be obtained or parsed. During dismissal, the same failure before the action blocks the action. After the action, failure to obtain usable verification evidence means the outcome is unverified. If a fresh, usable hierarchy still shows the dialog, report that it remains open. Keep the available evidence in each case.

A successful result confirms only that the observed dialog disappeared. Preserve the original test result in CI and record the recovery result separately. General app termination, crash-dialog handling, and test retries are out of scope.

## Tests

Keep sample UI hierarchies in `internal/anr/testdata/`. Cover:

- A normal window and the validated app and locale combination.
- Unsupported apps and stale or ambiguous controls.
- Invalid XML and ADB errors.
- A dialog that stays open, a timeout, and cancellation during verification.

See the [Android ANR guide](https://developer.android.com/topic/performance/issues/anr), [Appium research](../research/appium.md) and [maestro-playground research](../research/maestro.md).
