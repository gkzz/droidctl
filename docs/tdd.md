# Specification-driven TDD

Use test-driven development (TDD) to connect a behavioral contract to a focused test, an implementation change, and verification.

## Development cycle

1. Identify one requested behavior a caller or downstream component can observe.
2. Read the relevant contract in the [specification index](README.md#specifications), the [architecture](architecture.md), and any applicable [architecture decisions](adr/README.md).
3. Establish the contract before editing production code. For a bug fix, check whether the existing specification already defines the correct behavior. Resolve missing or ambiguous requirements before implementing the affected behavior.
4. Identify accepted inputs, observable outputs, failure conditions, and acceptance criteria. Include side effects and interruption behavior where relevant.
5. **Red.** Write a focused test. Derive expected values from the contract without using the output of the implementation under test. Run the test and confirm that the intended assertion fails for the expected reason.
6. **Green.** Make the smallest implementation change that satisfies the test, then rerun it. Keep its expectations tied to the contract. Do not weaken assertions or regenerate expected values merely to get a pass.
7. **Refactor.** Simplify the implementation where needed while preserving behavior. Rerun the affected tests after changes.
8. Run the affected package tests and `make check` from the repository root. See [Development and CI](development.md) for tool setup and command details.
9. Review the contract, implementation, and representative tests together using the [coverage review](#specification-coverage-review).
10. Report the behavior changed, commands run, observed results, and remaining limitations. Identify checks skipped or blocked and state why.

Specifications define what callers can rely on. When code and a specification disagree, resolve the discrepancy against the requested behavior before editing either to match. Never rewrite a contract silently to justify current behavior.

A compilation failure, missing fixture, or unavailable tool cannot establish behavioral Red. Record a Red or Green result only after running the corresponding test at that stage and observing its result.

For a new package or API, add only the declarations or stub code needed to compile the focused test. Leave the requested behavior unimplemented. Run the test and confirm the expected behavioral failure before proceeding to Green.

Scale the workflow to the change. One rule and one focused regression test may cover a small fix. For behavior-preserving refactoring, use regression checks without introducing a defect to force Red. For documentation-only changes, run the relevant documentation checks without adding a failing Go test.

## Illustrative example: ambiguous device selection

The proposed [device selection contract](specs/device.md) rejects implicit selection when discovery returns two or more devices, even if only one is usable. Once the command exists, test `diagnostics collect --dir DIR --output json` without `--serial`. Use a fresh destination and a fake runner that records calls. Return synthetic device rows out of order, with `serial-z` in state `device` followed by `serial-a` in state `offline`.

- Confirm the runner received the device discovery call.
- Expect exit code 2 and `error.code` equal to `ambiguous_device` in the [JSON result](specs/cli.md#output).
- Expect `error.serials` to contain every discovered serial in sorted order, `["serial-a", "serial-z"]`.
- Expect `error.message` to direct the caller to `--serial`.
- Confirm the runner received no device-scoped calls after discovery.
- Confirm the requested output directory was not created, as required by the [diagnostics selection rules](specs/diagnostics.md#device-identity).

A behavioral Red would show the command reaching discovery and then selecting a device despite the ambiguity. Green would make the smallest selection change that passes these assertions. This scenario is illustrative and its stages have no observed results.

## Existing regression example: usage output

The [bootstrap test](../cmd/droidctl/main_test.go) calls [`printUsage`](../cmd/droidctl/main.go) with a buffer and checks the exact text `Usage: droidctl` followed by a newline. This exercises the usage writer on the host. The planned [CLI contract](specs/cli.md) is broader.

After [Go setup](development.md#set-up-go-tools), run the existing test from the repository root.

```sh
mise exec -- go test ./cmd/droidctl -run '^TestPrintUsage$' -count=1 -v
```

This is a regression command. Its result cannot establish a test-first history.

## Specification coverage review

State the review scope. For each behavior, record the specification section, implementation entry point, representative test cases and their assertions, verification level, and remaining gaps. Use the [verification levels](testing.md#verification-levels) and say which checks actually ran.

Distinguish an absent contract, an unimplemented contract, missing tests for implemented behavior, and an intentional exclusion. Record the reason for each exclusion. Identify limits such as a fake dependency, an unresolved upstream assumption, or an untested Android configuration. Test files and passing runs provide evidence for the cases they exercise and cannot establish exhaustive coverage.

Suggest concrete follow-up issues with the behavior, missing evidence, and an acceptance condition. Track open gaps in [GitHub Issues](https://github.com/gkzz/droidctl/issues) instead of keeping temporary coverage snapshots in the docs. Get authorization before creating or updating an issue.
