---
name: llmwiki-query
description: Answer questions against any flat, hierarchical sub-wiki, or loose Markdown knowledge base using pure Agent progressive disclosure (index.md -> sub-wiki README/index -> rg -> read_file) with zero scripts, and optionally save grounded answers back into the wiki. Use when the user asks a question against the wiki/sub-wiki or wants to save an answer (--save) (查询知识库、子wiki检索问答、保存问答).
---

# llmwiki-query

Pure Agent workflow (no script required). Works uniformly on flat `llmwiki` vaults, nested sub-wikis (`Ficus-KB`), and loose Markdown folders.

## Workflow

1. **Progressive Disclosure & Search (Agent)**:
   - Start from `<root>/index.md` or `<root>/wiki/index.md` (or directory listing if no index exists) to narrow down the relevant domain or nested sub-wiki.
   - Read that sub-wiki's `index.md` or `README.md`, run targeted `rg` searches (scoped to that sub-folder when appropriate, or across the whole vault), and inspect candidate files with `read_file`.
   - Follow relevant `[[wikilinks]]` and relative `.md` links 1 hop outward to pull supporting context.
2. **Synthesize Grounded Answer (Agent)**:
   - Ground every claim strictly in the files you actually read.
   - Cite referenced pages (`[[page]]` or relative `.md` links) and preserve `^[source:START-END]` spans where present; report only files you actually read.
3. **Optional Compounding (`--save` or `--review`) (Agent)**:
   - Verify every link and `^[source]` citation in your drafted answer resolves to an existing file (direct save refuses broken or pending targets).
   - Write the saved query page into `wiki/queries/<slug>.md` or the target sub-wiki folder (`type: query`, `title`, `summary`/`description`, `sources`, `createdAt`, `updatedAt`), update the matching index and `log.md`, or stage in `.llmwiki/candidates/` if `--review` is requested.

See [REFERENCE.md](REFERENCE.md) for saved-query frontmatter and staging details.
