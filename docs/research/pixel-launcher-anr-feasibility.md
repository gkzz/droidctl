# Pixel Launcher ANR recovery feasibility

[Issue #21](https://github.com/gkzz/droidctl/issues/21) tracks this investigation.
Two maestro-playground CI jobs showed the Pixel Launcher dialog. The second job supplied a [sanitized Maestro hierarchy](#second-incident-on-the-unicode-retry).
Controlled reproduction, XML-based identification, and manual dismissal remain unverified.

## Original incident

The [Android 17 English job](https://github.com/gkzz/maestro-playground/actions/runs/46159601678/job/141023719951) failed on November 28, 2026 in [PR #72](https://github.com/gkzz/maestro-playground/pull/72).
The run metadata identifies commit `2798268c9468b14be320d7a1126c7cee7eaf3bc3`.
See the pinned [workflow](https://github.com/gkzz/maestro-playground/blob/2798268c9468b14be320d7a1126c7cee7eaf3bc3/.github/workflows/e2e.yml) and [Unicode flow](https://github.com/gkzz/maestro-playground/blob/2798268c9468b14be320d7a1126c7cee7eaf3bc3/.maestro/unicode/android.yml).

Maestro 2.12.1 launched the Flutter demo app with cleared state.
The first attempt to tap `Input/Keyboard` then failed with `Element not found`.
The [original issue's screenshot](https://github.com/gkzz/maestro-playground/issues/74) shows the Pixel Launcher ANR over the demo app, with the requested button visible behind the dialog.
The trigger inside Pixel Launcher is unknown.
The Japanese job in the same run passed, which gives one comparison without establishing a locale dependency.

| Item | Historical evidence |
| --- | --- |
| Host | GitHub-hosted Ubuntu 26.04.1, x86-64 SDK and AVD |
| Image | `system-images;android-37.0;google_apis_ps16k;x86_64`, revision 8 from the SDK install log |
| Android build | Build ID and fingerprint unknown |
| Emulator | Linux package build `16970787` from the download name. Runtime version unknown. |
| Platform-Tools | Version and build unknown |
| AVD | Pixel 9 profile, SwiftShader, headless, hardware acceleration, snapshots disabled. Effective CPU count, RAM, and display density unknown. |
| Locale | CI matrix `en`, readiness log `persist.sys.locale=en-US`, English dialog in screenshot |
| Launcher | Visible label Pixel Launcher. Package and version unverified. |
| ADB | Workflow configured the loopback server on TCP port 5037 and serial `emulator-5554`. |

The screenshot shows the title “Pixel Launcher isn't responding” and the actions “Close app” and “Wait”.
The upstream issue reports `android:id/alertTitle`, `android:id/aerr_close`, and `android:id/aerr_wait` from Maestro hierarchy JSON.
The [artifact](https://github.com/gkzz/maestro-playground/actions/runs/46159601678/artifacts/15269550505) upload appears in the job log with `retention-days: 1`. Its API lookup returned HTTP 404. Expiry is possible, and the response leaves the cause unknown.
The raw hierarchy, dialog package, class, enabled and clickable state, bounds, and control uniqueness remain unverified.
Maestro JSON also leaves open what `uiautomator dump` exposes on that image.

The failure did not match the retry condition for a `deviceInfo` disconnect.
The job failed and shut down the emulator. No dismissal or successful recovery is recorded for this incident.
[PR #75](https://github.com/gkzz/maestro-playground/pull/75), merged at `0ecd808504036a6ae62e3d8d36b4b3f78602aef5`, later proposed pressing Close app and verifying disappearance before a retry.
Its description discusses a separate System UI ANR and lists local device E2E as unrun.

## Second incident on the Unicode retry

The [Android 17 English job](https://github.com/gkzz/maestro-playground/actions/runs/49271019225/job/151588983955) in [PR #85](https://github.com/gkzz/maestro-playground/pull/85) failed on December 14, 2026.
The [workflow at the job revision](https://github.com/gkzz/maestro-playground/blob/21ae7baaaafba613307eb58a4c13c3ffbcb357bc/.github/workflows/e2e.yml) skipped both optional droidctl steps.

| Setting | Evidence |
| --- | --- |
| SDK | Android 17, `system-images;android-37.0;google_apis_ps16k;x86_64`, revision 8 from the download name |
| Emulator | Linux package build `16970787`, Pixel 9 profile, headless SwiftShader, acceleration on, snapshots off |
| Display and locale | 1080 × 2424 screenshot, `persist.sys.locale=en-US`, English dialog |
| Flow | Maestro 2.13.0, Unicode, Flutter demo app `com.example.example` launched with cleared state |
| Unverified | Android build ID and fingerprint, Platform-Tools version, Launcher package version, display density, effective CPU and RAM |

1. The first attempt lost the Maestro device server during `deviceInfo`. The first-attempt log reports gRPC `UNAVAILABLE` and a closed TCP connection.
2. The wrapper retried once. The retry failed to find `Input/Keyboard` and exited with code 1.
3. In the `maestro-android-unicode-17-en` artifact, `android-2/commands.json` links the only failed command (sequence 3) to the step 004 PNG and JSON.
   The command started at 11:11:46 UTC. The job logged the failed tap at 11:12:05 UTC. Exact capture times are unknown.

The screenshot shows the dimmed Flutter home page with the requested button still visible behind the dialog.
The corresponding Maestro hierarchy omits that button. It contains one of each element below under the same `android:id/parentPanel`.

| Text | Resource ID | Class | Enabled | Clickable |
| --- | --- | --- | --- | --- |
| Pixel Launcher isn't responding | `android:id/alertTitle` | `android.widget.TextView` | Yes | No |
| Close app | `android:id/aerr_close` | `android.widget.Button` | Yes | Yes |
| Wait | `android:id/aerr_wait` | `android.widget.Button` | Yes | Yes |

The [sanitized fixture](../../internal/adb/testdata/anr/pixel-launcher/pr85.json) retains the panel subtree, text, IDs, classes, bounds, enabled state and clickability.
It excludes the status bar, other windows and unrelated attributes. The original screenshot and logs stay outside Git.
The bounds describe this capture only. Never reuse them for input.

The [research test](../../internal/adb/anr_flow_test.go) pairs this panel with the four command statuses and sequence numbers from the retry.
It uses synthetic filenames and a placeholder for the step 004 screenshot.
It checks a candidate match, a different app, conflicting titles, duplicate controls and a missing control.
These are research markers. [Issue #25](https://github.com/gkzz/droidctl/issues/25) still needs evidence for classifying a complete foreground hierarchy.
The files do not establish when the dialog appeared or whether it caused the first disconnect.
No ADB hierarchy XML or post-dismissal observation accompanies this step. The [manual procedure](#manual-dismissal-and-outcome) still requires a separate emulator trial.

## System UI comparison on the first Unicode attempt

A later [Android 17 English job](https://github.com/gkzz/maestro-playground/actions/runs/49288475505/job/151649364024) in the same PR passed after one retry.
The [workflow](https://github.com/gkzz/maestro-playground/blob/760683a1d2baaadc90fbdae0911a1561532869d5/.github/workflows/e2e.yml) requested a Pixel 9 with the x86-64 Google APIs 16 KB image.
The droidctl device list check passed before Maestro started.

The first attempt failed at `Input/Keyboard`. The failed command started on December 14, 2026 at 12:53:17 UTC. The exact capture time is unknown.
The [first-attempt artifact](https://github.com/gkzz/maestro-playground/actions/runs/49288475505/artifacts/16753697496) links command sequence 3 to the step 004 screenshot and hierarchy.
The 1080 × 2424 screenshot shows “System UI isn't responding” over the Flutter demo app.
The [sanitized System UI panel](../../internal/adb/testdata/anr/system-ui/pr85.json) keeps the same attributes and excludes the same unrelated UI as the [Pixel Launcher fixture](#second-incident-on-the-unicode-retry).

Both panels have the same title and button resource IDs. The title text and bounds differ.
The research test expects `candidate` for Pixel Launcher and `no_match` for System UI.
Here `no_match` means that the Pixel Launcher signature is absent. An ANR is still visible.

The [playground retry wrapper](https://github.com/gkzz/maestro-playground/blob/760683a1d2baaadc90fbdae0911a1561532869d5/e2e/test_android_with_retry) reported dialog dismissal on its first verification check.
Maestro then completed the flow. This run provides no evidence of droidctl dismissal or Pixel Launcher recovery.

## Available environment and results

The local host ran Linux x86-64 under WSL2, with 8 logical CPUs and 7.6 GiB of visible memory.
`adb version` reported Platform-Tools 37.0.1, build `15733141`.
The Linux SDK lacked the Emulator and system image directories. The host exposed no `/dev/kvm`.
A Windows Emulator executable was present on the mounted Windows SDK. This investigation left it and existing ADB servers untouched.
A macOS device-validation host was unavailable. droidctl CI runs host checks on Linux and macOS.

| Check | Result |
| --- | --- |
| Natural reproduction | One droidctl Trial E run reproduced the missing `Input/Keyboard` element. That trial did not confirm the dialog. |
| Induced ANR | Zero attempts |
| Evidence | CI captured screenshots, hierarchies, and logcat on temporary runners. The historical screenshot remains the visual reference. |
| Manual dismissal | Unverified. No input sent. |
| Fresh verification | Unverified. No post-action hierarchy or screenshot. |
| Fixtures | Pending sanitized device captures. Historical evidence remains linked upstream. |

## Workflow and local evidence

The [Pixel Launcher ANR research workflow](../../.github/workflows/pixel-launcher-anr.yml) runs one headless trial per manual dispatch on GitHub-hosted Ubuntu x86-64.
It reuses the transport workflow's host and SDK setup and the Go research Emulator launcher.
The job records the installed tools, image revision, and AVD hardware settings.
The workflow requires Android SDK Command-line Tools 22.0 and the `pixel_9` hardware profile.
It checks the installed revision, installs 22.0 when needed, and verifies the profile in both the device list and the generated AVD configuration.
A missing profile stops setup. The SDK default produced a different display and unreliable framework observations on Android 17.
The research ADB server uses loopback port 5037 so Maestro can discover the dedicated emulator.

The job builds the incident checkout's demo app and runs its original Unicode task once with Maestro 2.12.1.
Before launching the emulator, the job checks the built APK for 16 KB ZIP and x86-64 ELF load alignment.
The alignment results are diagnostic and the job continues to the install attempt.
The job log retains the Android build fingerprint and ID, locale properties, display size and density, and effective resource configuration from `am get-config`.
Metadata probes record a command's exit status and mark a failed value as `unavailable`. The trial continues collecting the other values.
A zero exit code with missing or invalid output counts as a failed probe (`invalid_output`). An empty `persist.sys.locale` means the locale override is unset and does not count as a failure.
The trial reports `complete` when all required values are valid and no probe failed, `partial` when some values are usable, and `unavailable` when none are usable.
The job summary uses the in-memory result. A failed evidence write adds a separate warning and preserves the probe exit code and trial outcome.
Each probe stores stdout and stderr separately in private evidence. The job logs fixed labels for recognized ActivityManager and WindowManager Binder errors.
The trial records metadata completeness, the failure count, and the first failed probe separately from the install and Maestro outcomes.
The first metadata failure and an install failure each trigger a diagnostic snapshot on the original transport.
The snapshot probes the boot property, `system_server`, the activity, window, and package services, and the Package Manager response.
It rechecks `am get-config` and `wm size` once and captures memory information, storage, and bounded system and crash log output.
The job reports fixed log markers for framework, storage, memory pressure, and Binder errors.
The trial compares the private `system_server` PID observations at boot readiness, the first metadata failure, before installation, and after an install failure.
The metadata probes share a 20-second budget. Each failure snapshot has a separate 25-second budget and stores raw output by phase.
Individual probes have time and output limits. A failure snapshot can delay installation, and the job reports elapsed time from boot readiness to installation.
A crash marker can come from an earlier event.
Fixed log messages identify APK installation, Maestro version verification, and AVD transport verification failures before the flow starts.
The trial checks that `e2e/apps/demo_app.apk` is nonempty and readable.
It rechecks the original transport immediately before running `adb install -r` with that transport ID.
On an APK install failure, the job logs the exit status, elapsed time, and fixed labels for observed install and Package Manager output.
For a Package Manager exception, the job reports the header operation, the session stage shown by stack frames, and recognized exception and cause labels.
The first error is `unclassified` when no known pattern matches. The full output stays in the private `install.log`.
Immediately before and after the install attempt, the job rechecks the transport and runs bounded `stat` and `df -k /data` probes.
It records the guest filesystem total, available and free KiB, total and free inodes, and both probe exit and parse states.
[AOSP Toybox's `stat` implementation](https://android.googlesource.com/platform/external/toybox/+/refs/heads/main/toys/other/stat.c) uses `%S` for the block-count unit and `%s` for the preferred transfer size.
The job logs both sizes and uses the total from `df` as a cross-check when available.
It reports a parsed zero as `0` and a failed or unparseable measurement as `unavailable`.
Raw probe output stays private. On install failure, the job also records the guest page size and the existing framework diagnostics.
The job records the APK file size and available space on the host AVD filesystem.
It reports userdata file length and, when `qemu-img` is available, virtual capacity. File length alone cannot establish the guest capacity.
The install log classifier keeps the existing `no_space` label and reports `storage_signal` for recognized messages.
`enospc` identifies ENOSPC or a message that says the device ran out of space. `allocation` identifies known [AOSP install-volume rejection messages](https://github.com/aosp-mirror/platform_frameworks_base/blob/main/core/java/com/android/internal/content/InstallLocationUtils.java).
`both` means the log contains both signals, and `unknown` means neither pattern matched. StorageManager allocatable bytes require a separate measurement.
The Package Manager probe records `responded` when `pm path android` returns a package path.
The trial returns the original install exit status.
The flow receives `E2E_LOCALE=en`. Android keeps the fresh image's default locale, which may differ from the historical locale.
The workflow uses the runner's JDK 17 and current Emulator and Platform-Tools packages. Treat image revision, Emulator build, hardware profile, and locale differences as comparison conditions.

The workflow has a 49-minute ceiling. The Go trial stops after 25 minutes and reserves up to 40 seconds before its test deadline for cleanup.
Setup, boot, Maestro, and ADB evidence capture also have individual time limits.
The Go trial owns the ADB server and emulator process groups and stops them during test cleanup, including test failures.
It bounds Maestro and each ADB capture, preserves the first Maestro exit code, and continues collecting after a flow failure.
Host tests exercise transport replacement, incomplete storage and UI evidence, Watchdog markers, and preservation of a failed Maestro exit code.
The GitHub Step Summary includes metadata completeness, APK installation status, the Maestro exit code, and evidence availability.
After a failed flow, `maestro_failure` classifies the log and `pixel_launcher_anr` reports whether the post-flow hierarchy matches the historical title and control IDs.
The trial also checks [Maestro 2.12.1 step artifacts](https://github.com/mobile-dev-inc/Maestro/blob/67d8a677029261fa424a45a10d08eacd6aa0deed/maestro-orchestra/src/main/kotlin/maestro/orchestra/debug/ArtifactsGenerator.kt).
For a single failed command in `android/commands.json`, the trial adds one to its sequence number to locate the matching step.
It reports `step_screenshot` for a nonempty PNG file and `step_pixel_launcher_anr` for the JSON hierarchy separately.
Maestro captures them in sequence. File presence alone cannot confirm screenshot contents.
The JSON check uses the English title and both Android control IDs. Two or more alert titles yield `unknown` even when only one names Pixel Launcher. Missing or ambiguous step evidence yields `unknown`.
A candidate requires visual review. A missing match cannot rule out an earlier dialog.
GitHub-hosted runner storage is temporary. Raw captures and Maestro debug artifacts disappear when the job ends.
If ANR appears only in CI, its details cannot be recovered from that run. Use the local procedure below to save raw evidence.

### Boot timeout investigation

The run at `ff77390` saw `emulator-5554 offline` and reached the 10-minute boot deadline before APK installation.
The GPU backend, CPU and RAM allocation, and data wipe are comparison variables. The cause remains open.

Select `boot_only` to skip the incident checkout, APK build, and Maestro setup.
Both modes use the same boot gate. The owned transport must report `device` and return `sys.boot_completed=1`.
`memory_mb` selects `default`, `2048`, or `4096`. The workflow preselects `4096`. Choose `default` to use the RAM setting from the boot trial table.
The optional `observe_framework` input enables a 120-second framework observation in boot-only mode. It defaults to off.
An observed `offline` transition is evidence. A poll can miss it if Android connects between samples.
A boot-only run ends after the selected readiness checks, any observation window, and cleanup. A normal run proceeds to the Unicode flow.

Use one `boot_trial` per dispatch. Trial B is the workflow default for the storage comparison.

| Trial | GPU | CPU and RAM | Wipe data | Other flags |
| --- | --- | --- | --- | --- |
| A | `swiftshader_indirect` | 4 cores, 2048 MB | No | |
| B (workflow default) | `swiftshader` | 4 cores, 2048 MB | No | |
| C | `swiftshader` | 4 cores, 2048 MB | Yes | |
| D | `swiftshader` | AVD defaults | Yes | |
| E | `swiftshader` | AVD defaults | Yes | `-camera-back emulated -no-metrics` |

A uses the launch flags from the successful transport experiment. The ANR workflow creates a fresh Pixel 9 AVD for each dispatch.
Compare the logged profile and SDK versions across dispatches before attributing a result to a flag.
Android [deprecated `swiftshader_indirect`](https://developer.android.com/studio/run/emulator-acceleration) in 36.4.9. A uses it as a temporary research control.

Before launch, the job records available host memory and disk capacity.
On a failure, the Go log reports the final observed transport and boot property status when the readiness wait times out.
It also reports fixed diagnostic labels from error-level lines in the bounded child output tail.
Raw child output stays out of the job log and summary.

### Data partition comparison

[Run 48816659777](https://github.com/gkzz/droidctl/actions/runs/48816659777) used trial B with Android 17 and a 16 KB page size.
All seven metadata probes completed. Streamed APK installation failed during session creation.
Afterward, `df` timed out and the `stat` fallback reported zero available KiB. The job did not record the total capacity or the SDK partition setting.

Run the full trial with `boot_trial=B` and `data_partition_mb=8192`. For the control, dispatch the same revision with `data_partition_mb=default`.
Each run creates a fresh AVD and logs the SDK setting and the setting used before boot.
The 8192 MB condition sets `disk.dataPartition.size=8192M` before Emulator first creates the runtime userdata image.
Compare the pre-install guest filesystem total across runs to verify the size change. Filesystem overhead can make the total smaller than the configured partition size.
An increase followed by install success supports the capacity hypothesis.
If the total does not increase, check whether the Emulator applied the setting to userdata.
If the guest has ample space but installation still fails, compare the storage signal and investigate the allocation path.
Record whether the Unicode flow ran.

### Framework readiness comparison

[Run 48909331843](https://github.com/gkzz/droidctl/actions/runs/48909331843) used trial B with an 8192 MB data partition and no framework wait.
Before installation, `stat` reported 8107484 KiB total and 7190984 KiB available on `/data`.
The streamed install began 2963 ms after boot readiness and returned `broken_pipe` after 3639 ms.
The SDK fell back from `pixel_9` and logged `hw.ramSize=96M` and `hw.cpu.ncore=2` in the AVD configuration.
The launch command passed `-memory 2048 -cores 4`. The job log does not report guest `MemTotal`.

To repeat the historical readiness comparison, select `boot_trial=B`, `memory_mb=2048`, `data_partition_mb=8192`, and `framework_readiness=true`.
For the control, dispatch the same revision with `framework_readiness=false` and the same boot and data settings.
Keep the readiness input the same across both conditions when comparing data partition sizes instead.

The Go trial starts the optional wait after observing `sys.boot_completed=1`, before metadata, storage probes, and APK installation.
Each sample rechecks `sys.boot_completed=1`, a single `system_server` PID, and a successful `pm path android` response on the original transport.
The trial requires three consecutive successful samples with the same PID. It waits five seconds between samples and allows up to three seconds per probe.
A failed sample clears the streak. A changed PID starts a new streak if every probe in the sample succeeds.
The readiness wait ends after 60 seconds, or sooner if the original transport or owned Emulator process cannot be verified.
A failed wait stops the normal trial before APK installation and retains the observations. Boot-only framework observation can continue for the rest of its 120-second window after a readiness timeout, while the original transport remains verified.
The job reports a readiness timeout separately from the observation result.

The job summary records `framework_ready`, `framework_wait_ms`, `framework_probe_attempts`, `framework_probe_failures`, and `system_server_pid_changed`.
The attempt and failure counts refer to readiness samples. Individual probe results and bounded raw output stay in private `framework-readiness.jsonl`.
The existing `boot_to_install_ms` metric includes framework wait time when installation starts.
The boot-only summary reports the observation status and elapsed time, sample count, observed `system_server` PID changes, and Package Manager response failures.
It counts unavailable PIDs and unobserved Package Manager probes separately. Sample logs report the numeric PID or `unavailable` when it could not be read.
Both boot-only observers schedule the first sample at boot completion and later samples at five-second offsets for 120 seconds.
They probe the PID and Package Manager concurrently with a three-second timeout per probe.
An unavailable PID preserves the last valid PID for the next comparison.
The main harness includes readiness samples in this schedule. Extra diagnostics can delay individual samples.
Both runners divide the observation window into 24 five-second intervals (`scheduled_samples`).
Each interval with a sample that started there and finished without interruption counts once toward `completed_samples`. The remaining intervals count toward `missed_samples`.
Repeated attempts in one interval cannot fill an earlier gap. A completed sample can still report a probe failure.
`sample_lag_ms` gives the longest delay between a scheduled start and the actual probe start.
`pm_probe_unobserved` counts interrupted or unattempted Package Manager probes within started samples. A probe timeout within an active window counts as a failure.

Take a bounded framework snapshot when a PID change is observed. The observation includes `MemTotal`, `MemAvailable`, `MemFree`, `SwapTotal`, and `SwapFree` in KiB, plus `some` and `full` memory pressure stall information (PSI) when available.
Probe `init.svc.zygote` and `init.svc.servicemanager`. Keep bounded kernel and system log captures private, and report fixed labels for recognized OOM, low-memory-killer, watchdog, and framework markers.
The trial samples memory and init service state before and after installation. After an install failure, it captures framework diagnostics and then observes recovery for up to 30 seconds.
The Go runner prints sanitized summaries for routine samples and PID changes. If a private evidence write fails, both Go trial paths report `evidence_save=failed` alongside the available measurements and preserve the original trial outcome.
An unavailable or invalid probe remains `unavailable`. These measurements can support comparison but do not establish that memory pressure caused a process exit.

Compare 2048 MB and 4096 MB with trial B, 8192 MB data partition, four cores, SwiftShader, the same Android 17 16 KB image, APK, streamed install, and readiness setting.
The RAM selection changes only `-memory`. Record the effective AVD profile and image details for every run.
The shared log excerpt for [run 48912149823](https://github.com/gkzz/droidctl/actions/runs/48912149823) reports a PID change during the 2048 MB readiness wait.
The wait passed in 30,880 ms, and the streamed install then failed with `broken_pipe`.

Use the same revision with `boot_trial=B`, `data_partition_mb=8192`, and `framework_readiness=true` for each dispatch.

| Condition | `memory_mb` | `boot_only` | `observe_framework` |
| --- | --- | --- | --- |
| Install comparison | 2048 | false | false |
| Install comparison | 4096 | false | false |
| APK-free control | 2048 | true | true |
| APK-free control | 4096 | true | true |

The APK-free observation window begins at `sys.boot_completed=1` and includes readiness samples.
Compare PID changes and Package Manager response failures between the controls. Compare memory measurements and install outcomes under the two RAM settings.
Keep Android reboot and other system image changes as separate experiments.

The pinned [maestro-playground boot script](https://github.com/gkzz/maestro-playground/blob/2798268c9468b14be320d7a1126c7cee7eaf3bc3/utils/setup/android/android-emulator.sh) reboots Android after setting the locale.
It then checks boot completion, the expected locale, and Package Manager. The boot animation property appears only in diagnostics.
The [AVD creation script](https://github.com/gkzz/maestro-playground/blob/2798268c9468b14be320d7a1126c7cee7eaf3bc3/utils/setup/android/android-avd.sh) passes the hardware profile to `avdmanager`.
The [maestro-playground Android Emulator setup action](https://github.com/gkzz/maestro-playground/blob/c7e71b5bed0962a2160d4b680f4f893c6a1e5932/.github/actions/setup-android-emulator/action.yml) calls separate SDK, AVD creation, and boot scripts.
The [original incident job](https://github.com/gkzz/maestro-playground/actions/runs/46159601678/job/141023719951) used `pixel_9` and omitted `-memory` and `-cores`.
Its log does not report `hw.ramSize` or guest `MemTotal`. The effective memory difference remains unknown.

### 4096 MB RAM trial and reboot comparison

The shared log excerpt for [run 48916513271](https://github.com/gkzz/droidctl/actions/runs/48916513271) confirms that the selected 4096 MB RAM appeared as 3.82 GiB in guest `MemTotal`.
`MemAvailable` was 2.89 GiB after boot, 3.01 GiB after the first PID change, and 2.72 GiB before readiness completed.
Other `MemAvailable` samples measured 2.66 GiB before installation, 3.27 GiB after the install failure, and 2.95 GiB after framework recovery.
The install-time sample reported no swap in use. Kernel OOM, a system_server OOM kill, and lmkd were unobserved. Memory PSI was unavailable.

The observed system_server PID sequence was `680`, `2050`, unavailable during the failure, then `3923` after recovery.
The first change was recorded 5.487 seconds after boot completion, readiness passed at 16.572 seconds, and installation began at 17.975 seconds.
The install failed with `broken_pipe` about 19.359 seconds after boot completion. Package Manager responded after recovery.
The recovery result is one successful sample and does not establish a stable framework.

The first PID change snapshot reported `watchdog=present`. The install failure snapshot reported `watchdog=unobserved`.
These labels do not identify a Watchdog kill or its cause. The current marker only establishes that matching Watchdog-related log text was present in the captured window.
The 4096 MB result lowers the priority of chronic guest RAM shortage. It does not rule out a short memory spike or pressure on the host.
Further RAM increases are not the next comparison.

Keep trial B, `memory_mb=4096`, `data_partition_mb=8192`, four cores, SwiftShader, the Android 17 16 KB image, and `framework_readiness=true` for the comparison.
Use `reboot_after_boot=false` for conditions A and B, then `true` for conditions C and D.
Conditions A and C run the APK and Maestro flow. Conditions B and D use boot-only observation for 120 seconds.

| Condition | `reboot_after_boot` | `boot_only` | `observe_framework` |
| --- | --- | --- | --- |
| A, no reboot with install | false | false | false |
| B, no reboot control | false | true | true |
| C, reboot with install | true | false | false |
| D, reboot control | true | true | true |

The `reboot_after_boot` workflow input defaults to false. Set `DROIDCTL_ANR_REBOOT_AFTER_BOOT=true` for local runs.
When enabled, the trial issues one `adb reboot` after the first `sys.boot_completed=1` observation and preserves userdata.
Both conditions use the existing Emulator launch options, including `-no-boot-anim`, and keep the guest's locale and animation settings.
The normal readiness loop and 60-second readiness limit apply after the selected boot completion. The optional 120-second boot-only observation also starts after that point.

Before reboot, verify the owned Emulator process, expected serial, original ADB server, and online transport ID.
After reboot, wait for that serial to return online and discover its current transport ID from the owned ADB server.
Verify the Emulator process and serial again, and require `/proc/sys/kernel/random/boot_id` to differ from the pre-reboot value before starting readiness.
The transport ID may stay the same or change. Continue only with the currently listed ID after validating it against the dedicated serial and online state.
If the process, serial, transport, or changed boot ID cannot be verified, stop the trial and keep the evidence already collected.
The trial records both boot IDs in private evidence and logs the transport IDs and available system_server PIDs before and after reboot.

### Watchdog evidence and limits

The trial starts bounded, continuous `logcat` capture for the `main`, `system`, `crash`, and `events` buffers as soon as the initial transport is online.
It starts a separate capture for the verified reboot transport. Each capture keeps up to 4 MiB of private logcat output, retaining the beginning and end if the limit is reached.
The trial makes a best-effort attempt to read `system_server_watchdog` from DropBox on the final verified transport, including after install failure and recovery observation.
The DropBox request allows up to 15 seconds and 1 MiB. A report can contain entries from either boot. Missing permission or an absent report is recorded as unavailable.

The public trial log uses allowlisted classifications for Watchdog evidence. It distinguishes related log messages, pre-timeout, full timeout, and messages that explicitly say Watchdog is killing the system process.
A Watchdog tag alone establishes only that a related message appeared. A full timeout requires an explicit timeout or kill marker.
The classifier reports `source=unavailable` if it finds no usable lines and `source=partial` if a read error or byte limit interrupts usable input.
Both runners mark usable continuous logs as partial when the capture writer drops data, even if the retained file fits the classifier limit.
The standalone control also marks usable evidence as partial when a logcat snapshot fails or exceeds its output limit.
It also classifies blocked handlers and monitors, system_server death, zygote restart, fatal Java exceptions, and native crashes.
Service and thread names are mapped to known categories. A marker describes evidence in a bounded capture and leaves causation unconfirmed.

The reboot comparison and Watchdog collection await Android emulator verification. The cause of the observed process changes remains unknown.

### Emulator startup comparison

Run each row on fresh runners several times before changing the image. The row labels are independent of `boot_trial`.
Use `boot_trial=B`, `system_image=android-17-16k`, `research_backend=go`, `framework_readiness=true`, `boot_only=false`, and `reboot_after_boot=false`.
Keep the same revision, image revision, AVD profile, APK, 4096 MB RAM, 8192 MB userdata, four cores and SwiftShader.

| Row | `delay_adb` | `boot_animation` | Extra startup flags |
| --- | --- | --- | --- |
| A | false | false | `-no-boot-anim` |
| B | true | false | `-no-boot-anim -delay-adb` |
| C | false | true | None |
| D | true | true | `-delay-adb` |

The workflow checks for `-delay-adb` in the installed emulator's help before requesting it.
Compare the first observed ADB device and boot completion times from launch, framework wait duration, observed PID changes, pre-install failures, `broken_pipe`, and installation outcome.
Delayed ADB access can hide early restarts. Treat missing samples as unknown. Record a skipped installation separately from a failed attempt.
Keep service registration checks separate from this experiment. If restarts persist, repeat the affected settings in the image and command-line controls below.

### Android image and runner comparisons

The shared log excerpt for [run 48919985250](https://github.com/gkzz/droidctl/actions/runs/48919985250) reports that the 4096 MB, 8192 MB userdata trial still failed during streamed install with `broken_pipe`.
Framework readiness passed 16.467 seconds after the selected boot completed. Installation failed 1.549 seconds after it began.
The trial rebooted Android once. The observed PID sequence was `1752` before reboot, `670` after reboot, `1879` 5.362 seconds later, unavailable during install failure, and `3726` after recovery.
The post-reboot readiness passed with PID `1879`. The install failure coincided with unavailable activity, package, and window services.
At install time, guest `MemTotal` was 3.82 GiB, `MemAvailable` was 2.64 GiB, `MemFree` was 1.54 GiB, swap use was zero, `/data` had 6.83 GiB available, and host AVD storage had 66.94 GiB available.
The supplied evidence reported `system_server_death=present` before install. It did not identify the process exit cause.

The Android Emulator 36.6.11 release notes set a 4 GB RAM floor for phone AVDs on API 37. The selected 4096 MB condition meets it.
The Android Emulator troubleshooting guide describes failures in Google applications and GMSCore on unpatched API 37 images. Its workaround is API 37 image revision 5 or later.
That issue does not establish the cause of this `system_server` failure. Record the installed system image revision and compare it with revision 5 before interpreting the result. [Emulator 36.6.11 release notes](https://developer.android.com/studio/releases/emulator), [API 37 troubleshooting](https://developer.android.com/studio/run/emulator-troubleshooting)
On x86_64, the 16 KB image emulates 16 KB alignment for applications while its kernel still runs in 4 KB mode. The comparison covers SDK image packages and their contents along with application page-size behavior. [Adding 16 KB Page Size to Android](https://android-developers.googleblog.com/2024/08/adding-16-kb-page-size-to-android.html)

The droidctl workflow defaults to `system-images;android-37.0;google_apis_ps16k;x86_64` and 4096 MB RAM and requires the `pixel_9` profile.
It uses the `ubuntu-24.04` runner and installs the current Emulator and Platform-Tools packages. It does not pin their versions.
Its emulator launch requests four cores, the selected RAM, SwiftShader, headless operation, disabled snapshots, and disabled boot animation.
In [run 48919985250](https://github.com/gkzz/droidctl/actions/runs/48919985250), the installed Emulator was 37.3.10.0, build 16970787. Platform-Tools was 37.0.3, build 16887417, with ADB 1.0.41.
The image package reported revision 7. The requested `pixel_9` profile was missing, so the action used the SDK default, configured at 320×640 and density 160.
The guest reported page size 16384 and fingerprint `google/sdk_gphone16k_x86_64/emu64xa16k:17/CE2A.260420.051.A3/16571990:userdebug/dev-keys`.
The [incident revision of maestro-playground](https://github.com/gkzz/maestro-playground/tree/2798268c9468b14be320d7a1126c7cee7eaf3bc3) selected the same Android 17 system image package.
It requested `ubuntu-latest`, `pixel_9`, and `swiftshader` and used command-line tools 22.0.
Its setup script also restarted adbd as root, rebooted to apply the locale, and disabled Android animation settings. These settings differ from the present droidctl research trial.
The historical evidence records Ubuntu 26.04.1, image revision 8, and Emulator download build 16970787. The Emulator runtime version, Platform-Tools version, and effective display and memory remain unknown for that incident.

Use `sdkmanager --list_installed`, `emulator -version`, and `adb version` to record the effective SDK tool versions for every run.
Also record the selected SDK package ID, its `Pkg.Revision`, `ro.build.id`, fingerprint, `ro.kernel.qemu`, `getconf PAGE_SIZE`, `wm size`, `wm density`, and actual AVD profile and hardware values.
Record the GitHub runner image version and the resolved hardware profile.

The SDK repository queried for the next comparison currently lists both Android 17 x86_64 packages at revision 8:
`system-images;android-37.0;google_apis_ps16k;x86_64` and `system-images;android-37.0;google_apis;x86_64`.
It also lists both Android 16 x86_64 packages at revision 7:
`system-images;android-36;google_apis_ps16k;x86_64` and `system-images;android-36;google_apis;x86_64`.
These are the current package mappings for the workflow conditions `android-17-16k`, `android-17-4k`, `android-16-16k`, and `android-16-4k`. [Android SDK system image repository](https://dl.google.com/android/repository/sys-img/google_apis/sys-img2-3.xml)
Record the package revision installed by each run. Repository revisions can change.
Run 48919985250 used Android 17 image revision 7.
Keep the RAM at 4096 MB, userdata at 8192 MB, four cores, profile, GPU, runner image, SDK tool versions, readiness setting, and APK binary fixed.
The API 37 package revision and build fingerprint can differ between image flavors. Treat the result as a system image comparison rather than attributing every difference to page size alone.

Run the following five conditions on the same revision and runner image.

| Condition | `system_image` | `research_backend` | APK install |
| --- | --- | --- | --- |
| A | `android-17-16k` | `go` | No, 120-second observation |
| B | `android-17-4k` | `go` | No, 120-second observation |
| C | `android-17-4k` | `go` | Yes |
| D | `android-16-16k` | `go` | Yes |
| E | `android-16-4k` | `go` | Yes |

Start with the independent 16 KB control, then its 4 KB counterpart. Use conditions A and B for the corresponding Go harness runs.
Run A and B with `boot_only=true`, framework readiness enabled, and the 120-second framework observation enabled.
Compare PID changes, Package Manager probe failures, service availability, system_server death markers, and available memory measurements.
Then run condition C with the same Android 17 4 KB image. Conditions D and E are a later API 36 comparison if the first results point to an API or image dependency.
Build the incident APK for install conditions C, D, and E. Record its SHA-256 and compare the values. Matching hashes confirm that the same binary was tested.

The `adb-cli` research backend runs the independent command-line boot-only comparison without the Go harness readiness loop.
Use it only with `boot_only=true`, `observe_framework=true`, and `reboot_after_boot=false`.
Keep `boot_trial=B`, `memory_mb=4096`, and `data_partition_mb=8192`.
It uses the same Ubuntu 24.04 runner and SDK setup, but independently starts and observes the Emulator with the official CLI.
Its 120-second polling starts from `sys.boot_completed=1`. Do not treat its framework readiness result as a Go harness measurement.

### Pixel 9 comparison results

The [strict profile trial](https://github.com/gkzz/droidctl/actions/runs/48970056392) failed during AVD creation because the runner lacked `pixel_9`.
[Run 48970697892](https://github.com/gkzz/droidctl/actions/runs/48970697892) reported Command-line Tools 12.0 in `latest` and listed Pixel 9 after installing 22.0.
The SDK default used 320×640 at 160 dpi. Pixel 9 used 1080×2424 at 420 dpi.

The 120-second boot-only trials used four cores, 4096 MB RAM, 8192 MB userdata, SwiftShader and no explicit reboot.
The counts cover sampled PID transitions and failed Package Manager probes.

| Image | Profile and runner | PID changes | PM failures |
| --- | --- | --- | --- |
| [Android 17, 4 KB](https://github.com/gkzz/droidctl/actions/runs/48965675708) | SDK default, Go | 6 | 3 |
| [Android 17, 4 KB](https://github.com/gkzz/droidctl/actions/runs/48968598211) | SDK default, adb CLI | 10 | 4 |
| [Android 17, 16 KB](https://github.com/gkzz/droidctl/actions/runs/48965695347) | SDK default, Go | 8 | 2 |
| [Android 16, 4 KB](https://github.com/gkzz/droidctl/actions/runs/48966319912) | SDK default, Go | 0 | 0 |
| [Android 16, 16 KB](https://github.com/gkzz/droidctl/actions/runs/48966951230) | SDK default, Go | 0 | 0 |
| [Android 17, 4 KB](https://github.com/gkzz/droidctl/actions/runs/48970697892) | Pixel 9, Go | 0 | 0 |

The [Android 16 default-profile flow](https://github.com/gkzz/droidctl/actions/runs/48968583396) failed screenshot comparison.
With Pixel 9, [Android 16, 4 KB](https://github.com/gkzz/droidctl/actions/runs/48970635859/attempts/2) and [Android 17, 16 KB](https://github.com/gkzz/droidctl/actions/runs/48971470467) both installed the APK and returned Maestro exit code 0.
Both reported `en-US` as the product locale. The builds were `BE2A.250530.026.F3` and `CE2A.260420.051.A3`, respectively.
Each passed three consecutive readiness checks with a stable PID. These E2E runs sampled readiness before installation and did not measure 120 seconds of stability.
The tools and profile changed together. The runs leave the specific cause of the PID changes open.

### Trial E guest reboot comparison

Seven Pixel 9 trials used droidctl commit `4776d1d2a692` and maestro-playground commit `2798268c9468`.
They used the Android 17 Google APIs x86-64 image with 16 KB pages (revision 8), build `CE2A.260420.051.A3`, and product locale `en-US`.
All used Emulator 37.3.10, Platform-Tools 37.0.3, Maestro 2.12.1, the default Trial E RAM setting, and 8192 MB of userdata.
All passed framework readiness and APK installation. Each run built its own APK and recorded a distinct SHA-256 digest.
All APKs passed the 16 KB ZIP and x86-64 ELF alignment checks.

| Guest reboot | Maestro result | Runs |
| --- | --- | --- |
| One reboot | 3 passed, 1 failed | Passed [48979254389](https://github.com/gkzz/droidctl/actions/runs/48979254389), [48979260156](https://github.com/gkzz/droidctl/actions/runs/48979260156), [48979265932](https://github.com/gkzz/droidctl/actions/runs/48979265932). Failed [48974778592](https://github.com/gkzz/droidctl/actions/runs/48974778592). |
| No reboot | 3 passed | [48979251476](https://github.com/gkzz/droidctl/actions/runs/48979251476), [48979257450](https://github.com/gkzz/droidctl/actions/runs/48979257450), [48979262963](https://github.com/gkzz/droidctl/actions/runs/48979262963) |

The failed run returned Maestro exit code 1 with `maestro_failure=input_keyboard_not_found`.
Its post-flow hierarchy reported `pixel_launcher_anr=no_match`. The screen at the time of the failed action remains unknown.
All seven runs reported `am_anr=present`, and the published summaries leave the affected process unidentified.
The failed run saved a screenshot, hierarchy, and logcat on the runner. No downloadable artifacts remained for review.
These runs leave the effect of a guest reboot on the Maestro failure undetermined.

[Issue #21](https://github.com/gkzz/droidctl/issues/21) tracks capturing reviewable evidence near the failed action, identifying the dialog, and verifying its disappearance after manual dismissal.

### Post-review trials on `2ea8218`

The [Go runner](https://github.com/gkzz/droidctl/actions/runs/49053248761) and [ADB CLI control](https://github.com/gkzz/droidctl/actions/runs/49053251364) passed their boot-only trials.
Both used the Pixel 9 profile, Android 17 Google APIs x86-64 with 16 KB pages, Trial B, 4096 MB RAM, and 8192 MB userdata.
Both skipped the readiness gate and guest reboot. Each recorded 24 samples, zero PID changes, zero missing PIDs, and zero Package Manager failures.
The control confirmed 16384-byte pages and a 120-second observation. The reviewed log excerpts did not establish the guest build and locale.
These runs predate the interval coverage metrics and capture truncation changes. They cannot establish identical sampling density.
A separate [Trial E run](https://github.com/gkzz/droidctl/actions/runs/49053254125) passed with one guest reboot and default RAM. It reported build `CE2A.260420.051.A3`, product locale `en-US`, and 16384-byte pages.

### Observation coverage on `a4eba21`

The [Go runner](https://github.com/gkzz/droidctl/actions/runs/49054526326) and [ADB CLI control](https://github.com/gkzz/droidctl/actions/runs/49054528751) passed with the same Trial B inputs and verified 16384-byte pages.
Both covered all 24 intervals with zero PID changes, missing PIDs, failed Package Manager probes, or interrupted Package Manager probes.
The longest start delay was 3 ms for Go and 103 ms for the control.
Go reported build `CE2A.260420.051.A3`, product locale `en-US`, and a 1080 × 2424 display at 420 dpi. The reviewed control log did not establish its guest build or locale.
The control classified its final Watchdog evidence as `source=partial`. It found no full timeout marker in the available data. These runs predate the metadata validation changes.

### Independent command-line reproduction

Use `research_backend=adb-cli` to check whether process changes occur without the main research harness.
The Go control command runs on the same Ubuntu 24.04 host with the same SDK-created AVD profile and system image.
It starts and observes the Emulator through the official CLI and uses its own ADB polling loop.
The workflow builds the control separately and allows 17 minutes for execution. This leaves two minutes beyond the 15-minute trial deadline for final diagnostics and cleanup.
The control reports `completed` only after the full window. A shorter window reports `incomplete`, cancellation reports `interrupted`, and transport loss reports `transport_lost`.
Each unfinished observation returns a nonzero status. A completed observation can still record PID changes and Package Manager failures.
The control requires a verified match between the guest page size and the requested size. A missing or mismatched value changes a successful status to 2 and preserves any earlier failure.
Cancellation interrupts ADB startup, device discovery, and boot polling, including the delay between attempts. The control exits with status 130 after cleanup.
The backend records SDK package and tool metadata, AVD configuration, and guest build, page size, display, and memory values. The boot ID stays in private evidence.
It starts private bounded logcat capture before boot completion and polls PID and Package Manager response for 120 seconds without installing an APK.
If this backend reproduces process changes, that run does not require APK installation or the Go harness. The observation does not identify whether Android, Emulator, or host caused the failure.

To run locally, prepare a fresh dedicated AVD with the selected SDK image and set `disk.dataPartition.size=8192M`.
Run from the repository root on a Linux x86-64 host with KVM, the mise Go toolchain, and the Android SDK.
Set `ANDROID_HOME` and `ANDROID_AVD_HOME` before running the command.
Use an absolute path for a new evidence directory in a private parent.

```sh
mise exec -- go build -o /absolute/private/path/to/anr-framework-control ./cmd/anr-framework-control

IMAGE='system-images;android-37.0;google_apis_ps16k;x86_64' \
DROIDCTL_ANR_EXPECTED_PAGE_SIZE=16384 \
DROIDCTL_ANR_AVD=droidctl-pixel-launcher-anr \
DROIDCTL_ANR_EVIDENCE=/absolute/private/path/to/new-evidence \
  /absolute/private/path/to/anr-framework-control
```

### Preserve event logs around PID changes

The 4 MiB continuous logcat captures from [run 48919985250](https://github.com/gkzz/droidctl/actions/runs/48919985250) reached their size limits.
The current collector retains the first 2 MiB and a rolling 2 MiB tail, with a separator where the middle was discarded.
This keeps boot-start evidence and recent events. A PID change in the omitted middle can still lack adjacent context.

The Go backend retains a separate 1 MiB capture for process and failure markers, including `am_proc_died`, `am_crash`, `am_anr`, Watchdog, and fatal crash messages.
It records logcat and host observation timestamps in UTC, and preserves recent private log excerpts at PID change detection and after diagnostics.
Published classifications include fixed labels and validated system_server PIDs and times when those fields are available. Source messages stay private.

The DropBox result for run 48919985250 was `unavailable`. The updated Go backend distinguishes timeout, command failure, permission denial, no report, and a report that exceeds the capture limit.
DropBox output can include content from more than one boot. Classify entries with the same allowlist and keep their raw text only in private evidence.

The run reports `system_server_death=present` as a matching log marker. It does not prove that Watchdog caused the death.
Report Watchdog related logs, pre-timeout, full-timeout, system-process kill messages, blocked handlers or monitors, fatal Java, and native crash findings as separate labels.
The cause remains unconfirmed until the captured records identify an event that explains the observed PID transition.

### Local reproduction and raw evidence

Use a dedicated Linux x86-64 host with KVM, the Android SDK image, and the pinned incident checkout.
Install Maestro 2.12.1 and run `make build-demo-app` in that checkout before running the Go trial.
The trial installs the prebuilt APK on its own AVD and requires a checkout without `local/android.env`.
The local trial keeps raw ADB captures in the evidence directory and Maestro-generated debug artifacts in its separate `maestro-artifacts` subdirectory.
Use a new evidence path under an owner-only parent directory. The test creates the evidence directory with owner-only permissions and fails if it already exists.
It also stops its owned ADB server and emulator process groups after failures or timeouts.

Run this command from the droidctl repository root with SDK tools on `PATH` and the AVD home exported.
Replace both paths with absolute paths on the local host.

```sh
DROIDCTL_ANR_AVD=droidctl-pixel-launcher-anr \
DROIDCTL_MAESTRO_CHECKOUT=/absolute/path/to/maestro-incident \
DROIDCTL_ANR_EVIDENCE=/absolute/private/path/to/new-evidence \
  mise exec -- go test ./internal/adb -run '^TestPixelLauncherANRTrial$' -count=1 -v -timeout 27m
```

For a local boot-only trial, set `DROIDCTL_ANR_BOOT_ONLY=true` and omit `DROIDCTL_MAESTRO_CHECKOUT`.
Set `DROIDCTL_ANR_FRAMEWORK_READINESS=true` to enable the framework wait in either mode. Local runs skip it when this variable is unset.
Set `DROIDCTL_ANR_MEMORY_MB` to `2048` or `4096` to override only the RAM value. Leave it unset to use the boot trial setting.
Set `DROIDCTL_ANR_OBSERVE_FRAMEWORK=true` to observe framework health for up to 120 seconds in boot-only mode. Use `-timeout 14m` or longer for this mode.
Set `DROIDCTL_ANR_REBOOT_AFTER_BOOT=true` to request one userdata-preserving Android reboot after initial boot completion.
Use `-timeout 31m` for the full reboot trial or `-timeout 18m` when combining reboot and boot-only observation.
Set `DROIDCTL_ANR_BOOT_TRIAL` to select A through E. An unset value selects A.
Use a fresh dedicated AVD for each comparison, including trials that wipe its data.
For the local 8192 MB comparison, set `disk.dataPartition.size=8192M` once in the new AVD's `config.ini` before the first boot and set `DROIDCTL_ANR_BOOT_TRIAL=B`.

Device verification for these changes is pending. The observed dialog XML, sanitized fixtures, and manual dismissal results also remain pending.

## Local reproduction procedure

These steps and command examples await device validation.

| Mode | Purpose |
| --- | --- |
| Headless dedicated AVD with `-no-window` | Reproduce the original CI failure |
| Dedicated AVD with a GUI | Reproduce the dialog in a separate GUI trial before manual dismissal. Record removal of `-no-window` and other configuration differences. |
| Headless dedicated AVD with operator-issued ADB input | Candidate for manual dismissal when an operator can inspect fresh evidence and explicitly target the isolated AVD |

1. Start in a disposable Linux x86-64 host or VM with emulator acceleration. Check out the incident commit. Follow the pinned workflow's mise and JDK setup, Android CLI installer, and Flutter installer. Confirm Maestro 2.12.1.
2. Set `API_LEVEL=37.0`, `TARGET=google_apis_ps16k`, `ARCH=x86_64`, `COMPILE_SDK=36`, and `NDK_VERSION=28.2.13676358` before `make setup-android-sdk`. Use verified copies of the historical image revision and Emulator build when available. Record any different or unconfirmed revision, CPU architecture, or Emulator build as a comparison.
3. Set up the owned ADB endpoint and export `ADB_SERVER_SOCKET` before running the boot helper. Use a dedicated AVD home and reserve the emulator ports for this run. Create and boot the Pixel 9 AVD with the historical options and `E2E_LOCALE=en`. The upstream helper restarts adbd and reboots Android to apply the locale, so use it only on the dedicated AVD.
4. Before installing the demo app, set `ADB_SERVER_SOCKET` and `ANDROID_EMULATOR_SERIAL` in `local/android.env` and export `ANDROID_SERIAL` with that same serial. Confirm the dedicated AVD is online and is the only target on the owned endpoint. The pinned installer uses `adb install` without `-s`, and the Maestro task omits a device selector.
   Run `make build-demo-app` and `make install-android-apps` from the incident checkout. Set `ANDROID_VERSION=17`, `E2E_LOCALE=en`, `E2E_FLOW=unicode`, and `E2E_REQUIRE_SCREENSHOT_BASELINE=true`.
   Run the first attempt once per fresh boot using `mise run maestro:test-android` directly. The historical wrapper retried once on a `deviceInfo` disconnect. If testing that branch separately, save both attempt directories and both exit codes.
5. Limit the investigation to three fresh-boot trials. Use bounded boot and flow deadlines that leave time for evidence capture and process cleanup.
6. Record per trial the tool builds, image revision and fingerprint, host and guest CPU and RAM, display, locale, Launcher package and version, AVD name, endpoint, logs, exit code, and outcome. Count a match when the first `Input/Keyboard` action fails with the visible Pixel Launcher ANR over the demo app. Record other dialogs, absent dialogs, and incomplete observations separately. Label induced cases separately.
7. Save the first flow exit code and Maestro debug artifacts separately from raw ADB captures in a private directory. Preserve them before any manual inspection or recovery.
8. On completion, timeout, or cancellation, keep complete evidence already saved and record missing captures. Close only the emulator and ADB server owned by the run, then remove its temporary resources.
9. Keep the original captures private through review. For authorized sanitized uploads after cleanup, choose and record a retention period that covers review under the repository's retention policy.

## Evidence and manual verification

Use an owner-only local directory. Record capture start and end times in UTC and mark each file with the trial and phase.
Capture a screenshot first, then a fresh hierarchy and bounded logcat. Collect metadata before the trial where possible.
A screenshot and hierarchy are sequential observations, so record discrepancies in foreground state.
For each research ADB invocation below, export the owned `ADB_SERVER_SOCKET` and pass `-s "$ANDROID_EMULATOR_SERIAL"` after `adb`.
Confirm both values before each capture or input and stop if the target is uncertain.

| Artifact | Proposed collection on the dedicated endpoint and serial |
| --- | --- |
| Screenshot | `adb exec-out screencap -p`, with a 32 MiB limit and PNG validation |
| Hierarchy | `uiautomator dump` to a unique device path, then retrieve and validate the complete XML, with a 4 MiB limit |
| Logcat | `adb logcat -d -t 2000`, with an 8 MiB limit and no buffer clear |

Apply the [diagnostics limits](../specs/diagnostics.md) to each step, including the 15-second timeout.
Stop capture on transport uncertainty. Clean up the unique remote XML only if the original target is still available.
Record cleanup errors alongside the original result.

Within one fresh hierarchy, check the dialog subtree for the reported title and control IDs.
Record package, text, class, enabled and clickable attributes, and bounds.
Check whether the actionable node is the ID-bearing node or an ancestor.
Corroborate the affected package with the Launcher identity and contemporaneous ANR evidence when available.
The dialog's owning package may differ from the affected app. Shared framework IDs and localized labels require app-specific corroboration.

### Manual dismissal and outcome

Reserve the AVD for one operator and pause other automation. Before input, recheck the target, foreground, and dialog in a fresh hierarchy and screenshot.
Require a unique dialog, evidence of the affected app, and one visible, enabled, clickable Close app control with valid bounds on the expected display.
Record the foreground context expected after dismissal before sending input.
Save the exact revalidated XML and stop if the target changed or evidence could not be saved.

- **GUI:** Click Close app once in the dedicated emulator window after confirming it matches the saved observation.
- **Headless:** Proceed only when an operator can confirm the same dialog and control from fresh evidence on the dedicated endpoint and serial. The operator may issue one `adb shell input tap` using its revalidated bounds. Skip input if observation or targeting is uncertain.
- Use coordinates only from the current revalidated hierarchy. Leave uncertain input unverified and skip any repeat action. Save a fresh hierarchy and screenshot after input if the original target can still be confirmed.

| Post-action observation | Research outcome |
| --- | --- |
| Target absent and expected foreground context confirmed in saved fresh evidence | Dialog disappearance confirmed |
| Same target dialog and context confirmed in saved fresh evidence | Dialog remains |
| Another ANR, dialog, or unexpected foreground window | Record what appeared. Target outcome unverified. |
| Possible backgrounding or locked screen | Unverified |
| Missing, malformed, stale, or ambiguous hierarchy | Unverified |
| Required post-action evidence could not be saved, or input delivery is uncertain | Unverified |

Record dialog disappearance, Launcher usability, and the outcome of any later E2E run independently. Preserve the initial E2E failure.

The manual procedure records what an operator could establish. The [product dismissal contract](../specs/anr.md#dismissal) requires same-transport revalidation and publication of the exact pre-action XML.
It allows one tap and caps host processing at one second from receipt of the last XML byte to tap dispatch, including cleanup and evidence publication.
It requires up to three fresh observations at least 250 ms apart within 10 seconds and the command deadline.
A product outcome requires saved fresh evidence. Record the times of capture, XML receipt, operator confirmation, input, and each post-action observation.
Use those measurements to assess the product timing limits. A successful manual trial leaves the one-second dispatch budget and transport continuity to separate validation.

### Evidence provenance and fixtures

| Source | Role |
| --- | --- |
| Historical screenshot | Direct visual observation of the dialog over the demo app |
| Historical CI log | Direct record of the run, installation, and failed flow step |
| Upstream Maestro hierarchy metadata | Reported IDs: `android:id/alertTitle`, `android:id/aerr_close`, and `android:id/aerr_wait` |
| [PR #85 Maestro JSON](#second-incident-on-the-unicode-retry) | Direct observation of the retry dialog and controls, checked against the corresponding screenshot |
| Observed ADB hierarchy XML | Pending capture. The reported IDs have yet to be verified with `uiautomator dump`. |
| Synthetic fixture | Generated parser input, including deliberately malformed XML |
| Static source analysis | Pinned workflow and scripts explain setup and retry behavior |
| Unverified hypothesis | A candidate interpretation of source or UI structure awaiting device evidence |

Save sanitized copies under `testdata/anr/pixel-launcher/` once captured.
Keep sanitized fixtures distinct from raw captures. Record capture time, source revision, environment, trial and phase, and redactions with each fixture.
Review logs, screenshots, and XML for account data, secrets, and device identifiers before sharing.
Recovery profile verification requires evidence from a documented emulator run.

## Design handoff

- **Diagnostics** should preserve all complete artifacts when another capture fails. Record per-artifact status, timing, relative path, and bounded errors. Keep environment and trial provenance alongside the evidence. Use the proposed [manifest](../specs/diagnostics.md#collection-result) as the implementation contract.
- **Detection** should report positive when usable evidence identifies a visible ANR. An adequate observation with no visible ANR supports a negative result. Incomplete, malformed, stale, or ambiguous evidence supports an indeterminate result. Test unrelated ANRs, similar dialogs, and ambiguous controls before using a Pixel Launcher profile.
- **Dismissal** requires an explicit serial, exclusive use, and publication of the revalidated pre-action hierarchy. Require one unique supported control and one action, then use fresh evidence to verify the post-action context. Preserve an unverified result when delivery or observation is uncertain. See the [dismissal contract](../specs/anr.md#dismissal).
- **Device session** must bind screenshots, hierarchy dump and transfer, logcat, revalidation, input, verification, and remote cleanup to the original server and transport. Stop on loss or uncertainty and preserve evidence already saved. [Issue #15](https://github.com/gkzz/droidctl/issues/15) remains the gate. These incident findings provide no transport continuity verification.
