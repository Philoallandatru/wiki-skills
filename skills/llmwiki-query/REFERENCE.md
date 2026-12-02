# llmwiki-query Reference

## Scoped Lookup Pattern

1. Read top-level `index.md` / `wiki/index.md` to identify candidate sub-wikis.
2. Read the candidate sub-wiki's `index.md` or `README.md`.
3. Use `rg` inside that sub-wiki (or across the whole vault for cross-domain questions) to locate exact headings/terms.
4. Read the top matching `.md` files and follow relevant outbound `[[wikilinks]]` or relative `.md` links.

## Saved Query Page Format

```yaml
---
type: query
title: "Question text"
description: "One-line summary of the answer"
summary: "One-line summary of the answer"
sources:
  - referenced-source.md
createdAt: "2026-12-01T12:00:00Z"
updatedAt: "2026-12-01T12:00:00Z"
---
```

- Direct save (`--save`): verify every `[[wikilink]]`, relative `.md` link, and `^[source]` citation resolves to a real existing file before writing.
- Staged save (`--review`): write a candidate JSON to `.llmwiki/candidates/<id>.json` with `candidateKind: "validated-answer"`, `targetPath`, and `expectTargetAbsent: true` (or `expectedTargetHash`).
