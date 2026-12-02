# llmwiki-maintain Reference

## Lint Rules ([lint_wiki.py](scripts/lint_wiki.py))

| Rule | Severity | Tier | Checks |
|---|---|---|---|
| `broken-wikilink` | error | `deterministic` | `[[target]]` outside code not matching any page slug, relative pageId, alias, or sub-wiki `README`/`index` |
| `broken-md-link` | error | `deterministic` | Relative Markdown `.md` link pointing to a missing file |
| `pending-target` | info | `deterministic` | `[[target]]` pointing to `.llmwiki/candidates/` |
| `duplicate-concept` | error | `deterministic` | Multiple pages sharing the same normalized title |
| `broken-citation` | error / warning | `deterministic` | `^[source]` missing file / impossible range (error) or OOB line range (warning); `provenanceState: imported` exempt |
| `malformed-claim-citation` | error | `deterministic` | Unparseable `^[...]` citation |
| `empty-page` | warning | `deterministic` | Body < 50 characters |
| `missing-summary` | warning | `deterministic` | Missing both `summary` and `description` |
| `orphaned-page` | warning | `deterministic` | `orphaned: true` or all owning `sources/` deleted |
| `stale-page` | warning | `deterministic` | Owning file in `sources/` changed SHA-256 vs `.llmwiki/state.json` |
| `schema-crosslink` | warning | `deterministic` | Fewer wikilinks than `.llmwiki/schema.json` `minWikilinks` |
| `low-confidence` | warning | `provider-judgement` | Numeric `confidence < 0.5` |
| `contradicted-page` | warning | `provider-judgement` | Non-empty `contradictedBy` |

## Health Score & `.llmwiki/eval/`

- **Health Score (0–100)**: `max(0, 100 - deductions)`, where `broken-wikilink`, `broken-md-link`, `broken-citation`, `duplicate-concept` = `-4`; `contradicted-page` = `-2`; `pending-target` = `0`; others = `-1`.
- **`.llmwiki/eval/thresholds.yaml`**: optional `health_score`, `citation_coverage_percent`, `citation_precision_percent`, `citation_support_mean`, `source_utilization_rate`, `claim_level_citation_rate`.
- **`.llmwiki/eval/citation-cache.jsonl`**: JSON lines `{"key", "pageSlug", "citation", "score", "reason", "judgedAt"}`.
- **History**: `eval` appends snapshots to `.llmwiki/eval/history.jsonl`.

## CLI

- `python <skill-dir>/scripts/lint_wiki.py status [--root DIR] [--scope SUBPATH] [--all-dirs]`
- `python <skill-dir>/scripts/lint_wiki.py lint [--root DIR] [--scope SUBPATH] [--all-dirs] [--strict] [--tiered] [--json]`
- `python <skill-dir>/scripts/lint_wiki.py eval [--root DIR] [--scope SUBPATH] [--all-dirs] [--strict] [--record]`
