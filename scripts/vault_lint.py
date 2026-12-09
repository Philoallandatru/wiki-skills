#!/usr/bin/env python3
"""OKF v0.3/v0.2 conformance validator, graph auditor, and safe auto-fixer across loose/multi-level vaults."""

from __future__ import annotations

import argparse
import json
import posixpath
import re
import sys
import urllib.parse
from collections import Counter, defaultdict
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

_SCRIPT_DIR = Path(__file__).resolve().parent
if str(_SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(_SCRIPT_DIR))

from vault_common import (  # noqa: E402
    CASConflictError,
    RESERVED_FILENAMES,
    SUPPORTED_OKF_VERSION,
    atomic_write_cas,
    configure_utf8_stdio,
    derive_trust_tier,
    extract_links,
    find_vault_root,
    infer_note_group,
    inspect_frontmatter,
    is_excluded_path,
    iter_vault_markdown,
    mask_protected_spans,
    parse_iso_datetime,
    prepend_log_entry,
    sha256_bytes,
    split_frontmatter,
    strip_code_preserve_lines,
    unmask_protected_spans,
)

_ESCAPED_TABLE_PIPE_RE = re.compile(r"(\[\[[^\]\n\\]+)\\\|([^\]\n]+\]\])")
_PROTECTED_FIX_FILENAMES = frozenset(
    {"gemini.md", "agents.md", "claude.md", "skill.md", "hooks.json", "plugin.json", "log.md", "purpose.md"}
)
_FM_BOUNDARY_RE = re.compile(r"\A(\ufeff?---[ \t]*\r?\n)([\s\S]*?)(\r?\n---[ \t]*(?:\r?\n|\Z))([\s\S]*)\Z")
_WIKILINK_RE = re.compile(r"(?<!!)\[\[([^\]\n]+)\]\]")


def _encode_rel_link(path_str: str) -> str:
    parts = path_str.split("/")
    return "/".join(urllib.parse.quote(p, safe="-_.~") for p in parts)


def _strip_fragment(target: str) -> tuple[str, str]:
    if "#" in target:
        base, frag = target.split("#", 1)
        return base, "#" + frag
    return target, ""


def _resolve_target(
    source_rel: str,
    target: str,
    is_wikilink: bool,
    by_rel: dict[str, dict[str, Any]],
    by_stem: dict[str, list[dict[str, Any]]],
    by_alias: dict[str, list[dict[str, Any]]],
    vault_root: Path,
    extra_excludes: set[str],
) -> tuple[dict[str, Any] | None, str]:
    """Resolve wikilink or relative/root Markdown link -> (target_note_or_None, kind)."""
    base, _ = _strip_fragment(target.strip())
    if not base:
        return by_rel.get(source_rel), "anchor"

    if is_wikilink:
        norm = base.replace("\\", "/").lstrip("./")
        if norm.lower().endswith(".md"):
            cand = norm
        else:
            cand = norm + ".md"
        # Try direct rel, wiki/ + rel, same folder + rel
        src_dir = posixpath.dirname(source_rel)
        candidates = [
            cand,
            posixpath.join("wiki", cand) if not cand.startswith("wiki/") else cand,
            posixpath.normpath(posixpath.join(src_dir, cand)).replace("\\", "/"),
        ]
        for c in candidates:
            hit = by_rel.get(c.lower())
            if hit:
                return hit, "note"
        stem_key = Path(norm).stem.lower() if "/" in norm else norm.lower()
        stem_hits = by_stem.get(stem_key, [])
        if stem_hits:
            return stem_hits[0], "note"
        alias_hits = by_alias.get(norm.lower(), [])
        if alias_hits:
            return alias_hits[0], "note"
        return None, "missing"

    # Markdown relative or leading-'/' bundle-root link
    norm_md = base.replace("\\", "/")
    src_dir = posixpath.dirname(source_rel)
    if norm_md.startswith("/"):
        resolved_rel = posixpath.normpath(norm_md.lstrip("/")).replace("\\", "/")
    else:
        resolved_rel = posixpath.normpath(posixpath.join(src_dir, norm_md)).replace("\\", "/")
    if resolved_rel.startswith(".."):
        return None, "missing"

    if resolved_rel.lower() in by_rel:
        return by_rel[resolved_rel.lower()], "note"

    # Directory link -> dir/index.md or dir/README.md or valid static dir
    for idx_name in ("index.md", "readme.md"):
        dir_idx = posixpath.join(resolved_rel.rstrip("/"), idx_name).lower()
        if dir_idx in by_rel:
            return by_rel[dir_idx], "note"

    fs_target = vault_root / resolved_rel
    if fs_target.exists():
        return None, "asset_or_dir"
    return None, "missing"


