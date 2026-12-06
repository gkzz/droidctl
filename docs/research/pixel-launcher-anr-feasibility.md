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
The [artifact](https://github.com/gkzz/maestro-playground/actions/runs/46159601678/artifacts/15269550505) upload appears in the job log, but its API lookup returned HTTP 404.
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

## Reproduction procedure for a dedicated host

This procedure is pending device validation.

1. Use an exclusive Linux x86-64 host or VM with working emulator acceleration to match the original image. A macOS host with a different image or architecture is a comparison. Record host and guest CPU, RAM, display, accelerator, emulator and Platform-Tools builds, image package and revision, fingerprint, effective UI locale, Launcher package and version, and ADB endpoint.
2. Create a dedicated Pixel 9 AVD with the historical image and boot options above. Set English (United States). Keep the SDK, AVD state, and ADB endpoint private to the run. Use the upstream setup only in a disposable host where its default socket and ports belong to the experiment. Confirm the dedicated AVD name and explicitly selected serial before device interaction.
3. From a checkout at the incident commit, follow the workflow's SDK and Flutter setup, build and install the demo app, and run the `unicode` flow with Maestro 2.12.1. Use the workflow's English locale and screenshot-baseline settings. Run the flow once per fresh boot, with up to three trials and the upstream 45-minute budget per trial. Preserve the initial test result.
4. Count a match when the initial `Input/Keyboard` step fails with the visible Pixel Launcher ANR over the demo app. Record no matching dialog, other failures, and incomplete observations separately. Record the point at which the dialog first appeared if known. Keep induced ANRs and alternate images separate from natural reproductions.
5. On a match, keep the AVD running. Capture the evidence below before interacting with the dialog. End the run by closing only the dedicated emulator and its owned ADB server. Remove only temporary files created for the experiment.

## Evidence and manual verification

Use an owner-only local directory. Record capture start and end times in UTC and mark each file with the trial and phase.
Capture a screenshot first, then a fresh hierarchy and bounded logcat. Collect metadata before the trial where possible.
A screenshot and hierarchy are sequential observations, so record discrepancies in foreground state.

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

Save pre-action evidence and recheck the foreground dialog and its unique, enabled, clickable Close app control.
If the hierarchy and visible dialog agree on the target and the pre-action evidence is saved, click Close app once using the dedicated emulator UI.
Collect a fresh hierarchy and screenshot immediately afterward.

| Post-action observation | Research outcome |
| --- | --- |
| Target absent, expected foreground context visible | Dialog disappearance confirmed |
| Same target dialog and context still visible | Dialog remains |
| Different dialog visible | Record separate dialog and report the target outcome as unverified if its context cannot be established |
| Missing, invalid, stale, or ambiguous evidence | Unverified |

Record Launcher usability and the demo app's state separately from disappearance.
If a later manual flow run is needed, label it separately and preserve the original failure.

Save sanitized copies under `testdata/anr/pixel-launcher/` once captured.
Include positive, post-dismissal, and normal snapshots with provenance and any redactions documented.
Keep malformed XML and missing-evidence test inputs labeled as synthetic when created for parser tests.
Keep raw logs and screenshots local and review any proposed fixture for account data, secrets, and device identifiers.

## Design handoff

- **Diagnostics** should preserve all complete artifacts when another capture fails. Record per-artifact status, timing, relative path, and bounded errors. Keep environment and trial provenance alongside the evidence. Use the proposed [manifest](../specs/diagnostics.md#collection-result) as the implementation contract.
- **Detection** should report positive when usable evidence identifies a visible ANR. An adequate observation with no visible ANR supports a negative result. Incomplete, malformed, stale, or ambiguous evidence supports an indeterminate result. Test unrelated ANRs, similar dialogs, and ambiguous controls before using a Pixel Launcher profile.
- **Dismissal** requires an explicit serial, exclusive use, and publication of the revalidated pre-action hierarchy. Require one unique supported control and one action, then use fresh evidence to verify the post-action context. Preserve an unverified result when delivery or observation is uncertain. See the [dismissal contract](../specs/anr.md#dismissal).
- **Device session** must bind screenshots, hierarchy dump and transfer, logcat, revalidation, input, verification, and remote cleanup to the original server and transport. Stop on loss or uncertainty and preserve evidence already saved. [Issue #15](https://github.com/gkzz/droidctl/issues/15) remains the gate. These incident findings provide no transport continuity verification.
