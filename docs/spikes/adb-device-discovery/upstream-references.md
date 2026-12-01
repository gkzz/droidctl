# Upstream references

The spike uses upstream behavior as evidence for design decisions. It contains no copied upstream implementation.

## Android ADB

The inspected AOSP repository is `platform/packages/modules/adb` at `1cf2f017d312f73b3dc53bda85ef2610e35a80e9`. The inspected source files carry Apache-2.0 headers. The Platform-Tools executable's source revision was not established.

| Source and symbols | Observation | droidctl decision |
| --- | --- | --- |
| [client/commandline.cpp][adb-command], `adb_commandline` and the `devices` branch | Resolves selectors and endpoint variables. Checks the server version before inventory and prints a header on stdout. Parses `-t` with signed `strtoll`. | Adopt typed argument vectors and explicit host and port. Check the accepted ID range before any future target command. |
| [client/adb_client.cpp][adb-client], `__adb_check_server_version`, `adb_kill_server`, `switch_socket_transport` | Local startup and mismatch handling can change lifecycle state. The switch service for `-t` sends the numeric ID. | Document lifecycle side effects. Investigate server continuity before device operations. |
| [socket_spec.cpp][adb-socket], `tcp_host_is_local`, `is_local_socket_spec` | The TCP local check accepts literal `localhost` or an empty host. | Test spelling and supported host forms before release. |
| [transport.cpp][adb-transport], `append_transport`, `acquire_one_transport`, and [transport.h][adb-transport-header], `atransport` | Long listings append a transport ID and can print a missing-serial placeholder. Lookups compare IDs in the current server's transport registry. | Adopt numeric transport parsing and fail-closed selection. Investigate authoritative binding across subprocesses. |
| [adb.cpp][adb-server], `to_string(ConnectionState)` | The permission state uses a help string. Other states include offline, unauthorized, recovery, and sideload. | Preserve unavailable states and normalize the permissions label. |