def _fix_escaped_table_pipes(body: str) -> tuple[str, int]:
    count = 0
    in_fence = False
    out_lines: list[str] = []
    for line in body.splitlines(keepends=True):
        stripped = line.lstrip()
        if stripped.startswith(("```", "~~~")):
            in_fence = not in_fence
            out_lines.append(line)
            continue
        if not in_fence and "|" in line and "\\|" in line:
            new_line, n = _ESCAPED_TABLE_PIPE_RE.subn(r"\1|\2", line)
            count += n
            out_lines.append(new_line)
        else:
            out_lines.append(line)
    return "".join(out_lines), count


def _count_escaped_table_pipes(body: str) -> list[int]:
    lines_bad: list[int] = []
    in_fence = False
    for idx, line in enumerate(body.splitlines(), 1):
        stripped = line.lstrip()
        if stripped.startswith(("```", "~~~")):
            in_fence = not in_fence
            continue
        if not in_fence and "|" in line and _ESCAPED_TABLE_PIPE_RE.search(line):
            lines_bad.append(idx)
    return lines_bad


def _migrate_file_v03(path: Path, is_root_index: bool, rel_posix: str) -> bool:
    raw_bytes = path.read_bytes()
    raw = raw_bytes.decode("utf-8", errors="replace")
    nl = "\r\n" if "\r\n" in raw else "\n"
    meta, raw_yaml, body, has_fm = split_frontmatter(raw)
    sha = sha256_bytes(raw_bytes)

    if is_root_index:
        if not has_fm:
            new_text = f'---{nl}okf_version: "0.3"{nl}---{nl}{nl}' + body.lstrip("\r\n")
            atomic_write_cas(path, new_text, expected_sha256=sha)
            return True
        if str(meta.get("okf_version") or "").strip() == "0.3":
            return False
        if re.search(r"(?m)^okf_version\s*:", raw_yaml):
            updated_yaml = re.sub(
                r'(?m)^okf_version\s*:.*$', 'okf_version: "0.3"', raw_yaml
            )
        else:
            updated_yaml = f'okf_version: "0.3"{nl}' + raw_yaml
        new_text = f"---{nl}{updated_yaml}{nl}---{nl}" + body
        atomic_write_cas(path, new_text, expected_sha256=sha)
        return True

    # Strip accidental frontmatter on subdirectory index.md or log.md
    if rel_posix.lower() == "log.md" or path.name.lower() == "index.md":
        if has_fm:
            atomic_write_cas(path, body.lstrip("\r\n"), expected_sha256=sha)
            return True
    return False


def _rewrite_portable_links_in_note(
    path: Path,
    source_rel: str,
    by_rel: dict[str, dict[str, Any]],
    by_stem: dict[str, list[dict[str, Any]]],
    by_alias: dict[str, list[dict[str, Any]]],
    vault_root: Path,
    extra_excludes: set[str],
) -> int:
    raw_bytes = path.read_bytes()
    raw = raw_bytes.decode("utf-8", errors="replace")
    sha = sha256_bytes(raw_bytes)
    m = _FM_BOUNDARY_RE.match(raw)
    prefix = (m.group(1) + m.group(2) + m.group(3)) if m else ""
    body = m.group(4) if m else raw

    # Mask fenced/inline code + HTML comments only so wikilinks stay exposed
    masked, holders = mask_protected_spans(body)
    del masked, holders
    # Replace line by line outside code fences/inline code
    in_fence = False
    replaced_count = 0
    src_dir = posixpath.dirname(source_rel)
    out_lines: list[str] = []
    for line in body.splitlines(keepends=True):
        if line.lstrip().startswith(("```", "~~~")):
            in_fence = not in_fence
            out_lines.append(line)
            continue
        if in_fence:
            out_lines.append(line)
            continue

        # Protect inline code spans
        code_parts: list[str] = []

        def _hold_code(cm: re.Match[str]) -> str:
            code_parts.append(cm.group(0))
            return f"\x00CODE{len(code_parts)-1}\x00"

        safe_line = re.sub(r"`[^`\n]+`", _hold_code, line)

        def _repl_wiki(wm: re.Match[str]) -> str:
            nonlocal replaced_count
            inner = wm.group(1).strip()
            if "|" in inner:
                tgt, alias = inner.split("|", 1)
                tgt, alias = tgt.strip(), alias.strip()
            else:
                tgt, alias = inner, ""
            base, frag = _strip_fragment(tgt)
            hit, _ = _resolve_target(
                source_rel, base, True, by_rel, by_stem, by_alias, vault_root, extra_excludes
            )
            if not hit or hit["rel"] == source_rel:
                return wm.group(0)
            rel_href = posixpath.relpath(hit["rel"], src_dir or ".").replace("\\", "/")
            label = alias or hit["title"] or Path(hit["rel"]).stem
            replaced_count += 1
            return f"[{label}]({_encode_rel_link(rel_href)}{frag})"

        safe_line = _WIKILINK_RE.sub(_repl_wiki, safe_line)
        for idx in range(len(code_parts) - 1, -1, -1):
            safe_line = safe_line.replace(f"\x00CODE{idx}\x00", code_parts[idx])
        out_lines.append(safe_line)

    if replaced_count > 0:
        atomic_write_cas(path, prefix + "".join(out_lines), expected_sha256=sha)
    return replaced_count


