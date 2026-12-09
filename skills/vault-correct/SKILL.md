---
name: vault-correct
description: >-
  Sweeps a corrected fact through living notes across any OKF v0.3 or loose multi-level vault using Write-Correctness Laws: updates the single authoritative note, replaces restatements with wikilinks, preserves historical records untouched, and applies edits with SHA-256 compare-and-swap. Use when correcting outdated facts or resolving contradictions (/vault-correct). Don't use for creating new notes from external files (use ingest) or schema/link auditing (use vault-lint).
---

# Vault Correct (`/vault-correct`)

Eliminate fact drift cleanly across loose multi-level folders (`wiki/<domain>/`) or OKF 4-bucket vaults without rewriting historical logs, sources, or code blocks.

---

## Write-Correctness Invariants

1. **Plan-by-Default**: Always run without `--apply` first (`0` files mutated) and inspect the tri-state classification and unified diff.
2. **Explicit `--stale` Required**: Never guess obsolete phrases heuristically.
3. **Tri-State Classification**:
   - `AUTHORITATIVE`: Single living target note (`--target "<name or relpath>"`) updated with the corrected fact (`updated:` bumped in frontmatter).
   - `RESTATEMENT`: Other living `wiki/` notes stating `--stale` in body prose -> refactored into `[[Authoritative|Title]]` wikilinks (never escaping `|` in tables).
   - `HISTORICAL`: Untouchable records (`raw/`, `wiki/sources/`, `private/`, `diary/`, `_`/` .`-prefixed paths, `archive/`, `meetings/`, `1-1/`, `journal/`, `incidents/`, dated filenames `YYYY-MM-DD` / `(YYYY-MM)`, `status: deprecated|archived|superseded|completed|done`, reserved index/log/instruction files).
4. **Span Protection & CAS**: Fenced code, inline code, HTML comments, URLs, existing links, and YAML frontmatter keys are masked; `--apply` checks SHA-256 digests atomically (`exit 2` on conflict) and prepends an audit bullet to `log.md`.

---

## Procedure

### 1. Preview Plan & Diff (Zero Writes)
```bash
python ../../scripts/vault_correct.py "<corrected fact>" --stale "<old claim>" --target "<authoritative note>" --vault <vault>
```
Optional flags:
- `--replacement "<inline phrase>"`: custom text replacing `--stale` inside the authoritative note.
- `--json`: machine-readable diff and classification report.

### 2. Apply Atomically (`--apply`)
After verifying the diff looks accurate:
```bash
python ../../scripts/vault_correct.py "<corrected fact>" --stale "<old claim>" --target "<authoritative note>" --vault <vault> --apply
```
Exit codes: `0` success, `1` validation/ambiguous-target error, `2` missing vault or SHA-256 CAS conflict.

### 3. Re-Verify Graph Integrity
```bash
python ../../scripts/vault_lint.py <vault> --json
```
