---
name: vault-lint
description: >-
  Audits graph health, validates OKF v0.3/v0.2 frontmatter conformance, detects broken wikilinks and relative links, ranks wanted_pages, checks trust tiers and stale_after freshness, fixes escaped table pipes, stamps human approvals, and upgrades OKF v0.2 vaults to v0.3 across loose multi-level vaults. Use when checking vault health, auditing links, migrating to OKF v0.3, or approving human review (/vault-lint, /lint). Don't use for ingesting sources (use ingest) or launching the interactive graph viewer (use vault-graph).
---

# Vault Lint & Conformance Auditor (`/vault-lint`)

Deterministic structural validation and safe remediation across loose, domain-hierarchical, and OKF v0.3/v0.2 vaults (`private/`, `diary/`, and `.`/`_`-prefixed paths strictly excluded).

---

## Core Commands

```bash
# 1. Standard audit (JSON or human summary)
python ../../scripts/vault_lint.py <vault>
python ../../scripts/vault_lint.py <vault> --json

# 2. Strict conformance mode (exit 1 on warnings such as orphans, unindexed, stale_notes)
python ../../scripts/vault_lint.py <vault> --strict --json

# 3. Repair escaped table pipes (`[[Target\|Alias]]` -> `[[Target|Alias]]`)
python ../../scripts/vault_lint.py <vault> --fix

# 4. Idempotent OKF v0.2 -> v0.3 upgrade (sets okf_version: "0.3", strips sub-index/log frontmatter)
python ../../scripts/vault_lint.py <vault> --fix --migrate-v03

# 5. Also convert resolved [[wikilinks]] into portable relative .md links
python ../../scripts/vault_lint.py <vault> --fix --migrate-v03 --portable-links

# 6. Scan unlinked plain-text mentions of existing notes
python ../../scripts/vault_lint.py <vault> --mentions --json

# 7. Stamp human trust-tier verification (OKF v0.3 §5.3)
python ../../scripts/vault_lint.py <vault> --approve-human wiki/<path/to/note.md> --actor human:<id>
```

---

## Agent Remediation Checklist

After reviewing lint JSON/summary:
1. **Broken links & top `wanted_pages`**: Fix typos, update renamed targets, or create high-demand missing pages.
2. **Orphan & unindexed notes**: Add links from the parent domain `index.md` / `README.md` and weave reciprocal links into closely related notes.
3. **Stale notes & stale syntheses**: Re-verify notes past `stale_after` or synthesis notes older than their updated dependencies; bump `updated:` once refreshed.
4. **Exit codes**: `0` healthy, `1` conformance/lint findings, `2` invalid vault or invalid `--approve-human` target.
