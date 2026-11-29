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
