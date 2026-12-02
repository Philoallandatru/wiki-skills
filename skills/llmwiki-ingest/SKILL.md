---
name: llmwiki-ingest
description: Ingest mixed-type inputs (Markdown, text, HTML, PDF, images, DOCX/PPTX/XLSX/EPUB, web URLs, AI sessions) into a loose, sub-wiki, or standard llmwiki vault. Recommends target placement to avoid overlap, assesses whether content needs normalization/rewriting/merging, and updates indexes and log.md. Use when ingesting documents or multi-format bundles (导入混合文件、注入文档、判断归档位置、格式转换).
---

# llmwiki-ingest

Agent-first mixed-format ingestion with **placement routing**, **overlap checking**, and **optimization assessment**.

## Workflow

1. **Inventory Inputs & Inspect Vault Structure (Agent)**:
   - List all incoming items and classify by type (`.md`/`.txt`/code, `.html`, `.pdf`/images, `.docx`/`.pptx`/`.xlsx`/`.epub`, URLs, AI sessions).
   - Read `<root>/index.md`, `<root>/wiki/index.md`, and relevant sub-wiki `index.md`/`README.md` files; use `rg` on titles/keywords to find existing related or overlapping pages.
2. **Recommend Placement & Processing Level (Report to User First)**:
   - **Where to put it (no overlap)**:
     - If user named a sub-directory: check it and sibling folders for filename/topic collisions and suggest adjustments if overlapping.
     - If user named a broad root (e.g. `Ficus-KB` or `wiki/`): recommend the best-fitting existing sub-wiki (e.g. `wiki/specs/`), a new nested sub-wiki (`wiki/specs/<topic>/` for multi-doc series), or `sources/` (if compiling via `llmwiki-compile`), explaining why and noting any related pages.
   - **Whether to normalize / rewrite / optimize**: advise whether each item should be (a) lightly normalized (frontmatter + Markdown conversion + `assets/`), (b) rewritten/merged with overlapping existing pages or compiled via `llmwiki-compile`, or (c) kept raw in `sources/`.
3. **Convert & Write (Agent + optional [ingest_helper.py](scripts/ingest_helper.py))**:
   - `.md`/`.txt`/code: read & write directly (`read_file` / `write_file`).
   - Images & `.pdf`: read directly with multimodal `read_file` to transcribe text/tables/diagrams (copy binary figures to `assets/` if referenced).
   - `.html`/`.docx`/`.pptx`/`.xlsx`/`.epub`, static URLs, or sessions: run `<skill-dir>/scripts/ingest_helper.py` (`extract`, `url`, or `session`), or use the browser subagent for JS/auth-gated URLs.
4. **Update Target Index & `log.md` (Agent)**:
   - Add entries to the target sub-wiki's `index.md`/`README.md` and update `log.md` (top-down `## YYYY-MM-DD` in OKF vaults; bottom append in `llmwiki`).

See [REFERENCE.md](REFERENCE.md) for format handling, overlap checklist, rewrite criteria, and CLI flags.
