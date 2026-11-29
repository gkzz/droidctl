# Separate adapters from external plugins

## Context

Framework-specific behavior and independently distributed commands have different lifecycles.

## Decision

Keep framework integrations in adapters and use external executables as the proposed plugin mechanism.

## Alternatives

Use Go shared-library plugins or adopt Appium-style extension installation and activation in the first release.

## Consequences

The core remains usable on its own. Plugin dispatch and lifecycle management require separate designs.

## References

[Extensions](../extensions/README.md) and [kubectl research](../research/kubectl.md)