def approve_human(vault_root: Path, rel_path_str: str, actor: str) -> dict[str, Any]:
    if not actor.startswith("human:") or len(actor) <= len("human:"):
        raise ValueError(f"--actor must start with 'human:<id>', got '{actor}'")

    rel = Path(rel_path_str)
    if rel.is_absolute() or ".." in rel.parts:
        raise ValueError(f"Target path must be vault-relative without '..': {rel_path_str}")
    rel_posix = rel.as_posix().lstrip("./")
    if (vault_root / "wiki").is_dir() and not rel_posix.lower().startswith("wiki/"):
        raise ValueError(f"--approve-human target must live inside wiki/: {rel_posix}")
    if is_excluded_path(Path(rel_posix)) or Path(rel_posix).name.lower() in RESERVED_FILENAMES:
        raise ValueError(f"--approve-human cannot stamp excluded or reserved file: {rel_posix}")

    target = vault_root / rel_posix
    if not target.is_file() or target.is_symlink():
        raise FileNotFoundError(f"Target note does not exist or is a symlink: {target}")

    raw_bytes = target.read_bytes()
    raw = raw_bytes.decode("utf-8", errors="replace")
    nl = "\r\n" if "\r\n" in raw else "\n"
    sha = sha256_bytes(raw_bytes)
    meta, raw_yaml, body, has_fm = split_frontmatter(raw)
    if not has_fm:
        raise ValueError(f"Cannot approve note without YAML frontmatter: {rel_posix}")

    now_iso = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    # Remove any old top-level verified block before inserting canonical OKF v0.3 verified list
    yaml_lines = raw_yaml.splitlines()
    cleaned_lines: list[str] = []
    i = 0
    while i < len(yaml_lines):
        if re.match(r"^verified\s*:", yaml_lines[i]):
            i += 1
            while i < len(yaml_lines) and (yaml_lines[i].startswith("  ") or yaml_lines[i].startswith("- ") or not yaml_lines[i].strip()):
                i += 1
            continue
        cleaned_lines.append(yaml_lines[i])
        i += 1

    cleaned_lines.append("verified:")
    cleaned_lines.append(f'  - by: "{actor}"')
    cleaned_lines.append(f'    at: "{now_iso}"')

    new_text = f"---{nl}" + nl.join(cleaned_lines) + f"{nl}---{nl}" + body
    atomic_write_cas(target, new_text, expected_sha256=sha)
    prepend_log_entry(vault_root, "verify", f"Approved `{rel_posix}` as `{actor}`")
    return {"path": rel_posix, "actor": actor, "at": now_iso, "status": "approved", "type": meta.get("type")}


