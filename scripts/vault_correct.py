#!/usr/bin/env python3
"""Write-Correctness Laws engine (tri-state classification, masking, SHA-256 CAS) for OKF v0.3 & loose vaults."""

from __future__ import annotations

import argparse
import difflib
import json
import os
import re
import sys
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

_SCRIPT_DIR = Path(__file__).resolve().parent
if str(_SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(_SCRIPT_DIR))

from vault_common import (  # noqa: E402
    CASConflictError,
    HISTORICAL_DIRS,
    HISTORICAL_STATUSES,
    RESERVED_FILENAMES,
    atomic_write_cas,
    configure_utf8_stdio,
    find_vault_root,
    is_excluded_path,
    mask_protected_spans,
    prepend_log_entry,
    sha256_bytes,
    split_frontmatter,
    unmask_protected_spans,
)

_DATE_IN_NAME_RE = re.compile(r"(?:\b\d{4}-\d{2}-\d{2}\b|\(\d{4}-\d{2}\))")
_FM_BOUNDARY_RE = re.compile(r"\A(\ufeff?---[ \t]*\r?\n)([\s\S]*?)(\r?\n---[ \t]*(?:\r?\n|\Z))([\s\S]*)\Z")


def is_historical_note(rel: Path, meta: dict[str, Any]) -> tuple[bool, str]:
    """Return (True, reason) if path/metadata marks note as immutable historical record."""
    parts_low = [p.lower() for p in rel.parts]
    for p in parts_low[:-1]:
        if p in HISTORICAL_DIRS:
            return True, f"Immutable record directory '{p}/'"
    if len(parts_low) >= 2 and parts_low[0] == "wiki" and parts_low[1] == "sources":
        return True, "Source summary in 'wiki/sources/' is immutable"
    if _DATE_IN_NAME_RE.search(rel.name):
        return True, "Dated filename indicates historical snapshot"
    status = str(meta.get("status") or "").strip().lower()
    if status in HISTORICAL_STATUSES:
        return True, f"Frontmatter status '{status}' is historical"
    return False, ""


def _walk_candidate_files(vault_root: Path) -> list[Path]:
    """Walk vault files skipping private/, diary/, symlinks, and . / _ prefixed paths."""
    results: list[Path] = []
    for current, dirnames, filenames in os.walk(vault_root, followlinks=False):
        cur = Path(current)
        kept: list[str] = []
        for d in sorted(dirnames):
            dp = cur / d
            if dp.is_symlink():
                continue
            rel = dp.relative_to(vault_root)
            if is_excluded_path(rel):
                continue
            kept.append(d)
        dirnames[:] = kept
        for fn in sorted(filenames):
            if not fn.lower().endswith(".md"):
                continue
            fp = cur / fn
            if fp.is_symlink():
                continue
            rel = fp.relative_to(vault_root)
            if is_excluded_path(rel):
                continue
            results.append(fp)
    return sorted(results, key=lambda p: p.relative_to(vault_root).as_posix().lower())


def _bump_updated_frontmatter(raw_yaml: str, today: str, nl: str) -> str:
    if not raw_yaml.strip():
        return f'updated: "{today}"'
    if re.search(r"(?m)^updated\s*:", raw_yaml):
        return re.sub(r"(?m)^updated\s*:.*$", f'updated: "{today}"', raw_yaml)
    return raw_yaml.rstrip("\r\n") + f'{nl}updated: "{today}"'


def _replace_masked(body: str, needle: str, repl: str) -> tuple[str, int]:
    masked, holders = mask_protected_spans(body)
    count = masked.count(needle)
    if count == 0:
        return body, 0
    updated_masked = masked.replace(needle, repl)
    return unmask_protected_spans(updated_masked, holders), count


def _matches_target(rel_posix: str, stem: str, title: str, target_spec: str) -> bool:
    t = target_spec.replace("\\", "/").strip().lower()
    t_no_ext = t[:-3] if t.endswith(".md") else t
    rel_low = rel_posix.lower()
    rel_no_ext = rel_low[:-3] if rel_low.endswith(".md") else rel_low
    return (
        t == rel_low
        or t_no_ext == rel_no_ext
        or t_no_ext == stem.lower()
        or t == title.strip().lower()
    )


