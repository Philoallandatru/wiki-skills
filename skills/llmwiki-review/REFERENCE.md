# llmwiki-review Reference

## Candidate JSON Fields (`.llmwiki/candidates/<id>.json`)

- `id`, `title`, `slug`, `summary`, `sources`, `body`, `generatedAt`
- `reviewMode`: `"forced"` | `"policy"` | `"imported"`
- `heldReasons`: list of `{"code": "...", "message": "..."}`
- **Target resolution**:
  - Hierarchical sub-wiki candidate: `targetPath` (e.g. `wiki/llm/kv-cache-tiering.md`)
  - Standard `llmwiki` / OKF candidate: `wiki/<targetDirectory>/<slug>.md` (`concepts` or `queries`)
- `okfPath`: original bundle path for OKF-imported candidates
- `expectedTargetHash` / `expectTargetAbsent`: stale-state guards; abort approval and inform the user if the live page changed since staging
- `sourceStates`: per-source SHA-256 + concept list to merge into `.llmwiki/state.json["sources"]` on approval
- `schemaViolations` / `provenanceViolations`: diagnostics captured when staged

## Index & Log Updates on Approval

- **Hierarchical sub-wiki (`Ficus-KB`)**: add a link entry in the target sub-wiki's `index.md` / `README.md` and prepend an entry under today's `## YYYY-MM-DD` in `log.md`.
- **Flat `llmwiki`**: update `wiki/index.md` and append `## [ISO] review-approve | ...` to `log.md`.
