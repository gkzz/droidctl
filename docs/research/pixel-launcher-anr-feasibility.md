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

## Dedicated host plan

The first candidate is a `workflow_dispatch` research workflow on a GitHub-hosted Ubuntu x86-64 runner, separate from regular PR CI.
The original job used a hosted runner. GitHub documents Android hardware acceleration on hosted Linux.
Verify the selected runner and SDK in the research job. [GitHub-hosted runners reference](https://docs.github.com/en/actions/reference/runners/github-hosted-runners#supported-runners-and-hardware-resources)
The original job enabled KVM before starting the emulator.

The [ADB emulator research workflow](adb-transport-continuity.md#dedicated-linux-emulator-workflow) uses the original image package with the default AVD hardware profile.
It records the installed image revision, tool builds, and AVD settings.
Use its boot results to confirm the runner and SDK setup for a later ANR trial.
The Maestro flow, effective UI locale, and ANR reproduction await that dedicated trial.

| Host | Role |
| --- | --- |
| GitHub-hosted Ubuntu x86-64 | First candidate for matching the original headless CI setup |
| Dedicated Linux x86-64 host or VM with KVM | Alternative for a matching setup or a GUI trial with a desktop session |
| Supported macOS host | Comparison when the host, image, or emulator build differs |
| Windows Emulator | Reference only, outside v0.1.0 support |

Before allocating trials, verify KVM access, emulator acceleration, and availability of the exact SDK image and emulator build.
Check which pinned upstream setup steps can be reused on a disposable runner.
Confirm that the server endpoint, emulator ports, and AVD belong to that job alone.
Plan how an operator can inspect fresh headless evidence and explicitly approve one action within the job.
Set boot, trial, and job limits and estimate runner time before enabling the workflow.
Keep raw evidence private and review sanitized copies before any artifact upload.
Track this environment work in [#21](https://github.com/gkzz/droidctl/issues/21).

## Reproduction procedure for a dedicated host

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
5. Limit the investigation to three fresh-boot trials. The historical 45-minute timeout covered the entire CI job. Set a separate research job budget that reserves time for evidence and cleanup, with bounded boot and flow execution.
6. Record per trial the tool builds, image revision and fingerprint, host and guest CPU and RAM, display, locale, Launcher package and version, AVD name, endpoint, logs, exit code, and outcome. Count a match when the first `Input/Keyboard` action fails with the visible Pixel Launcher ANR over the demo app. Record other dialogs, absent dialogs, and incomplete observations separately. Label induced cases separately.
7. Save the first exit code, logs, and Maestro output in a private directory before retrying or attempting recovery. The pinned workflow always stops the emulator before artifact upload. Reuse its setup steps and defer shutdown until live capture, manual verification, and post-action capture finish.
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
