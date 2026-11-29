# maestro-playground

Use [issue #74](https://github.com/gkzz/maestro-playground/issues/74) and [PR #75](https://github.com/gkzz/maestro-playground/pull/75) to study Pixel Launcher and System UI ANRs and limits on retries. Read the original discussion before choosing test cases or retry rules.

## First validation candidate

[Issue #74](https://github.com/gkzz/maestro-playground/issues/74) reports a Pixel Launcher ANR during the `unicode` flow on Android 17 (API 37.0, English locale) with Maestro 2.12.1. The issue records the dialog title and the resource IDs for the title, Close app, and Wait controls from Maestro's saved hierarchy JSON. See the [failed CI attempt](https://github.com/gkzz/maestro-playground/actions/runs/46159601678/attempts/1?pr=72) and its [failure artifact](https://github.com/gkzz/maestro-playground/actions/runs/46159601678/artifacts/15269550505).

During droidctl validation, record the exact emulator image and build, reproduce the dialog, and check whether `uiautomator dump` exposes enough evidence to identify the dialog and its Close app control. Preserve the pre-action hierarchy and capture a fresh hierarchy after explicit dismissal to verify that the dialog is gone. The exact image build and the droidctl capture and dismissal results are pending.

## Reference implementation

Source paths verified in the local checkout at commit `ec63bf05ba0f70eb0fc73d66c21b0c89db356d63`:

- [android_anr.py](https://github.com/gkzz/maestro-playground/blob/ec63bf05ba0f70eb0fc73d66c21b0c89db356d63/e2e/android_anr.py)
- [test_android_retry.py](https://github.com/gkzz/maestro-playground/blob/ec63bf05ba0f70eb0fc73d66c21b0c89db356d63/e2e/test_android_retry.py)
- [android-emulator.sh](https://github.com/gkzz/maestro-playground/blob/ec63bf05ba0f70eb0fc73d66c21b0c89db356d63/utils/setup/android/android-emulator.sh)

See the [ANR specification](../specs/anr.md) for the proposed droidctl behavior.
