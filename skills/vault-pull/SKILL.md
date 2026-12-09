---
name: vault-pull
description: >-
  Safely pulls and integrates curated OKF v0.3/v0.2 notes or shared engineering patterns from an external Git repository or bundle into local domain folders (previewing diffs first, preserving private/, diary/, raw/, and local modifications). Use when importing or syncing shared team patterns into the local vault (/vault-pull, /pull-patterns). Don't use for sharing local notes outbound (use vault-share) or ingesting arbitrary binary files (use ingest).
---

# Vault Pattern Pull & Safe Merge (`/vault-pull`)

Agent-first workflow for importing vetted OKF Markdown notes from a shared Git repository (`$OKF_PATTERNS_PATH` or user-specified path/URL) into a local vault without clobbering private files or breaking domain organization.

---

## Safety Guarantees

1. **Dry-Run Preview First**: List incoming new files, identical skips, and content conflicts before copying or modifying any local file.
2. **Protected Local Boundaries**: Never write into or overwrite `private/`, `diary/`, `raw/`, `_`-prefixed paths, or root `AGENTS.md`/`purpose.md`.
3. **Overlap & Domain Routing**: Route pulled notes into matching local domain subdirectories (e.g. `wiki/specs/`, `wiki/agents/`, `wiki/engineering/`, or `wiki/patterns/`) after running `vault_query.py --check-duplicate`.

---

## Agent Workflow

1. **Fetch / Inspect Upstream Source**:
   - Update local clone of the shared repository (`git fetch` / `git pull --ff-only` on clean working tree) or inspect the specified source folder.
2. **Pre-Flight Duplicate & Conflict Check**:
   - Compare file hashes and run duplicate checks per incoming topic:
     ```bash
     python ../../scripts/vault_query.py "<note title>" --vault <vault> --check-duplicate --json
     ```
   - Skip byte-identical notes; for modified existing notes, present a concise diff and ask before overwriting local edits.
3. **Copy, Re-Link & Update Indexes**:
   - Place approved notes into their domain directories, rewrite any upstream links (`[[...]]` or relative `.md`) to match local paths, update parent `index.md` / `README.md`, and append `- **pull** | ...` under `## YYYY-MM-DD` in `<vault>/log.md`.
4. **Validate Graph Health**:
   ```bash
   python ../../scripts/vault_lint.py <vault> --fix --json
   ```
