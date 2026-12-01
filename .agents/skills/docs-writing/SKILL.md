---
name: docs-writing
description: Create, update, or review droidctl README files, development guides, specifications, and architecture decision records.
---

# Write droidctl documentation

Use this skill when a task changes or reviews repository documentation.

1. Read the [writing guide](../../../docs/writing.md) and find related material in the [documentation index](../../../docs/README.md).
2. Read the relevant implementation and tests. Check technical claims, terminology, and whether the documented behavior is proposed, implemented, or verified.
3. Apply the guide and review the result for readability. Preserve technical meaning and existing heading anchors.
4. Resolve relative links from the containing file and check heading targets. Run command examples where practical and compare their output with the document.
5. Preview Markdown and Mermaid diagrams with a compatible renderer when available. Check diagram labels and relationships against the text and implementation.
6. Run `make docs-lint` and `git diff --check` from the repository root. Report the results and identify examples, diagrams, or claims that remain unverified.
