# maestro-playground

Use [issue #74](https://github.com/gkzz/maestro-playground/issues/74) and [PR #75](https://github.com/gkzz/maestro-playground/pull/75) to study Pixel Launcher and System UI ANRs and limits on retries. Read the original discussion before choosing test cases or retry rules.

## First validation candidate

[Issue #74](https://github.com/gkzz/maestro-playground/issues/74) reports a Pixel Launcher ANR during the `unicode` flow on Android 17 (API 37.0, English locale) with Maestro 2.12.1. The issue records the dialog title and the resource IDs for the title, Close app, and Wait controls from Maestro's saved hierarchy JSON. See the [failed CI attempt](https://github.com/gkzz/maestro-playground/actions/runs/46159601678/attempts/1?pr=72) and its [failure artifact](https://github.com/gkzz/maestro-playground/actions/runs/46159601678/artifacts/15269550505).

During droidctl validation, record the exact emulator image and build, reproduce the dialog, and check whether `uiautomator dump` exposes enough evidence to identify the dialog and its Close app control. Preserve the pre-action hierarchy and capture a fresh hierarchy after explicit dismissal to verify that the dialog is gone. The exact image build and the droidctl capture and dismissal results are pending.

## Android Unicode baseline

[Issue #45](https://github.com/gkzz/droidctl/issues/45) tracks the first attempt before adding droidctl diagnostics.
Use the [Pixel Launcher research workflow](../../.github/workflows/pixel-launcher-anr.yml) on a disposable Ubuntu runner.
The default `unicode` flow pins maestro-playground to [the incident revision](https://github.com/gkzz/maestro-playground/tree/2798268c9468b14be320d7a1126c7cee7eaf3bc3).
Neither that tree nor the [PR #75 merge](https://github.com/gkzz/maestro-playground/tree/0ecd808504036a6ae62e3d8d36b4b3f78602aef5) contains a root license file. These references describe observed behavior.

### Comparison settings

The workflow defaults to trial B and 4096 MB of RAM.
For the baseline, select trial E and set `memory_mb=default` to omit the emulator's `-memory` argument.
[Trial E](../../internal/adb/anr_research_test.go) wipes the disposable virtual device on startup.

From the droidctl repository root, use an authenticated GitHub CLI with permission to run Actions.
This command starts one trial on the current `main` revision.
[GitHub CLI v2.87.0](https://github.com/cli/cli/releases/tag/v2.87.0) and later [print the run URL when available](https://cli.github.com/manual/gh_workflow_run).

```sh
gh workflow run pixel-launcher-anr.yml --ref main \
  -f system_image=android-17-16k -f research_backend=go \
  -f boot_trial=E -f memory_mb=default -f data_partition_mb=8192 \
  -f framework_readiness=true -f boot_only=false -f delay_adb=false \
  -f boot_animation=false -f reboot_after_boot=false -f observe_framework=false
```

If the CLI prints no URL, check recent runs before starting another trial.
Match the dispatch time and commit to identify the run.

```sh
gh run list --workflow pixel-launcher-anr.yml --branch main \
  --event workflow_dispatch --json createdAt,headSha,url,attempt
```

### Record a trial

Record the run URL, attempt number and resolved droidctl commit.
Reruns share a run ID, so use the attempt number to distinguish their results.
Keep reboot trials separate and note any changes to the inputs.

| Source | Values to record |
| --- | --- |
| Setup logs | Image package and revision, Emulator and Platform-Tools versions, Pixel 9 profile, userdata size and APK SHA-256 |
| Host capacity before boot | Runner image name and version, available host memory in KiB |
| Guest configuration | Build ID, page size in bytes, display size, density, product locale and persistent locale |
| Job summary | Trial status, metadata completeness, APK install status, framework readiness, Maestro exit code and `maestro_first_attempt_ms` |
| Evidence availability | Screenshot, UI hierarchy, logcat and Maestro-generated artifacts |

Record effective guest RAM separately. Use `unknown` if no guest measurement is available.
Neither `memory_mb=default` nor available host memory establishes how much RAM the guest received.

The flow requests English and checks Maestro 2.12.1.
Check the `Effective Android resource configuration` log entry for the locale qualifier.
Record the effective locale as unknown if only the product default and requested language are available.
Check that the guest reports `page_size=16384` and `page_size_check=matches` before grouping a run with other 16 KB trials.

Keep the Maestro exit code separate from the job result.
For example, a successful flow can still produce a failed job if post-flow capture fails.
On failure, record the failed-step and post-flow markers separately. A later hierarchy cannot establish what appeared at the failed step.
Keep raw evidence private.

The [Go runner](../../internal/adb/anr_unicode_trial_test.go) times one invocation of `mise run maestro:test-android` through process cleanup.
This includes the [task's own version check](https://github.com/gkzz/maestro-playground/blob/2798268c9468b14be320d7a1126c7cee7eaf3bc3/.config/mise/config.toml).
It excludes emulator boot, APK installation, the runner's separate version check, and post-flow capture.
If the task process never starts, the duration is absent. A measured duration of zero means less than one millisecond.

### Trial E results without a guest reboot

Four of five workflow runs reached Maestro. All four Unicode flows passed on the first invocation with exit code 0.
The median duration was 63,267.5 ms. Each row shows attempt 1, available host memory before boot and guest memory after APK installation.

| Run | Host available (KiB) | Guest MemTotal (KiB) | First attempt (ms) |
| --- | ---: | ---: | ---: |
| [49087860091](https://github.com/gkzz/droidctl/actions/runs/49087860091/attempts/1) | 11,931,388 | 4,007,040 | 61,473 |
| [49091507807](https://github.com/gkzz/droidctl/actions/runs/49091507807/attempts/1) | 8,517,692 | 4,007,052 | 69,557 |
| [49091510302](https://github.com/gkzz/droidctl/actions/runs/49091510302/attempts/1) | 11,221,864 | 4,007,040 | 65,062 |
| [49091515490](https://github.com/gkzz/droidctl/actions/runs/49091515490/attempts/1) | 10,680,220 | 4,007,040 | 55,926 |

The first run used droidctl `fd7209d`. The other four used `cfe2b49`, which changed only this document.
All used Ubuntu 24.04 runner image `20261129.29.1` and the pinned playground revision in [Comparison settings](#comparison-settings).

The four measured runs used the Pixel 9 profile, Emulator 37.3.10, Platform-Tools 37.0.3 and Maestro 2.12.1.
All four used revision 8 of the Android 17 Google APIs x86-64 system image with 16 KB pages and build `CE2A.260420.051.A3`.
Each reported product locale `en-US` and the locale qualifier `en-rUS` in the effective Android resource configuration.
The `persist.sys.locale` property was unset in all four runs.

In run 49091512749, Maven Central returned HTTP 429 while Gradle fetched the Kotlin 2.2.20 plugin BOM.
Both [attempt 1](https://github.com/gkzz/droidctl/actions/runs/49091512749/attempts/1) and [attempt 2](https://github.com/gkzz/droidctl/actions/runs/49091512749/attempts/2) stopped before Maestro started.

All four partial cold-boot logs reported `am_anr=present`. The summaries identify neither the affected process nor whether a Pixel Launcher dialog appeared.
None of the five runs had downloadable artifacts at review time.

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

### Check retry behavior on a Linux host

Run this command from the droidctl root with Bash, GNU coreutils, Git and a local maestro-playground clone containing the PR #75 merge.
Replace the path with your clone.

```sh
bash internal/adb/testdata/maestro/check.sh ../maestro-playground
```

The script reads the later wrapper from Git and checks its SHA-256 digest before running it in a temporary directory.
It substitutes local fakes for the Maestro task, ANR detection and dismissal, the retry delay and diagnostic collection.
Each scenario runs twice, with collection disabled and enabled. Expect 18 PASS lines.

The experiment checks exit codes, action order and the location of the first log.
The observer records the initial status before collection and gives the fake collector five seconds.
The timeout case simulates exit code 124. It does not measure elapsed time.
The script removes its temporary files on exit.

These checks cover the later wrapper only. They do not verify device identity, reproduce the incident or measure diagnostic overhead.
The Android workflow continues to run the pinned baseline without the observer.

### Target verification

The research runner checks for a single online `emulator-5554` with the expected transport ID on its dedicated endpoint before starting the task.
The pinned Maestro task supplies a host without a device selector. This check alone cannot prove connection continuity.
The [Trial E results](#trial-e-results-without-a-guest-reboot) from [#50](https://github.com/gkzz/droidctl/pull/50) establish first-attempt timing only.
Four invocations passed and one workflow stopped before Maestro. None measured failure collection or retry overhead.

| Evidence | What the checks established |
| --- | --- |
| [#61](https://github.com/gkzz/droidctl/pull/61) and [#62](adb-transport-continuity.md#managed-session-shutdown-and-tcp-reconnect) | Once the tracker observes transport loss, the session stays invalid even if a synthetic peer reconnects with the same ID. |
| [#63](https://github.com/gkzz/droidctl/pull/63) and [#64](adb-transport-continuity.md#android-17-shutdown-result) | The managed server discovered a running Android 17 emulator after the boot server exited. Stopping the emulator invalidated the session. |
| [#65](adb-transport-continuity.md#selection-and-session-loss-with-two-synthetic-peers) | Two synthetic peers remained ambiguous during one peer's outage. Explicit selection rejected the offline peer and the other session remained usable. |
| [#67](https://github.com/gkzz/droidctl/pull/67) and the [Android 17 trial](adb-transport-continuity.md#android-17-concurrent-discovery-result) | The managed server detected the expected serial online while the dedicated TCP server still reported its original online transport. |
| [#69](https://github.com/gkzz/droidctl/pull/69) and the [Android 17 replacement trial](adb-transport-continuity.md#android-17-replacement-result) | After replacement on port 5554, the original session stayed invalid. The managed server rejected ID `1` and accepted ID `2`. |

These probes did not establish that Maestro and a diagnostic command used the same emulator.
The [Unicode runner](../../internal/adb/anr_unicode_trial_test.go) requires a TCP endpoint, while the [droidctl-managed ADB server](../specs/adb.md#managed-server) uses a private Unix socket.
Transport IDs are local to each server. Matching serials and transport IDs across servers cannot establish device identity.

Before starting the first-failure trial, establish a way to verify that both tools target the same running emulator throughout the handoff from Maestro to droidctl.
Keep diagnostics disabled until that method is verified and the following checks pass.

- [#15](https://github.com/gkzz/droidctl/issues/15) — Bind each operation to the original server and transport. Reject missing or unsupported IDs and stop on loss of identity.
- [#16](https://github.com/gkzz/droidctl/issues/16) — Apply device selection in the CLI. Distinguish empty and omitted serials and report selection errors in text and JSON with exit code 2.
- [#17](https://github.com/gkzz/droidctl/issues/17) — Verify selection and dispatch on real ADB setups, including ambiguous targets, unavailable devices and reconnects. Record which cases remain untested.

### Proposed handoff trial

Use a disposable, instrumented emulator. Keep the dedicated TCP server for Maestro and use the managed server for the droidctl test probe.
The concurrent discovery and replacement tests lack the independent observers needed for this trial.

1. Assign a run identifier and record the emulator process start and guest boot through a separate test channel. Start tracking the original managed transport before Maestro runs. Observe the process and guest throughout the trial.
2. Trace a request from the pinned Maestro invocation to the guest. If the observer cannot distinguish Maestro traffic from setup commands, mark the trial inconclusive.
3. Save Maestro's exit status immediately. Use the [routing and execution controls](adb-transport-continuity.md#independent-evidence-on-a-real-emulator) to trace a unique probe marker to the same process and guest boot.
4. Repeat with a replacement AVD on the same port between Maestro exit and the probe. Verify that the original session rejects the probe before dispatch.

Fail if either request reaches the wrong target. Missing observations or failed controls make the result inconclusive unless a violation was observed.
Require both observers to cover the full interval. Pass only if the original target executes the marker in the uninterrupted run and the replacement receives no stale request.
This trial alone cannot establish the dispatch guarantee in #15.

#### Offline handoff checks

The [research test](../../internal/adb/handoff_research_test.go) evaluates one private JSON export at a time.
It does not start Maestro, send ADB requests or collect observations. The exporter reads completed observation files. The emulator and guest still need independent instrumentation.
The [uninterrupted](../../internal/adb/testdata/handoff-steady.json) and [replacement](../../internal/adb/testdata/handoff-replacement.json) examples contain synthetic data.

From the repository root, run the host checks or replay an example with Go.

```sh
go test ./internal/adb -run '^TestHandoffEvidence$'
DROIDCTL_HANDOFF_EVIDENCE="$PWD/internal/adb/testdata/handoff-replacement.json" \
  go test -count=1 -v ./internal/adb -run '^TestMaestroHandoff$'
```

`TestMaestroHandoff` expects playground commit `2798268c9468b14be320d7a1126c7cee7eaf3bc3` by default.
For another trial, set `DROIDCTL_HANDOFF_REVISION` to the expected playground commit SHA before replaying the export.
Use all 40 lowercase hexadecimal digits from the checkout. An empty value selects the default.

For a live trial, keep the export outside Git and upload paths. Use the exact JSON field names in the examples. Duplicate keys and unknown fields invalidate the export.
Use a trusted exporter with these inputs.

- Record a unique `Run`, the pinned playground `Revision`, whether tracking started before Maestro (`TrackedBeforeFlow`) and the original Maestro exit code (`Exit`).
- Record host events in `Timeline` as they occur. For an uninterrupted run, record `maestro-exit` followed by `probe-attempt`.
- For a replacement, record `maestro-exit`, `replacement-start`, `replacement-ready` and `probe-attempt` in that order. Record the attempt even when the session blocks dispatch.
- Identify each emulator by process instance and guest boot. Use independent connection labels for the original managed connection, Maestro and any replacement. Do not use server-local transport IDs.
- Assign distinct nonces to the opening control (`Before`), an identifiable Maestro request (`Flow`), the droidctl marker (`Probe`) and the closing control (`After`).
- Export matching ADB OPEN events under `Routing` and guest execution starts under `Execution` in observation order. Include duplicates and unexpected destinations. Set `Complete` only for uninterrupted coverage through the final control.
- For an uninterrupted run, require all four events in order and record `Outcome` as `sent` for the probe.
- For a replacement, record `Replacement` and require a fresh closing control on that guest. Record `rejected` only if the original session blocked the probe before dispatch.

A wrong destination, repeated probe or stale dispatch fails the identity check even if a control failed.
Missing or out-of-order host events and blank identifiers or nonces leave the result inconclusive unless the evidence shows a violation. Both outcomes fail the Go test. A nonzero Maestro exit also fails the test independently of identity.
The checker trusts the exporter's attribution and coverage claims. Keep collection disabled after a synthetic pass.

#### Export independent handoff records

The [test exporter](../../internal/adb/handoff_exporter_test.go) combines three private files from one run. The [routing control](#tcp-reconnect-routing-control) also uses a real ADB server with a synthetic peer.
Keep the directory outside the repository and artifact upload paths. Finish writing all files before exporting.

- Write `host.json` using the example fields above, excluding `Routing` and `Execution`. Record the first Maestro exit immediately.
- Write emulator ADB `OPEN` observations to `routing.jsonl` and guest execution starts to `execution.jsonl`.
  Each observer must independently identify the process, boot and connection. Never derive one stream from the other.
- Start each stream with `begin` before the opening control. Number every record consecutively from 1.
  Write one `event` per observation, including duplicates. Record any loss of coverage with `gap`. Finish with `end` after the closing control.

These synthetic lines show the beginning of the routing stream. Use `execution` as the channel for the guest stream.

```jsonl
{"Channel":"routing","Run":"run1","Sequence":1,"Kind":"begin"}
{"Channel":"routing","Run":"run1","Sequence":2,"Kind":"event","Nonce":"c1","Target":{"Process":"p1","Boot":"b1","Connection":"managed1"}}
```

Set `DROIDCTL_HANDOFF_DIR` to the absolute path of the private directory. From the repository root, export and check the evidence.

```sh
DROIDCTL_HANDOFF_DIR="${DROIDCTL_HANDOFF_DIR:?}" go test -count=1 ./internal/adb -run '^TestExportMaestroHandoff$' &&
  DROIDCTL_HANDOFF_EVIDENCE="$DROIDCTL_HANDOFF_DIR/evidence.json" go test -count=1 -v ./internal/adb -run '^TestMaestroHandoff$'
```

Use a filesystem that supports hard links. The exporter writes an owner-only temporary file and closes it before linking it to `evidence.json`.
It never overwrites an existing file. An interruption can leave a private `evidence-*.partial` file, which does not block a retry.
A successful export only confirms file creation. Missing streams, malformed records, gaps and mismatched run or channel labels invalidate coverage.
The checker still evaluates attributable events for violations. Keep diagnostics disabled.

#### Evidence publication checks

The [publication tests](../../internal/adb/handoff_export_test.go) passed ten times each on ext4 and tmpfs under Linux x86-64 (WSL2).
Two concurrent writers produced one owner-only file containing the successful writer's record. Neither writer left a temporary file.
The final path stayed absent during a partial write, and a failed encoding allowed a retry. A child process also exited after writing one byte, before it could close the file or run deferred cleanup.
Only a private partial file remained. A retry published complete evidence without changing that file. These tests did not simulate power loss.

To repeat the checks from the repository root, set `root` to a writable temporary directory on the filesystem under test.

```sh
go test -race -count=10 -exec "env TMPDIR=${root:?}" ./internal/adb -run '^TestHandoff(ConcurrentPublication|InterruptedPublication|WriteRetry|PublishAfterWrite)$'
```

#### TCP reconnect routing control

The [loopback test](../../internal/adb/handoff_loopback_test.go) checks whether the exporter and checker detect a deliberately misrouted probe.
Use an isolated Linux host with `adb` on `PATH` and no attached devices. Run from the repository root.

```sh
DROIDCTL_ADB_LOOPBACK=handoff go test -race -count=3 -v -timeout 3m ./internal/adb -run '^TestHandoffRouting(Marker|Loopback)$'
```

For a hosted run, select `handoff-routing` in the [ADB emulator research workflow](../../.github/workflows/adb-emulator-research.yml). The separate `handoff` option runs offline checks.

The test starts a private managed server and tracks a synthetic TCP peer. A test-only helper selects the tracked transport and writes a unique shell marker on the same socket. The original peer must receive the matching ADB `OPEN` packet.
After reconnect, the test waits for the tracker to report the loss. The same helper must then reject a new marker with `ErrTransportLost`.
The test checks for unexpected `OPEN` packets for 250 ms. If ADB assigns a different transport ID, the test reports a skip because it cannot reproduce stale routing through a reused ID.
When ADB reuses the ID, the test deliberately bypasses `TransportSession` and selects the old ID on a fresh socket.
It sends a unique marker and extracts the nonce from the second connection's ADB `OPEN` packet. The export records a coverage gap and omits guest execution evidence.

In three local runs on Linux x86-64 (WSL2) with Platform-Tools 37.0.1 build `15733141`, the server reused ID `1` each time.
The original peer received the control marker. The session rejected the next marker after observing the loss, and the replacement received no `OPEN` during the observation window.
The fresh socket delivered the marker to the replacement. The checker returned `fail` in all three runs, so the detection test passed. A different run, a control nonce and a `WRTE` packet each produced `inconclusive` in the host tests.

The [host tests](../../internal/adb/session_test.go) simulate transport loss or an explicit session close while selection is pending.
A separate test reports transport loss after the client reads `OKAY` and before the final session check. It keeps the selected socket open and verifies that the client sends no marker.

The [socket test](../../internal/adb/handoff_before_write_test.go) pauses the marker after the final session check and before the underlying Unix socket write.
The tracker then reports an empty device list. Both cases return `ErrTransportLost`, but the simulated ADB server observes different outcomes.

- With session cancellation active, the test waits for EOF before resuming the write. The server receives no marker bytes, and the write returns `net.ErrClosed`.
- The negative control keeps the socket open by using only the caller deadline for the exchange. The server receives the complete marker after the tracker reports loss.

The control models a delayed socket close. It does not measure how often this ordering occurs with ADB. Treat delivery as unknown when only the caller error is available.

The [write tests](../../internal/adb/handoff_write_test.go) simulate transport loss during `Write` after the socket accepts zero bytes, the four-byte length prefix or the entire frame.
The caller receives the transport loss and any socket write error. A second marker triggers neither transport selection nor another write.
A separate test checks the result immediately after a successful write. It covers caller cancellation, server shutdown and transport loss without relying on the outer session checks.
A complete local write does not prove delivery. The final check and the write remain separate operations, and cancellation cannot recall bytes that the socket has accepted.

The peer executes no shell commands. This control does not verify Maestro or Android guest execution. A reconnect can still occur before the tracker reports the loss, so the test cannot establish continuous transport identity. Keep diagnostics disabled.

#### System UI failures on Android 17

The [playground run](https://github.com/gkzz/maestro-playground/actions/runs/50490009229) used commit `760683a1d2baaadc90fbdae0911a1561532869d5`, Maestro 2.13.0, Android 17, English and the Pixel 9 profile.
The Unicode job selected `google_apis_ps16k`. The device check used droidctl `17231d9`.

- [Unicode](https://github.com/gkzz/maestro-playground/actions/runs/50490009229/artifacts/17311260805) failed while tapping `Input/Keyboard`, before the screenshot comparison. The comparison passed on retry.
- [Wikipedia](https://github.com/gkzz/maestro-playground/actions/runs/50490009229/artifacts/17310762238) failed while checking whether “All the world's knowledge” was visible.

The playground detected a System UI ANR after both failures. Both flows passed after one retry.
The logs do not establish the cause of either failure.

For reproduction, keep this run separate from the Pixel Launcher trial with Maestro 2.12.1.
Record the image revision, guest build, Emulator and Platform-Tools versions before comparing runs. Those values remain unverified for this run.
Matching the environment cannot establish transport continuity.

#### Wikipedia trial

The [next Wikipedia run](https://github.com/gkzz/maestro-playground/actions/runs/50501915272/job/155826968118#step:16:107) also failed the English welcome text check.
The playground again detected a System UI ANR and passed on retry.
Replaying the [first attempt](https://github.com/gkzz/maestro-playground/actions/runs/50501915272/artifacts/17314969819) through the failed-step checker identified a System UI candidate at `step-005`.
The Pixel Launcher signature did not match.

In the [Japanese Android 17 job](https://github.com/gkzz/maestro-playground/actions/runs/50635745642/job/156244472406), the droidctl device check passed before Maestro started.
The [first attempt](https://github.com/gkzz/maestro-playground/actions/runs/50635745642/artifacts/17369709711) had four completed commands and one failed command at sequence number 4.
The [sanitized panel](../../internal/adb/testdata/anr/system-ui/wikipedia-ja.json) retains the Japanese System UI title and both controls from `step-005`.
The [offline test](../../internal/adb/anr_flow_test.go) matches System UI and excludes Pixel Launcher. It does not establish why the command failed.

The playground reported two XML syntax errors while checking dismissal, then reported success on the third check and retried once.
The job passed. The device check tested ADB availability before the flow. It did not detect or dismiss the dialog.

To study the first attempt in droidctl, use the [comparison settings](#comparison-settings) with `-f flow=wikipedia` on a revision containing this option.
Keep `research_backend=go` and `boot_only=false`. The workflow downloads `wikipedia.apk` from the [pinned playground manifest](https://github.com/gkzz/maestro-playground/blob/8ec7a86df33604d76b356e55182bd778aa93ff1b/e2e/manifest.txt).
Record the APK SHA-256 because the download URL can serve different bytes.

The runner checks Maestro 2.13.0 and runs the English Wikipedia flow once without a screenshot baseline.
It preserves the original exit code and leaves the dialog open. No retry or recovery runs.
The summary reports `wikipedia_text_not_visible` for the welcome text assertion.
Check `step_system_ui_anr` for the failed step and `system_ui_anr` for the later hierarchy.
A candidate requires the System UI title and both dialog controls. A missing hierarchy leaves the result unknown.
If either ANR control appears without a readable title, both app markers report `unknown`.
Only host tests have verified this droidctl flow so far.

### First-failure trial

For [#46](https://github.com/gkzz/droidctl/issues/46), run the opt-in experiment in droidctl on a disposable emulator.
Leave the playground workflow unchanged.

1. Select the intended emulator explicitly and verify its identity before starting Maestro.
2. Save the exit status of the first Maestro invocation immediately, before running any other command. Skip collection on success or when the trial is disabled.
3. Verify the emulator’s identity again before collection. Skip diagnostics if the result is uncertain. Never restart a shared ADB server.
4. On failure, run the [diagnostics command](https://github.com/gkzz/droidctl/issues/24) once with a timeout before log rotation, dismissal or retry. Use a fresh private directory outside automatic uploads.
5. Record collection status, duration and output size separately. Preserve the first failure, retry decisions, artifact layout and final exit status even if collection fails or times out.

Keep raw diagnostics out of Git, CI logs and job summaries.
Require explicit approval before uploading any diagnostic evidence.

For [#47](https://github.com/gkzz/droidctl/issues/47), compare enabled and disabled runs with the same wrapper, versions and failure conditions.
Record what each source explains and how long recovery waits. Keep synthetic failures separate from the original incident.

[Playground #86](https://github.com/gkzz/maestro-playground/pull/86) and [#88](https://github.com/gkzz/maestro-playground/pull/88) describe Maestro 2.13.0, while Trial E used 2.12.1.
For equal-size images below the threshold, the newer report shows the measured match percentage.
The bundle lacked the actual comparison input. A later diagnostic screenshot can show the pre-recovery screen but cannot establish which pixels Maestro compared.

## Reference implementation

Source paths verified in the local checkout at commit `ec63bf05ba0f70eb0fc73d66c21b0c89db356d63`:

- [android_anr.py](https://github.com/gkzz/maestro-playground/blob/ec63bf05ba0f70eb0fc73d66c21b0c89db356d63/e2e/android_anr.py)
- [test_android_retry.py](https://github.com/gkzz/maestro-playground/blob/ec63bf05ba0f70eb0fc73d66c21b0c89db356d63/e2e/test_android_retry.py)
- [android-emulator.sh](https://github.com/gkzz/maestro-playground/blob/ec63bf05ba0f70eb0fc73d66c21b0c89db356d63/utils/setup/android/android-emulator.sh)

See the [ANR specification](../specs/anr.md) for the proposed droidctl behavior.
