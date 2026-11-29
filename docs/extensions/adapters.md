# Adapters

Status: Proposed after v0.1.0

- Maestro could read `commands.json` and Maestro logs.
- Appium could check helper APKs and find out why a session failed to start.

Keep framework file formats and package names in their adapters. Share device checks and results through core interfaces.

A future invocation could use `droidctl health check --adapter appium`. See [Appium research](../research/appium.md) and [Maestro research](../research/maestro.md).
