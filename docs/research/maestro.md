# maestro-playground

Use [issue #74](https://github.com/gkzz/maestro-playground/issues/74) and [PR #75](https://github.com/gkzz/maestro-playground/pull/75) to study Pixel Launcher and System UI ANRs and limits on retries. Read the original discussion before choosing test cases or retry rules.

## First validation candidate

[Issue #74](https://github.com/gkzz/maestro-playground/issues/74) reports a Pixel Launcher ANR during the `unicode` flow on Android 17 (API 37.0, English locale) with Maestro 2.12.1. The issue records the dialog title and the resource IDs for the title, Close app, and Wait controls from Maestro's saved hierarchy JSON. See the [failed CI attempt](https://github.com/gkzz/maestro-playground/actions/runs/46159601678/attempts/1?pr=72) and its [failure artifact](https://github.com/gkzz/maestro-playground/actions/runs/46159601678/artifacts/15269550505).

During droidctl validation, record the exact emulator image and build, reproduce the dialog, and check whether `uiautomator dump` exposes enough evidence to identify the dialog and its Close app control. Preserve the pre-action hierarchy and capture a fresh hierarchy after explicit dismissal to verify that the dialog is gone. The exact image build and the droidctl capture and dismissal results are pending.

## Android Unicode baseline

[Issue #45](https://github.com/gkzz/droidctl/issues/45) tracks the first attempt before adding droidctl diagnostics.
Use the [Pixel Launcher research workflow](../../.github/workflows/pixel-launcher-anr.yml) on a disposable Ubuntu runner.
It pins maestro-playground to [the incident revision](https://github.com/gkzz/maestro-playground/tree/2798268c9468b14be320d7a1126c7cee7eaf3bc3).
Neither that tree nor the [PR #75 merge](https://github.com/gkzz/maestro-playground/tree/0ecd808504036a6ae62e3d8d36b4b3f78602aef5) contains a root license file. These references describe observed behavior.

### Comparison settings

Select the Go backend, `android-17-16k`, boot trial E, default RAM, and 8192 MB of userdata.
Enable framework readiness. Leave boot-only mode, framework observation, delayed ADB, boot animation and guest reboot disabled.
Record any changes to these settings. Keep reboot trials separate.

- Record the droidctl run SHA, image package and revision, Emulator and Platform-Tools versions, APK digest, and Pixel 9 AVD settings from the run metadata and logs.
- Check the guest build, page size, effective locale, display size and density. Record missing values as unknown. The flow requests English and checks Maestro 2.12.1.
- Save the initial exit code, `maestro_first_attempt_ms`, and artifact availability from the job summary. Keep raw evidence private.

The [Go runner](../../internal/adb/anr_unicode_trial_test.go) times one invocation of `mise run maestro:test-android` through process cleanup.
This includes the [task's own version check](https://github.com/gkzz/maestro-playground/blob/2798268c9468b14be320d7a1126c7cee7eaf3bc3/.config/mise/config.toml).
It excludes emulator boot, APK installation, the runner's separate version check, and post-flow capture.
If the task process never starts, the duration is absent. A measured duration of zero means less than one millisecond.

### Historical observations

The [Trial E comparison](pixel-launcher-anr-feasibility.md#trial-e-guest-reboot-comparison) used droidctl revision `4776d1d2a692a2c93e119973c5e803c5aefaf157`.
It recorded Android 17 Google APIs x86-64 with 16 KB pages, image revision 8, build `CE2A.260420.051.A3`, and product locale `en-US`.
The tools were Emulator 37.3.10, Platform-Tools 37.0.3 and Maestro 2.12.1.

| Job | Outcome | Step duration and scope |
| --- | --- | --- |
| [Original playground incident](https://github.com/gkzz/maestro-playground/actions/runs/46159601678/job/141023719951) | Failed at Input/Keyboard with a visible Pixel Launcher dialog | 55 seconds for the Android Maestro wrapper |
| [Trial E without reboot](https://github.com/gkzz/droidctl/actions/runs/48979251476/job/150647842038) | Passed on the first attempt | 185 seconds for boot and the Unicode trial |
| [Trial E with reboot](https://github.com/gkzz/droidctl/actions/runs/48974778592/job/150633540921) | Exit 1 at Input/Keyboard. The post-flow hierarchy showed no matching dialog. | 215 seconds for boot and the Unicode trial |

These durations come from Actions step timestamps. None isolates the first attempt. They cannot establish diagnostic overhead or explain the failure.

### Retries and evidence

The research runner bypasses the retry wrapper. It saves `maestro.log`, `maestro-exit-code` and `maestro-artifacts/` in the private trial directory.
The workflow publishes a summary. Raw evidence expires with the runner.

The [incident wrapper](https://github.com/gkzz/maestro-playground/blob/2798268c9468b14be320d7a1126c7cee7eaf3bc3/e2e/test_android_with_retry) retried once only after a device server disconnect during `deviceInfo`.
The [later wrapper](https://github.com/gkzz/maestro-playground/blob/0ecd808504036a6ae62e3d8d36b4b3f78602aef5/e2e/test_android_with_retry) also retries once after detecting an ANR and successfully dismissing it.
It keeps the primary output under `artifacts/maestro/android/unicode/` and moves the first ANR attempt under `unicode-first-attempt.*/unicode/` before dismissal.
If dismissal fails, it restores the original output and returns the first failure. The disconnect branch preserves `maestro-first-attempt.log` in the primary directory.

### Target verification

The research runner checks for a single online `emulator-5554` with the expected transport ID on its dedicated endpoint before starting the task.
The pinned Maestro task supplies a host without a device selector. This check alone cannot prove connection continuity.
Keep CLI diagnostics disabled until [#15](https://github.com/gkzz/droidctl/issues/15), [#16](https://github.com/gkzz/droidctl/issues/16) and [#17](https://github.com/gkzz/droidctl/issues/17) establish target selection and binding.
Skip diagnostic operations on ambiguous or unverified targets. Never restart a shared ADB server.

## Reference implementation

Source paths verified in the local checkout at commit `ec63bf05ba0f70eb0fc73d66c21b0c89db356d63`:

- [android_anr.py](https://github.com/gkzz/maestro-playground/blob/ec63bf05ba0f70eb0fc73d66c21b0c89db356d63/e2e/android_anr.py)
- [test_android_retry.py](https://github.com/gkzz/maestro-playground/blob/ec63bf05ba0f70eb0fc73d66c21b0c89db356d63/e2e/test_android_retry.py)
- [android-emulator.sh](https://github.com/gkzz/maestro-playground/blob/ec63bf05ba0f70eb0fc73d66c21b0c89db356d63/utils/setup/android/android-emulator.sh)

See the [ANR specification](../specs/anr.md) for the proposed droidctl behavior.