See the [pinned manual][adb-manual] and [Android developer guide](https://developer.android.com/tools/adb). The guide covers client, server, and device daemon roles and debugging authorization. Runtime comparison of startup, mismatch, server replacement, and selectors is deferred.

## Appium

| Repository and revision | Source and symbols | Observation and decision |
| --- | --- | --- |
| `appium/appium-adb` at `ba7ad47f5e1187073d520fcec1ace112d5e6f826`, [Apache-2.0][appium-adb-license] | [lib/tools/system-calls.ts][appium-adb-calls], `adbExec`, `getConnectedDevices`, `getDevicesWithRetry`, `reconnect`, `restartAdb` | Adopt centralized execution and explicit time budgets. Exclude implicit retry, reconnect, and restart. |
| `appium/appium-android` at `ef2cdb116cefbffe83207a30bb0cf04ed15d3894`, [Apache-2.0][appium-android-license] | [packages/adb/lib/adb.ts][monorepo-adb], [lib/tools/system-calls.ts][monorepo-calls], and [test/unit/system-calls.spec.ts][monorepo-tests] under `packages/adb` | The monorepo still supports stdout or full output and reconnect or restart during retries. Inventory can filter offline rows. Tests stub the subprocess call and exercise offline and retry paths. Adopt dependency substitution. Preserve all states and keep binary streams intact. |
| `appium/appium-android-driver` at `ce35384b86ed2e4c496212743581ff53155b16b6`, [Apache-2.0][appium-driver-license] | [lib/commands/device/common.ts][appium-driver], `getDeviceInfoFromCaps`, `initDevice` | It checks an explicit UDID and can choose the first device as a fallback. Session setup can also prepare helper apps. Adopt exact matching. Keep helpers and session setup out of core. |
| `appium/appium-uiautomator2-driver` at `2a1d81f00244a4f9b54d07366e77b9d44aec8730`, [Apache-2.0][appium-ui-license] | [lib/commands/alert.ts][appium-ui-alert], `mobileDismissAlert` | A session-specific operation can pass a button label to the alert endpoint. Defer behavior that depends on an Appium session or helper server. |

- [#14209](https://github.com/appium/appium/issues/14209) reports a Settings helper failure. A connected ADB transport alone provides little evidence about framework readiness.
- [#1668](https://github.com/appium/appium/issues/1668) requests automatic Android system-dialog dismissal. [PR #1677](https://github.com/appium/appium/pull/1677) records the historical change at merge commit `4b5a83550be0a0fa1d8fcfc99291c98f371f6d11`. Keep recovery explicit.
- [#7623](https://github.com/appium/appium/issues/7623) asks for selective alert handling. It provides policy context for opt-in action. Android dialog recognition remains a separate validation task.
- [#17084](https://github.com/appium/appium/issues/17084) reports difficulty passing plugin flags. [The extension CLI reference](https://appium.io/docs/en/latest/reference/cli/extensions/) shows separate install, list, and update operations. Keep extension lifecycle and namespacing out of the initial CLI.

## kubectl

The inspected `kubernetes/kubectl` revision is `42c02a9ec899ff118c8014a659a56c2549988657`, [Apache-2.0][kubectl-license].

| Source and symbols | Observation | droidctl decision |
| --- | --- | --- |
| [pkg/cmd/cmd.go][kubectl-cmd], `NewDefaultKubectlCommandWithArgs`, `NewKubectlCommand` | Builds a Cobra tree, registers shared flags and commands, and injects options and streams. Plugin resolution considers the command lookup result. | Adopt injectable streams and isolated registration. Defer a kubectl-style factory and plugin dispatch. |
| [pkg/cmd/plugin.go][kubectl-dispatch], `HandlePluginCommand` and `DefaultPluginHandler.Lookup` | Resolves command names on PATH and forwards remaining arguments and environment to the executable. | Revisit flag boundaries and trusted PATH handling in the plugin design. |
| [pkg/cmd/plugin/plugin.go][kubectl-plugin], `NewCmdPlugin`, `CommandOverrideVerifier.Verify` | Discovers executable names and checks duplicate paths and built-in commands. | Revisit built-in priority and conflict reporting when plugins are in scope. |
| [pkg/cmd/plugin/plugin_test.go][kubectl-tests], `TestPluginPathsAreUnaltered`, `TestPluginPathsAreValid`, `TestListPlugins` | Tests inject streams and verify paths and diagnostics. | Adopt synthetic PATH and conflict fixtures later. |

[KEP-2379](https://www.k8s.dev/resources/keps/2379/) and the [plugin guide](https://kubernetes.io/docs/tasks/extend-kubectl/kubectl-plugins/) describe the external executable model. It avoids an in-process language dependency. Executables still run with the user's permissions.

- [kubectl #884](https://github.com/kubernetes/kubectl/issues/884) reports plugin lookup failure when flags precede a plugin name. Define flag ordering before exposing extension dispatch.
- [kubectl #1821](https://github.com/kubernetes/kubectl/issues/1821) reports a Windows path separator conflict. Use platform path functions if Windows is supported.
- [kubernetes #74178](https://github.com/kubernetes/kubernetes/issues/74178) proposes plugin completion. Treat completion as an independent feature.

## Go and Cobra

| Repository and revision | Source and symbols | Observation and decision |
| --- | --- | --- |
| `golang/go` at `7b2881024c95a11ddb86663a616340aa3a88b67f` (Go 1.27.4), [BSD-3-Clause][go-license] | [src/os/exec/exec.go][go-exec], `CommandContext`, `Run`, `watchCtx`, `Wait`, `awaitGoroutines` | Adopt direct-child cancellation and bounded inherited pipe waits. Require writers that return promptly. |
| `spf13/cobra` at `88b30ab89da2d0d0abb153818746c5a2d30eccec` (v1.10.2), [Apache-2.0][cobra-license] | [command.go][cobra-command], `ExecuteContextC`, `PersistentFlags`, `InitDefaultHelpFlag`, `InitDefaultVersionFlag`, `SetArgs` | Defer the dependency. Reevaluate when command count or flag inheritance makes it worthwhile. |

The prototype also relies on [context](https://pkg.go.dev/context) for cancellation reasons, [io](https://pkg.go.dev/io) for byte writer contracts, [errors](https://pkg.go.dev/errors) for joins and classification, and [testing](https://pkg.go.dev/testing) for table tests, temporary directories, and environment substitution.

[adb-command]: https://android.googlesource.com/platform/packages/modules/adb/+/1cf2f017d312f73b3dc53bda85ef2610e35a80e9/client/commandline.cpp
[adb-client]: https://android.googlesource.com/platform/packages/modules/adb/+/1cf2f017d312f73b3dc53bda85ef2610e35a80e9/client/adb_client.cpp
[adb-socket]: https://android.googlesource.com/platform/packages/modules/adb/+/1cf2f017d312f73b3dc53bda85ef2610e35a80e9/socket_spec.cpp
[adb-transport]: https://android.googlesource.com/platform/packages/modules/adb/+/1cf2f017d312f73b3dc53bda85ef2610e35a80e9/transport.cpp
[adb-transport-header]: https://android.googlesource.com/platform/packages/modules/adb/+/1cf2f017d312f73b3dc53bda85ef2610e35a80e9/transport.h
[adb-server]: https://android.googlesource.com/platform/packages/modules/adb/+/1cf2f017d312f73b3dc53bda85ef2610e35a80e9/adb.cpp
[adb-manual]: https://android.googlesource.com/platform/packages/modules/adb/+/1cf2f017d312f73b3dc53bda85ef2610e35a80e9/docs/user/adb.1.md
[appium-adb-license]: https://github.com/appium/appium-adb/blob/ba7ad47f5e1187073d520fcec1ace112d5e6f826/LICENSE
[appium-adb-calls]: https://github.com/appium/appium-adb/blob/ba7ad47f5e1187073d520fcec1ace112d5e6f826/lib/tools/system-calls.ts
[appium-android-license]: https://github.com/appium/appium-android/blob/ef2cdb116cefbffe83207a30bb0cf04ed15d3894/LICENSE
[monorepo-adb]: https://github.com/appium/appium-android/blob/ef2cdb116cefbffe83207a30bb0cf04ed15d3894/packages/adb/lib/adb.ts
[monorepo-calls]: https://github.com/appium/appium-android/blob/ef2cdb116cefbffe83207a30bb0cf04ed15d3894/packages/adb/lib/tools/system-calls.ts
[monorepo-tests]: https://github.com/appium/appium-android/blob/ef2cdb116cefbffe83207a30bb0cf04ed15d3894/packages/adb/test/unit/system-calls.spec.ts
[appium-driver-license]: https://github.com/appium/appium-android-driver/blob/ce35384b86ed2e4c496212743581ff53155b16b6/LICENSE
[appium-driver]: https://github.com/appium/appium-android-driver/blob/ce35384b86ed2e4c496212743581ff53155b16b6/lib/commands/device/common.ts
[appium-ui-license]: https://github.com/appium/appium-uiautomator2-driver/blob/2a1d81f00244a4f9b54d07366e77b9d44aec8730/LICENSE
[appium-ui-alert]: https://github.com/appium/appium-uiautomator2-driver/blob/2a1d81f00244a4f9b54d07366e77b9d44aec8730/lib/commands/alert.ts
[kubectl-license]: https://github.com/kubernetes/kubectl/blob/42c02a9ec899ff118c8014a659a56c2549988657/LICENSE
[kubectl-cmd]: https://github.com/kubernetes/kubectl/blob/42c02a9ec899ff118c8014a659a56c2549988657/pkg/cmd/cmd.go
[kubectl-plugin]: https://github.com/kubernetes/kubectl/blob/42c02a9ec899ff118c8014a659a56c2549988657/pkg/cmd/plugin/plugin.go
[kubectl-tests]: https://github.com/kubernetes/kubectl/blob/42c02a9ec899ff118c8014a659a56c2549988657/pkg/cmd/plugin/plugin_test.go
[go-license]: https://github.com/golang/go/blob/7b2881024c95a11ddb86663a616340aa3a88b67f/LICENSE
[go-exec]: https://github.com/golang/go/blob/7b2881024c95a11ddb86663a616340aa3a88b67f/src/os/exec/exec.go
[cobra-license]: https://github.com/spf13/cobra/blob/88b30ab89da2d0d0abb153818746c5a2d30eccec/LICENSE.txt
[cobra-command]: https://github.com/spf13/cobra/blob/88b30ab89da2d0d0abb153818746c5a2d30eccec/command.go
[kubectl-dispatch]: https://github.com/kubernetes/kubectl/blob/42c02a9ec899ff118c8014a659a56c2549988657/pkg/cmd/plugin.go
