# Require explicit recovery

## Context

Dismissal changes device state and may remove evidence of a test failure.

## Decision

Separate detection from dismissal. Require an explicit serial and a new evidence directory. Revalidate the device and dialog, then publish the pre-action hierarchy before sending any input. Failed pre-action evidence publication blocks recovery.

## Alternatives

Automatically dismiss detected dialogs during diagnostics or readiness checks.

## Consequences

Users and CI can inspect failures before deciding whether to act. Recovery attempts one action and verifies its result against the expected foreground context on the original transport. Failure to establish the outcome leaves recovery unverified and preserves available evidence.

## References

[ANR specification](../specs/anr.md)

## v0.1.0 rollout

Verify recovery for one visible ANR dialog from a reported CI failure before
expanding image, app, or locale coverage. Require an explicit serial for dismissal. Preserve the
pre-action hierarchy and verify disappearance using a fresh hierarchy from the
same emulator. If post-action verification cannot be completed, report the
outcome as unverified. Keep the original CI test result and record the recovery
result separately.
