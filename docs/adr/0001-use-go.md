# Use Go

## Context

Local and CI users need a portable CLI.

## Decision

Build one Go binary per supported platform.

## Alternatives

Distribute scripts or a runtime-dependent application.

## Consequences

Release automation must build and test supported targets. Android operations still depend on Platform-Tools.

## References

[Architecture](../architecture.md)
