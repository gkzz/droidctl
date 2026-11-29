# Appium

- [#1668](https://github.com/appium/appium/issues/1668) records a request to dismiss Android crash and ANR dialogs. It informs [ANR recovery](../specs/anr.md).
- [#14209](https://github.com/appium/appium/issues/14209) is a lead for investigating helper-app failures beyond ADB connectivity. It informs [readiness](../specs/health.md) and [adapters](../extensions/adapters.md).
- [#7623](https://github.com/appium/appium/issues/7623) is an iOS discussion about selective alert handling. It informs opt-in policy without serving as evidence for Android dialog matching.
- [#17084](https://github.com/appium/appium/issues/17084) is a lead for investigating extension-specific CLI flags.

## Verified upstream behavior

| Area | Observation | Source |
| --- | --- | --- |
| ADB execution and retries | `adbExec()` applies a default subprocess timeout and can return stdout alone or full output. On matching errors it calls device discovery with retry and can retry the original command. Discovery can try `reconnect` and fall back to restarting the server. `restartAdb()` calls kill/start unless `suppressKillServer` is enabled. | [appium-adb source at ba7ad47](https://github.com/appium/appium-adb/blob/ba7ad47f5e1187073d520fcec1ace112d5e6f826/lib/tools/system-calls.ts), [Apache-2.0](https://github.com/appium/appium-adb/blob/ba7ad47f5e1187073d520fcec1ace112d5e6f826/LICENSE) |
| Device selection and session initialization | `getDeviceInfoFromCaps()` checks an explicit UDID against discovered devices. In the fallback branch it takes the first device. `initDevice()` can prepare the Settings helper app depending on capabilities. | [appium-android-driver source at ce35384](https://github.com/appium/appium-android-driver/blob/ce35384b86ed2e4c496212743581ff53155b16b6/lib/commands/device/common.ts), [Apache-2.0](https://github.com/appium/appium-android-driver/blob/ce35384b86ed2e4c496212743581ff53155b16b6/LICENSE) |
| Doctor | The shared Android checks validate `ANDROID_HOME` and `JAVA_HOME` and check for SDK binaries such as `adb` and `emulator`. | [Doctor checks at ce35384](https://github.com/appium/appium-android-driver/blob/ce35384b86ed2e4c496212743581ff53155b16b6/lib/doctor/checks.ts) |
| Monorepo migration | At this revision the monorepo contains ADB and shared Android driver packages under `packages/adb` and `packages/driver-lib`. | [appium-android packages at 98e017c](https://github.com/appium/appium-android/tree/98e017c9efd9793cf71fe2894aceac0cc76fab66/packages), [Apache-2.0](https://github.com/appium/appium-android/blob/98e017c9efd9793cf71fe2894aceac0cc76fab66/LICENSE) |
| Generic dialog action | `mobileDismissAlert()` forwards an optional button label to the UiAutomator2 session server's `/alert/dismiss` endpoint. | [UiAutomator2 driver source at 2a1d81f](https://github.com/appium/appium-uiautomator2-driver/blob/2a1d81f00244a4f9b54d07366e77b9d44aec8730/lib/commands/alert.ts), [Apache-2.0](https://github.com/appium/appium-uiautomator2-driver/blob/2a1d81f00244a4f9b54d07366e77b9d44aec8730/LICENSE) |
| Historical ANR handling | [PR #1677](https://github.com/appium/appium/pull/1677) introduced bootstrap UI watchers for automatic dismissal of ANR and crash dialogs. | [Merge revision 4b5a835](https://github.com/appium/appium/commit/4b5a83550be0a0fa1d8fcfc99291c98f371f6d11), [Apache-2.0 license notice](https://github.com/appium/appium/blob/4b5a83550be0a0fa1d8fcfc99291c98f371f6d11/LICENSE) |

## Proposed droidctl decisions

| Area | Adopt | Exclude from v0.1.0 |
| --- | --- | --- |
| Process execution | Centralize ADB execution, bound subprocesses, and preserve failure details. | Implicit reconnect, server restart, and retry of recovery input. |
| Device selection | Resolve explicit serials by exact match and require an unambiguous target for diagnostics. | First-device fallback and session preparation. |
| Doctor | Keep host prerequisites and remediation as a separate feature for v0.2.0. | Appium-specific Java and helper prerequisites. |
| Dialogs | Keep detection and action separate. Validate one ANR profile and verify its disappearance with saved evidence. | Generic alert actions, automatic watchers, and installation of the UiAutomator2 server or Settings helper. |

See the [ADB](../specs/adb.md), [device](../specs/device.md), [Doctor](../specs/doctor.md), and [ANR](../specs/anr.md) specifications.

Use the [Appium extension CLI documentation](https://appium.io/docs/en/latest/reference/cli/extensions/) for later plugin and driver comparisons.

## Open questions

- Compare moved ADB, session initialization, and Doctor code against the pinned standalone versions before using monorepo implementation details.
- Inspect the UiAutomator2 server's alert selection and tests before drawing conclusions about which buttons it chooses.
- Verify the foreground UI and dismissal control exposed by `uiautomator dump` on the target emulator. The Appium watchers and driver endpoint do not establish what that command exposes.
- Revisit whether bounded, read-only retries are useful after observing real transport failures. No reconnect or restart is part of the current design.
