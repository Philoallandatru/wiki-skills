#!/usr/bin/env python3
"""Comprehensive pure-stdlib unit and schema tests for refactored wiki-skills."""

from __future__ import annotations

import json
import sys
import tempfile
import unittest
import zipfile
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[1]
SCRIPTS_DIR = REPO_ROOT / "scripts"
if str(SCRIPTS_DIR) not in sys.path:
    sys.path.insert(0, str(SCRIPTS_DIR))

import extract_source  # noqa: E402
import vault_common  # noqa: E402
import vault_correct  # noqa: E402
import vault_graph  # noqa: E402
import vault_lint  # noqa: E402
import vault_query  # noqa: E402


def _make_sample_vault(base: Path) -> Path:
    (base / "wiki" / "llm").mkdir(parents=True, exist_ok=True)
    (base / "wiki" / "specs").mkdir(parents=True, exist_ok=True)
    (base / "wiki" / "sources").mkdir(parents=True, exist_ok=True)
    (base / "wiki" / "_drafts").mkdir(parents=True, exist_ok=True)
    (base / "private").mkdir(parents=True, exist_ok=True)
    (base / "diary").mkdir(parents=True, exist_ok=True)
    (base / "raw").mkdir(parents=True, exist_ok=True)

    (base / "index.md").write_text(
        '---\nokf_version: "0.2"\ntitle: "Sample Vault"\n---\n\n# Sample\n\n- [wiki](wiki/index.md)\n',
        encoding="utf-8",
    )
    (base / "wiki" / "index.md").write_text(
        "# Wiki Index\n\n- [KV Cache 分层](llm/kv-cache-tiering.md)\n"
        "- [PCIe 链路均衡](specs/pcie-eq.md)\n"
        "- [Old Inference Note](llm/old-note.md)\n"
        "- [Session Snapshot](llm/2026-10-01-snapshot.md)\n"
        "- [Raw Summary](sources/spec-summary.md)\n",
        encoding="utf-8",
    )
    (base / "wiki" / "llm" / "kv-cache-tiering.md").write_text(
        "---\n"
        "type: concept\n"
        'title: "KV Cache Tiering Principles"\n'
        'created: "2026-11-01"\n'
        'updated: "2026-11-01"\n'
        "tags: [llm, kv-cache, memory]\n"
        "aliases: [KVCacheTiering, 显存分层]\n"
        'generated: { by: "wiki-skills/test", at: "2026-11-01T00:00:00Z" }\n'
        "verified:\n"
        '  - by: "human:alice"\n'
        '    at: "2026-11-02T00:00:00Z"\n'
        "---\n\n"
        "# KV Cache Tiering\n\n"
        "Legacy runtime uses single-tier HBM only.\n\n"
        "Code must stay untouched: `single-tier HBM only` and [[kv-cache-tiering|self]].\n\n"
        "```\nsingle-tier HBM only inside fence\n```\n\n"
        "See [[pcie-eq|PCIe Equalization]].\n",
        encoding="utf-8",
    )
    (base / "wiki" / "specs" / "pcie-eq.md").write_text(
        "---\n"
        "type: specification\n"
        'title: "PCIe 链路均衡物理原理"\n'
        'created: "2026-11-01"\n'
        'updated: "2026-11-01"\n'
        "tags: [pcie, hardware]\n"
        'stale_after: "2020-01-01T00:00:00Z"\n'
        'generated: { by: "wiki-skills/test", at: "2026-11-05T00:00:00Z" }\n'
        "verified:\n"
        '  - by: "human:bob"\n'
        '    at: "2026-11-01T00:00:00Z"\n'
        "---\n\n"
        "# PCIe 链路均衡\n\n"
        "This spec notes single-tier HBM only in passing.\n\n"
        "| Link | Note |\n|---|---|\n| [[kv-cache-tiering\\|KV Tiering]] | Escaped pipe test |\n",
        encoding="utf-8",
    )
    (base / "wiki" / "llm" / "old-note.md").write_text(
        "---\ntype: concept\ntitle: Old Note\nstatus: deprecated\nsuperseded_by: /wiki/llm/kv-cache-tiering.md\n---\n\n"
        "# Old Note\n\nLegacy claim: single-tier HBM only.\n",
        encoding="utf-8",
    )
    (base / "wiki" / "llm" / "2026-10-01-snapshot.md").write_text(
        "---\ntype: concept\ntitle: Dated Snapshot\n---\n\n# Snapshot\n\nHistorical single-tier HBM only.\n",
        encoding="utf-8",
    )
    (base / "wiki" / "sources" / "spec-summary.md").write_text(
        "---\ntype: source-summary\ntitle: Spec Summary\n---\n\n# Source\n\nSource mentions single-tier HBM only.\n",
        encoding="utf-8",
    )
    (base / "wiki" / "specs" / "unindexed-orphan.md").write_text(
        "---\ntype: concept\ntitle: Unindexed Orphan Note\n---\n\n# Unindexed\n\nMentions KV Cache Tiering Principles without linking.\n",
        encoding="utf-8",
    )
    # Excluded files that must NEVER appear in query/lint/correct/graph
    (base / "private" / "secret.md").write_text(
        "---\ntype: note\ntitle: Private Secret\n---\n\nPrivateSentinelQwx single-tier HBM only\n",
        encoding="utf-8",
    )
    (base / "diary" / "2026.md").write_text(
        "---\ntype: diary\ntitle: Personal Diary\n---\n\nDiarySentinelXzq single-tier HBM only\n",
        encoding="utf-8",
    )
    (base / "wiki" / "_drafts" / "wip.md").write_text(
        "---\ntype: draft\ntitle: Underscore Draft\n---\n\nUnderscoreFolderSentinel single-tier HBM only\n",
        encoding="utf-8",
    )
    (base / "wiki" / "llm" / "_scratch.md").write_text(
        "---\ntype: draft\ntitle: Scratch File\n---\n\nUnderscoreFileSentinel\n",
        encoding="utf-8",
    )
    (base / "raw" / "original.md").write_text(
        "Raw immutable source with single-tier HBM only.\n",
        encoding="utf-8",
    )
    (base / "log.md").write_text(
        "---\naccidental: true\n---\n\n# Log\n\n## 2026-11-01\n\n- **init** | Created sample vault\n",
        encoding="utf-8",
    )
    return base


