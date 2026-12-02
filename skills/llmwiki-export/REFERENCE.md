# llmwiki-export Reference

## Portable Export & OKF Round-Trip ([export_wiki.py](scripts/export_wiki.py))

- Traverses `wiki/**/*.md` (or `<root>/**/*.md` when no `wiki/` dir exists or `--all-dirs` is set, skipping `index.md` / `README.md` / `log.md` / hidden dirs), or narrows to `--scope <subpath>`.
- **OKF Export (`--target okf`)**:
  - Writes `index.md`, `log.md`, `references/<safeRefName>`, and each page at its restored `x-okf.okfPath` (when safe & uncontested) or its relative content path.
  - Emits `x-llmwiki` (`schemaVersion`, `contentHash`, `pageDirectory`, `sources`, `provenanceState`, `confidence`, `citations`), preserves foreign `type` & custom producer keys from `x-okf.originalFrontmatter`, updates `title`/`description`/`tags`/`timestamp` from the current page, and omits `x-okf`.
- **OKF Import (`import-okf`)**:
  - Skips hidden files and docs without a valid `type` (`missing-type`).
  - Default mode stages candidates in `.llmwiki/candidates/*.json` with `reviewMode: "imported"`, `targetPath` honoring `--target-dir` (works with or without a `wiki/` directory), `provenanceState: "imported"`, `okf:<bundle>` source token, and `x-okf` provenance snapshot.

## Rule Candidate Format (Agent Workflow)

Write each extracted rule to `.llmwiki/rule-candidates/rulecand.<category>.<slug>-<hash8>.json` with `status: "proposed" | "approved" | "rejected"`, `confidence: "high" | "medium" | "low"`, `proposed: {category, title, description, when, then}`, `evidence: [{kind: "source", file, lineStart, lineEnd}]`, and `provenance`. Export approved items as a JSON array to `dist/exports/rule-candidates.json`.

## CLI

- `export --target <llms-txt|llms-full|json|json-ld|graphml|marp|okf> --out PATH [--root DIR] [--scope SUBPATH] [--all-dirs] [--project-id ID]`
- `import-okf <bundle-dir> [--root DIR] [--target-dir SUBDIR] [--dry-run] [--trusted]`