def plan_vault_correction(
    vault_root: Path,
    fact: str,
    stale_claim: str,
    target_authoritative: str | None = None,
    replacement: str | None = None,
) -> dict[str, Any]:
    """Classify vault notes into AUTHORITATIVE / RESTATEMENT / HISTORICAL and compute unified diffs."""
    if not stale_claim:
        raise ValueError("--stale must be a non-empty string")

    today = datetime.now(timezone.utc).strftime("%Y-%m-%d")
    candidates = _walk_candidate_files(vault_root)

    historical: list[dict[str, str]] = []
    living_notes: list[dict[str, Any]] = []

    for fp in candidates:
        rel = fp.relative_to(vault_root)
        rel_posix = rel.as_posix()
        if fp.name.lower() in RESERVED_FILENAMES or any(
            p.lower() in {"rules", "skills", ".agents", ".gemini"} for p in rel.parts[:-1]
        ):
            continue

        raw_bytes = fp.read_bytes()
        sha = sha256_bytes(raw_bytes)
        raw_text = raw_bytes.decode("utf-8", errors="replace")
        meta, raw_yaml, body, has_fm = split_frontmatter(raw_text)

        is_hist, hist_reason = is_historical_note(rel, meta)
        if is_hist:
            masked_body, _ = mask_protected_spans(body)
            if stale_claim in masked_body or (
                target_authoritative
                and _matches_target(rel_posix, fp.stem, str(meta.get("title") or fp.stem), target_authoritative)
            ):
                historical.append({"path": rel_posix, "reason": hist_reason})
            continue

        masked_body, _ = mask_protected_spans(body)
        has_stale = stale_claim in masked_body
        living_notes.append(
            {
                "path_obj": fp,
                "rel": rel_posix,
                "stem": fp.stem,
                "title": str(meta.get("title") or fp.stem).strip(),
                "sha256": sha,
                "raw_text": raw_text,
                "has_fm": has_fm,
                "raw_yaml": raw_yaml,
                "body": body,
                "has_stale": has_stale,
            }
        )

    # Resolve single AUTHORITATIVE note
    auth_note: dict[str, Any] | None = None
    if target_authoritative:
        matched = [
            n
            for n in living_notes
            if _matches_target(n["rel"], n["stem"], n["title"], target_authoritative)
        ]
        if len(matched) == 0:
            raise ValueError(
                f"Target authoritative note '{target_authoritative}' not found among living notes"
            )
        if len(matched) > 1:
            paths = ", ".join(n["rel"] for n in matched)
            raise ValueError(f"Ambiguous --target '{target_authoritative}', matched: {paths}")
        auth_note = matched[0]
    else:
        stale_hits = [n for n in living_notes if n["has_stale"]]
        if len(stale_hits) == 1:
            auth_note = stale_hits[0]
        elif len(stale_hits) > 1:
            paths = ", ".join(n["rel"] for n in stale_hits)
            raise ValueError(
                f"Multiple living notes match stale claim ({paths}); pass --target to designate the single AUTHORITATIVE note"
            )
        else:
            raise ValueError("No living notes match stale claim and no --target was given")

    auth_stem = auth_note["stem"]
    auth_title = auth_note["title"]
    wikilink_ref = (
        f"[[{auth_stem}]]"
        if auth_stem.lower() == auth_title.lower()
        else f"[[{auth_stem}|{auth_title}]]"
    )
    auth_repl = replacement if replacement is not None else fact

    mutations: list[dict[str, Any]] = []
    restatements: list[str] = []

    def _build_edit(note: dict[str, Any], new_body: str, role: str, replacements: int) -> dict[str, Any]:
        nl = "\r\n" if "\r\n" in note["raw_text"] else "\n"
        if note["has_fm"]:
            m = _FM_BOUNDARY_RE.match(note["raw_text"])
            new_yaml = _bump_updated_frontmatter(note["raw_yaml"], today, nl)
            new_text = f"---{nl}{new_yaml}{m.group(3)}{new_body}"
        else:
            new_text = new_body
        diff_lines = list(
            difflib.unified_diff(
                note["raw_text"].splitlines(keepends=True),
                new_text.splitlines(keepends=True),
                fromfile=f"a/{note['rel']}",
                tofile=f"b/{note['rel']}",
                n=2,
            )
        )
        return {
            "role": role,
            "path": note["rel"],
            "abs_path": str(note["path_obj"]),
            "pre_sha256": note["sha256"],
            "replacements": replacements,
            "new_text": new_text,
            "diff": "".join(diff_lines),
        }

    # Authoritative note mutation
    new_auth_body, auth_cnt = _replace_masked(auth_note["body"], stale_claim, auth_repl)
    if auth_cnt == 0 and fact not in auth_note["body"]:
        sep = "\n\n" if auth_note["body"].endswith("\n") else "\n\n"
        new_auth_body = auth_note["body"].rstrip() + f"{sep}> **Correction ({today}):** {fact}\n"
        auth_cnt = 1
    if new_auth_body != auth_note["body"]:
        mutations.append(_build_edit(auth_note, new_auth_body, "authoritative", auth_cnt))

    # Restatement living notes
    for n in living_notes:
        if n["rel"] == auth_note["rel"] or not n["has_stale"]:
            continue
        new_body, cnt = _replace_masked(n["body"], stale_claim, wikilink_ref)
        if cnt > 0 and new_body != n["body"]:
            restatements.append(n["rel"])
            mutations.append(_build_edit(n, new_body, "restatement", cnt))

    return {
        "vault": str(vault_root),
        "mode": "plan",
        "fact": fact,
        "stale_claim": stale_claim,
        "authoritative": auth_note["rel"],
        "wikilink": wikilink_ref,
        "restatements": restatements,
        "historical": historical,
        "mutations": [
            {
                "role": m["role"],
                "path": m["path"],
                "pre_sha256": m["pre_sha256"],
                "replacements": m["replacements"],
                "diff": m["diff"],
            }
            for m in mutations
        ],
        "_internal_mutations": mutations,
    }


