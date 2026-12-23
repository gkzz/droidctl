# ANR detection and recovery

Status: Proposed for v0.1.0

ANR means “application not responding.” Android can raise ANRs without displaying a dialog. `anr detect` examines the current foreground UI and reports `detected`, `not_detected`, or `indeterminate`. Report `indeterminate` when the hierarchy is missing, invalid, or insufficient to assess the visible UI. Detection can recognize an ANR outside the recovery profile.

## Offline XML classification

The internal `DetectXML` function examines one UI Automator XML document supplied by the caller.
It assumes the caller captured the foreground UI. It cannot verify freshness or window focus.
Device capture and the public command remain proposed.

| Result | Evidence |
| --- | --- |
| `detected` | One Android parent panel contains a unique ANR title, Close control and Wait control. All four nodes belong to the same package. |
| `not_detected` | A usable hierarchy contains no recognized ANR title or ANR controls. |
| `indeterminate` | The document is missing, malformed or insufficient, or the dialog evidence is incomplete or ambiguous. |

A usable document has one `hierarchy` root and at least one `node` with a package and class.
The classifier accepts one optional UTF-8 byte order mark at the start of the document, before any XML declaration.
Nodes must identify their package. Explicitly hidden nodes make the observation inconclusive.
An ordinary confirmation in a separate panel does not affect detection, regardless of its position in the document.
Two or more ANR panels or duplicate titles in the same panel yield `indeterminate`.
The classifier recognizes English titles ending in “isn't responding” or “isn’t responding” and Japanese titles of the form “「App」は応答していません”.
If either title pattern has a missing or blank app label, the result is `indeterminate` even without ANR controls.
It reports the panel owner's package and the app label from the title separately.
A label alone cannot identify the affected package or justify recovery.

