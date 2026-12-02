---
name: llmwiki-export
description: Export flat or hierarchical sub-wikis to portable formats (llms.txt, JSON, JSON-LD, GraphML, Marp, OKF bundles), safely import OKF bundles into concepts/ or a target sub-wiki, and manage schema.json or workflow rule extraction directly as the Agent. Use when exporting wikis, importing OKF bundles, editing schema.json, or extracting workflow rules (导出知识库、OKF导入导出、提取规则).
---

# llmwiki-export

Use [export_wiki.py](scripts/export_wiki.py) (invoked via its full skill-dir path) for deterministic serialization (`llms-txt`, `llms-full`, `json`, `json-ld`, `graphml`, `marp`, `okf`) and OKF import/round-trip; handle `schema.json` and workflow rule extraction directly as the Agent.

## Workflows

1. **Portable Export (supports `--scope <subpath>` and `--all-dirs`)**:
   ```bash
   python <skill-dir>/scripts/export_wiki.py export --root <dir> --target okf --out ./dist/bundle [--scope llm/kv-cache-ecosystem] [--all-dirs]
   python <skill-dir>/scripts/export_wiki.py export --root <dir> --target json --out ./dist/wiki.json --project-id my-proj
   ```
   Supported targets: `llms-txt`, `llms-full`, `json`, `json-ld`, `graphml`, `marp`, `okf`.
   Works on `wiki/` vaults, sub-wiki folders passed directly as `--root`, or loose Markdown trees. `okf` preserves relative paths and foreign `type`/metadata in `x-okf` while stripping internal `x-okf` on re-export.
2. **OKF Import (review-gated by default)**:
   ```bash
   python <skill-dir>/scripts/export_wiki.py import-okf <bundle-dir> --root <dir> [--target-dir concepts|llm/topic] --dry-run
   python <skill-dir>/scripts/export_wiki.py import-okf <bundle-dir> --root <dir> [--target-dir ...]           # stages candidates for llmwiki-review
   python <skill-dir>/scripts/export_wiki.py import-okf <bundle-dir> --root <dir> [--target-dir ...] --trusted # writes directly
   ```
3. **Schema & Workflow Rule Extraction (Agent)**:
   - Edit `<root>/.llmwiki/schema.json` directly (`defaultKind`, `kinds`, `seedPages`).
   - To extract workflow rules from `sources/`: read changed sources vs `.llmwiki/rule-state.json`, extract 1–6 enforceable `{category, title, description, when, then, confidence}` rules per [REFERENCE.md](REFERENCE.md), save candidates in `.llmwiki/rule-candidates/`, and export approved entries to `dist/exports/rule-candidates.json`.

See [REFERENCE.md](REFERENCE.md) for OKF round-trip rules, export schemas, and rule candidate format.
