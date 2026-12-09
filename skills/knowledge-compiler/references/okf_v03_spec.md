# Open Knowledge Format (OKF v0.3) Specification Quick Reference

OKF v0.3 standardizes compiled Markdown knowledge vaults so humans, Obsidian, Git, static web servers (`kb-server`), and AI coding agents read and maintain the same files cleanly (backward-compatible with OKF v0.2).

---

## 1. Reserved Bundle Files (`index.md`, `log.md`, `README.md`)

1. **Root `index.md` (§8.1)**:
   - Declares quoted `okf_version: "0.3"` (or legacy `"0.2"`), plus optional `title`, `description`, and top-level domain links.
2. **Subdirectory `index.md` / `README.md`**:
   - MUST NOT include YAML frontmatter.
3. **`log.md` (§9)**:
   - MUST NOT include YAML frontmatter.
   - Uses newest-first `## YYYY-MM-DD` date headings with `- **<action>** | <summary>` bullets.

---

## 2. Compiled Note Frontmatter (OKF v0.3 §4–§10)

Every non-reserved note inside `wiki/` MUST declare valid YAML frontmatter (`<= 16 KiB`, no `&`/`*` YAML anchors or aliases) with at least a non-empty `type`:

```yaml
---
type: concept # concept | entity | source-summary | synthesis | specification | playbook
title: "Canonical Note Title"
description: "One-sentence takeaway for index cards and BM25 snippets."
created: "2026-12-09"
updated: "2026-12-09"
tags:
  - domain/topic
status: stable # draft | stable | deprecated
superseded_by: "/wiki/domain/Replacement.md" # Optional with status: deprecated
stale_after: "2027-06-01T00:00:00Z" # Optional RFC 3339 or YYYY-MM-DD
sources:
  - id: primary-doc
    resource: "/raw/document.md" # Leading '/' resolves from vault root
    title: "Source Document"
generated: { by: "wiki-skills/agent", at: "2026-12-09T06:00:00Z" }
aliases:
  - "Common Acronym"
---
```

### Trust Tiers (§5.3)
- **`human-reviewed`**: Latest valid `verified` entry has `by: human:<id>` and `at >= generated.at`.
- **`machine-confirmed`**: Valid `verified` entry with `by: process:...`, `by: team:...`, or `tool/ver` and `at >= generated.at`.
- **`unverified`**: No current verification event (`verified` absent or older than `generated.at`). Agents must omit `verified:` when authoring notes.

---

## 3. Links, Paths, and Table Invariants

- **Path resolution**: Paths starting with `/` in frontmatter fields (`resource`, `sources[].resource`, `superseded_by`) resolve from the vault root; bare relative paths resolve from the note's directory.
- **Portable Links**: Both Obsidian `[[Target|Alias]]` and relative `.md` links (`[Title](relative/path.md)`) are first-class across `vault_lint.py`, `vault_graph.py`, and `kb-server`.
- **Markdown Table Pipe Rule**: Never escape `|` inside a table wikilink (`| [[Target|Alias]] |`, never `| [[Target\|Alias]] |`).
- **Privacy & Draft Exclusions**: `private/`, `diary/`, and any path segment starting with `.` or `_` are excluded from indexing, linting, querying, graphing, and serving.
