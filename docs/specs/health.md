# Health checks

Status: Proposed for v0.1.0

`internal/health/` backs two commands:

- `health check` checks the device once.
- `health wait` repeats the checks until the device is ready or the deadline passes. If it fails, report the last results.

Check the ADB connection, device state, boot completion, and whether Package Manager responds. Read and check the UI hierarchy, then look for supported [ANR dialogs](anr.md) without changing the device UI.

Use [doctor](doctor.md) for host setup. Application and framework checks belong to later releases.

A check result contains `name`, `status`, `message`, and optional `remediation`.

| Status | Meaning |
| --- | --- |
| `pass` | The check passed. |
| `fail` | The check failed. |
| `warn` | The check found something to review. |
| `unknown` | The check could not get the evidence it needed. |
| `skipped` | An earlier check blocked this check. |

Report the device as ready only when all required checks are verified and none fail.

Test each check, failed prerequisites, boot transitions, malformed hierarchy, ANR presence, deadline, and cancellation using fakes. See [Appium research](../research/appium.md).
