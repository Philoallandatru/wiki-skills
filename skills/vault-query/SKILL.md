---
name: vault-query
description: >-
  Searches, traverses, and synthesizes cited answers across an OKF v0.3 or loose multi-level knowledge vault using progressive disclosure and zero-index Okapi BM25 ranking, optionally compounding cross-cutting answers back into wiki/. Use when asked what the vault knows about a topic, searching notes, or synthesizing across multiple domain docs (/vault-query, /query). Don't use for ingesting new external sources (use ingest) or editing facts across notes (use vault-correct).
---

# Vault Query & Synthesis (`/vault-query`)

Retrieve grounded answers from local Markdown knowledge bases with zero database overhead and automatic privacy exclusions (`private/`, `diary/`, `.` and `_` prefixes skipped by default).

---

## Step 1: Progressive Disclosure Discovery

1. Locate the vault root (`$KC_VAULT_PATH` -> `$OBSIDIAN_VAULT_PATH` -> upward walk for `index.md` + `wiki/`).
2. Read `<vault>/index.md` and relevant domain `index.md` / `README.md` files for high-level orientation.
3. Run stateless multi-field Okapi BM25 search (weights: `title` 3.0x, `aliases` 2.5x, `tags` 2.0x, `headings` 1.5x, `body` 1.0x; supports CamelCase identifiers and CJK bigrams):
   ```bash
   python ../../scripts/vault_query.py "<query>" --vault <vault> --top-k 10 --json
   ```
   - Optional flags:
     - `--include-raw`: include `raw/` notes at `0.7x` weight wrapped in `<untrusted-snippet>`.
     - `--federated <shared_repo>`: include a sanitized shared patterns repo alongside the local vault.

---

## Step 2: Targeted Read & Link Traversal

1. Read only the relevant sections of top-scoring notes via `read_file` (follow outgoing and reciprocal `[[wikilinks]]` / relative `.md` links across domain folders).
2. Check frontmatter `status` (`deprecated` / `superseded_by`) and `trust_tier` (`human-reviewed` vs `unverified`) so stale notes are never presented as current truth without warning.

---

## Step 3: Grounded Synthesis & Optional Writeback

1. Present a structured, cited answer:
   - Include clickable `[Note Title](file:///abs/path/to/note.md)` links.
   - Use clean ASCII/Unicode or Mermaid diagrams when comparing architectures or data flows.
   - Cite only facts directly observed in the read notes.
2. **Compounding Synthesis (when non-trivial)**: If the user asks to save the synthesis (or the answer bridges multiple notes in a novel way), check duplicates with `--check-duplicate`, write an OKF v0.3 `type: synthesis` note under the best-fitting domain folder or `wiki/synthesis/`, update the folder index + `log.md`, and run `../../scripts/vault_lint.py <vault> --json`.
