# wiki-skills

Agent-first **OKF v0.3 Knowledge Compiler** plugin and standalone skill suite modeled after [GoogleCloudPlatform/knowledge-compiler](https://github.com/GoogleCloudPlatform/knowledge-compiler) — adapted natively for **loose and multi-level domain vaults** (such as `wiki/<domain>/<sub-wiki>/`) with a single-binary Go documentation server (`kb-server`) and zero third-party Python dependencies.

## Key Capabilities

- **Works With Any Vault Topology**: Supports flat Markdown folders, multi-level domain hierarchies (`wiki/llm/`, `wiki/specs/`, `wiki/storage/`), and Google OKF 4-bucket vaults (`wiki/{sources,entities,concepts,synthesis}/`).
- **Hard Privacy & Draft Exclusions**: All scripts and skills automatically ignore `private/`, `diary/`, `node_modules/`, and any file or folder starting with `.` or `_`.
- **OKF v0.3 Conformance & Safe Fact Sweeps**: Frontmatter schema checks, `human:` vs `machine` trust tiers (`verified.at >= generated.at`), table pipe invariants, one-command `v0.2 -> v0.3` migration, and SHA-256 CAS Write-Correctness sweeps (`vault_correct.py`).
- **Minimal Pure-Stdlib Tooling**: 6 focused Python 3.10+ stdlib scripts in [scripts/](scripts/) plus the Go `kb-server` viewer in [skills/wiki-serve/scripts/kb-server/](skills/wiki-serve/scripts/kb-server/main.go).

---

## Included Skills (`skills/`, 11 Total)

| Skill | Role | Backing Script |
|---|---|---|
| [knowledge-compiler](skills/knowledge-compiler/SKILL.md) | Vault setup, OKF v0.3 spec, 11-skill coordinator | Coordinator |
| [ingest](skills/ingest/SKILL.md) | Mixed-format ingestion with **placement routing, overlap checking & rewrite advice** | [extract_source.py](scripts/extract_source.py), [vault_query.py](scripts/vault_query.py) |
| [distill-session](skills/distill-session/SKILL.md) | Distill session conclusions & decisions into atomic domain notes with diagrams | [vault_query.py](scripts/vault_query.py), [vault_correct.py](scripts/vault_correct.py) |
| [vault-query](skills/vault-query/SKILL.md) | Progressive disclosure + zero-index multi-field Okapi BM25 search (CamelCase & CJK) | [vault_query.py](scripts/vault_query.py) |
| [vault-correct](skills/vault-correct/SKILL.md) | Tri-state fact correction (`AUTHORITATIVE` / `RESTATEMENT` / `HISTORICAL`) + SHA-256 CAS | [vault_correct.py](scripts/vault_correct.py) |
| [vault-lint](skills/vault-lint/SKILL.md) | OKF v0.3/v0.2 audit, broken links, `wanted_pages`, pipe auto-fix, `--approve-human`, `--migrate-v03` | [vault_lint.py](scripts/vault_lint.py) |
| [vault-graph](skills/vault-graph/SKILL.md) | Zero-CDN 2D force / 3D trackball knowledge graph HTML exporter & loopback viewer | [vault_graph.py](scripts/vault_graph.py) |
| [vault-share](skills/vault-share/SKILL.md) | Privacy-audited pattern export & sanitization (`private/`, `diary/`, `raw/`, `_*` blocked) | Agent-first + [vault_lint.py](scripts/vault_lint.py) |
| [vault-pull](skills/vault-pull/SKILL.md) | Dry-run-first import of curated shared patterns into local domain directories | [vault_query.py](scripts/vault_query.py), [vault_lint.py](scripts/vault_lint.py) |
| [wikiskill](skills/wikiskill/SKILL.md) | Closed-loop skill evolution with pattern dossiers & asymmetric rollback ledger | Agent-first + [vault_lint.py](scripts/vault_lint.py) |
| [wiki-serve](skills/wiki-serve/SKILL.md) | Single-binary Go `kb-server` web reader (KaTeX, Mermaid/DOT/SVG, FTS5 `trigram`, 6 themes) | [kb-server](skills/wiki-serve/scripts/kb-server/main.go) |

---

## Quick Start

### 1. Install as an Antigravity Plugin (or Link `skills/`)
Install directly from GitHub:
```bash
agy plugin install https://github.com/Philoallandatru/wiki-skills
```
Manifest ([plugin.json](plugin.json)), icon ([assets/logo.svg](assets/logo.svg)), and workspace rules ([rules/AGENTS.md](rules/AGENTS.md)) are packaged at the repository root.

### 2. Core CLI Commands
```bash
# Search with CamelCase & CJK bigram Okapi BM25
python scripts/vault_query.py "KV Cache tiering" --vault /path/to/vault --json

# Pre-ingest overlap check
python scripts/vault_query.py "Candidate Topic" --vault /path/to/vault --check-duplicate --json

# Audit links, OKF conformance, orphans & trust tiers
python scripts/vault_lint.py /path/to/vault --json

# Preview a Write-Correctness sweep (0 writes without --apply)
python scripts/vault_correct.py "New canonical fact" --stale "Old claim" --target "Note Name" --vault /path/to/vault

# Export standalone 2D/3D graph HTML or launch loopback viewer
python scripts/vault_graph.py /path/to/vault --export graph.html
python scripts/vault_graph.py /path/to/vault --serve --port 8765

# Serve full web documentation site with Go kb-server
cd skills/wiki-serve/scripts/kb-server && go run . --root /path/to/vault/wiki --addr 127.0.0.1:8787
```

---

## Verification

```bash
# Pure-stdlib Python unit & plugin schema tests
python -m unittest discover -s tests -v

# Go kb-server tests
cd skills/wiki-serve/scripts/kb-server && go test -v ./...
```

## Requirements

- **Python 3.10+** (standard library only; zero `pip` packages needed)
- **Go 1.27.4+** (build machine only, for compiling `kb-server`)