def execute_vault_correction(
    vault_root: Path,
    fact: str,
    stale_claim: str,
    target_authoritative: str | None = None,
    replacement: str | None = None,
    apply: bool = False,
) -> dict[str, Any]:
    plan = plan_vault_correction(
        vault_root=vault_root,
        fact=fact,
        stale_claim=stale_claim,
        target_authoritative=target_authoritative,
        replacement=replacement,
    )
    internal_muts = plan.pop("_internal_mutations", [])
    if not apply:
        return plan

    applied_paths: list[str] = []
    for mut in internal_muts:
        atomic_write_cas(
            Path(mut["abs_path"]),
            mut["new_text"],
            expected_sha256=mut["pre_sha256"],
        )
        applied_paths.append(mut["path"])

    if applied_paths:
        details = [f"Stale claim `{stale_claim}` -> authoritative `{plan['authoritative']}`"]
        if plan["restatements"]:
            details.append("Refactored restatements: " + ", ".join(f"`{p}`" for p in plan["restatements"]))
        prepend_log_entry(vault_root, "correct", f"Updated `{plan['authoritative']}`: {fact}", details)

    plan["mode"] = "applied"
    plan["applied_files"] = applied_paths
    return plan


def main(argv: list[str] | None = None) -> int:
    configure_utf8_stdio()
    parser = argparse.ArgumentParser(
        description="Write-Correctness Laws engine: Plan-by-default diff preview and SHA-256 CAS apply."
    )
    parser.add_argument("fact", help="Corrected canonical fact as it is now true")
    parser.add_argument("--stale", required=True, help="Exact obsolete claim string to sweep")
    parser.add_argument("--target", default=None, help="Authoritative note name, title, or relative path")
    parser.add_argument("--replacement", default=None, help="Optional custom inline phrase for authoritative note")
    parser.add_argument("--vault", default=None, help="Vault root path")
    parser.add_argument("--apply", action="store_true", help="Atomically apply changes with SHA-256 CAS")
    parser.add_argument("--dry-run", action="store_true", help="Explicit synonym for default Plan preview")
    parser.add_argument("--json", action="store_true", help="Emit JSON output")
    args = parser.parse_args(argv)

    try:
        vault_root = find_vault_root(args.vault)
    except FileNotFoundError as exc:
        print(json.dumps({"error": str(exc)}), file=sys.stderr)
        return 2

    apply_flag = bool(args.apply) and not bool(args.dry_run)
    try:
        result = execute_vault_correction(
            vault_root=vault_root,
            fact=args.fact,
            stale_claim=args.stale,
            target_authoritative=args.target,
            replacement=args.replacement,
            apply=apply_flag,
        )
    except CASConflictError as exc:
        print(json.dumps({"error": str(exc)}), file=sys.stderr)
        return 2
    except ValueError as exc:
        print(json.dumps({"error": str(exc)}), file=sys.stderr)
        return 1

    if args.json:
        print(json.dumps(result, ensure_ascii=False, indent=2))
    else:
        print(f"Mode: {result['mode'].upper()} | Authoritative: {result['authoritative']}")
        print(f"Restatements ({len(result['restatements'])}): {result['restatements']}")
        print(f"Historical preserved ({len(result['historical'])}): {[h['path'] for h in result['historical']]}")
        for m in result["mutations"]:
            print(m["diff"])

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
