# Health checks

Status: Proposed for v0.2.0

`internal/health/` backs two commands:

- `health check` checks the device once.
- `health wait` repeats the checks until the device is ready or the deadline passes. If it fails, report the last results.

Check the ADB connection, device state, boot completion, and whether Package Manager responds. Read and check the UI hierarchy, then look for supported [ANR dialogs](anr.md) without changing the device UI.

Use [doctor](doctor.md) for host setup. Application and adapter checks belong to later releases.

## Readiness evidence

| Layer | What a successful check establishes |
| --- | --- |
| Transport | The selected ADB transport reports the device in the `device` state. |
| Boot | Android reports `sys.boot_completed=1`. Record boot animation state separately when available. |
| Framework | Package Manager answered the probe. PID stability and service registration are additional research observations. |
| Operation | The requested operation succeeded. A valid UI hierarchy establishes that the dump worked at that time. |

A device can finish booting and later lose framework services. A successful dump gives no evidence about APK installation or adapter startup.
Keep adapter checks outside core health checks. See the [emulator observations](../research/appium.md#emulator-readiness-and-framework-stability).

During `health wait`, keep the first failed sample alongside the final results. Follow the [ADB polling rules](adb.md#polling-and-retries).

## Results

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
