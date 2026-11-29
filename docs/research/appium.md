# Appium

- [#1668](https://github.com/appium/appium/issues/1668) records a request to dismiss Android crash and ANR dialogs. It informs [ANR recovery](../specs/anr.md).
- [#14209](https://github.com/appium/appium/issues/14209) is a lead for investigating helper-app failures beyond ADB connectivity. It informs [readiness](../specs/health.md) and [adapters](../extensions/adapters.md).
- [#7623](https://github.com/appium/appium/issues/7623) is an iOS discussion about selective alert handling. It informs opt-in policy without serving as evidence for Android dialog matching.
- [#17084](https://github.com/appium/appium/issues/17084) is a lead for investigating extension-specific CLI flags.

## Historical ANR handling

[PR #1677](https://github.com/appium/appium/pull/1677) is the historical follow-up to issue #1668. Use it to trace the older UiAutomator watcher approach. Its merge revision is [`4b5a835`](https://github.com/appium/appium/commit/4b5a83550be0a0fa1d8fcfc99291c98f371f6d11) ([Apache-2.0 license](https://github.com/appium/appium/blob/4b5a83550be0a0fa1d8fcfc99291c98f371f6d11/LICENSE)).

## Current UiAutomator2 API

The [UiAutomator2 execute methods reference](https://appium.github.io/appium-uiautomator2-driver/latest/reference/execute-methods/#mobile-dismissalert) documents `mobile: dismissAlert` as a general alert action within an Appium session. droidctl's proposed flow identifies a supported ANR dialog on a selected emulator and verifies its disappearance with a fresh hierarchy. See the [droidctl ANR specification](../specs/anr.md).

## ADB and device selection source references

- `appium-adb` at `ba7ad47` ([Apache-2.0 license](https://github.com/appium/appium-adb/blob/ba7ad47f5e1187073d520fcec1ace112d5e6f826/LICENSE)). See [ADB client construction](https://github.com/appium/appium-adb/blob/ba7ad47f5e1187073d520fcec1ace112d5e6f826/lib/adb.ts) and [ADB execution, timeout, and retry handling](https://github.com/appium/appium-adb/blob/ba7ad47f5e1187073d520fcec1ace112d5e6f826/lib/tools/system-calls.ts). The project's README points to [packages/adb in the appium-android monorepo](https://github.com/appium/appium-android/tree/main/packages/adb) for ongoing development.
- `appium-android-driver` at `ce35384` ([Apache-2.0 license](https://github.com/appium/appium-android-driver/blob/ce35384b86ed2e4c496212743581ff53155b16b6/LICENSE)). See [device selection and initialization](https://github.com/appium/appium-android-driver/blob/ce35384b86ed2e4c496212743581ff53155b16b6/lib/commands/device/common.ts).

Use the [Appium extension CLI documentation](https://appium.io/docs/en/latest/reference/cli/extensions/) to compare separately managed drivers and plugins.
