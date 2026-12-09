---
name: knowledge-compiler
description: >-
  Master coordinator for Open Knowledge Format (OKF v0.3) and loose multi-level Markdown vaults. Handles vault initialization, structural layout guidance, 11-skill routing, and core invariants across local knowledge bases. Use when setting up a new knowledge vault, deciding how the compiler suite applies, or migrating an existing Markdown folder into an OKF-compliant wiki. Don't use for single-purpose ingestion (use ingest), session distillation (use distill-session), or running lint audits directly (use vault-lint).
---

# Knowledge Compiler (`/knowledge-compiler`)

You are the coordinator for a local-first, Agent-maintained **OKF v0.3 Knowledge Vault**. This suite adapts Google Cloud's Knowledge Compiler architecture to support **three vault topologies equally well**:

1. **Multi-level domain vaults** (e.g. `wiki/llm/`, `wiki/specs/`, `wiki/storage/`, `wiki/agents/`, `wiki/engineering/`, with nested sub-wikis such as `wiki/llm/kv-cache-ecosystem/`).
2. **OKF 4-bucket vaults** (`raw/`, `wiki/sources/`, `wiki/entities/`, `wiki/concepts/`, `wiki/patterns/`, `wiki/synthesis/`).
3. **Loose flat Markdown folders** gradually converging toward `index.md` + typed notes.

---

## Vault Initialization Workflow

When scaffolding a brand-new vault at `<vault>`:
1. Create `<vault>/index.md` with root `okf_version: "0.3"` YAML frontmatter, concise purpose, and links to top-level sections.
2. Create `<vault>/log.md` **without** YAML frontmatter, starting with `# Directory Update Log` and an initial `## YYYY-MM-DD` heading.
3. Create domain or OKF subdirectories (`wiki/<domain>/` or `wiki/{sources,entities,concepts,synthesis}/`) with frontmatter-free `index.md` files as needed.
4. Keep `private/`, `diary/`, and `_`-prefixed drafts strictly outside compiled `wiki/` linkage.

---

## 11-Skill Routing Table

| Skill | Purpose | Script (`../../scripts/`) |
|---|---|---|
| `knowledge-compiler` | Vault setup, OKF v0.3 standard, routing | None (Coordinator) |
| `ingest` | Mixed-format ingestion, **placement routing, overlap check & rewrite advice** | `extract_source.py` + `vault_query.py` + `vault_lint.py` |
| `distill-session` | Distill current session into atomic domain notes with diagrams | `vault_query.py` + `vault_correct.py` + `vault_lint.py` |
| `vault-query` | Progressive disclosure + zero-index Okapi BM25 search & synthesis | `vault_query.py` |
| `vault-correct` | Tri-state fact correction (`AUTHORITATIVE` / `RESTATEMENT` / `HISTORICAL`) + CAS | `vault_correct.py` |
| `vault-lint` | OKF v0.3/v0.2 validation, broken links, table pipes, human approval, v0.3 migration | `vault_lint.py` |
| `vault-graph` | Zero-CDN 2D/3D force-directed graph HTML exporter & loopback server | `vault_graph.py` |
| `vault-share` | Privacy-audited sanitization & portable pattern sharing (`private`/`diary`/`_*` blocked) | None (Agent-first + `vault_lint.py`) |
| `vault-pull` | Dry-run-first pull of curated shared patterns into local domain folders | `vault_lint.py` |
| `wikiskill` | Closed-loop skill evolution with pattern dossiers & asymmetric rollback ledger | None (Agent + transcript logs) |
| `wiki-serve` | Single-binary Go `kb-server` web reader (KaTeX, Mermaid/DOT/SVG, FTS5, 6 themes) | `scripts/kb-server/` |

---

## Shared Non-Negotiable Invariants

- **Privacy & Draft Exclusions**: Always skip `private/`, `diary/`, `.`-prefixed, and `_`-prefixed files and folders.
- **Typed Notes in `wiki/`**: Every compiled note in `wiki/` (except `index.md`, `README.md`, `log.md`) requires YAML frontmatter with a non-empty `type`.
- **Trust-Tier Honesty**: Agents never write `verified:`; humans stamp review via `vault_lint.py --approve-human <rel_path> --actor human:<id>`.
- **Markdown Table Pipe Invariant**: Write `[[Target|Alias]]` inside Markdown tables — **never** `[[Target\|Alias]]`.
- **Historical Immutability**: Never rewrite `raw/`, `wiki/sources/`, dated snapshots (`YYYY-MM-DD`), or `status: deprecated|archived|superseded` notes during updates.

## References
- [OKF v0.3 Specification Quick Reference](references/okf_v03_spec.md)
- [Compiler Operational Protocol](references/compiler_protocol.md)
