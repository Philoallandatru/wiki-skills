# llmwiki-compile Reference

## Two-Phase Rules (`PROMPT_VERSION = v7`)

- **Phase 1 (Extraction)**:
  - Default: 3–8 distinct concepts per source (`--no-pages-limit`: only concepts genuinely supported by the source; 0 if none).
  - Track epistemic fields: `confidence` (`0..1`), `provenanceState` (`extracted` | `merged` | `inferred` | `ambiguous`), `contradictedBy` (`[{slug, reason}]`), `kind` (`concept` | `entity` | `comparison` | `overview`).
- **Phase 2 (Synthesis)**:
  - Draw facts **only** from input material (existing pages are context for links and structure, not evidence for unsupported claims).
  - Use `read_file` line numbers for `^[filename.md:START-END]` citations at paragraph/claim ends (never on headings, list items, or code blocks).
  - Cross-source merge: `confidence = min(...)`, `provenanceState: merged`, union `contradictedBy` and `sources`.

## Adapting to Loose & Hierarchical Vaults

- **Loose / nested layout**: Write pages directly into the target folder (e.g. `wiki/<domain>/<sub-wiki>/<slug>.md` or `<root>/<topic>/<slug>.md`).
- **Frontmatter**: Match the target folder's convention (include OKF `type` and `description` when in an OKF vault).
- **Links**: Use Obsidian `[[slug|Title]]` or relative Markdown links matching neighboring pages; insert links only in prose (never inside code blocks, URLs, or tables).
- **Indexes**: Add new entries to the appropriate section of that folder's `index.md`/`README.md`.

## Review Policy & Candidate Staging

Valid `review.hold` modes in `.llmwiki/config.json`: `low-confidence` (`< 0.5`), `contradicted`, `schema-violating`, `provenance-violating`, `all`, `off`.
When a page triggers a hold mode (or `--review`), write `.llmwiki/candidates/<id>.json` with `id`, `title`, `slug`, `summary`, `sources`, `targetPath`, `body`, `reviewMode`, `heldReasons`, and `sourceStates`.
