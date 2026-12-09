# wiki-skills

Agent-executable knowledge compiler skills adapted from [atomicstrata/llm-wiki-compiler](https://github.com/atomicstrata/llm-wiki-compiler) — zero external LLM API keys required.

Designed for **Agent-first execution** across:
- Standard `llmwiki` vaults (`sources/` + `wiki/concepts/` + `wiki/queries/`)
- Hierarchical multi-level sub-wikis (e.g. `wiki/<domain>/<sub-wiki>/`)
- Loose Markdown folders without rigid layout requirements

## Included Skills (`skills/`)

| Skill | Role | Scripts |
|---|---|---|
| [llmwiki-ingest](skills/llmwiki-ingest/SKILL.md) | Mixed-format ingestion (`.md`, `.txt`, `.html`, `.pdf`, images, `.docx`, `.pptx`, `.xlsx`, `.epub`, URLs, AI sessions) with placement routing, overlap checking & rewrite advice | `ingest_helper.py` (optional stdlib converter) |
| [llmwiki-compile](skills/llmwiki-compile/SKILL.md) | Two-phase incremental compilation, cross-source merging, line-range citations & sub-wiki index updates | None (pure Agent) |
| [llmwiki-query](skills/llmwiki-query/SKILL.md) | Progressive disclosure Q&A (`index.md` → sub-wiki `README`/`index` → `rg` → `read_file`) and answer compounding | None (pure Agent) |
| [llmwiki-review](skills/llmwiki-review/SKILL.md) | Inspect, diff, approve, or reject staged candidates in `.llmwiki/candidates/` | None (pure Agent) |
| [llmwiki-maintain](skills/llmwiki-maintain/SKILL.md) | Deterministic link/citation/duplicate/staleness scan (`--scope`, `--all-dirs`) + Agent semantic evaluation | `lint_wiki.py` (read-only by default) |
| [llmwiki-export](skills/llmwiki-export/SKILL.md) | Export to `llms-txt`, `llms-full`, `json`, `json-ld`, `graphml`, `marp`, `okf` + review-gated OKF import/round-trip | `export_wiki.py` |
| [llmwiki-serve](skills/llmwiki-serve/SKILL.md) | Serve & deploy a single-binary Go web viewer (`goldmark` + KaTeX math + Mermaid/Graphviz/SVG diagram stage + callouts + LRU cache + SQLite FTS5 `trigram` search + `Ctrl+K` palette + 6 themes & layout controls) | `kb-server` (Go source) |

## Requirements

- Python 3.9+ (standard library only; zero `pip` packages needed)
- Go 1.27.4+ (matching `go.mod`; only required on the build machine for `llmwiki-serve` local compilation or Linux cross-compilation — target servers run the single compiled binary with zero Go runtime needed)
