# Wiki Knowledge Compiler Rules

When the `wiki-skills` plugin is active, follow these operating rules across flat folders, Google-style four-bucket vaults (`wiki/sources/`, `wiki/entities/`, `wiki/concepts/`, `wiki/synthesis/`), and hierarchical multi-level domain vaults (such as `Ficus-KB`'s `wiki/<domain>/<sub-wiki>/`).

## 1. Vault Discovery Order

Locate the active vault root using this priority chain:
1. Explicit path argument passed by the user or CLI flag.
2. `$KC_VAULT_PATH` environment variable.
3. `$OBSIDIAN_VAULT_PATH` environment variable.
4. Walk upward from the current working directory looking for `index.md` + `wiki/`, then `wiki/`, then `index.md` / `README.md`.

## 2. Hard Privacy & Draft Exclusion Boundaries

Never scan, index, search by default, mutate, link into, serve, or export:
- `private/`, `diary/`, `node_modules/`, `__pycache__/`, `.git/`, `.obsidian/`, `.agents/`, `.gemini/`, `.llmwiki/`, `.venv/`
- Any file or directory whose name starts with `.` or `_` (for example `_drafts/`, `_scratch.md`).

Keep personal notes and `raw/` sources strictly local unless explicitly asked to export sanitized concepts.

## 3. OKF v0.3 & Loose-Vault Invariants

- **Required Frontmatter on Compiled Notes**: Every note inside `wiki/` (except `index.md`, `README.md`, and `log.md`) MUST declare YAML frontmatter with a non-empty `type` (plus recommended `title`, `description`, `created`, `updated`, `tags`, `status`, `sources`, `generated`).
- **Trust-Tier Integrity**: Never add `verified:` on Agent-authored notes. Human review is stamped only via `vault_lint.py --approve-human <rel_path> --actor human:<id>`.
- **Reserved File Headers**:
  - Root `index.md` carries `okf_version: "0.3"` (or `"0.2"` before migration).
  - Subdirectory `index.md` files and `log.md` MUST NOT carry YAML frontmatter.
  - `log.md` uses newest-first `## YYYY-MM-DD` date headings with `- **<action>** | <summary>` bullets.
- **Markdown Table Pipe Invariant**: Inside Markdown tables, **never** escape the pipe inside a wikilink alias. Always write `[[Target|Alias]]`, never `[[Target\|Alias]]`.
- **Reciprocal Links & Clean Diffs**: Prefer mutual `[[wikilinks]]` or relative `.md` links between closely related domain notes, and preserve historical records (`raw/`, `wiki/sources/`, dated notes, `status: deprecated|archived|superseded`) untouched during fact corrections.

## 4. Core Commands

- `/knowledge-compiler`: Master coordinator, vault initialization (`index.md`, `log.md`, `wiki/`), and OKF v0.3 reference.
- `/ingest <target>`: Mixed-format ingestion with placement routing, duplicate/overlap checking, rewrite assessment, and two-pass compilation.
- `/distill-session`: Distill conversation conclusions, root causes, and architectural decisions into atomic domain notes with diagrams.
- `/vault-query <query>`: Progressive disclosure + zero-index Okapi BM25 search and associative link traversal.
- `/vault-correct "<fact>" --stale "<old>"`: Tri-state Write-Correctness sweep (Plan preview first, SHA-256 CAS `--apply` on authoritative + living notes, historical records preserved).
- `/vault-lint`: OKF v0.3/v0.2 conformance, broken link & `wanted_pages` ranking, table pipe repair, human trust approval, and `v0.2 -> v0.3` migration.
- `/vault-graph`: Standalone zero-CDN 2D/3D force-directed graph HTML exporter and loopback viewer.
- `/vault-share` & `/vault-pull`: Privacy-audited pattern export/sanitization and safe pattern ingestion.
- `/wikiskill`: Closed-loop skill evolution with pattern dossiers and `wiki/skill-impact.md` asymmetric rollback ledger.
- `/wiki-serve`: Single-binary Go `kb-server` web reader (`goldmark` + KaTeX + Mermaid/Graphviz/SVG stage + SQLite FTS5 + 6 themes).
