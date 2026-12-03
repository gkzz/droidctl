# Writing documentation

Use plain English in documentation, source comments, configuration comments, and task descriptions. See the contribution guide for [commit messages](../CONTRIBUTING.md#commit-messages) and [pull requests](../CONTRIBUTING.md#open-a-pull-request).

## Write for the reader

- Use familiar words and give each sentence one main point. Aim for 15–25 words per sentence and keep each sentence within 35 words.
- Break up long explanations with headings, lists, or tables. Use numbered steps for tasks that readers must do in order.
- Use consistent technical terms and exact command names, option names, and output fields. Explain abbreviations on first use.
- Keep each rule or procedure in one place and link to it from related pages. Track temporary progress and work items in GitHub Issues.
- Follow the structure of existing specifications and architecture decision records. Keep existing heading anchors when editing them.

## Explain behavior and examples

Use fenced code blocks for commands. State where to run each command, list its prerequisites, and explain placeholders or expected output when readers need them.

| To explain | Use |
| --- | --- |
| Steps or decisions | Mermaid flowchart |
| How components connect | Mermaid or plain-text diagram |
| Command input and output | Code blocks with a concrete example |
| Options or fields | Table |

Check specifications and examples against the implementation and tests. State what the evidence supports.

| Status | What to say |
| --- | --- |
| Proposed | Describe the planned behavior. |
| Implemented | Point to the code or tests that show the behavior. |
| Verified | Name the checks that ran and any limits on devices or environments. |

## Check documentation with textlint

Follow the [documentation setup](development.md#set-up-documentation-tools). Then run this command from the repository root:

```sh
make docs-lint
```

Textlint checks writing style in `README.md`, `AGENTS.md`, `CONTRIBUTING.md`, and Markdown under `docs/` and `.agents/skills/`. Reviewers check technical accuracy, English usage, and source code comments. The rules live in [the textlint configuration](../.config/textlint/.textlintrc.json).

- `en-max-word-count` flags sentences with more than 35 words.
- `write-good` flags repeated words, wordy phrases, and clichés. It allows passive voice and skips checks such as those for adverbs and vague words.

Fix findings by hand. The current rules report issues for you to edit.

1. Use the file and line number in each finding to locate the text.
2. Split long sentences, remove repeated words, or replace wordy phrases.
3. Check that your edits preserve the meaning, then run `make docs-lint` again.
