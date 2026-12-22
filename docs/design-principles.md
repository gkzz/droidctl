# Design principles

Respect the defaults and configuration of the execution environment. Any deviation from those defaults requires a concrete justification.

## Respect environment defaults

Start with the effective configuration of the host and device, including settings applied by users and administrators. This includes file permissions, umask, access control lists (ACLs), environment variables, temporary directories, executable discovery, and Android Debug Bridge (ADB) configuration. It also includes locale and how the operating system manages processes and resources.

Conservative creation modes and standard temporary-file APIs can protect resources that droidctl creates while relying on the host's permission mechanisms. Changing process-wide settings, rewriting inherited permissions, or adding platform-specific permission checks calls for a documented reason.

## Honor explicit user configuration

Honor explicit settings within the supported command contract. When a setting conflicts with a documented constraint, explain the constraint and why the requested setting cannot be used. Avoid silently ignoring, replacing, or rewriting explicit settings.

## Prefer standard mechanisms

Use operating system, ADB, and Go standard library mechanisms when they meet the command’s needs. Compare correctness, safety, compatibility, and maintenance costs before adding custom behavior.

## Minimize intervention

Limit changes to the resources and operations the command needs. Distinguish resources that droidctl creates and owns from resources that belong to users or other tools.

Require explicit authorization under the command contract before droidctl terminates an existing ADB server, resets a device, or changes permissions on an existing path. Apply the same rule to global environment changes, helper installation, and changes to emulator or system security settings. The installed ADB client can still replace an incompatible server during [device discovery](specs/adb.md).

## Justify and document deviations

For a departure from the environment's defaults, identify the setting it overrides and the guarantee that needs a different approach. Record the failure or risk, the evidence, and the standard alternatives considered. Explain the scope, compatibility and maintenance costs, and remaining limitations.

Scale the explanation to the change. Record behavioral requirements in the relevant specification and significant decisions in an [architecture decision record](adr/README.md).

## Use proportionate safeguards

droidctl targets developer-controlled local environments and continuous integration (CI) runners. The caller or administrator configures the host, workspace, and execution account. General isolation between mutually untrusted users or workloads falls outside that scope. The [diagnostics specification](specs/diagnostics.md#output-directory-and-files) describes private creation modes and the caller’s responsibility for the output location.

Base safeguards on supported environments, use cases, and documented threats.

Operating system specifications, upstream source, reproducible checks, and a documented threat model can justify a safeguard. A credible failure scenario in a supported environment can justify a safeguard before an incident occurs. Explain what the failure would affect, and weigh compatibility and maintenance costs against the risk.

## Preserve correctness and safety

Keep the guarantees in the [command and feature specifications](README.md#specifications).

- Bind device operations to the intended device and stop when its identity is uncertain.
- Require an explicit request for recovery.
- Treat incomplete evidence as unknown or failed, as the command contract requires.
- Avoid retrying operations whose delivery is uncertain.
- Preserve the original application or test failure.
- Preserve existing evidence according to the publication contract.

If a default prevents droidctl from meeting a guarantee, use the smallest deviation that satisfies it. Identify which controls enforce the command contract and which go beyond the contract.

## Evidence-driven diagnostics

Keep enough evidence for developers to reproduce each finding and review missed or incorrect detections.
Measure detection accuracy against independently reviewed cases and report inconclusive results separately.
Check whether the device returned to the expected state after recovery. Preserve the original test outcome even when recovery succeeds.

## Avoid speculative complexity

Prefer the simplest design that satisfies supported use cases. Add custom mechanisms when a concrete need warrants their complexity and ongoing maintenance. A possible future use case alone is insufficient.

## Design review

Use these questions when proposing or reviewing a change.

- Does it respect effective environment defaults and supported explicit settings?
- Can an existing platform, ADB, or standard library mechanism meet the same need?
- Which concrete need and evidence justify each deviation?
- Does each safeguard address a threat or failure in a supported use case?
- What compatibility costs, maintenance costs, and limitations remain?
- Where are the safety requirements and trade-offs documented?

Review unnecessary controls as well as missing safeguards. Claims that a change is safer or more robust need a concrete failure scenario, impact, and reason to act. When a safeguard blocks a merge, tie it to a product guarantee or documented support commitment.

## Examples

These examples show how to assess a decision. Review each existing deviation on its own evidence. The current specifications and architecture decisions apply until they are explicitly revised.

| Area | Starting point | Possible reason to deviate |
| --- | --- | --- |
| File permissions | Use normal file creation behavior, including umask and applicable ACLs. | A documented confidentiality requirement for particular evidence. Explain which data needs protection and why normal creation is insufficient before requiring controls such as platform-specific ACL checks. |
| Temporary directories | Use the platform's temporary directory, including `TMPDIR` where applicable. | A documented Unix socket path limit. Justify the scope of any fixed path such as `/tmp`. |
| ADB server and transport | Use the installed ADB and respect its environment and supported settings. | Prevent operations on an unintended device. Evaluate managed server isolation and override restrictions against the transport guarantee and available ADB mechanisms. |
| Timeouts | Start with the underlying operation's timing behavior. | Enforce a documented command deadline or prevent an unbounded wait in CI. Explain how command, operation, and cleanup deadlines interact. |
| Artifact publication | Use standard filesystem APIs. | Publish complete evidence atomically and preserve existing entries. Assess additional path and permission controls against their own requirements. |
