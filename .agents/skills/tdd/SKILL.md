---
name: tdd
description: Use specification-driven TDD to implement features, fix bugs, create or update behavioral specifications, review specification and test coverage, and document TDD workflows and examples.
---

# Specification-driven TDD

1. Find the requested behavior in the [specification index](../../../docs/README.md#specifications). Follow its links to related contracts and decisions. Check which behavior is proposed and which has implementation or verification evidence.
2. For a feature or fix, follow the [TDD workflow](../../../docs/tdd.md#development-cycle). Use the [specification template](../../../docs/templates/spec-template.md) for new contracts and the [testing strategy](../../../docs/testing.md) for test design.
3. For coverage reviews, map the requested behavior to evidence using the [review process](../../../docs/tdd.md#specification-coverage-review). Report concrete gaps within the review scope.
4. For specifications, guides, and examples, follow the [writing guide](../../../docs/writing.md) and [docs-writing skill](../docs-writing/SKILL.md). Label illustrative examples, existing regression tests, and observed test-first results according to their evidence.

Run checks from the repository root using [Development and CI](../../../docs/development.md). Report the changed behavior or documents, commands and observed results, verification limits, and suggested follow-up work. Identify any observed Red result separately from regression results.
