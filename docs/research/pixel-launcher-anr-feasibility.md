# Pixel Launcher ANR recovery feasibility

[Issue #21](https://github.com/gkzz/droidctl/issues/21) tracks this investigation.
The original CI failure and its visible dialog are confirmed.
Reproduction, XML-based identification, and manual dismissal await a dedicated AVD on a supported host.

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

## Available environment and results

The local host ran Linux x86-64 under WSL2, with 8 logical CPUs and 7.6 GiB of visible memory.
`adb version` reported Platform-Tools 37.0.1, build `15733141`.
The Linux SDK lacked the Emulator and system image directories. The host exposed no `/dev/kvm`.
A Windows Emulator executable was present on the mounted Windows SDK. This investigation left it and existing ADB servers untouched.
A macOS device-validation host was unavailable. droidctl CI runs host checks on Linux and macOS.

| Check | Result |
| --- | --- |
| Natural reproduction | Zero attempts on a supported isolated AVD |
| Induced ANR | Zero attempts |
| Evidence | Historical screenshot inspected locally. No new device screenshot, hierarchy, or logcat. |
| Manual dismissal | Unverified. No input sent. |
| Fresh verification | Unverified. No post-action hierarchy or screenshot. |
| Fixtures | Pending sanitized device captures. Historical evidence remains linked upstream. |

## Workflow and local evidence

The [Pixel Launcher ANR research workflow](../../.github/workflows/pixel-launcher-anr.yml) runs one headless trial per manual dispatch on GitHub-hosted Ubuntu x86-64.
It reuses the transport workflow's host and SDK setup and the Go research Emulator launcher.
The job records the installed tools, image revision, and AVD hardware settings.
It checks whether the SDK lists `pixel_9` and records any fallback to the default profile.
The research ADB server uses loopback port 5037 so Maestro can discover the dedicated emulator.

The job builds the incident checkout's demo app and runs its original Unicode task once with Maestro 2.12.1.
Before launching the emulator, the job checks the built APK for 16 KB ZIP and x86-64 ELF load alignment.
The alignment results are diagnostic and the job continues to the install attempt.
The job log retains the Android build fingerprint and ID, locale properties, display size and density, and effective resource configuration from `am get-config`.
Metadata probes record a command's exit status and mark a failed value as `unavailable`. The trial continues collecting the other values.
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
It reports userdata file length and, when `qemu-img` and `jq` are available, virtual capacity. File length alone cannot establish the guest capacity.
The install log classifier keeps the existing `no_space` label and reports `storage_signal` for recognized messages.
`enospc` identifies ENOSPC or a message that says the device ran out of space. `allocation` identifies known [AOSP install-volume rejection messages](https://github.com/aosp-mirror/platform_frameworks_base/blob/main/core/java/com/android/internal/content/InstallLocationUtils.java).
`both` means the log contains both signals, and `unknown` means neither pattern matched. StorageManager allocatable bytes require a separate measurement.
The Package Manager probe records `responded` when `pm path android` returns a package path.
The trial returns the original install exit status.
The flow receives `E2E_LOCALE=en`. Android keeps the fresh image's default locale, which may differ from the historical locale.
The workflow uses the runner's JDK 17 and current SDK packages. Treat image revision, Emulator build, hardware profile, and locale differences as comparison conditions.

The workflow has a 45-minute ceiling. The Go trial stops after 25 minutes and reserves up to 40 seconds before its test deadline for cleanup.
Setup, boot, Maestro, and ADB evidence capture also have individual time limits.
The Go trial owns the ADB server and emulator process groups and stops them during test cleanup, including test failures.
The shell runner bounds Maestro and each ADB capture, preserves the first Maestro exit code, and continues collecting after a flow failure.
The GitHub Step Summary includes metadata completeness, APK installation status, the Maestro exit code, and evidence availability.
The trial records ANR assessment as `not assessed` because the collected evidence requires review.
GitHub-hosted runner storage is temporary. Raw captures and Maestro debug artifacts disappear when the job ends.
If ANR appears only in CI, its details cannot be recovered from that run. Use the local procedure below to save raw evidence.

### Boot timeout investigation

The run at `ff77390` saw `emulator-5554 offline` and reached the 10-minute boot deadline before APK installation.
The GPU backend, CPU and RAM allocation, and data wipe are comparison variables. The cause remains open.

Select `boot_only` to skip the incident checkout, APK build, and Maestro setup.
Both modes use the same boot gate. The owned transport must report `device` and return `sys.boot_completed=1`.
`memory_mb` selects `default`, `2048`, or `4096`. `default` uses the selected boot trial's RAM setting. A numeric choice overrides only the Emulator `-memory` value.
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

A uses the launch flags from the successful transport experiment. The ANR workflow keeps its own AVD profile selection and uses a fresh AVD per dispatch.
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

Run the full trial with `boot_trial=B`, `data_partition_mb=8192`, and `framework_readiness=true`.
The workflow uses these defaults for the 2048 MB RAM and 8192 MB data partition comparison.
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
Take a bounded framework snapshot when a PID change is observed. The observation includes `MemTotal`, `MemAvailable`, `MemFree`, `SwapTotal`, and `SwapFree` in KiB, plus `some` and `full` memory pressure stall information (PSI) when available.
Probe `init.svc.zygote` and `init.svc.servicemanager`. Keep bounded kernel and system log captures private, and report fixed labels for recognized OOM, low-memory-killer, watchdog, and framework markers.
The trial samples memory and init service state before and after installation. After an install failure, it captures framework diagnostics and then observes recovery for up to 30 seconds.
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
It also classifies blocked handlers and monitors, system_server death, zygote restart, fatal Java exceptions, and native crashes.
Service and thread names are mapped to known categories. A marker describes evidence in a bounded capture and leaves causation unconfirmed.

The reboot comparison and Watchdog collection await Android emulator verification. The cause of the observed process changes remains unknown.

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
