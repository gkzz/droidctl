# Require explicit recovery

## Context

Dismissal changes device state and may remove evidence of a test failure.

## Decision

Separate detection from dismissal and require the caller to request dismissal explicitly.

## Alternatives

Automatically dismiss detected dialogs during diagnostics or readiness checks.

## Consequences

Users and CI can inspect failures before deciding whether to act. Recovery verifies the result with a fresh hierarchy.

## References

[ANR specification](../specs/anr.md)

## v0.1.0 rollout

Validate one visible ANR dialog from a reported CI failure before expanding image,
app, or locale coverage. Require an explicit serial for dismissal. Preserve the
pre-action hierarchy and verify disappearance using a fresh hierarchy from the
same emulator. If post-action verification cannot be completed, report the
outcome as unverified. Keep the original CI test result and record the recovery
result separately.
