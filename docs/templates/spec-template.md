# Behavior name

<!-- Copy this template into docs/specs/. Replace the prompts and omit sections that do not apply. -->

Status: Proposed

State the status for the documented behavior. Use **Proposed** for planned behavior, **Implemented** when code provides it, and **Verified** for behavior observed through named checks. If a contract has mixed status, identify the applicable behavior and environment for each claim.

## Scope and non-goals

Describe when the contract applies and what it excludes. Link to related specifications and decisions.

## Input and validation

List accepted inputs, defaults, precedence, and invalid cases. Describe when the command rejects input and what work is allowed before rejection.

## Observable behavior

Describe the rules a caller can observe. State the sequence where ordering affects results or safety. Give representative acceptance cases. Leave implementation details open unless they constrain the observable contract.

For external dependencies, cite the upstream source and version or commit for verified facts. State droidctl's own guarantees separately and identify any assumptions that still need verification.

## Output and failures

Specify output formats, streams, exit codes, and errors where applicable. Describe partial results, evidence kept after failure, and which error takes precedence.

## Side effects and safety constraints

State what the operation can read or change. Describe required authorization, target identity checks, and conditions that block actions.

## Cancellation and timeout behavior

Describe deadlines, cancellation, bounded cleanup, and the result or evidence callers can expect after interruption.

## Implementation and test evidence

Link to relevant implementation files and representative tests when they exist. Name the behavior each test exercises. Record verification commands or device checks that ran, their results, and the environment and limits of those results.
