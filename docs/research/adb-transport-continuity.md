# ADB transport continuity

## Source findings

- AOSP assigns transport IDs from a process-local counter. Its TCP reconnect handler can register the same transport object again. [Transport source][transport]
- A successful `host:transport-id` request selects the transport on that smart socket. A device-list tracker sends snapshots on a separate connection. [Host request handling][requests] [Device tracking][tracker]

These references are from AOSP commit `f4ba8d73079b99532069dbe888a58167b8723d6c` and carry Apache License 2.0 headers.
The [Platform-Tools release notes][release] identify version 37.0.1. The exact AOSP revision for binary build `15733141` remains unverified.
The observations below come from running the released binary.

## Host observations

The private-server probes ran on Linux x86-64 (WSL2) with Platform-Tools 37.0.1 build `15733141` and ADB server protocol `0029`.
Each probe started its own foreground ADB server with an inherited Unix listener.

| Probe | Observation | Limit |
| --- | --- | --- |
| TCP reconnect | The same server reported transport ID `1` before and after reconnect. | A synthetic peer accepted two loopback TCP connections. |
| Selected smart socket | A service request on the socket selected before disconnect returned EOF after reconnect. | One request ordering was exercised. |
| Fresh smart socket | Selecting ID `1` again forwarded a service request to the second TCP connection. | The synthetic peer acknowledged the request without executing it. |
| Device tracker | A separate tracker reported non-online and online snapshots. The fresh request succeeded before the client read those updates. | This demonstrates a race with delayed notification processing. |
| Host transport metadata | Both ordinary TCP and explicit emulator registration returned `unknown` for `get-devpath`. The `host:transport-local` selector accepted each as the sole transport. | The probe used synthetic peers. These responses cannot distinguish the two registration paths. |
| Isolated server lifetimes | Two private servers answered `host:version`. One child still answered after its test parent received SIGKILL. The other server answered after the test stopped the orphan. | The test supervisor reaped both children. USB ownership and physical device discovery were outside this probe. |

### Managed session shutdown and TCP reconnect

The [session probe](../../internal/adb/session_research_test.go) uses the installed ADB server, a private Unix listener and a synthetic TCP peer.
It uses a temporary Android home and disables automatic mDNS connections and emulator scanning to isolate the peer.
Run it on a Linux host without attached Android devices or running emulators.
From the repository root, with Go and Platform-Tools on `PATH`, run the following commands.

```sh
adb version
sha256sum "$(command -v adb)"
DROIDCTL_ADB_LOOPBACK=session go test -race -count=5 -v -timeout 2m ./internal/adb -run '^TestManagedTransportSessionLoopback$'
```

For a hosted run, select `session` in the [ADB emulator research workflow](../../.github/workflows/adb-emulator-research.yml).
This runs the probe once without starting an emulator. The default `emulator` option runs the separate AVD experiment.

All five local runs passed with the Go race detector on Linux x86-64 (WSL2) using Platform-Tools 37.0.1 build `15733141`.
The ADB binary had SHA-256 `a902be8f45c6c62e76c9efaf6947a0fa747c9cabd89a2ac8e0d16ecb30b3ed01`.

- Canceling the caller stopped the first tracker. Four concurrent `Close` calls waited for the second tracker to stop.
- The third session observed transport loss. After automatic TCP reconnect, ADB still reported ID `1`.
- The original session rejected a probe, while a fresh selection of ID `1` succeeded on the same server.

The probe sends no device service requests. It leaves Android behavior and routing during dispatch unverified.

### Reproduce the TCP probe