def run_vault_lint(
    vault_root: Path,
    strict: bool = False,
    fix: bool = False,
    migrate_v03: bool = False,
    portable_links: bool = False,
    check_mentions: bool = False,
    extra_excludes: set[str] | None = None,
) -> dict[str, Any]:
    now_utc = datetime.now(timezone.utc)
    excludes = set(extra_excludes or set())

    notes_raw = iter_vault_markdown(
        vault_root, include_raw=False, extra_excludes=excludes, include_root_reserved=True
    )

    # First pass apply --fix / --migrate-v03 if requested
    repaired_files: list[str] = []
    migrated_files: list[str] = []
    if fix:
        for p in notes_raw:
            rel = p.relative_to(vault_root).as_posix()
            fname_low = p.name.lower()
            if migrate_v03 and (rel.lower() == "index.md" or rel.lower() == "log.md" or fname_low == "index.md"):
                if _migrate_file_v03(p, is_root_index=(rel.lower() == "index.md"), rel_posix=rel):
                    migrated_files.append(rel)
            if fname_low in _PROTECTED_FIX_FILENAMES or fname_low in RESERVED_FILENAMES:
                continue
            raw_bytes = p.read_bytes()
            raw_text = raw_bytes.decode("utf-8", errors="replace")
            m = _FM_BOUNDARY_RE.match(raw_text)
            prefix = (m.group(1) + m.group(2) + m.group(3)) if m else ""
            body = m.group(4) if m else raw_text
            fixed_body, count = _fix_escaped_table_pipes(body)
            if count > 0:
                atomic_write_cas(p, prefix + fixed_body, expected_sha256=sha256_bytes(raw_bytes))
                repaired_files.append(rel)

    # Re-scan current state after optional pipe/v03 fixes
    notes_raw = iter_vault_markdown(
        vault_root, include_raw=False, extra_excludes=excludes, include_root_reserved=True
    )
    docs: list[dict[str, Any]] = []
    by_rel: dict[str, dict[str, Any]] = {}
    by_stem: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_alias: dict[str, list[dict[str, Any]]] = defaultdict(list)

    root_okf_version: str | None = None

    for p in notes_raw:
        rel = p.relative_to(vault_root).as_posix()
        text = p.read_text(encoding="utf-8", errors="replace")
        meta, raw_yaml, body, has_fm = split_frontmatter(text)
        fm_stats = inspect_frontmatter(raw_yaml) if has_fm else {"bytes": 0, "oversized": False, "has_anchors_or_aliases": False}
        is_reserved = p.name.lower() in RESERVED_FILENAMES or rel.lower() in {"index.md", "log.md", "purpose.md", "readme.md"}

        if rel.lower() == "index.md" and has_fm and meta.get("okf_version") is not None:
            root_okf_version = str(meta.get("okf_version")).strip()

        trust_tier, stale_verif = derive_trust_tier(meta)
        doc = {
            "path_obj": p,
            "rel": rel,
            "stem": p.stem,
            "is_reserved": is_reserved,
            "meta": meta,
            "has_fm": has_fm,
            "fm_stats": fm_stats,
            "body": body,
            "title": str(meta.get("title") or p.stem).strip(),
            "type": str(meta.get("type") or "").strip(),
            "status": str(meta.get("status") or "stable").strip().lower(),
            "group": infer_note_group(rel, meta),
            "trust_tier": trust_tier,
            "stale_verification": stale_verif,
        }
        docs.append(doc)
        by_rel[rel.lower()] = doc
        if not is_reserved:
            by_stem[p.stem.lower()].append(doc)
            aliases = meta.get("aliases") or []
            if isinstance(aliases, str):
                aliases = [aliases]
            for a in aliases:
                ak = str(a).strip().lower()
                if ak:
                    by_alias[ak].append(doc)

    # Optional --portable-links pass after index structures are ready
    portable_converted = 0
    if fix and migrate_v03 and portable_links:
        for d in docs:
            if d["is_reserved"]:
                continue
            portable_converted += _rewrite_portable_links_in_note(
                d["path_obj"], d["rel"], by_rel, by_stem, by_alias, vault_root, excludes
            )
        if portable_converted > 0:
            # Reload body for graph check
            for d in docs:
                text = d["path_obj"].read_text(encoding="utf-8", errors="replace")
                _, _, d["body"], _ = split_frontmatter(text)

    # Analyze links, schemas, trust tiers, staleness, graph metrics
    missing_frontmatter: list[str] = []
    missing_type: list[str] = []
    frontmatter_violations: list[dict[str, Any]] = []
    reserved_fm_violations: list[str] = []
    table_pipe_violations: list[dict[str, Any]] = []
    broken_links: list[dict[str, Any]] = []
    wanted_counter: Counter[str] = Counter()
    stale_notes: list[dict[str, Any]] = []
    stale_verification_notes: list[str] = []
    legacy_sources_notes: list[str] = []
    broken_superseded_by: list[dict[str, Any]] = []
    trust_tier_counts: Counter[str] = Counter()

    inbound: dict[str, set[str]] = defaultdict(set)
    outbound: dict[str, set[str]] = defaultdict(set)
    indexed_targets: set[str] = set()
    link_count = 0

    for d in docs:
        rel = d["rel"]
        meta = d["meta"]
        is_res = d["is_reserved"]
        wikis, mds = extract_links(d["body"])

        # Pipe invariant on all files
        bad_lines = _count_escaped_table_pipes(d["body"])
        if bad_lines:
            table_pipe_violations.append({"file": rel, "lines": bad_lines})

        if is_res:
            if (d["path_obj"].name.lower() == "index.md" and rel.lower() != "index.md" and d["has_fm"]) or (
                rel.lower() == "log.md" and d["has_fm"]
            ):
                reserved_fm_violations.append(rel)
        else:
            trust_tier_counts[d["trust_tier"]] += 1
            if d["stale_verification"]:
                stale_verification_notes.append(rel)
            if not d["has_fm"]:
                missing_frontmatter.append(rel)
            else:
                if not d["type"]:
                    missing_type.append(rel)
                if d["fm_stats"]["oversized"] or d["fm_stats"]["has_anchors_or_aliases"]:
                    frontmatter_violations.append(
                        {
                            "file": rel,
                            "oversized": d["fm_stats"]["oversized"],
                            "has_anchors_or_aliases": d["fm_stats"]["has_anchors_or_aliases"],
                        }
                    )
            # Check legacy string sources vs {id, resource}
            sources_val = meta.get("sources")
            if isinstance(sources_val, list) and any(isinstance(s, str) for s in sources_val):
                legacy_sources_notes.append(rel)

            # Check stale_after fail-closed
            if "stale_after" in meta and meta.get("stale_after") not in (None, ""):
                stale_dt = parse_iso_datetime(meta.get("stale_after"))
                if stale_dt is None or now_utc >= stale_dt:
                    stale_notes.append({"file": rel, "stale_after": str(meta.get("stale_after"))})

            # Check superseded_by target
            if d["status"] == "deprecated" and meta.get("superseded_by"):
                sup = str(meta["superseded_by"]).strip()
                hit, kind = _resolve_target(
                    rel, sup, False, by_rel, by_stem, by_alias, vault_root, excludes
                )
                if not hit or kind == "missing":
                    broken_superseded_by.append({"file": rel, "superseded_by": sup})

        # Traverse links
        is_index_doc = d["path_obj"].name.lower() in ("index.md", "readme.md")
        for target, _, ln in wikis:
            hit, kind = _resolve_target(
                rel, target, True, by_rel, by_stem, by_alias, vault_root, excludes
            )
            if hit:
                link_count += 1
                if hit["rel"] != rel:
                    inbound[hit["rel"]].add(rel)
                    if not is_res:
                        outbound[rel].add(hit["rel"])
                    if is_index_doc:
                        indexed_targets.add(hit["rel"])
            elif kind == "missing":
                broken_links.append({"file": rel, "line": ln, "target": target, "kind": "wikilink"})
                wanted_counter[target] += 1

        for target, _, ln in mds:
            hit, kind = _resolve_target(
                rel, target, False, by_rel, by_stem, by_alias, vault_root, excludes
            )
            if hit:
                link_count += 1
                if hit["rel"] != rel:
                    inbound[hit["rel"]].add(rel)
                    if not is_res:
                        outbound[rel].add(hit["rel"])
                    if is_index_doc:
                        indexed_targets.add(hit["rel"])
            elif kind == "missing":
                broken_links.append({"file": rel, "line": ln, "target": target, "kind": "markdown"})
                wanted_counter[target] += 1

    content_docs = [d for d in docs if not d["is_reserved"]]
    orphan_notes = [d["rel"] for d in content_docs if len(inbound[d["rel"]]) == 0]
    dead_end_notes = [d["rel"] for d in content_docs if len(outbound[d["rel"]]) == 0]
    unindexed_notes = [d["rel"] for d in content_docs if d["rel"] not in indexed_targets]

    # Bridge hubs (>= 2 distinct groups among neighbors + self) & cluster cohesion
    rel_to_group = {d["rel"]: d["group"] for d in content_docs}
    bridge_hubs: list[dict[str, Any]] = []
    group_nodes: dict[str, list[str]] = defaultdict(list)
    for d in content_docs:
        group_nodes[d["group"]].append(d["rel"])
        neighbors = inbound[d["rel"]] | outbound[d["rel"]]
        neighbor_groups = {rel_to_group[n] for n in neighbors if n in rel_to_group}
        neighbor_groups.discard(d["group"])
        deg = len(neighbors)
        if len(neighbor_groups) >= 2 and deg >= 2:
            bridge_hubs.append(
                {
                    "file": d["rel"],
                    "title": d["title"],
                    "degree": deg,
                    "connected_groups": sorted([d["group"], *neighbor_groups]),
                }
            )
    bridge_hubs.sort(key=lambda x: (-x["degree"], x["file"]))

    cluster_cohesion: dict[str, float] = {}
    for grp, nodes in sorted(group_nodes.items()):
        v = len(nodes)
        if v < 2:
            cluster_cohesion[grp] = 0.0
            continue
        node_set = set(nodes)
        edges: set[tuple[str, str]] = set()
        for src in nodes:
            for dst in outbound[src]:
                if dst in node_set and src != dst:
                    edges.add(tuple(sorted((src, dst))))
        cluster_cohesion[grp] = round((2.0 * len(edges)) / (v * (v - 1)), 3)

    # Stale syntheses: synthesis updated date older than linked dependency's updated date
    updated_map: dict[str, datetime] = {}
    for d in content_docs:
        ud = parse_iso_datetime(d["meta"].get("updated") or d["meta"].get("created"))
        if ud is not None:
            updated_map[d["rel"]] = ud
    stale_syntheses: list[dict[str, Any]] = []
    for d in content_docs:
        if d["type"].lower() != "synthesis" and "/synthesis/" not in ("/" + d["rel"].lower()):
            continue
        syn_dt = updated_map.get(d["rel"])
        if syn_dt is None:
            continue
        newer_deps = []
        for dep in outbound[d["rel"]]:
            dep_dt = updated_map.get(dep)
            if dep_dt is not None and dep_dt > syn_dt:
                newer_deps.append(dep)
        if newer_deps:
            stale_syntheses.append({"file": d["rel"], "newer_dependencies": sorted(newer_deps)})

    # Optional unlinked mention scan
    unlinked_mentions: list[dict[str, Any]] = []
    if check_mentions:
        candidates = [
            (d["title"], d["rel"])
            for d in content_docs
            if d["title"] and (len(d["title"]) >= 4 or any("\u4e00" <= c <= "\u9fff" for c in d["title"]))
        ]
        for d in content_docs:
            stripped_body = strip_code_preserve_lines(d["body"])
            # Also remove existing links before checking mentions
            masked, _ = mask_protected_spans(stripped_body)
            linked = inbound[d["rel"]] | outbound[d["rel"]] | {d["rel"]}
            for cand_title, cand_rel in candidates:
                if cand_rel in linked:
                    continue
                if cand_title.lower() in masked.lower():
                    unlinked_mentions.append(
                        {"file": d["rel"], "mentions": cand_title, "target": cand_rel}
                    )

    wanted_pages = [
        {"target": t, "inbound_count": cnt}
        for t, cnt in wanted_counter.most_common(25)
    ]

    hard_errors = (
        len(broken_links)
        + len(table_pipe_violations)
        + len(missing_frontmatter)
        + len(missing_type)
        + len(frontmatter_violations)
        + len(broken_superseded_by)
    )
    warnings = (
        len(orphan_notes)
        + len(unindexed_notes)
        + len(stale_notes)
        + len(stale_verification_notes)
        + len(reserved_fm_violations)
        + len(legacy_sources_notes)
    )
    is_healthy = hard_errors == 0 and (not strict or warnings == 0)

    return {
        "vault": str(vault_root),
        "supported_okf_version": SUPPORTED_OKF_VERSION,
        "root_okf_version": root_okf_version,
        "is_healthy": is_healthy,
        "strict": strict,
        "total_files": len(docs),
        "total_content_notes": len(content_docs),
        "total_links": link_count,
        "hard_errors": hard_errors,
        "warnings": warnings,
        "trust_tier_counts": dict(trust_tier_counts),
        "broken_links": broken_links,
        "wanted_pages": wanted_pages,
        "table_pipe_violations": table_pipe_violations,
        "missing_frontmatter": missing_frontmatter,
        "missing_type": missing_type,
        "frontmatter_violations": frontmatter_violations,
        "reserved_frontmatter_violations": reserved_fm_violations,
        "broken_superseded_by": broken_superseded_by,
        "orphan_notes": orphan_notes,
        "dead_end_notes": dead_end_notes,
        "unindexed_notes": unindexed_notes,
        "stale_notes": stale_notes,
        "stale_verification_notes": stale_verification_notes,
        "legacy_sources_notes": legacy_sources_notes,
        "stale_syntheses": stale_syntheses,
        "bridge_hubs": bridge_hubs[:15],
        "cluster_cohesion": cluster_cohesion,
        "unlinked_mentions": unlinked_mentions[:50] if check_mentions else [],
        "repaired_files": repaired_files,
        "migrated_files": migrated_files,
        "portable_links_converted": portable_converted,
    }


