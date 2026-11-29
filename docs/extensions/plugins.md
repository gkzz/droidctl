# External plugins

Status: Proposed after v0.1.0

The proposal uses executables named `droidctl-*` on PATH. For example, `droidctl custom-diagnostics` would run `droidctl-custom-diagnostics`. Authors can use any language.

- Built-in commands keep their paths and take priority.
- Invoke plugins only when requested. Keep installation and updates separate from invocation.
- Detect duplicate names and PATH conflicts.
- Define which arguments and environment variables plugins receive. Define how to pass exit codes and standard streams back to the caller.
- A plugin runs with the caller's privileges. Process separation provides no security sandbox.

See [kubectl research](../research/kubectl.md) for naming, Windows conflicts, argument ordering, and completion.
