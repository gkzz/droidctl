# maestro-playground

Use [issue #74](https://github.com/gkzz/maestro-playground/issues/74) and [PR #75](https://github.com/gkzz/maestro-playground/pull/75) to study Pixel Launcher and System UI ANRs and limits on retries. Read the original discussion before choosing test cases or retry rules.

Source paths verified in the local checkout at commit `ec63bf05ba0f70eb0fc73d66c21b0c89db356d63`:

- [android_anr.py](https://github.com/gkzz/maestro-playground/blob/ec63bf05ba0f70eb0fc73d66c21b0c89db356d63/e2e/android_anr.py)
- [test_android_retry.py](https://github.com/gkzz/maestro-playground/blob/ec63bf05ba0f70eb0fc73d66c21b0c89db356d63/e2e/test_android_retry.py)
- [android-emulator.sh](https://github.com/gkzz/maestro-playground/blob/ec63bf05ba0f70eb0fc73d66c21b0c89db356d63/utils/setup/android/android-emulator.sh)

See the [ANR specification](../specs/anr.md) for the proposed droidctl behavior.
