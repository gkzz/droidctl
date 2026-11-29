# Appium

- [#1668](https://github.com/appium/appium/issues/1668) records a request to dismiss Android crash and ANR dialogs. It informs [ANR recovery](../specs/anr.md).
- [#14209](https://github.com/appium/appium/issues/14209) is a lead for investigating helper-app failures beyond ADB connectivity. It informs [readiness](../specs/health.md) and [adapters](../extensions/adapters.md).
- [#7623](https://github.com/appium/appium/issues/7623) is an iOS discussion about selective alert handling. It informs opt-in policy without serving as evidence for Android dialog matching.
- [#17084](https://github.com/appium/appium/issues/17084) is a lead for investigating extension-specific CLI flags.

Inspect the ADB client, system calls, emulator commands, and system-call tests in [appium-adb](https://github.com/appium/appium-adb). Use the [Appium extension CLI documentation](https://appium.io/docs/en/latest/reference/cli/extensions/) to compare separately managed drivers and plugins. Pin source revisions and confirm applicable licenses before citing specific implementation behavior.
