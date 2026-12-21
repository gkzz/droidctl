# Discussion guide

Search [GitHub Discussions](https://github.com/gkzz/droidctl/discussions) before starting a topic. Discuss the problem and agree on the scope before opening an implementation issue.

## Choose a category and title

| Category | Use it when | Example title |
| --- | --- | --- |
| [General](https://github.com/gkzz/droidctl/discussions/categories/general) | You need observations or examples to answer a question. | Research: What evidence survives an emulator shutdown? |
| [Ideas](https://github.com/gkzz/droidctl/discussions/categories/ideas) | You want feedback on a feature or product direction. | Proposal: Report recurring Android failures in maestro-playground |
| [Specs](https://github.com/gkzz/droidctl/discussions/categories/specs) | You need agreement on observable behavior and acceptance criteria. | Proposal: Define when ANR detection returns an indeterminate result |
| [Architecture](https://github.com/gkzz/droidctl/discussions/categories/architecture) | You need to decide how components share responsibilities. | Proposal: Isolate Maestro JSON parsing from ANR detection |

Use the title prefix to show the stage of the discussion. Keep the category when the stage changes. If behavior and architecture need separate decisions, link the two discussions.

## Ask for a decision

Describe who faces the problem, what they observed, and what remains uncertain. Link related discussions and compare the trade-offs of the options.

- For product direction, explain which user decision the change would support and what evidence would justify expanding the [roadmap](roadmap.md).
- For a specification, give inputs, expected results, and acceptance criteria. Include a case where the evidence is incomplete.
- For architecture, describe which component owns each responsibility and how the alternatives affect callers.

For example, [Discussion #85](https://github.com/gkzz/droidctl/discussions/85) asks how to identify a Pixel Launcher dialog in a saved UI hierarchy.
A separate discussion could ask which recurring failures in maestro-playground deserve support. Link the two so contributors can follow both questions.

Use synthetic or sanitized examples. Remove secrets, personal data, and device identifiers. For emulator observations, include the Android image, build, locale, and device configuration when available.

## Record the outcome

Summarize the evidence, decision, rationale, and remaining questions in a final comment. Update the title prefix to reflect the outcome.

| Prefix | What to record |
| --- | --- |
| `Research:` | Keep this prefix if the investigation produced findings without a decision. |
| `Accepted:` | State the agreed scope and how to verify it. |
| `Deferred:` | Explain what would prompt another review. |
| `Rejected:` | Explain why the proposal does not meet the need. |
| `Archived:` | Link the duplicate or superseding discussion when available. |

Record agreed behavior in the relevant [specification](README.md#specifications) and significant design decisions in [architecture decision records](adr/README.md). Link back to the discussion.

Track implementation in a linked [issue](https://github.com/gkzz/droidctl/issues). Close the discussion once the outcome is clear. Report implementation and verification separately in the pull request.