def main(argv: list[str] | None = None) -> int:
    configure_utf8_stdio()
    parser = argparse.ArgumentParser(
        description="OKF v0.3/v0.2 validator, graph intelligence auditor, and safe auto-fixer."
    )
    parser.add_argument("vault", nargs="?", default=None, help="Vault root path")
    parser.add_argument("--strict", action="store_true", help="Fail with exit 1 on warnings too")
    parser.add_argument("--json", action="store_true", help="Emit JSON output")
    parser.add_argument("--fix", action="store_true", help="Auto-repair escaped table pipes (and apply migration flags)")
    parser.add_argument("--migrate-v03", action="store_true", help="With --fix, upgrade root index.md to okf_version 0.3 & strip sub-index/log frontmatter")
    parser.add_argument("--portable-links", action="store_true", help="With --fix --migrate-v03, convert resolved wikilinks to relative .md links")
    parser.add_argument("--mentions", action="store_true", help="Scan for unlinked plain-text mentions")
    parser.add_argument("--approve-human", default="", help="Stamp human verification onto a wiki/ note")
    parser.add_argument("--actor", default="", help="Human actor string (human:<id>) for --approve-human")
    parser.add_argument("--exclude", action="append", default=[], help="Extra dir/file exclusions")
    args = parser.parse_args(argv)

    try:
        vault_root = find_vault_root(args.vault)
    except FileNotFoundError as exc:
        print(json.dumps({"error": str(exc)}), file=sys.stderr)
        return 2

    if args.approve_human:
        try:
            res = approve_human(vault_root, args.approve_human, args.actor)
            print(json.dumps(res, ensure_ascii=False, indent=2))
            return 0
        except (ValueError, FileNotFoundError, CASConflictError) as exc:
            print(json.dumps({"error": str(exc)}, ensure_ascii=False), file=sys.stderr)
            return 2

    report = run_vault_lint(
        vault_root,
        strict=args.strict,
        fix=args.fix,
        migrate_v03=args.migrate_v03,
        portable_links=args.portable_links,
        check_mentions=args.mentions,
        extra_excludes={x for x in args.exclude if x},
    )

    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    else:
        status = "HEALTHY" if report["is_healthy"] else "ISSUES_FOUND"
        print(
            f"[{status}] {report['vault']} | okf={report['root_okf_version']} | "
            f"notes={report['total_content_notes']} | links={report['total_links']} | "
            f"errors={report['hard_errors']} | warnings={report['warnings']}"
        )
        print(f"Trust tiers: {report['trust_tier_counts']}")
        if report["broken_links"]:
            print(f"Broken links ({len(report['broken_links'])}):")
            for item in report["broken_links"][:10]:
                print(f"  - {item['file']}:{item['line']} -> {item['target']} ({item['kind']})")
        if report["table_pipe_violations"]:
            print(f"Escaped table pipes ({len(report['table_pipe_violations'])})")
        if report["orphan_notes"]:
            print(f"Orphan notes ({len(report['orphan_notes'])}): {report['orphan_notes'][:10]}")
        if report["unindexed_notes"]:
            print(f"Unindexed notes ({len(report['unindexed_notes'])})")

    return 0 if report["is_healthy"] else 1


if __name__ == "__main__":
    raise SystemExit(main())
