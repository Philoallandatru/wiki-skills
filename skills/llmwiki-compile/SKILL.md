---
name: llmwiki-compile
description: Run two-phase incremental knowledge compilation directly as the Agent with zero scripts, adapting naturally to flat llmwiki vaults, nested sub-wikis (like Ficus-KB), or loose Markdown folders. Use when the user wants to compile sources/, extract concepts, synthesize or update wiki pages, or repair stale pages (编译知识库、提取概念、生成子wiki页面).
---

# llmwiki-compile

Pure Agent workflow (no script required). Adapts to whatever structure the project uses — standard `wiki/concepts/`, nested sub-wikis (`wiki/<domain>/<sub-wiki>/`), or a loose Markdown folder without `wiki/` or `sources/`.

## Workflow

1. **Discover layout & inputs (Agent)**:
   - Inspect `<root>/index.md`, `<root>/wiki/index.md`, or `<root>` directory tree to see the vault's layout, frontmatter style (e.g. OKF `type`/`description`), and link style (`[[wikilink]]` vs relative `.md` links).
   - **If `<root>/sources/` and `.llmwiki/state.json` exist**: compare current `sources/` files against recorded hashes/timestamps (using `sha256` or `git status` only if needed) to find new/changed/deleted sources, plus any unchanged co-owning sources that share a concept with a changed source.
   - **If there is no `sources/`** (loose vault or direct compilation from conversation / external repo): work directly from the user-provided files, paths, or conversation context.
2. **Phase 1 — Concept Extraction**:
   Read input material with `read_file` (which already includes 1-based line numbers) and check the target sub-wiki's `index.md`/`README.md` to avoid duplicates. Identify distinct concepts with `confidence`, `provenanceState`, and `contradictedBy`.
3. **Phase 2 — Synthesize & Write / Stage**:
   - Place pages in the target sub-wiki (e.g. `wiki/llm/<topic>/`) or `wiki/concepts/`, merging shared concepts (`confidence = min(...)`, `provenanceState: merged`).
   - Ground claims strictly in inputs and cite with `^[file:START-END]` or the vault's existing citation/source convention.
   - If `.llmwiki/config.json` defines an active review policy (or `--review` is set), stage held drafts into `.llmwiki/candidates/<id>.json` instead of writing live pages.
4. **Update Indexes, State & Log**:
   - Update only the affected sub-wiki's `index.md`/`README.md` (preserving existing sections); never wipe hand-curated parent indexes.
   - Update `.llmwiki/state.json` (only if already using incremental `sources/` tracking) and `log.md` (top-down `## YYYY-MM-DD` for OKF vaults, or bottom append for `llmwiki`).

See [REFERENCE.md](REFERENCE.md) for extraction rules, citation syntax, and review staging schema.
