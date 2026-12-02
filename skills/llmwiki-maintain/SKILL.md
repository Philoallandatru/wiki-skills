---
name: llmwiki-maintain
description: Inspect wiki status, run deterministic lint/eval across flat or hierarchical sub-wikis (--scope), score citation support directly as the Agent, and perform targeted stale/orphan repair. Use when the user asks for status, lint, eval, health score, broken links, stale/orphan pages, or refresh --stale (维基体检、检查断链、质量评分、修复过期页面).
---

# llmwiki-maintain

Agent-first maintenance. Use [lint_wiki.py](scripts/lint_wiki.py) (optional, invoked via its full skill-dir path, completely read-only by default) when you want an exhaustive mechanical scan across many files; handle semantic evaluation and repairs directly as the Agent.

## Workflow

1. **Snapshot, Lint & Eval (Optional Script — Zero Side Effects)**:
   ```bash
   python <skill-dir>/scripts/lint_wiki.py status --root <dir> [--scope <subpath>] [--all-dirs]
   python <skill-dir>/scripts/lint_wiki.py lint --root <dir> [--scope <subpath>] [--all-dirs] [--strict] [--tiered]
   python <skill-dir>/scripts/lint_wiki.py eval --root <dir> [--scope <subpath>] [--all-dirs] [--record]
   ```
   - Automatically adapts to flat `wiki/concepts/`, hierarchical `wiki/<domain>/<sub-wiki>/`, or loose Markdown folders with no `wiki/` directory (use `--all-dirs` to include sibling folders like `diary/` alongside `wiki/`).
   - Validates `[[wikilinks]]`, relative Markdown `.md` links, `^[source:L1-L2]` spans, duplicate titles, stale SHA-256 hashes, `orphaned`, `confidence < 0.5`, and `contradictedBy`.
   - Loose notes without `.llmwiki/schema.json` skip noisy `missing-summary`/`empty-page` warnings unless `--strict` is set; `eval` writes `history.jsonl` only with `--record`.
2. **Semantic Citation Support (`eval --suite full`, Agent)**:
   Read uncached paragraphs carrying `^[source:start-end]` citations alongside the cited source lines (`read_file`), score each pair `0` (unsupported), `1` (partially supported), or `2` (fully supported), append verdicts to `.llmwiki/eval/citation-cache.jsonl`, and check `.llmwiki/eval/thresholds.yaml`.
3. **Repair Stale, Orphaned, or Broken Items (Agent)**:
   - **Stale pages**: recompile only the listed `staleSources` via `llmwiki-compile` (`diff --source <file>`) without touching unrelated new sources.
   - **Broken links / orphaned pages**: inspect with `read_file`, fix broken links or remove confirmed orphans with user confirmation, then update the affected sub-wiki `index.md`/`README.md` and `log.md`.

See [REFERENCE.md](REFERENCE.md) for lint rules, health score deductions, thresholds, and cache format.
