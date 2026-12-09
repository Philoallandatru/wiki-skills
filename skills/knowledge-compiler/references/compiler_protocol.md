# Compiler Operational Protocol (Loose & Multi-Level Vaults)

This protocol governs how `ingest`, `distill-session`, `vault-correct`, and `vault-lint` work together without forcing a rigid single folder schema.

## 1. Respect Existing Domain Topology

Before creating any note:
1. Read `<vault>/index.md` and `<vault>/wiki/index.md` (or `<vault>/wiki/README.md`).
2. Inspect existing domain subdirectories (e.g. `wiki/llm/`, `wiki/specs/`, `wiki/storage/`, `wiki/agents/`, `wiki/engineering/`) or OKF 4-bucket subdirectories (`wiki/concepts/`, `wiki/entities/`, `wiki/patterns/`, `wiki/sources/`, `wiki/synthesis/`).
3. Prefer placing new notes into the closest matching domain folder (or a nested sub-wiki `<domain>/<topic>/` when a multi-part series warrants its own README/index) rather than inventing duplicate top-level buckets.

## 2. Two-Pass Compilation Flow

1. **Extract / Read**: Use native `read_file` for `.md`, `.txt`, code, images, and PDFs; invoke `../../scripts/extract_source.py` only for `.docx`, `.pptx`, `.xlsx`, `.epub`, `.html`, URLs, or batch SHA-256 caching.
2. **Blueprint & Overlap Check**: Run `../../scripts/vault_query.py "<candidate title>" --vault <vault> --check-duplicate --json` to detect collisions (`exists` / `probable` / `unknown`) before choosing whether to create, merge, or rewrite.
3. **Compile & Cross-Link**: Write OKF v0.3 Markdown notes with clear prose, ASCII or Mermaid diagrams, footnotes, and reciprocal links to related domain notes.
4. **Correct Drift**: If new evidence supersedes an older claim in living notes, preview with `../../scripts/vault_correct.py` first before `--apply`.
5. **Index & Verify**: Update the parent `index.md` / `README.md`, prepend to `log.md`, and run `../../scripts/vault_lint.py <vault> --json`.
