---
name: vault-share
description: >-
  Audits, sanitizes, and packages reusable wiki notes or domain sub-wikis for sharing into a team Git repository or portable public bundle while blocking private/, diary/, raw/, and underscore drafts, rewriting private entity references into neutral prose, and scrubbing local filesystem paths. Use when exporting or publishing sanitized knowledge (/vault-share, /share-pattern). Don't use for pulling shared patterns into your vault (use vault-pull) or serving the local web viewer (use wiki-serve).
---

# Vault Privacy Audit & Pattern Sharing (`/vault-share`)

Agent-first workflow to extract and sanitize reusable technical concepts, specs, and playbooks before publishing to a shared Git pattern repo or sharing externally.

---

## Hard Privacy & Air-Gap Rules

1. **Blocked Paths (Never Export)**:
   - `private/`, `diary/`, `raw/`, `archive/`, `meetings/`, `1-1/`, `journal/`
   - Any file or directory starting with `.` or `_`
   - Notes containing secrets, tokens, personal compensation/HR data, or private client contracts
2. **Dry-Run Diff First**: Always inspect candidate files and list exact redactions/rewrites before writing to any target export directory or remote repo.

---

## Agent Workflow

1. **Select & Inspect Candidates**:
   - Locate target domain notes (e.g. `wiki/specs/*.md`, `wiki/concepts/*.md`, `wiki/engineering/*.md`) using `read_file` and `rg`.
   - Confirm none sit in blocked paths or carry `status: draft` unless explicitly intended.
2. **Sanitize Copy (Leave Original Intact Unless Asked)**:
   - **Private Entity Rewriting**: Replace private organization/people/project names (and entity wikilinks pointing to unshared private dossiers) with neutral role/archetype descriptions (e.g. "internal test cluster", "enterprise storage platform").
   - **Local Path & Credential Scrubbing**: Replace machine paths (`C:\Users\...`, `/Users/...`, `/home/...`) with `/workspace/...` or relative repo paths, and verify zero API keys, internal hostnames, emails, or account IDs remain (cross-check with `rg`).
   - **Link & Frontmatter Hygiene**: Drop unshared private links/sources from `sources:` so shared files contain zero broken links, preserve KaTeX formulas and Mermaid/ASCII diagrams, and avoid escaped table pipes (`[[Target|Alias]]`).
3. **Write, Index & Verify Target Export**:
   - Copy sanitized notes to the target shared repository (`$OKF_PATTERNS_PATH` or user-specified folder), update its `index.md` / `log.md`, and run:
     ```bash
     python ../../scripts/vault_lint.py <shared_target_dir> --strict --json
     ```
   - Only commit or open a PR if the user explicitly confirms pushing/publishing.
