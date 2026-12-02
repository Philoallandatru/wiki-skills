---
name: llmwiki-review
description: Inspect, diff, approve, or reject pending wiki candidates in .llmwiki/candidates/ directly as the Agent without scripts (supporting both flat concepts/queries and nested sub-wiki target paths). Use when the user wants to review candidates, approve or reject held wiki pages, or inspect pending diffs (审核候选页面、批准或拒绝待审词条).
---

# llmwiki-review

Pure Agent workflow (no script required) for processing pending candidates in `<root>/.llmwiki/candidates/*.json`.

## Workflow

1. **List pending candidates**:
   Read or list JSON files in `<root>/.llmwiki/candidates/` (ignoring `archive/`). Present `id`, `title`, target path (`targetPath` or `wiki/<targetDirectory>/<slug>.md`), `reviewMode`, and `heldReasons`.
2. **Inspect & diff**:
   Read the selected candidate JSON (`read_file`). If the live target file already exists in `wiki/`, read it too and show the user the key differences, `schemaViolations`, and `provenanceViolations`.
3. **Approve (after user confirmation)**:
   - Check target preconditions if present: `expectTargetAbsent: true` (target must not exist) or `expectedTargetHash` (live file hash must still match).
   - Verify any `^[source]` citations point to existing files under `sources/` (skip for `provenanceState: imported` OKF pages).
   - Write `body` to the target path (`targetPath`, or `wiki/<targetDirectory>/<slug>.md`), update only the corresponding sub-wiki `index.md`/`README.md` (preserving existing structure), flush `sourceStates` into `.llmwiki/state.json` if present, update `log.md`, and remove the candidate `.json` file.
4. **Reject**:
   - Move/write the candidate JSON into `.llmwiki/candidates/archive/<id>.json` (optionally recording `rejectedAt` and `rejectReason`), remove the active candidate file, and leave `wiki/` untouched.

See [REFERENCE.md](REFERENCE.md) for candidate JSON fields and precondition details.