The [host tests](../../internal/anr/detect_test.go) use synthetic XML with titles and resource IDs from [sanitized Maestro panels](../research/pixel-launcher-anr-feasibility.md#evidence-provenance-and-fixtures).
The XML structure and package assignments still need verification against emulator captures.

## Recovery profile

Start with one reproduced case. Use the [reported Pixel Launcher failure](../research/maestro.md#first-validation-candidate) as the first validation candidate. Record the exact emulator image/build, app, locale, display configuration, ANR and control signatures, and observable before and after window states.

Enable dismissal only after this profile can be verified on the emulator. If the available observations cannot distinguish dismissal from a backgrounded dialog, screen lock, or unrelated window, the case cannot qualify for recovery.

## Dismissal

`anr dismiss --dir DIR` requires explicit `--serial` and a new directory under the [artifact file rules](diagnostics.md). Use the original ADB server and transport throughout. Recovery requires exclusive use of the emulator during the operation. Other automation or manual input can change the foreground UI between observation and tap.

1. Read a fresh hierarchy and look for a unique supported dialog and a unique enabled, visible dismissal control. Require valid bounds on the expected display. Do not act on an unknown or ambiguous target.
2. Immediately before acting, revalidate the device, transport, foreground context, dialog identity, control, and bounds against a new observation. If the target or control changed, stop without input. Publish the exact revalidated XML as `hierarchy-before.xml` before sending input. An evidence write failure blocks input regardless of elapsed time. If no action is taken, preserve the latest usable hierarchy there when available.

   Use a monotonic clock on the host. Record the start time when the host receives the last byte of the XML for revalidation, before any post-receipt cleanup. Check the elapsed time immediately before starting `adb shell input tap`. Include post-receipt ADB client cleanup, such as remote temporary file removal, as well as XML parsing, revalidation, and evidence writing and publication.

   If more than one second has elapsed, return `stale_evidence` without starting the tap command. At one second or less, all other safety checks must still pass before input. This limit bounds host-side processing before input dispatch. Snapshot age and the time of input delivery on the device are outside this guarantee.
3. Send one tap using the revalidated bounds and original transport. Do not reuse coordinates from a prior run or retry an uncertain tap. An uncertain tap result is `unverified`.
4. Verify with fresh observations on the same transport. Use up to three observations, at least 250 ms apart, within a 10-second verification budget and the command deadline. Check that the hierarchy is complete and nonempty and that the foreground window meets the profile conditions. Treat a locked screen, unexpected window, or ambiguous view as insufficient. Publish the observation supporting the final decision as `hierarchy-after.xml`, or keep the latest usable post-action hierarchy when the result is unverified. A missing or unwritable verification artifact rules out `dismissed` and `still_present`.

| Status | Condition |
| --- | --- |
| `dismissed` | Fresh, saved evidence shows the expected post-dismissal window context with no target dialog visible |
| `still_present` | The final observation is usable, saved, and still shows the same target dialog after the verification checks |
| `unverified` | Input was attempted, but execution, verification, or post-action evidence could not establish either outcome |
| `unsupported` | An ANR is visible but its profile, window, or control is unsupported, ambiguous, or changed before input |
| `not_detected` | A usable pre-action observation shows no visible ANR |

Before input, use the CLI error contract for selection, ADB, unusable or stale hierarchy, or evidence write failures.

After reserving the directory, write `result.json` using the shared artifact file rules. Include `schema_version`, `serial`, `status`, `action_attempted`, an `evidence` object with relative `before` and `after` paths when published, and an `error` object when applicable.

If result publication fails, report an I/O error via the CLI. Use `unverified` after input and `error` before input. Keep any preceding failure in the diagnostic details. Preserve published files. Report cancellation or command deadlines using the [CLI exit code precedence](cli.md).

Dismissal confirms disappearance of the observed dialog. Keep the original application and CI test outcomes and record recovery separately.

Test sanitized fixtures for normal and supported UI, unsupported apps, invalid or stale XML, foreground changes, ambiguous controls, transport changes, evidence write failures, still-visible dialogs, timeouts, and cancellation. Verify the recovery profile separately on its documented emulator.

See the [Android ANR guide](https://developer.android.com/topic/performance/issues/anr) and [Appium research](../research/appium.md).

## Saved hierarchy research

The offline research detector checks one Maestro JSON hierarchy for the English Pixel Launcher dialog reported in [issue #74](../research/maestro.md#first-validation-candidate).
A match requires one alert title and both ANR controls in the same Android parent panel.
Return the original title and all three resource IDs for a match.
Report incomplete, ambiguous or malformed evidence as `indeterminate`.
A usable hierarchy without this signature yields `not_detected`.
The result cannot establish why a test failed or grant permission for recovery.

### Offline research command

From the repository root, build the helper and pass one saved Maestro hierarchy on standard input.
This example uses the sanitized Pixel Launcher panel from the host tests.

```sh
go build -o /tmp/anr-check ./cmd/anr-check
/tmp/anr-check < internal/adb/testdata/anr/pixel-launcher/pr85.json
```

The example exits with code 1 and writes one JSON object to standard output.
Only a match includes the original `title` and `resource_ids` in title, Close and Wait order.

| Exit code | Result |
| --- | --- |
| 0 | `not_detected` |
| 1 | `detected` |
| 2 | Unexpected arguments. The command prints usage on standard error. |
| 3 | `indeterminate`, including read failures and input over 4 MiB, or failure to write the result |

The helper runs without ADB. Keep its exit code separate from the original test result.

Exit code 3 applies when the output write returns an error.
On Unix, if the pipe reader closes early, the process may exit on `SIGPIPE` before the write returns.
In that case, callers cannot rely on exit code 3 or a complete JSON result.

### Check a saved hierarchy in CI

Run this Bash example in a separate diagnostic step after the test.
It requires `jq`, the binary built above, and a saved hierarchy at `hierarchy.json` in the working directory.
Keep the original test result when reporting the job outcome.

The shell can return 1 when it cannot open the input file.
Capture the output from this invocation and check that exactly one JSON object agrees with the exit code before reporting a detection.

```bash
set -e
code=0
result=$(/tmp/anr-check < hierarchy.json) || code=$?

if jq -se --argjson code "$code" '
  length == 1 and (
    ($code == 0 and .[0].status == "not_detected") or
    ($code == 1 and .[0].status == "detected") or
    ($code == 3 and .[0].status == "indeterminate")
  )
' <<< "$result" >/dev/null; then
  printf '%s\n' "$result"
else
  printf 'No valid ANR result (exit %s)\n' "$code" >&2
fi
```