Use a Linux test environment without attached Android devices or running emulators.
Follow the [Go setup instructions](../development.md#setup) and put the Platform-Tools version under test on `PATH`.
From the repository root, run the [loopback probe](../../internal/adb/loopback_research_test.go).

```sh
adb version
DROIDCTL_ADB_LOOPBACK=tcp go test -v -count=1 ./internal/adb -run '^TestADBLoopback$'
```

The probe uses a temporary home and a private inherited Unix listener. It sets `ADB_LOCAL_TRANSPORT_MAX_PORT=0` and clears `ADB_MDNS_AUTO_CONNECT`.
It reads the `host:connect` status, completes the peer's `CNXN` handshake, and then reads the response body.
The peer acknowledges synthetic service requests without executing them.
The probe prints the ADB executable, Platform-Tools build, host OS and architecture, and probe mode.
On failure the shared process helper reports error labels and the size of the captured log tail.
During test cleanup, the probe terminates and reaps its own ADB child. It kills that child if termination exceeds the timeout.

Both the loopback and server lifetime probes handle SIGINT, SIGTERM and SIGHUP.
They interrupt socket waits and fail the test so cleanup can stop the owned servers.
The [Linux interruption test](../../internal/adb/interrupt_linux_test.go) sends SIGINT while a fake server withholds its version response.
It checks that the probe reaps the server and removes the Unix socket.

Selected Go test messages from Platform-Tools 37.0.1 build `15733141` on Linux x86-64:

```text
ADB server protocol: 0029
Transport IDs before and after reconnect: 1, 1
stale client outcome: EOF
Replacement peer received OPEN: "shell:echo droidctl-fresh"
Client received OKAY for shell:echo droidctl-fresh
Tracker snapshots read after the service request: non-online, non-online, online
```

This experiment shows a change of TCP connection to a synthetic peer. Physical device identity was outside the experiment.
The [Go regression test](../../internal/adb/managed_test.go) uses synthetic online and offline snapshots with the same ID.
It checks that managed discovery preserves those states and that a fresh transport selection can still succeed.

### Compare transport IDs after local emulator registration

In the same isolated Linux environment, run the loopback probe in emulator registration mode.

```sh
DROIDCTL_ADB_LOOPBACK=emulator-registration go test -v -count=1 ./internal/adb -run '^TestADBLoopback$'
```

The probe sends `host:emulator:<port>` to its private ADB server.
It closes the first synthetic peer's connection and waits until the server removes that transport from its device list. It then registers the same port again.
ADB handles this notification through its local transport discovery path. [AOSP emulator notification handler][emulator-notify]

Both loopback modes use distinct markers for requests on the stale and fresh smart sockets.
The replacement peer records incoming `OPEN` packets and expects the fresh marker alone.
The observation includes a 250 ms window before the fresh request and another 250 ms window after the fresh socket closes.
The result describes packets received within those windows. Transport continuity outside those windows remains unverified.

Selected Go test messages from Platform-Tools 37.0.1 build `15733141` on Linux x86-64:

```text
ADB server protocol: 0029
Transport IDs before and after reconnect: 1, 2
Fresh smart socket rejected the original transport ID
stale client outcome: EOF
Replacement peer received OPEN: "shell:echo droidctl-fresh"
Client received OKAY for shell:echo droidctl-fresh
```

The same server assigned a new transport ID and kept the synthetic peer's `emulator-` serial.
Qualifying a transport for device operations requires evidence beyond the serial prefix.
This mode requests registration again after the old row disappears.

### Observe automatic reconnect after emulator registration

Use the same isolated Linux setup as the [TCP probe](#reproduce-the-tcp-probe).

```sh
DROIDCTL_ADB_LOOPBACK=emulator-reconnect go test -v -count=1 ./internal/adb -run '^TestADBLoopback$'
```

The probe sends `host:emulator:<port>` once and selects the original ID on a smart socket.
After closing the first peer connection, the probe keeps the listener open and waits up to eight seconds for ADB to connect again.
It neither polls for removal nor requests another registration. An offline interval could still occur.

On Linux x86-64 (WSL2), both ADB builds reported server protocol `0029`.
Each row describes one run with a synthetic peer.

| Platform-Tools build | Mode | IDs before and after | Request on the old socket | Selection of the original ID on a new socket |
| --- | --- | --- | --- | --- |
| 37.0.1-15733141 | `emulator-reconnect` | 1 → 2 | Broken pipe | Rejected |
| 37.0.3-16887417 | `emulator-reconnect` | 1 → 2 | Broken pipe | Rejected |
| 37.0.3-16887417 | `emulator-registration` | 1 → 2 | EOF | Rejected |
| 37.0.3-16887417 | `tcp` | 1 → 1 | EOF | Reached the replacement |
| 37.0.3-16887417 | [`dispatch`](#disconnect-during-dispatch) | 1 → 1 | EOF | Reached the replacement |

In both automatic emulator runs, the replacement peer received only the fresh marker during the observation windows.
The probe fails if ADB reuses the ID, accepts the old ID, or routes the stale request to the replacement during observation.
The TCP and emulator runs returned the same `unknown` device path and accepted the local selector.
These results leave the registration path of a discovered device uncertain.
Later Linux trials covered [rediscovery after server shutdown](#android-17-shutdown-result) and [discovery alongside a dedicated TCP server](#android-17-concurrent-discovery-result).

### Repeat emulator reconnects and interrupt a pending request

Use the [isolated Linux setup](#reproduce-the-tcp-probe) with each Platform-Tools build on PATH in turn.
Run these commands from the repository root. Each of the first two commands starts a new private server for each trial.
The last command keeps one server and listener across four reconnects.

```sh
adb version
DROIDCTL_ADB_LOOPBACK=emulator-reconnect go test -v -count=20 ./internal/adb -run '^TestADBLoopback$'
DROIDCTL_ADB_LOOPBACK=emulator-dispatch go test -v -count=20 ./internal/adb -run '^TestADBLoopback$'
DROIDCTL_ADB_LOOPBACK=emulator-reconnect go test -v -count=1 ./internal/adb -run '^TestADBLoopbackSeries$'
```

In `emulator-dispatch`, the original peer receives the pending `OPEN` and withholds its reply.
After a 250 ms check for duplicate packets, the peer disconnects. ADB reconnects without a second registration request.
The [TCP dispatch probe](#disconnect-during-dispatch) expects a delayed selection of the original ID to succeed.
Both automatic emulator modes require a different ID and rejection of the original ID on a new socket.

The probe fails on an unexpected `OPEN`, a successful pending or stale request, or a missing fresh response.
A timeout or incomplete packet also fails the probe. Each fresh control must reach the replacement once and return `OKAY`.

| Platform-Tools on Linux x86-64 (WSL2) | Independent reconnects | Independent disconnects during dispatch | IDs in one server |
| --- | --- | --- | --- |
| 37.0.1-15733141 | 20/20 passed | 20/20 passed | 1 → 2 → 3 → 4 → 5 |
| 37.0.3-16887417 | 20/20 passed | 20/20 passed | 1 → 2 → 3 → 4 → 5 |

Both builds reported server protocol `0029`. Each independent trial changed the ID from 1 to 2.
ADB rejected all 40 pending requests with `closed` after the original peer received their `OPEN` packets.
In the dispatch trials, the stale socket returned EOF 9 times on 37.0.1 and 12 times on 37.0.3. The other stale writes failed with a broken pipe.
In each series, ADB rejected all earlier IDs after every reconnect, for ten rejected selections per build.
The series used a distinct fresh marker per round and tested the previous socket without a pending request.

The replacement peers received only the fresh controls during observation.
Each packet check covers 250 ms. Later delivery remains unknown.
The synthetic peers acknowledge controls without executing commands. EOF or a broken pipe cannot rule out device-side execution or justify retrying an ANR dismissal.

### Reproduce the server lifetime probe

Use the same isolated Linux test environment.
From the repository root, run the [server lifetime probe](../../internal/adb/lifetime_research_linux_test.go).

```sh
adb version
DROIDCTL_ADB_LIFETIME=1 go test -v -count=1 ./internal/adb -run '^TestADBServerLifetime$'
```

The probe starts two private foreground ADB servers, each under its own test parent.
Each ADB child runs in a separate process group. The probe sends SIGKILL to the second test parent and probes its child over the original Unix socket.
The supervisor uses Linux child subreaping to adopt, stop, and reap the orphan. The first test parent stops and reaps its own child.

Selected Go test messages from Platform-Tools 37.0.1 build `15733141` on Linux x86-64:

```text
two private servers answered host:version
second server still answered after its parent received SIGKILL
first server still answered after stopping the second server
owned ADB servers stopped and reaped
```

### Emulator observation

On Windows, the existing local ADB server listed one online emulator.
Direct smart socket requests read build properties using a single connection per property.

| Configuration | Evidence |
| --- | --- |
| Android image | The product reported `sdk_gphone64_x86_64`. The SDK image package, tag, and revision remain unverified. |
| Android API and build | API 37, build `CE2A.260420.051.A3`, and build type `userdebug`. |
| Emulator configuration | The ABI was `x86_64`. The running AVD profile, hardware settings, and launch options remain unverified. |
| Locale | The product locale was `en-US` and the persisted locale property was empty. The effective UI locale remains unverified. |

This initial check used the existing server and recorded discovery and build properties.
See [Dedicated Windows emulator restart](#dedicated-windows-emulator-restart) for the later restart test.
Automatic reconnect, managed discovery, and coexistence with Android Studio remain unverified.
USB discovery and reconnect, macOS behavior, and orphan impact on USB or CI resources also remain unverified.

### Dedicated Windows emulator restart

Linux and macOS are the initial targets for v0.1.0. Native Windows and interoperability between WSL2 and a Windows-hosted ADB server are outside the current support scope. [Release roadmap](../roadmap.md)

The Windows ADB and Android Emulator observations are exploratory. The harness used a dedicated Windows ADB server and did not run the droidctl managed server. The WSL2 loopback probes used a Linux ADB executable and a private Unix listener.

Run the next managed discovery and transport continuity tests on Linux and macOS. The v0.1.0 release criteria do not require further Windows testing.

The Windows probe used Platform-Tools 37.0.1 build `15733141` and Android Emulator 37.2.13.0 build `16740729`.
The Pixel 9 AVD used SDK package `system-images;android-37.0;google_apis;x86_64`, four virtual CPUs, and 2048 MiB of RAM.
The AVD configuration identifies the image package. The installed package revision was not recorded.
The guest reported API 37, build `CE2A.260420.051.A3`, ABI `x86_64`, and product locale `en-US`. Its persisted locale property was empty.

1. Start a dedicated ADB server with `adb.exe -P 15037 server nodaemon`. Use `host:devices-l` to verify that its device list is empty.
2. Set `ADB_SERVER_SOCKET=tcp:127.0.0.1:15037` and `ANDROID_ADB_SERVER_PORT=15037` for the test emulator process.
3. In PowerShell with the test endpoint configured above, start the AVD with the following command.

   ```powershell
   emulator.exe -avd Pixel_9 -port 5584 -read-only -no-snapshot -no-window -no-audio -no-boot-anim
   ```

4. Poll `host:devices-l`. The harness could send `host:emulator:5585` to the dedicated server if the guest port was listening and the emulator was still absent.
   Select the listed ID with `host:transport-id:<id>` and leave that socket open. On separate selected sockets, read build properties with `shell:getprop`.
5. Stop the test emulator and wait until the server removes its transport from the device list. Restart the same AVD on the same port and keep the ADB server running.
6. Send `shell:getprop ro.build.id` on the original socket and try selecting the old ID on a fresh socket.
   Select the new ID and send the same read on another socket. Stop the test emulator and server, then check that their ports are free.

| Check | Observation |
| --- | --- |
| Discovery after restart | The same emulator serial had ID `1` before restart and ID `2` after restart. |
| Previously selected socket | The build property request failed. |
| Original ID on a new socket | The server rejected the old ID. |
| New ID on a new socket | The server accepted the new ID and returned the build property on the same socket. |

The Windows harness recorded the parsed IDs and the success or rejection of each request.
The raw device lists, registration trigger for each boot, and exact old socket error were not recorded.
The peer-side `OPEN` evidence above comes from the synthetic probe.

This probe used a dedicated Windows ADB server with a TCP listener and explicitly stopped and restarted the emulator.
Coexistence with a managed Unix listener, rediscovery without an observed gap, and disconnect during request dispatch still need verification.
Before enabling device operations, establish how the managed server can identify an eligible local emulator transport independently of its serial.

### Concurrent discovery on a Linux emulator

For [#45](https://github.com/gkzz/droidctl/issues/45), select `coexist-avd` in [ADB emulator research](../../.github/workflows/adb-emulator-research.yml) on a disposable GitHub-hosted runner.
The [experiment](../../internal/adb/coexist_research_test.go) keeps the dedicated TCP server running after the Android 17 emulator boots.
It starts the managed Unix socket server alongside it. The discovery phase sends only `host:devices-l` queries.

Each managed query falls between two TCP queries. Both TCP snapshots must show only the original online `emulator-5554` with its original transport ID.
The managed server must report the same serial online with a positive ID. The two servers assign IDs independently.
If the managed server lists no devices or lists only the expected serial in any state except `device`, the test waits one second before sampling again.
The 90-second limit applies across all samples, including `offline`, `unauthorized` and `no permissions`.
Unexpected devices, ambiguous results, a changed boot transport or a timeout fail the trial.

The test reports counts for completed managed queries even on timeout. It omits raw ADB responses.
`empty` means no devices appeared. `offline` and `online` count single entries for the expected serial in states `offline` and `device`, respectively.
`other` covers all remaining results, including `unauthorized` and `no permissions`. An online observation alone does not establish a valid transport ID.

A pass shows overlapping server lifetimes and matching snapshots. It cannot rule out a reconnect between queries or establish which emulator Maestro used.
Keep diagnostics disabled.

#### Android 17 concurrent discovery result

The [December 18, 2026 hosted test](https://github.com/gkzz/droidctl/actions/runs/50317350825/job/155210823339) passed on attempt 1 at commit `e51fe15`.
The 56.39 seconds cover the whole test, including emulator startup and cleanup.
The dedicated TCP server reported `emulator-5554` offline and then online with transport ID `1`. Android reported `sys.boot_completed=1`.

The counts and the test's stop condition establish the order of the two managed samples. The first was offline and the second was online.
The test waits one second between samples. It passed the TCP checks for the original online serial and ID before and after both managed queries.
The test checked for a positive managed ID without logging its value.

| Managed observations | Count |
| --- | ---: |
| Empty | 0 |
| Offline | 1 |
| Online | 1 |
| Other | 0 |

The runner image, ADB build and SHA-256, emulator version and Android fingerprint matched the [shutdown trial](#android-17-shutdown-result).
The Ubuntu 24.04 runner used Platform-Tools `37.0.3-16887417` and Emulator `37.3.10.0`.
The Android 17 Google APIs x86-64 image used 16 KB pages, revision 7 and build `CE2A.260420.051.A3`.
The headless AVD used port 5554 with four requested cores, 2048 MiB of RAM and `swiftshader_indirect`.
Android reported `ro.product.locale=en-US` and an empty `persist.sys.locale`. The effective UI locale remains unverified.

In this run, the managed server discovered the emulator without stopping the TCP server. The test did not run Maestro or dispatch a diagnostic request.
See the [proposed Maestro handoff trial](maestro.md#proposed-handoff-trial) for the remaining identity check in #45.

### Managed session shutdown on a Linux emulator

Select `managed-avd` in [ADB emulator research](../../.github/workflows/adb-emulator-research.yml) on a disposable GitHub-hosted runner.
The [shutdown experiment](../../internal/adb/managed_avd_research_test.go) shares the [Linux emulator setup](#dedicated-linux-emulator-workflow) through first boot.
Record the run URL, commit, ADB build and SHA-256, system image revision, emulator configuration, Android build and locale.

1. Stop the dedicated TCP ADB server while the AVD stays running. Start a managed ADB server on a private Unix listener.
2. Allow 90 seconds for the managed server to discover `emulator-5554` online. Reject extra rows, unexpected serials and missing or invalid online transport IDs.
3. Start a tracker and probe the ID from managed discovery. The ID from the first server has no authority on the second server.
4. Stop the owned AVD. Require the tracker to report transport loss, the original session to reject another probe and managed discovery to return an empty list. An offline row still counts as present.

The 60-second shutdown budget includes tracker startup and selection. A timeout or tracker EOF alone leaves the result inconclusive and fails the test.

#### Android 17 shutdown result

The [December 17, 2026 hosted test](https://github.com/gkzz/droidctl/actions/runs/50079670576/job/154396677104) passed in 50.45 seconds at commit `05d6fb0`.
The dedicated TCP server reported `emulator-5554` first offline, then online with transport ID `1`. Android reported `sys.boot_completed=1`.
After the TCP server stopped, the managed server discovered the running AVD on its private Unix listener and selected ID `1`.
The two servers assigned IDs independently. The matching numbers do not establish connection continuity.

After the AVD stopped, the tracker reported transport loss, the original session rejected another probe and managed discovery returned no transports.
This shutdown trial did not test [concurrent discovery](#android-17-concurrent-discovery-result) or disconnect during service dispatch.

| Environment | Recorded value |
| --- | --- |
| Runner | Ubuntu 24.04 x86-64, image `20261129.29.1` |
| Platform-Tools | `37.0.3-16887417`, ADB SHA-256 `7c8042370cb04ad0f6ead179174d8cc52f119ffbcafdefe6db9a4db49b731f95` |
| Emulator | `37.3.10.0`, build `16970787` |
| System image | `system-images;android-37.0;google_apis_ps16k;x86_64`, revision 7 |
| AVD | SDK default profile, 320 × 640 at 160 dpi. Launch arguments requested four cores, 2048 MiB of RAM and `swiftshader_indirect`. |
| Android | API 37, build `CE2A.260420.051.A3`, fingerprint `google/sdk_gphone16k_x86_64/emu64xa16k:17/CE2A.260420.051.A3/16571990:userdebug/dev-keys` |
| Locale | `ro.product.locale=en-US`, empty `persist.sys.locale`. The effective UI locale remains unverified. |

### Managed session after emulator replacement

Select `replace-avd` in [ADB emulator research](../../.github/workflows/adb-emulator-research.yml) on a disposable GitHub-hosted runner.
The [replacement test](../../internal/adb/managed_avd_research_test.go) keeps both ADB servers running across two emulator processes.

1. Track and select the original transport on the managed server. Stop the emulator and wait for the tracker to report transport loss.
2. Require both servers to list no transports before restarting the same AVD on port 5554.
3. Once the replacement comes online, check that the original session still reports transport loss. This check can return a cached error.
4. If the ID changed, ask the managed server to select the old ID directly. Require an ADB `FAIL` response. A connection error cannot establish rejection.
5. Select the current ID through a fresh connection. This must succeed even if the server reused the original number.

#### Android 17 replacement result

The [first run](https://github.com/gkzz/droidctl/actions/runs/50335050348/job/155272565591) at `4143f94` passed the session check but omitted the direct request in step 4.
The [December 19, 2026 run](https://github.com/gkzz/droidctl/actions/runs/50432260242/job/155608391040) at `5f08d32` passed all five steps in 73.49 seconds.
The managed server assigned ID `1` to the original `emulator-5554` and ID `2` to its replacement.
After the replacement booted, the server rejected ID `1` and accepted ID `2`. The original session remained invalid.

The Ubuntu 24.04 runner used KVM, Platform-Tools `37.0.3-16887417` and Emulator `37.3.10.0`.
The Android 17 Google APIs x86-64 image used 16 KB pages, revision 7 and build `CE2A.260420.051.A3`.
The headless AVD used the SDK default profile with four requested cores, 2048 MiB of RAM and `swiftshader_indirect`.
Android reported `ro.product.locale=en-US` and an empty `persist.sys.locale`. The effective UI locale remains unverified.

Only the simulated server exercised ID reuse in this experiment. Successful port reuse does not prove that every child process exited.
Neither run involved Maestro or sent a device service request through the managed session. Keep diagnostics disabled pending the [handoff trial](maestro.md#proposed-handoff-trial).

### Dedicated Linux emulator workflow

Select the default `emulator` experiment in [ADB emulator research](../../.github/workflows/adb-emulator-research.yml) for the restart comparisons.
The workflow creates a headless AVD on a disposable GitHub-hosted Ubuntu 24.04 x86-64 runner.
It uses the default hardware profile because the runner's `avdmanager` rejected `pixel_9` and the transport trial only requires a bootable AVD.
It checks KVM access and installs the SDK packages available at dispatch.
It records the runner, Platform-Tools and Emulator builds, system image revision, AVD settings, Android build and fingerprint, and product and persisted locale properties.
An empty persisted locale leaves the effective UI locale unverified.
The image package matches the [Pixel Launcher incident](pixel-launcher-anr-feasibility.md#original-incident). Compare the logged revision and builds with the historical record.

| Phase | Evidence |
| --- | --- |
| First boot | State transitions, boot completion, original transport ID, `get-devpath`, and the local selector result |
| AVD restart on the same server | Observed absence, rediscovery at the same serial, IDs before and after, and a read-only marker request on the previously selected socket and on fresh selections of both IDs |
| ADB server restart with the AVD still running | Old and new server process IDs, rediscovery, and the same socket and transport ID comparisons |
| Idle control after each restart comparison | A socket selected on the current transport must return its marker after an idle period matching the measured restart and rediscovery interval |

The ADB server listens on loopback port 15037. The emulator uses ports 5554 and 5555.
The [Go research test](../../internal/adb/emulator_research_test.go) reuses the managed client's smart socket framing and device list parser.
It runs with `DROIDCTL_RESEARCH_AVD` set to the dedicated AVD name.
It allows five minutes per boot and 90 seconds for the replacement server to find the running AVD.
During readiness polling, it logs and retries device list, transport selection, and boot property errors within the wait window.
Each read-only marker request uses a unique nonce and runs once.
A matching response is evidence of service execution on the socket that returned it.
An ADB rejection, closed connection, or timeout leaves execution on the device unknown because the probe has no independent device-side record.
The fresh selection of the current ID must return the marker for the comparison to complete.
The workflow records configuration and probe results in the job log.
On failure, it reports exit status and fixed diagnostic keywords from the last 16 KiB of each child's combined output. Raw child output stays out of the job log.
The probe launches each owned process in a separate process group and signals that group during shutdown.

#### Initial Linux AVD results

The [December 8, 2026 CI run](https://github.com/gkzz/droidctl/actions/runs/48053574877/job/147433213380) used commit `3a887b6` on Ubuntu 24.04 x86-64 with KVM.
It used Platform-Tools `37.0.3-16887417`, Emulator `37.3.10.0` build `16970787`, and image revision 7 of `system-images;android-37.0;google_apis_ps16k;x86_64`.
The AVD used the default hardware profile with a 320 × 640 display at 160 dpi. The launch command requested four CPU cores and 2048 MiB of RAM.
Android API 37 reported build `CE2A.260420.051.A3`, fingerprint `google/sdk_gphone16k_x86_64/emu64xa16k:17/CE2A.260420.051.A3/16571990:userdebug/dev-keys`, product locale `en-US`, and an empty persisted locale.

| Observation | Result |
| --- | --- |
| First boot | Transport ID 1, `get-devpath` returned `unknown`, and the local transport selector succeeded |
| AVD restart | The transport disappeared and returned at the same serial with ID 2. The old socket returned EOF. Fresh selection of ID 1 was rejected, and ID 2 returned the marker. |
| ADB server restart | The server PID changed from 4717 to 5020 and the transport ID changed from 2 to 1. The old socket returned EOF. Fresh selection of ID 2 was rejected, and ID 1 returned the marker. |

The run preceded the per-request nonce and idle controls. Those checks await a run of the revised workflow.
Runner teardown terminated a remaining emulator process. The revised probe's process group cleanup also awaits emulator verification.
Existing TCP evidence shows that fresh selection of the same ID can reach a replacement connection.
The original server and its replacement have separate ID namespaces, even if they report the same values on the same endpoint.
This trial covers a single AVD with an observed disconnect and a dedicated TCP listener.
A [later trial](#android-17-concurrent-discovery-result) tested discovery through a managed Unix listener while the dedicated TCP server stayed active.
Coexistence with a user's ADB server, USB, selection among two or more real targets and disconnect during dispatch remain unverified.
Record the run link and observed limits in [#15][pinning] and [#17][validation]. Record the environment comparison in [#21][anr].

## Device operation gate

| Candidate | Evidence and decision |
| --- | --- |
| Select the original ID on each request | The fresh socket reached the reconnected peer with the same ID. Reject this as a continuity check. |
| Use a device-list tracker to invalidate a session | Use updates as a stop signal. A service request can reach the reconnected peer before the client handles the update. |
| Identify local emulator transports from host metadata | The tested `get-devpath` and `host:transport-local` requests returned the same results for ordinary TCP and emulator registration. Do not use them to qualify an emulator transport. |
| Keep a transport-selected smart socket | The old socket returned EOF in the probe. A later selection can still race with discovery, and each new service needs a verified binding. |
| Require a transport connection identity or restrict support | Keep services disabled until a candidate binds discovery and service execution or a verified transport class prevents ambiguous reconnects. |

For a future device session, start from managed discovery and reject missing or unsupported transport IDs.
Select the transport and run each service on the same smart socket.
Invalidate the session permanently on server loss, transport loss, or uncertain continuity. Apply the same gate to cleanup.
Track the remaining transport and environment checks in [issue #15][pinning] and [issue #17][validation].

## Proposed implementation plan for issue #15

The first question is whether the server can prevent a request from reaching a replacement connection.
A successful lookup before dispatch and a successful check afterward leave the interval between them unobserved.
Keep device services disabled while that question remains open.

### What the client can establish today

| Mechanism | What it establishes | Remaining gap |
| --- | --- | --- |
| ADB executable with a host, port and transport ID | The client can address a server and request a transport by number. | The executable can replace the server. A replacement can assign the same number. |
| Private listener and owned foreground server | The [managed client](../../internal/adb/managed.go) reserves the listener and checks its identity before and after dialing. | A transport can reconnect inside that server. The design assumes trusted processes under the same user account. |
| Managed discovery followed by `CheckTransport` | The server accepted the ID on a temporary connection. | The check closes that socket. Its result cannot authorize a later request. |

The [managed server contract](../specs/adb.md#managed-server) accepts IDs from 1 through 2⁶⁴ − 1.
The [managed tests](../../internal/adb/managed_test.go) already exercise socket replacement and successful selection of the same ID after an offline snapshot.
Keep that last test as evidence of the limit of a point-in-time check.

### Disconnect during dispatch

Use the [TCP probe setup](#reproduce-the-tcp-probe) and run the following command from the repository root.

```sh
DROIDCTL_ADB_LOOPBACK=dispatch go test -v -count=1 ./internal/adb -run '^TestADBLoopback$'
```

The probe uses separate smart sockets and distinct markers across one TCP reconnect.
The original peer closes the connection after receiving the pending `OPEN`, before sending a reply.
The client waits for the replacement peer to come online before using the socket selected before disconnect.
It reads tracker updates only after both replacement requests finish.

On Linux x86-64 with Platform-Tools 37.0.1 build `15733141`, both connections had transport ID `1`.

| Marker | Peer that received the OPEN | Client result |
| --- | --- | --- |
| `droidctl-control` | Original, once before disconnect | `OKAY` |
| `droidctl-pending` | Original, once without a reply | ADB returned `FAIL` |
| `droidctl-stale` | No observed request on the replacement | EOF on the socket selected before disconnect |
| `droidctl-delayed-selection` | Replacement, using the ID from the original discovery | `OKAY` |
| `droidctl-fresh` | Replacement, after a new discovery | `OKAY` |

The tracker reported two non-online snapshots followed by an online snapshot in this run.
Selecting the original ID after reconnect routed the request to the replacement before the client processed those updates.

Neither peer showed a duplicate pending request during observation.
The probe watches for more packets for 250 ms at each checkpoint. Later delivery remains unknown.
Treat delivery as unknown if a control fails, a trace is incomplete or the only evidence is EOF.
An `OPEN` shows routing. The synthetic peers never execute commands.

The probe checks the replacement peer before and after waiting for the pending reply.
If the pending request times out, the probe reports an inconclusive client outcome and stops before sending the stale request.
A timeout on either request fails the probe even when the probe observes no `OPEN` on the replacement.
If the peer received an unexpected `OPEN`, the probe reports its marker.

The Test workflow runs the [dispatch regression tests](../../internal/adb/dispatch_test.go) with the Go suite. The ADB experiments remain manual.
Run the regression tests from the repository root.
They simulate replay and timeout outcomes without starting ADB.
The fake queues a replay during the pending read so an early peer check cannot detect it.

```sh
go test ./internal/adb -run '^TestDispatch'
```

### Can support start with local emulators?

Keep emulator operations disabled. The [repeated trials](#repeat-emulator-reconnects-and-interrupt-a-pending-request) controlled how the peer registered.
In production, the managed server discovers an existing device. The client needs evidence of how that particular transport registered.
An emulator serial, an expected port or a successful `device list` check cannot supply that evidence.

Test whether the server can identify the registration path before relying on ID retirement.
Use the [automatic reconnect probe](#observe-automatic-reconnect-after-emulator-registration) as the positive control and ordinary TCP as the negative control.

1. Start a private server for each control. Keep the peer and its advertised properties identical across runs.
2. Record what managed discovery exposes for the selected ID before disconnect. Keep the probe mode hidden from the selection logic.
3. Reject the candidate if it accepts ordinary TCP or needs a device service to classify the transport.
   If it rejects both controls, it cannot enable emulator support.
4. If it distinguishes the controls, trace the signal to the server code for the supported build.
   Verify that the signal belongs to the selected transport and that every reconnect retires its ID before another peer can receive a request.

If the server exposes no reliable distinction, require a server check that binds dispatch to the connection observed at discovery.
Do not fall back to checking the ID again. The [TCP dispatch trial](#disconnect-during-dispatch) shows where that request can go.

#### Evidence for each trial

Record the Platform-Tools version and build number, the SHA-256 digest of the ADB executable that started the server, and the AOSP revision under review.
Include the build records or other evidence linking that revision to the executable.
If the link is unknown, report the observed behavior but leave any guarantee that depends on the source unverified.
Repeat verification when the executable changes.

#### Mixed transports as a negative control

The [v0.1.0 proposal](https://github.com/gkzz/droidctl/issues/15#issuecomment-7701766648) limits initial support to one local emulator on the managed server.
Operating on one of several transports falls outside this proposed scope. Keep device listing and serial selection unchanged.

Register an emulator and an ordinary TCP peer on the same managed server. Select each by serial in separate trials.
Repeat with two emulators and include a case with one offline row.
For each successful selection, require the client to reject the operation before sending any device service request.
Verify that neither peer receives a request. Keep the single-peer controls to test classification independently.

#### Selection and session loss with two synthetic peers

Run the [mixed transport test](../../internal/adb/mixed_research_test.go) with the [isolated Linux setup](#reproduce-the-tcp-probe) or select `mixed` in the ADB emulator research workflow.

```sh
DROIDCTL_ADB_LOOPBACK=mixed go test -race -count=1 -v -timeout 2m ./internal/adb -run '^TestManagedMixedTransports$'
```

On WSL2 (x86-64), the private server ran Platform-Tools 37.0.1, build 15733141.
The ADB executable had SHA-256 `a902be8f45c6c62e76c9efaf6947a0fa747c9cabd89a2ac8e0d16ecb30b3ed01`.
We could not link this binary to the reviewed AOSP revision.

The first synthetic peer registered as an emulator. The second registered as either an ordinary TCP peer or another emulator.
We disconnected the first peer and delayed its next handshake. Both configurations produced the same discovery results.

| Phase | First peer (state and ID) | Second peer (state and ID) |
| --- | --- | --- |
| Before disconnect | device, 1 | device, 2 |
| Waiting for handshake | offline, 3 | device, 2 |
| After handshake | device, 3 | device, 2 |

Implicit selection reported both serials as ambiguous throughout. Explicit selection succeeded for each online serial and rejected the offline serial as unusable.
The first session stayed invalid after reconnection. The second session passed every selection probe.
The observed IDs do not guarantee connection continuity.

Neither peer received an `OPEN` packet during the observation windows.
These host probes did not exercise device operations or verify the proposed rejection before dispatch.
Device operations remain disabled. We did not test Android devices, USB transports, or loss of the ordinary TCP peer.

#### Registration signals on the private server

**Decision for #15:** Reject the tested signals. Matching the selected ID against the local selector accepts ordinary TCP.
Keep device operations disabled until the server can bind dispatch to the connection observed during discovery.

At the [reviewed AOSP revision](#source-findings), [socket registration][registration] uses an internal flag to skip the connection wait for emulators.
The [long listing][listing] omits this flag. The [host selector][requests] maps `tport:local` to `kTransportLocal` and returns the selected transport ID.
That ID identifies the selection. It carries no registration flag.

Run the [classification probe](../../internal/adb/classification_research_test.go) from the repository root with the [isolated Linux setup](#reproduce-the-tcp-probe).

```sh
DROIDCTL_ADB_CLASSIFICATION=1 go test -v -count=1 ./internal/adb -run '^TestADBLoopbackClassification$'
```

One run on Linux x86-64 (WSL2) used Platform-Tools 37.0.1 build `15733141`, protocol `0029`.
The executable had SHA-256 `a902be8f45c6c62e76c9efaf6947a0fa747c9cabd89a2ac8e0d16ecb30b3ed01`.
Its source revision remains unverified. Each row below used a fresh server and the same synthetic banner.
Pairs follow registration order. Each peer disconnected once in that order and ADB reconnected without another registration request.

| Registration | Initial IDs | After first reconnect | After second reconnect | `host:tport:local` throughout |
| --- | --- | --- | --- | --- |
| Emulator | 1 | 2 | — | Matched selected ID |
| Ordinary TCP | 1 | 1 | — | Matched selected ID |
| Emulator, TCP | 1, 2 | 3, 2 | 3, 2 | Rejected |
| Emulator, emulator | 1, 2 | 3, 2 | 3, 4 | Rejected |

For each online row, `host:tport:serial` returned the ID from `host:devices-l`. The probe used serials only for lookup.
Every ID-specific `get-devpath` returned `unknown`. The local selector also rejected both two-peer configurations while one emulator withheld its handshake and appeared offline.
The log uses zero for selector rejection. Neither peer received an `OPEN` during the 250 ms checks after each selection.

ID changes distinguished these reconnects only after disconnection. They cannot establish the origin of a newly discovered transport before dispatch.
The probe stops at host queries. It tests neither a production dispatch guard nor a real AVD.

#### Independent evidence on a real emulator

Run the acceptance trial with a running Android Virtual Device (AVD) on the [droidctl-managed server](../specs/adb.md#managed-server).
Use that same server for discovery, transport selection and every probe request.
Test coexistence separately with the user's ADB server running alongside the managed server.
Exclude requests through the user's server from the acceptance results.

The [Linux AVD trial](#initial-linux-avd-results) observed a restart with a visible gap.
Also delay selection until after reconnect without waiting for an offline snapshot. Interrupt a pending request in a separate trial.
Give each probe request a unique nonce. Collect two independent observations outside the client response.

- **Routing** — Trace incoming ADB `OPEN` packets at the emulator in a test build. Record the nonce and connection for each packet across the disconnect.
- **Execution** — Instrument the test image to log each marker command's nonce and originating connection when execution begins. Export these records through a separate test channel.

Use fresh control requests before and after reconnect to verify both observers. Record the observation window and any gaps.
Fail the trial if the replacement receives or executes a request for the original connection, even if the client reports failure.
An `OPEN` alone establishes routing. EOF and `FAIL` leave execution uncertain and never justify a retry.
If no violation appears but a control fails or required evidence is missing, mark the trial `inconclusive`. It cannot support enabling device operations.
Pass only if both controls succeed, both records cover the full window and no stale request reaches the replacement.
Limit the result to the instrumented build and the observed interval.

##### Assess a stock emulator before changing the image

The table summarizes the Android documentation. The [stock AVD probe](#stock-avd-visibility-probe) below tests marker visibility on a running emulator.

| Candidate | Documented scope | Evidence still needed |
| --- | --- | --- |
| [Emulator `-tcpdump`](https://developer.android.com/studio/run/emulator-commandline) | Packets on the virtual Ethernet LAN | Show that the capture includes the emulator's incoming ADB `OPEN` and identifies its connection. A host port alone can refer to successive emulators. |
| [Logcat](https://developer.android.com/tools/logcat) | Android log messages in circular buffers | Show that the guest records the marker at execution start with its originating ADB connection. A matching message alone cannot identify that connection. |

Neither documented interface establishes all the required fields. This leaves stock image support open.
Before a Maestro trial, check the observers on a disposable instrumented test setup with a known process instance and guest boot.

1. Send distinct control markers on two known connections to the same guest. Verify that each observer can distinguish the connections without copying labels from the other stream.
2. Repeat after reconnect. Check that the observers distinguish the new connection even if the serial and transport ID stay the same.
3. If either observer lacks attribution or coverage, record the gap and stop before collecting diagnostics. Identify which observation needs instrumentation before changing the guest image.

The [offline checker](maestro.md#offline-handoff-checks) trusts the exporter to establish independence. Its synthetic tests cover missing probes, missing connection labels and conflicting observations with intact controls.
Run them without a device from the repository root.

```sh
go test -race -count=1 ./internal/adb -run '^TestHandoffProbeAttribution$'
```

##### Stock AVD visibility probe

Run `stock-observers` in the [manual workflow](../../.github/workflows/adb-emulator-research.yml) on a disposable runner.
The [probe](../../internal/adb/stock_observer_test.go) boots one Android 17 AVD with filtered [Logcat output and virtual LAN capture](https://developer.android.com/studio/run/emulator-commandline).
It sends one control through the dedicated TCP server, stops that server and sends another through the private managed server.
These are separate discovery sessions. Never compare their transport IDs.

Before the first control, the probe checks a list of candidate `adbd` paths with `test -f` and asks Toybox to hash readable files with SHA-256.
It checks the filename in each response and reports the digest or `unknown`. It logs fixed failure labels without exposing raw shell output.
The search stops at the first valid digest. A failed file check alone cannot distinguish a missing file from an access restriction.

Compare the digest with a reference binary whose build records identify the source revision.
A match identifies the file contents. It cannot establish which daemon handled either request.
For a [maestro-playground trial](pixel-launcher-anr-feasibility.md), record the image and digest alongside the UI evidence.
If transport loss makes the hierarchy unreliable, report [ANR detection](../specs/anr.md) as `indeterminate` and preserve the original Maestro result.

Each control request contains a unique token and constructs two more tokens from fragments in the guest.
One goes to the Android log. The other crosses the virtual LAN to a temporary listener on the [host loopback interface](https://developer.android.com/studio/run/emulator-networking-address).
The guest must acknowledge the log command and the listener must receive the expected bytes.
After the second control, the probe checks for both tagged messages immediately and every 100 ms for up to five seconds.
It reports the initial and final presence flags in control order and the elapsed time. The probe never resends a marker.
If either message remains missing, the probe still stops the emulator and checks the final output.
Compare all three observations to identify messages that appeared during the wait or only in the final output.
The probe also checks the final capture for the LAN and request tokens.
Keep raw files in the test's temporary directory and outside artifact uploads.

A successful test means the controls ran. It does not certify either observer.
A missing LAN token leaves the capture uncalibrated. Even a matching request token would require packet decoding and connection attribution.
A tagged log message alone cannot identify the connection or establish execution start. Keep the handoff verdict inconclusive.

In [run 50605676549](https://github.com/gkzz/droidctl/actions/runs/50605676549), both tagged messages appeared in the first check and remained visible after shutdown.
The probe needed no polling interval, so this run did not exercise delayed delivery.
The final capture contained both LAN tokens and neither ADB request token. The originating connection remains unknown.

The run used the SDK default hardware profile with `system-images;android-37.0;google_apis_ps16k;x86_64` and build `CE2A.260420.051.A3`.
The guest reported `ro.product.locale=en-US` and an empty `persist.sys.locale`.

[Run 50618874704](https://github.com/gkzz/droidctl/actions/runs/50618874704) repeated the probe at `c0c8811` with the same image, build, profile and locale settings.
Both messages matched the exact tag on the first check and after shutdown. The LAN and request token results were unchanged.
Neither run exercised the final read at timeout. The two servers cannot establish continuity across a reconnect on one managed server.

[Run 50631158332](https://github.com/gkzz/droidctl/actions/runs/50631158332) repeated the probe at commit [`8fc6e82`](https://github.com/gkzz/droidctl/commit/8fc6e82ed1e9806ca511c6eb83c190409e8d88e4).
It used `system-images;android-37.0;google_apis_ps16k;x86_64`, the SDK default hardware profile, Android build `CE2A.260420.051.A3` and locale `en-US`.
The probe redirected the file to standard input and reported `unknown`. This run did not identify why the digest was unavailable.
Both tagged Logcat messages and both LAN tokens were visible. Neither ADB request token appeared in the capture.
Both messages appeared on the first check. The probe did not exercise the timeout read.
The two controls used separate discovery sessions. These observations do not attribute a guest process to a connection or prove transport continuity.

[Run 50631809069](https://github.com/gkzz/droidctl/actions/runs/50631809069) at commit [`3162ea0`](https://github.com/gkzz/droidctl/commit/3162ea00ca8e15fe5e1dfdc575c65ec554ee9468) returned `unknown` for `/apex/com.android.adbd/bin/adbd`.
The file check reported false, so that run did not produce a guest digest.
The image, build, profile, locale and marker observations matched the previous run. Both Logcat markers and LAN tokens appeared, while neither request token appeared in the capture.

[Run 50632218544](https://github.com/gkzz/droidctl/actions/runs/50632218544) at commit [`58a192f`](https://github.com/gkzz/droidctl/commit/58a192f9fd12b4d2a6c1f56bdfcfff6c9024cb2a) checked six candidate locations: `/system/bin/adbd`, `/apex/com.android.adbd/bin/adbd`, `/apex/com.google.android.adbd/bin/adbd`, `/system_ext/bin/adbd`, `/vendor/bin/adbd` and `/sbin/adbd`.
Each check logged `unavailable`, and every reported digest was `unknown`.
The run used image `system-images;android-37.0;google_apis_ps16k;x86_64` at revision 7, the SDK default profile, build `CE2A.260420.051.A3`, locale `en-US` and an empty `persist.sys.locale`.
Both tagged Logcat markers and both LAN tokens were visible. Neither ADB request token appeared in the capture. Both messages appeared on the first check, so the probe did not exercise the timeout read.
The candidate checks do not identify a readable guest binary. Transport attribution remains inconclusive.

The optional `hash-as-root` workflow input defaults to false. Use it only with a disposable userdebug emulator.
After the ordinary checks, the probe checks the build type and emulator properties before requesting `su 0` for one fixed Toybox hash command.
The probe does not restart the daemon.

[Run 50632879868](https://github.com/gkzz/droidctl/actions/runs/50632879868) at commit `691831e` enabled this input on the same Android 17 image and SDK default profile.
The build was `CE2A.260420.051.A3` with `ro.product.locale=en-US` and an empty `persist.sys.locale`.
The command for `/apex/com.android.adbd/bin/adbd` failed and the digest remained `unknown`.
The failure label cannot distinguish a failed privilege request from a failed hash command.
Both Logcat markers appeared on the first check. The capture contained both LAN tokens and neither request token.

##### Inspect the packaged adbd binary on the host

The four guest trials above left the file digest unknown.
Select `sdk-adbd-identity` in the [manual workflow](../../.github/workflows/adb-emulator-research.yml) to inspect the SDK package without starting an emulator.
The job requests `system-images;android-37.0;google_apis_ps16k;x86_64` and logs its revision. Compare that revision with revision 7 from the guest trial.

The [inspection script](../../.github/scripts/sdk-adbd-identity.sh) converts Android sparse images before reading ext4 with debugfs.
It checks `/system/apex` and `/apex` for `com.android.adbd.apex` or `com.android.adbd.capex`.
For compressed packages it first extracts `original_apex`. It reads `/bin/adbd` from the ext4 file system in `apex_payload.img`.
The script compares each extracted package and binary with the byte count in its ext4 inode.
If a count is missing or differs, the script stops before printing the digest or Build ID.
The script checks the ELF header and notes before reporting either identifier.
A nonzero exit or any diagnostic on standard error from either `readelf` invocation stops the inspection.
The script prints the package path, SHA-256 and ELF Build ID. A missing or ambiguous Build ID yields `unknown`.
The script reports the file system type for each image or `unknown` when identification fails.
Only ext4 proceeds to extraction. An unsupported layout or extraction error fails the job and names the failed stage.
The script deletes temporary files on exit. The workflow uploads no binary artifacts.

The [host tests](../../tests/sdk-adbd-identity.sh) recovered the expected digest and Build ID from raw and Android sparse images.
They covered both package formats under both directories. A sparse header without its chunks failed at `sparse-conversion`.
They distinguished ext2 from empty input and rejected an ext4 image without a matching package.
The tests also confirmed that truncated package and binary reads fail at `apex-extraction` and `bin/adbd`, respectively.
A valid file system containing a truncated ELF failed at `elf-header`. A simulated diagnostic with a successful exit failed at `elf-notes`.
Neither case printed an identifier. These checks cannot detect every change to the binary.

[Run 50641710796](https://github.com/gkzz/droidctl/actions/runs/50641710796/job/156263160585) tested [`a61c07e`](https://github.com/gkzz/droidctl/commit/a61c07ed0fde519259846ffb17ec501aaca5860a) on Ubuntu 24.04.
The synthetic tests passed. The runner installed revision 7 of `system-images;android-37.0;google_apis_ps16k;x86_64`, matching the guest trial.
The probe did not recognize the Android sparse header. It reported `system filesystem=unknown` and failed at `system-filesystem`.
The job stopped before searching for APEX packages and reported neither a SHA-256 digest nor a Build ID.
The image layout and the location of `adbd` remain unknown.
A digest identifies packaged bytes. It cannot establish which daemon served a request or prove transport continuity.

##### Where the guest loses the transport argument

These findings cover the Apache 2.0 sources at the [AOSP revision above](#source-findings). We have not matched that revision to the guest binary.

1. The [ADB packet handler](https://android.googlesource.com/platform/packages/modules/adb/+/f4ba8d73079b99532069dbe888a58167b8723d6c/adb.cpp#363) receives the service destination and transport together for an `OPEN`.
2. The [local socket factory](https://android.googlesource.com/platform/packages/modules/adb/+/f4ba8d73079b99532069dbe888a58167b8723d6c/sockets.cpp#403) and [service dispatcher](https://android.googlesource.com/platform/packages/modules/adb/+/f4ba8d73079b99532069dbe888a58167b8723d6c/services.cpp#77) pass the transport to the [daemon shell branch](https://android.googlesource.com/platform/packages/modules/adb/+/f4ba8d73079b99532069dbe888a58167b8723d6c/daemon/services.cpp#320).
3. [ShellService](https://android.googlesource.com/platform/packages/modules/adb/+/f4ba8d73079b99532069dbe888a58167b8723d6c/daemon/services.cpp#85) receives the transport but passes only the command, terminal type, subprocess type and protocol to `StartSubprocess`.
4. The [child process](https://android.googlesource.com/platform/packages/modules/adb/+/f4ba8d73079b99532069dbe888a58167b8723d6c/daemon/shell_service.cpp#391) attempts to execute the shell with the command. This call alone cannot establish that the marker started.

The current [control command](../../internal/adb/stock_observer_test.go) assigns the request token to a shell variable.
It builds different tokens for Logcat and the LAN listener. Neither output carries an independently observed connection identity.

##### Proposed attribution trial

Use a disposable test build. Keep the [two observation streams](maestro.md#offline-handoff-checks) separate.

1. At the emulator endpoint, assign a fresh connection label on each accept. Record each decoded marker `OPEN` with its nonce and the receiving connection.
2. In the guest, check whether each new host connection has a distinct guest channel lifetime. Stop if channels are shared or the mapping is ambiguous.
3. Bind the guest channel generation to the child before launch. Have a dedicated test marker emit the nonce and generation at entry through a separate test channel.
4. Calibrate both observers with known connections to the same boot. Repeat after reconnect on the same managed server, including reuse of the serial and port.

Verify each mapping against the test harness independently. Never infer a connection from a nonce, the other observer's records or a reused transport ID.
If the marker fails to start, keep the routing event. Missing execution evidence leaves the result inconclusive unless a routing violation already establishes failure.
Do not enable diagnostics or retry a request on this evidence.

### Conditions for enabling a session

Require a server guarantee that ties the discovered connection to service dispatch.
One possible guarantee would let the server reject a changed connection generation when opening the service.
Another would be a reliably identifiable transport class where every reconnect retires the original ID.
Neither guarantee has been verified.
In the [host probes](#host-observations), the `get-devpath` and `host:transport-local` responses could not distinguish emulator registration from ordinary TCP registration.

| Boundary | Required behavior and test |
| --- | --- |
| Discovery | Select from the owned server. Reject a missing or zero ID before reserving diagnostic output. Test the maximum ID and reject overflow during parsing. |
| Before dispatch | Replace the server with one reporting the same serial and ID. Assert that the replacement receives no service request. |
| Selection | Select the original ID and send the service on one socket. Reject a changed ID even when the serial matches. Never select by serial again. |
| During dispatch | On uncertain delivery, preserve the original failure and invalidate the session. Assert that no retry reaches either peer. |
| After loss | Reject every later service, including remote cleanup. Preserve saved files and mark remaining [diagnostics](../specs/diagnostics.md) as skipped. |
| Cancellation | Allow bounded remote cleanup only while continuity remains proven. Always release local resources and close the owned server. |

### Environment and lifecycle

Keep the private listener for device operations. It lets the caller reserve the endpoint across requests without taking over a user's server.
Leave ordinary device listing on the [configured endpoint](../specs/cli.md#configuration).
Review explicit overrides with [#16](https://github.com/gkzz/droidctl/issues/16) before exposing device commands.

The client currently creates the socket directory under `/tmp`. A short path helps with Unix socket length limits.
Test the platform temporary directory first, including a short `TMPDIR`, a long path and an unwritable directory.
Try a shorter generated name before choosing a fallback. Report permission failures without silently changing directories.

The separate process group leaves time for cleanup after a terminal interrupt.
The [host probe](#host-observations) also found that a server could outlive a killed parent.
Test cancellation and abrupt parent death separately with a supervisor that can reap the test child.
Do not use a shared server shutdown command to reclaim an orphan.

### Pull request sequence

1. The [dispatch probe](#disconnect-during-dispatch) covers controlled disconnects. Service requests remain inside the research probe.
2. Review temporary paths and child lifetime independently of transport support. Cover startup failure, cancellation and concurrent close on supported hosts.
3. Check [emulator registration](#can-support-start-with-local-emulators) before testing a binding guarantee against the [real environment matrix][validation]. Check USB coexistence separately.
4. Once the tests confirm the guarantee, add the session and connect the read-only diagnostics source. Keep dismissal subject to [ANR revalidation](../specs/anr.md#dismissal).

[registration]: https://android.googlesource.com/platform/packages/modules/adb/+/f4ba8d73079b99532069dbe888a58167b8723d6c/transport.cpp#1426
[listing]: https://android.googlesource.com/platform/packages/modules/adb/+/f4ba8d73079b99532069dbe888a58167b8723d6c/transport.cpp#1333
[transport]: https://android.googlesource.com/platform/packages/modules/adb/+/f4ba8d73079b99532069dbe888a58167b8723d6c/transport.cpp#257
[requests]: https://android.googlesource.com/platform/packages/modules/adb/+/f4ba8d73079b99532069dbe888a58167b8723d6c/adb.cpp#1123
[tracker]: https://android.googlesource.com/platform/packages/modules/adb/+/f4ba8d73079b99532069dbe888a58167b8723d6c/transport.cpp#707
[emulator-notify]: https://android.googlesource.com/platform/packages/modules/adb/+/f4ba8d73079b99532069dbe888a58167b8723d6c/adb.cpp#1308
[release]: https://developer.android.com/tools/releases/platform-tools#3701_july_2026
[pinning]: https://github.com/gkzz/droidctl/issues/15
[validation]: https://github.com/gkzz/droidctl/issues/17
[anr]: https://github.com/gkzz/droidctl/issues/21