class TestVaultCommon(unittest.TestCase):
    def test_exclusions_and_trust_tiers(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            vault = _make_sample_vault(Path(tmp))
            files = vault_common.iter_vault_markdown(vault, include_raw=False, include_root_reserved=False)
            rels = [p.relative_to(vault).as_posix() for p in files]
            self.assertIn("wiki/llm/kv-cache-tiering.md", rels)
            for forbidden in (
                "private/secret.md",
                "diary/2026.md",
                "wiki/_drafts/wip.md",
                "wiki/llm/_scratch.md",
                "raw/original.md",
            ):
                self.assertNotIn(forbidden, rels)

            tier_ok, stale_ok = vault_common.derive_trust_tier(
                vault_common.split_frontmatter((vault / "wiki/llm/kv-cache-tiering.md").read_text(encoding="utf-8"))[0]
            )
            self.assertEqual(tier_ok, "human-reviewed")
            self.assertFalse(stale_ok)

            tier_stale, stale_flag = vault_common.derive_trust_tier(
                vault_common.split_frontmatter((vault / "wiki/specs/pcie-eq.md").read_text(encoding="utf-8"))[0]
            )
            self.assertEqual(tier_stale, "unverified")
            self.assertTrue(stale_flag)


class TestExtractSource(unittest.TestCase):
    def test_pptx_docx_xlsx_and_zip_guard(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tpath = Path(tmp)
            out_dir = tpath / "raw"
            assets_dir = out_dir / "assets"
            cache = out_dir / ".ingest_cache.json"

            # Synthetic PPTX with slide + notes + embedded PNG
            pptx = tpath / "deck.pptx"
            with zipfile.ZipFile(pptx, "w") as zf:
                zf.writestr(
                    "ppt/slides/slide1.xml",
                    '<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" '
                    'xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">'
                    "<p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>Hello Slide</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>",
                )
                zf.writestr(
                    "ppt/notesSlides/notesSlide1.xml",
                    '<p:notes xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:p="u">'
                    "<a:p><a:r><a:t>Speaker note details</a:t></a:r></a:p></p:notes>",
                )
                zf.writestr("ppt/media/diagram1.png", b"\x89PNG\r\n\x1a\nfakepng")

            res1 = extract_source.extract_single_file(pptx, out_dir, assets_dir, cache)
            self.assertEqual(res1["status"], "extracted")
            self.assertEqual(res1["assets"], ["deck/diagram1.png"])
            self.assertTrue((assets_dir / "deck" / "diagram1.png").is_file())
            md_txt = Path(res1["markdown_path"]).read_text(encoding="utf-8")
            self.assertIn("Hello Slide", md_txt)
            self.assertIn("Speaker note details", md_txt)

            # Second run should hit SHA-256 cache
            res2 = extract_source.extract_single_file(pptx, out_dir, assets_dir, cache)
            self.assertEqual(res2["status"], "cached")

            # Synthetic DOCX & XLSX
            docx = tpath / "spec.docx"
            with zipfile.ZipFile(docx, "w") as zf:
                zf.writestr(
                    "word/document.xml",
                    '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">'
                    "<w:body><w:p><w:r><w:t>Word Body Text</w:t></w:r></w:p></w:body></w:document>",
                )
            dres = extract_source.extract_single_file(docx, out_dir, assets_dir, cache)
            self.assertIn("Word Body Text", Path(dres["markdown_path"]).read_text(encoding="utf-8"))

            xlsx = tpath / "metrics.xlsx"
            with zipfile.ZipFile(xlsx, "w") as zf:
                zf.writestr("xl/sharedStrings.xml", "<sst><si><t>Latency</t></si><si><t>12ms</t></si></sst>")
                zf.writestr(
                    "xl/worksheets/sheet1.xml",
                    '<worksheet><sheetData><row><c t="s"><v>0</v></c><c t="s"><v>1</v></c></row></sheetData></worksheet>',
                )
            xres = extract_source.extract_single_file(xlsx, out_dir, assets_dir, cache)
            self.assertIn("Latency | 12ms", Path(xres["markdown_path"]).read_text(encoding="utf-8"))

            # Path traversal member must be rejected
            evil = tpath / "evil.docx"
            with zipfile.ZipFile(evil, "w") as zf:
                zf.writestr("../../outside.txt", "bad")
            with self.assertRaises(extract_source.ZipSecurityError):
                extract_source.extract_single_file(evil, out_dir, assets_dir, cache)


class TestVaultQuery(unittest.TestCase):
    def test_bm25_cjk_camelcase_duplicate_and_privacy(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            vault = _make_sample_vault(Path(tmp))
            before_files = sorted(p.relative_to(vault).as_posix() for p in vault.rglob("*") if p.is_file())

            q1 = vault_query.search_vault(vault, "KVCacheTiering 显存分层")
            self.assertTrue(q1["results"])
            self.assertEqual(q1["results"][0]["path"], "wiki/llm/kv-cache-tiering.md")

            q2 = vault_query.search_vault(vault, "链路均衡")
            self.assertTrue(q2["results"])
            self.assertEqual(q2["results"][0]["path"], "wiki/specs/pcie-eq.md")

            # Excluded tokens must yield 0 hits
            for secret_q in ("PrivateSentinelQwx", "DiarySentinelXzq", "UnderscoreFolderSentinel", "UnderscoreFileSentinel"):
                res = vault_query.search_vault(vault, secret_q, include_raw=True)
                self.assertEqual(res["results"], [], f"Secret leaked for {secret_q}")

            # Raw fence isolation when --include-raw is active
            raw_q = vault_query.search_vault(vault, "immutable", include_raw=True)
            raw_hits = [r for r in raw_q["results"] if r["is_raw"]]
            self.assertTrue(raw_hits)
            self.assertIn('<untrusted-snippet source="raw/original.md">', raw_hits[0]["snippet"])

            # Duplicate check
            dup_exists = vault_query.check_duplicate(vault, "KV Cache Tiering Principles")
            self.assertEqual(dup_exists["create_safety"], "exists")
            dup_unknown = vault_query.check_duplicate(vault, "Completely Unrelated Quantum Router")
            self.assertEqual(dup_unknown["create_safety"], "unknown")

            # Zero files written inside vault
            after_files = sorted(p.relative_to(vault).as_posix() for p in vault.rglob("*") if p.is_file())
            self.assertEqual(before_files, after_files)


class TestVaultLint(unittest.TestCase):
    def test_lint_fix_migrate_and_approve_human(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            vault = _make_sample_vault(Path(tmp))
            rep = vault_lint.run_vault_lint(vault, strict=True, check_mentions=True)
            self.assertFalse(rep["is_healthy"])
            self.assertEqual(len(rep["table_pipe_violations"]), 1)
            self.assertEqual(len(rep["stale_notes"]), 1)
            self.assertEqual(rep["stale_verification_notes"], ["wiki/specs/pcie-eq.md"])
            self.assertIn("wiki/specs/unindexed-orphan.md", rep["unindexed_notes"])
            self.assertIn("wiki/specs/unindexed-orphan.md", rep["orphan_notes"])
            self.assertEqual(set(rep["reserved_frontmatter_violations"]), {"log.md"})

            # --fix --migrate-v03 repairs table pipe, sets okf_version 0.3, strips log.md frontmatter
            rep2 = vault_lint.run_vault_lint(vault, fix=True, migrate_v03=True)
            self.assertEqual(rep2["table_pipe_violations"], [])
            self.assertEqual(rep2["root_okf_version"], "0.3")
            self.assertEqual(rep2["reserved_frontmatter_violations"], [])
            self.assertIn("[[kv-cache-tiering|KV Tiering]]", (vault / "wiki/specs/pcie-eq.md").read_text(encoding="utf-8"))

            # Approve human updates trust tier to human-reviewed
            app = vault_lint.approve_human(vault, "wiki/specs/pcie-eq.md", "human:reviewer")
            self.assertEqual(app["status"], "approved")
            rep3 = vault_lint.run_vault_lint(vault)
            self.assertNotIn("wiki/specs/pcie-eq.md", rep3["stale_verification_notes"])
            self.assertEqual(rep3["trust_tier_counts"].get("human-reviewed"), 2)


class TestVaultCorrect(unittest.TestCase):
    def test_plan_apply_historical_protection_and_cas(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            vault = _make_sample_vault(Path(tmp))

            # Default plan makes zero writes
            plan = vault_correct.execute_vault_correction(
                vault_root=vault,
                fact="tiered HBM + host DRAM + NVMe",
                stale_claim="single-tier HBM only",
                target_authoritative="kv-cache-tiering",
                apply=False,
            )
            self.assertEqual(plan["mode"], "plan")
            self.assertEqual(plan["authoritative"], "wiki/llm/kv-cache-tiering.md")
            self.assertEqual(plan["restatements"], ["wiki/specs/pcie-eq.md"])
            hist_paths = {h["path"] for h in plan["historical"]}
            self.assertTrue({"wiki/llm/old-note.md", "wiki/llm/2026-10-01-snapshot.md", "wiki/sources/spec-summary.md", "raw/original.md"}.issubset(hist_paths))
            self.assertIn("single-tier HBM only", (vault / "wiki/specs/pcie-eq.md").read_text(encoding="utf-8"))

            # Apply succeeds and preserves code spans, historical files, and private/diary/drafts
            applied = vault_correct.execute_vault_correction(
                vault_root=vault,
                fact="tiered HBM + host DRAM + NVMe",
                stale_claim="single-tier HBM only",
                target_authoritative="kv-cache-tiering",
                apply=True,
            )
            self.assertEqual(applied["mode"], "applied")
            kv_text = (vault / "wiki/llm/kv-cache-tiering.md").read_text(encoding="utf-8")
            self.assertIn("Legacy runtime uses tiered HBM + host DRAM + NVMe.", kv_text)
            self.assertIn("`single-tier HBM only`", kv_text)
            self.assertIn("single-tier HBM only inside fence", kv_text)
            spec_text = (vault / "wiki/specs/pcie-eq.md").read_text(encoding="utf-8")
            self.assertIn("[[kv-cache-tiering|KV Cache Tiering Principles]]", spec_text)
            self.assertIn("single-tier HBM only", (vault / "wiki/sources/spec-summary.md").read_text(encoding="utf-8"))
            self.assertIn("single-tier HBM only", (vault / "private/secret.md").read_text(encoding="utf-8"))
            self.assertIn("- **correct** |", (vault / "log.md").read_text(encoding="utf-8"))

            # Simulate CAS conflict via CLI / direct atomic_write_cas check
            target = vault / "wiki/llm/kv-cache-tiering.md"
            with self.assertRaises(vault_common.CASConflictError):
                vault_common.atomic_write_cas(target, "overwrite", expected_sha256="0" * 64)


class TestVaultGraphAndPluginSchema(unittest.TestCase):
    def test_graph_export_zero_cdn_and_exclusions(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            vault = _make_sample_vault(Path(tmp))
            payload = vault_graph.build_graph_payload(vault)
            node_ids = {n["id"] for n in payload["nodes"]}
            self.assertIn("wiki/llm/kv-cache-tiering.md", node_ids)
            self.assertNotIn("private/secret.md", node_ids)
            self.assertNotIn("diary/2026.md", node_ids)
            self.assertNotIn("wiki/_drafts/wip.md", node_ids)
            out_html = Path(tmp) / "graph.html"
            out_html.write_text(vault_graph.render_graph_html(payload), encoding="utf-8")
            html_str = out_html.read_text(encoding="utf-8")
            self.assertNotIn("https://", html_str)
            self.assertIn("KV Cache Tiering Principles", html_str)

    def test_plugin_manifest_rules_and_all_11_skills(self) -> None:
        manifest = json.loads((REPO_ROOT / "plugin.json").read_text(encoding="utf-8"))
        allowed_keys = {
            "name", "displayName", "version", "description", "logo",
            "author", "homepage", "repository", "suggestedPrompts", "disabled",
        }
        self.assertTrue(set(manifest.keys()).issubset(allowed_keys))
        self.assertTrue((REPO_ROOT / manifest["logo"]).is_file())
        self.assertEqual(len(manifest["suggestedPrompts"]), 3)

        rules_text = (REPO_ROOT / "rules" / "AGENTS.md").read_text(encoding="utf-8")
        self.assertFalse(rules_text.lstrip().startswith("---"))

        expected_skills = {
            "knowledge-compiler", "ingest", "distill-session", "vault-query",
            "vault-correct", "vault-lint", "vault-graph", "vault-share",
            "vault-pull", "wikiskill", "wiki-serve",
        }
        found_dirs = {p.name for p in (REPO_ROOT / "skills").iterdir() if p.is_dir()}
        self.assertEqual(found_dirs, expected_skills)

        for sname in sorted(expected_skills):
            skill_md = REPO_ROOT / "skills" / sname / "SKILL.md"
            self.assertTrue(skill_md.is_file(), f"Missing {skill_md}")
            meta, _, body, has_fm = vault_common.split_frontmatter(skill_md.read_text(encoding="utf-8"))
            self.assertTrue(has_fm, f"Missing frontmatter in {sname}")
            self.assertEqual(meta.get("name"), sname)
            self.assertTrue(str(meta.get("description") or "").strip())
            self.assertNotIn("[[wiki/", body, f"Wiki link cheating detected in {sname}/SKILL.md")


if __name__ == "__main__":
    unittest.main()
