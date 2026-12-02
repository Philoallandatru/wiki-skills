# llmwiki-ingest Reference

## Mixed-Format Handling Matrix

| Input Type | How to Process |
|---|---|
| `.md`, `.txt`, `.rst`, `.csv`, `.json`, `.yaml`, code | Agent `read_file` → normalize/copy via `write_file` |
| `.png`, `.jpg`, `.webp`, `.gif`, `.svg`, `.pdf` | Agent multimodal `read_file` → transcribe text/tables/diagrams to Markdown; copy key visual assets to `<target>/assets/` when helpful |
| `.html`, `.htm`, `.docx`, `.pptx`, `.xlsx`, `.epub` | `python <skill-dir>/scripts/ingest_helper.py extract <file> [--out <file.md>]` (pure Python stdlib, outputs clean Markdown + frontmatter) |
| Static Web URL | `python <skill-dir>/scripts/ingest_helper.py url <url> --out <file.md>` (use browser subagent for JS-rendered or login-gated pages) |
| Claude `.jsonl` / Codex / Cursor session | `python <skill-dir>/scripts/ingest_helper.py session <path> --out-dir <dir>` |

## Placement & Overlap Decision Guide

1. **Exact or near-duplicate filename/title** in target or sibling sub-wiki → warn user; propose merging or renaming before writing.
2. **1–2 standalone concepts** matching an existing domain (e.g., PCIe physical layer / link equalization alongside `wiki/specs/pcie-nvme-queues-and-packets.md`) → place in that domain folder (`wiki/specs/`) and cross-link.
3. **3+ tightly coupled docs or mixed media bundle** (e.g., slides + PDF + notes on one topic) → propose a dedicated nested sub-wiki folder (`wiki/specs/<topic>/` with a `README.md` index + `assets/`) and link it from the parent `index.md`.
4. **Raw material meant for concept synthesis** → stage in `sources/` (when using `llmwiki-compile` workflow) instead of landing directly in `wiki/`.

## Processing Level Recommendation Criteria

- **Light normalize (archive directly)**: already well-structured Markdown/notes; only add/fix frontmatter (`type`, `title`, `description`, `tags`, `sources`, `createdAt`) and cross-links.
- **Rewrite / optimize / compile**: noisy PDF/PPTX/HTML dumps, fragmented multi-file notes on overlapping concepts, or content that overlaps an existing wiki page and should be merged or distilled before landing in `wiki/`.
- **Stage raw**: reference specs/papers kept verbatim in `sources/` for `llmwiki-compile`.
