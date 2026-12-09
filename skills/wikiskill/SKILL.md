---
name: wikiskill
description: >-
  Evolves and hardens procedural Agent skills (SKILL.md) using empirical failure analysis, root-cause pattern dossiers, and asymmetric rollback gating. Captures recurring tool errors or user corrections into reusable wiki patterns and skill-impact ledgers before proposing minimal diffs to SKILL.md. Use when asked to improve, debug, or evolve a skill based on recent runs (/wikiskill, /evolve-skill). Don't use for general document ingestion (use ingest) or vault health linting (use vault-lint).
---

# WikiSkill: Closed-Loop Skill Evolution (`/wikiskill`)

Evolve procedural skills (`SKILL.md`) empirically from real session failures and user corrections, keeping persistent knowledge separate from live skill instructions.

---

## Core Design Principles

1. **Root-Cause Dossiers Live in the Wiki; Instructions Stay Lean**: Record observed failure traces, root causes, and verified fixes as durable notes under `wiki/agents/` (or `wiki/patterns/`), never bloating `SKILL.md` with prose history.
2. **No Wiki Cheating Inside `SKILL.md`**: Never embed `[[wikilinks]]` pointing into the vault inside a `SKILL.md` patch — every skill must remain self-contained and portable.
3. **Human-Approved Patches & Asymmetric Rollback**:
   - Never auto-modify a `SKILL.md` file unattended — present a minimal unified diff and verify test cases first.
   - Maintain an evolution ledger at `wiki/skill-impact.md`: log both `Accepted` and `Rejected` proposals. Even if a candidate `SKILL.md` patch is rolled back after regression, **never roll back** the documented failure pattern or ledger entry so future agents avoid repeating the dead end.

---

## 4-Step Evolutionary Workflow

### Step 1: Inspect Session Traces & Corrections
- Read the active conversation or compact transcript at `<appDataDir>/brain/<conversation-id>/.system_generated/logs/transcript.jsonl` (never dump raw secrets or tokens into vault notes — redact sensitive values).
- Extract concrete tool failures, schema mismatches, wrong assumptions, or user corrections affecting the target skill.

### Step 2: Compile a Pattern Dossier (`wiki/agents/` or `wiki/patterns/`)
- Check for an existing pattern note via `../../scripts/vault_query.py "<pattern>" --vault <vault> --check-duplicate --json`.
- Author or enrich an OKF v0.3 pattern note documenting:
  - **Observed Failure**: exact command/parameter error or misbehavior (redacted).
  - **Root Cause**: missing guardrail, unclear step order, or platform quirk (e.g. PowerShell 5.1 `;` vs `&&`).
  - **Minimal Corrective Directive**: smallest rule change that eliminates the failure.

### Step 3: Propose & Test Minimal `SKILL.md` Patch
- Read `wiki/skill-impact.md` (if present) so previously rejected ideas are not retried unchanged.
- Draft an atomic candidate patch to the target `SKILL.md` (keep frontmatter valid, under concise size budgets, zero `[[wikilinks]]`).
- Validate behavior against concrete baseline/regression checks before proposing the edit.

### Step 4: User Approval, Ledger Update & Lint
- Present the unified diff and verification result to the user.
- Apply the `SKILL.md` update only after confirmation; append the `Accepted` or `Rejected` outcome to `wiki/skill-impact.md`, update `log.md`, and run `../../scripts/vault_lint.py <vault> --json`.
