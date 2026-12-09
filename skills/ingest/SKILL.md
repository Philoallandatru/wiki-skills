---
name: ingest
description: >-
  Ingests mixed-format inputs (Markdown, text, HTML, PDF, images, DOCX, PPTX, XLSX, EPUB, web URLs, codebases, and transcripts) into an OKF v0.3 or loose multi-level Markdown vault. Recommends target placement to prevent topic overlap, evaluates whether to normalize, rewrite, or merge with existing notes, compiles linked pages, and updates indexes and log.md. Use when the user asks to ingest or import files, URLs, or folders into the wiki (导入文档、注入资料、归档路由). Don't use for distilling the current chat without external inputs (use distill-session) or read-only lookups (use vault-query).
---

# Knowledge Ingestion & Placement Router (`/ingest`)

Agent-first mixed-format ingestion combining **placement routing + overlap prevention** with **Google Knowledge Compiler's Two-Pass Compilation Pipeline** and OKF v0.3 conformance.

---

## Step 0: Inventory Inputs & Conditional Extraction

1. Classify every incoming item:
   - **Native Agent reading**: `.md`, `.txt`, code files, raster images (`.png`, `.jpg`, `.webp`), and `.pdf` (read directly with `read_file` / multimodal vision to capture tables, equations, and diagrams).
   - **Deterministic stdlib extraction**: For `.pptx`, `.docx`, `.xlsx`, `.epub`, `.html`, or public HTTP/HTTPS URLs — or batch directory scanning with SHA-256 caching — run:
     ```bash
     python ../../scripts/extract_source.py extract <file_or_dir> --out <vault>/raw
     # or for URLs / JSONL sessions:
     python ../../scripts/extract_source.py url "<url>" --out <vault>/raw
     ```
     (`--assets-dir` unpacks embedded PPTX/DOCX/XLSX diagrams into `raw/assets/<slug>/` for visual inspection; if a URL requires login or JS rendering, delegate fetching to the `browser` subagent.)
   - Respect exclusions: skip `.`- and `_`-prefixed files/folders, `private/`, `diary/`, `node_modules/`.

---

## Pass 1: Vault Inspection, Overlap Check & Placement Recommendation

Before writing permanent notes into `wiki/`:
1. Read `<vault>/index.md`, `<vault>/wiki/index.md` (or `README.md`), and any target domain sub-index.
2. Check for topic overlap or existing notes using the zero-index BM25 duplicate detector:
   ```bash
   python ../../scripts/vault_query.py "<topic or candidate title>" --vault <vault> --check-duplicate --json
   ```
3. **Formulate & Report Placement + Processing Advice** (report clearly to the user when the target path is broad or when overlap/merge decisions arise):
   - **Where to put it (Zero-Overlap Routing)**:
     - *If the user named a sub-directory*: inspect that folder and sibling folders for topic collisions; confirm or suggest a cleaner subfolder if overlapped.
     - *If the user named a broad root (e.g. `Ficus-KB` or `wiki/`)*: recommend the best-fitting existing domain directory (e.g. `wiki/specs/`, `wiki/llm/`), a new nested sub-wiki (`wiki/<domain>/<topic>/`) for a multi-part series, or `raw/` + `wiki/sources/` (for raw archival + compiled concept extraction).
   - **How deeply to process it**:
     - *(a) Light normalize*: clean headings/frontmatter + copy referenced figures + preserve original structure.
     - *(b) Rewrite / Synthesize / Merge*: condense noisy slides/exports, merge into an overlapping existing note (`create_safety: exists|probable`), or split multi-topic sources into atomic pages.
     - *(c) Contradiction check*: if new verified facts supersede claims in living notes, plan a `/vault-correct` sweep (`vault_correct.py` without `--apply` first).

---

## Pass 2: Compile OKF v0.3 Notes, Update Index & Lint

1. **Author Compiled Notes** in the confirmed target folder:
   - Include valid OKF v0.3 YAML frontmatter (`type`, `title`, `description`, `created`, `updated`, `tags`, `status: stable`, `sources`, `generated`). Omit `verified:` on Agent-authored notes.
   - Transcribe key diagrams into clean **Mermaid** blocks or **ASCII/Unicode** diagrams; preserve formulas in `$...$` / `$$...$$`.
   - Inject reciprocal `[[Target]]` or relative `.md` links to related notes across domains. Never escape `|` in table wikilinks (`[[Target|Alias]]`).
   - If using `raw/`, keep raw source files immutable once extracted.
2. **Update Parent Indexes & `log.md`**:
   - Add one-line annotated links in the target folder's `index.md` / `README.md` (keeping subdirectory `index.md` frontmatter-free).
   - Prepend an entry under `## YYYY-MM-DD` in `<vault>/log.md`: `- **ingest** | <Title> -> <target_path>`.
3. **Verify Integrity**:
   ```bash
   python ../../scripts/vault_lint.py <vault> --json
   ```
   Confirm `0` broken links, `0` escaped table pipes, and valid frontmatter across all modified files.
