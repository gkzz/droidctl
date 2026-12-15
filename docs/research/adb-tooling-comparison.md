# ADB device identity across Android tools

Can a command reach a replacement connection after device selection?
None of the paths reviewed here establishes that every request, including setup and cleanup, stays on the connection seen at discovery.
That finding limits what droidctl can infer from these examples. We did not audit every path or run the [replacement experiment](adb-transport-continuity.md#disconnect-during-dispatch) against these tools.

## What each mechanism protects

These are comparison criteria for [issue #15](https://github.com/gkzz/droidctl/issues/15). They describe different properties that a tool can combine.

| Property | Question | Example of a remaining risk |
| --- | --- | --- |
| Target selection | Which discovery row did the caller choose? | A later lookup can resolve the same serial to another connection. |
| Session isolation | Who can use the assigned device or server during the job? | The assigned emulator can restart during the job. |
| Connection continuity | Can the server prevent dispatch to a replacement after discovery? | A dialog can change even on an uninterrupted connection. |

| Tool | Selection and session | ADB server management | Failure behavior in the reviewed path |
| --- | --- | --- | --- |
| Appium | UDID claim and UiAutomator2 session | Configurable host and port, optional server startup | Some errors trigger rediscovery and command replay |
| Maestro and dadb | Serial lookup and a gRPC channel | dadb can use a running server at a configured endpoint | A service open can fail. Some driver operations have their own retries |
| scrcpy | Device selector, then sockets to a device server | Calls the installed ADB client | Retries tunnel setup and exits on a runtime disconnect event |
| Trade Federation | Managed allocation record and ddmlib device handle | Manages a bridge and invokes ADB | Can retry TCP setup and replace the handle on reconnect |
| droidctl | Proposed original ID on each service socket | Owns a foreground server and private listener for managed discovery | Device services remain disabled under the [current contract](../specs/adb.md#managed-server) |

Starting a server or owning a client object alone does not establish exclusive access to a server process.
The four upstream paths below do not show that each tool requires a private ADB server per job.
Each source link pins the reviewed revision. The linked projects use Apache-2.0. We reviewed the components independently and did not verify a particular release's dependency graph.

## Appium

The [UiAutomator2 driver][uia] records the selected UDID and claims it for the session.
The [device server handles dialog requests](appium.md#verified-upstream-behavior).
The [Android ADB wrapper][app-config] configures the endpoint and can start the server.
[Device selection][app-select] adds `-s` to later commands.
On matching errors, [adbExec][app-retry] can rediscover devices and retry the command once.
A session claim helps coordinate callers. It cannot tell whether a later ADB invocation resolves the UDID to the same connection.

## Maestro and dadb

[AndroidDeviceConnection.byId][maestro-select] looks up the requested serial.
The connection owns [dadb and a gRPC channel][maestro-session] and [closes both][maestro-close].
The [driver's locale loop][maestro-retry] retries an operation when verification fails. This is specific to locale changes.

In dadb's ADB server path, [enumeration][dadb-list] builds a serial selector for each device.
[Opening a service][dadb-open] ensures the server is running, opens a socket and sends the selector followed by the destination.
The open path propagates failures without a command replay loop. A later open resolves the serial again.
This observation covers the server path only.

Users reported [later flows failing after disconnect](https://github.com/mobile-dev-inc/Maestro/issues/3720),
[an offline result despite CLI access](https://github.com/mobile-dev-inc/Maestro/issues/3451) and
[execution on an unexpected device](https://github.com/mobile-dev-inc/Maestro/issues/3013).
These reports establish neither a common cause nor transport ID reuse.

## scrcpy

[Startup][sc-start] starts ADB and selects a device. [Push and tunnel commands][sc-adb] use the serial.
The client [retries the initial forwarded socket connection][sc-connect] while the device server starts.
Once connected, it [uses session sockets and closes the tunnel][sc-sockets].
The [event loop][sc-exit] returns a distinct disconnect status instead of selecting another device.
Stopping on disconnect limits later actions. It cannot protect an earlier push or tunnel request from a stale selection.

## Trade Federation

DeviceManager [initializes a ddmlib bridge][tf-init] and supports [allocation by serial][tf-select].
Its [listener][tf-listener] tracks disconnection and can install a new device handle in a managed record on reconnect.
The [TCP setup path][tf-tcp] retries connection attempts and can attempt USB recovery.
This supports allocation across connection changes. It does not establish a general replay policy for device commands.

## Implications for droidctl

The [TCP trial](adb-transport-continuity.md#disconnect-during-dispatch) showed why device tracking cannot prevent a pending request from reaching a replacement.
In [PR #56](https://github.com/gkzz/droidctl/pull/56), serial and local selection agreed for each single-peer control, including ordinary TCP.
An isolated job must control which peers can appear. The selector cannot enforce that deployment assumption.
[Discussion #58](https://github.com/gkzz/droidctl/discussions/58) considers that risk separately for data collection and recovery.

[uia]: https://github.com/appium/appium-uiautomator2-driver/blob/12c0e321dc087aa8d11eaa43b40c915b63db5fd3/lib/driver.ts#L349
[app-config]: https://github.com/appium/appium-android/blob/d3137223bed94eb610541c7c40e3ba7586622754/packages/adb/lib/adb.ts#L352
[app-select]: https://github.com/appium/appium-android/blob/d3137223bed94eb610541c7c40e3ba7586622754/packages/adb/lib/tools/system-calls.ts#L733
[app-retry]: https://github.com/appium/appium-android/blob/d3137223bed94eb610541c7c40e3ba7586622754/packages/adb/lib/tools/system-calls.ts#L535
[maestro-select]: https://github.com/mobile-dev-inc/Maestro/blob/7c7f4bc7affc80020b6fa14389fe23415c7530da/maestro-client/src/main/java/maestro/android/AndroidDeviceConnection.kt#L413
[maestro-session]: https://github.com/mobile-dev-inc/Maestro/blob/7c7f4bc7affc80020b6fa14389fe23415c7530da/maestro-client/src/main/java/maestro/android/AndroidDeviceConnection.kt#L53
[maestro-close]: https://github.com/mobile-dev-inc/Maestro/blob/7c7f4bc7affc80020b6fa14389fe23415c7530da/maestro-client/src/main/java/maestro/android/AndroidDeviceConnection.kt#L286
[maestro-retry]: https://github.com/mobile-dev-inc/Maestro/blob/7c7f4bc7affc80020b6fa14389fe23415c7530da/maestro-client/src/main/java/maestro/drivers/AndroidDriver.kt#L955
[dadb-list]: https://github.com/mobile-dev-inc/dadb/blob/55cb08849b9b17c1e627156a0de11d91d36034de/dadb/src/main/kotlin/dadb/adbserver/AdbServer.kt#L64
[dadb-open]: https://github.com/mobile-dev-inc/dadb/blob/55cb08849b9b17c1e627156a0de11d91d36034de/dadb/src/main/kotlin/dadb/adbserver/AdbServer.kt#L140
[sc-start]: https://github.com/Genymobile/scrcpy/blob/3d624f8bab1295f3e8afc104296024128f62189a/app/src/server.c#L977
[sc-connect]: https://github.com/Genymobile/scrcpy/blob/3d624f8bab1295f3e8afc104296024128f62189a/app/src/server.c#L513
[sc-sockets]: https://github.com/Genymobile/scrcpy/blob/3d624f8bab1295f3e8afc104296024128f62189a/app/src/server.c#L632
[sc-adb]: https://github.com/Genymobile/scrcpy/blob/3d624f8bab1295f3e8afc104296024128f62189a/app/src/adb/adb.c#L266
[sc-exit]: https://github.com/Genymobile/scrcpy/blob/3d624f8bab1295f3e8afc104296024128f62189a/app/src/scrcpy.c#L100
[tf-init]: https://android.googlesource.com/platform/tools/tradefederation/+/deb028cdc52bae937841cf95866d1812c7f35328/src/com/android/tradefed/device/DeviceManager.java#218
[tf-select]: https://android.googlesource.com/platform/tools/tradefederation/+/deb028cdc52bae937841cf95866d1812c7f35328/src/com/android/tradefed/device/DeviceManager.java#471
[tf-listener]: https://android.googlesource.com/platform/tools/tradefederation/+/deb028cdc52bae937841cf95866d1812c7f35328/src/com/android/tradefed/device/DeviceManager.java#1003
[tf-tcp]: https://android.googlesource.com/platform/tools/tradefederation/+/deb028cdc52bae937841cf95866d1812c7f35328/src/com/android/tradefed/device/DeviceManager.java#682
