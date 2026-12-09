#!/usr/bin/env python3
"""Stateless pure-stdlib multi-field Okapi BM25 search and pre-ingest duplicate detector."""

from __future__ import annotations

import argparse
import json
import math
import re
import sys
from collections import Counter
from pathlib import Path
from typing import Any

_SCRIPT_DIR = Path(__file__).resolve().parent
if str(_SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(_SCRIPT_DIR))

from vault_common import (  # noqa: E402
    HISTORICAL_STATUSES,
    RESERVED_FILENAMES,
    configure_utf8_stdio,
    derive_trust_tier,
    find_vault_root,
    infer_note_group,
    iter_vault_markdown,
    split_frontmatter,
    strip_code_preserve_lines,
)

BM25_K1 = 1.5
BM25_B = 0.75

FIELD_WEIGHTS = {
    "title": 3.0,
    "aliases": 2.5,
    "tags": 2.0,
    "headings": 1.5,
    "body": 1.0,
}

DEPRECATED_FACTOR = 0.4
RAW_WEIGHT_FACTOR = 0.7

_CAMEL_BOUNDARY_RE = re.compile(r"(?<=[a-z0-9])(?=[A-Z])|(?<=[A-Z])(?=[A-Z][a-z])")
_ASCII_WORD_RE = re.compile(r"[a-z0-9]+")
_CJK_RUN_RE = re.compile(r"[\u4e00-\u9fff\u3400-\u4dbf]+")
_HEADING_RE = re.compile(r"^#{1,6}\s+(.+)$", re.MULTILINE)


def tokenize(text: str) -> list[str]:
    """Identifier-aware + CJK unigram/bigram tokenizer (linear pass, zero external deps)."""
    if not text:
        return []
    tokens: list[str] = []
    # Split identifiers on separators and CamelCase / ACRONYMBoundary
    split_text = _CAMEL_BOUNDARY_RE.sub(" ", text)
    split_text = re.sub(r"[-_./:\\]+", " ", split_text)

    for m in _ASCII_WORD_RE.finditer(split_text.lower()):
        tok = m.group(0)
        if tok:
            tokens.append(tok)

    for cm in _CJK_RUN_RE.finditer(text):
        run = cm.group(0)
        for ch in run:
            tokens.append(ch)
        for idx in range(len(run) - 1):
            tokens.append(run[idx : idx + 2])
    return tokens


def _normalize_name(text: str) -> str:
    return re.sub(r"[\s\-_/\\:：·•]+", "", text.strip().lower())


def _extract_snippet(body: str, query_tokens: set[str], is_raw: bool, rel_posix: str) -> str:
    clean_lines = [line.strip() for line in strip_code_preserve_lines(body).splitlines() if line.strip()]
    best_line = ""
    best_hits = -1
    for line in clean_lines[:200]:
        line_tokens = set(tokenize(line))
        hits = len(line_tokens & query_tokens)
        if hits > best_hits:
            best_hits = hits
            best_line = line
        if hits >= len(query_tokens) and hits > 0:
            break
    if not best_line and clean_lines:
        best_line = clean_lines[0]
    snippet = best_line[:220]
    if is_raw:
        return f'<untrusted-snippet source="{rel_posix}">{snippet}</untrusted-snippet>'
    return snippet


def _collect_documents(
    vault_root: Path,
    include_raw: bool,
    extra_excludes: set[str] | None,
    federated_dirs: list[Path] | None = None,
) -> list[dict[str, Any]]:
    docs: list[dict[str, Any]] = []
    roots: list[tuple[Path, str]] = [(vault_root, "local")]
    for fdir in federated_dirs or []:
        if fdir.is_dir():
            roots.append((fdir, "federated"))

    for root, origin in roots:
        for fp in iter_vault_markdown(root, include_raw=include_raw, extra_excludes=extra_excludes):
            if fp.name.lower() in RESERVED_FILENAMES:
                continue
            rel = fp.relative_to(root).as_posix()
            raw_text = fp.read_text(encoding="utf-8", errors="replace")
            meta, _, body, _ = split_frontmatter(raw_text)
            is_raw = rel.lower().startswith("raw/")
            title = str(meta.get("title") or fp.stem).strip()
            aliases = meta.get("aliases") or []
            if isinstance(aliases, str):
                aliases = [aliases]
            tags = meta.get("tags") or []
            if isinstance(tags, str):
                tags = [tags]
            headings = _HEADING_RE.findall(body)
            status = str(meta.get("status") or "stable").strip().lower()
            trust_tier, _ = derive_trust_tier(meta)

            fields_text = {
                "title": title,
                "aliases": " ".join(str(a) for a in aliases),
                "tags": " ".join(str(t) for t in tags),
                "headings": " ".join(headings),
                "body": body,
            }
            field_tokens = {k: tokenize(v) for k, v in fields_text.items()}
            field_counts = {k: Counter(toks) for k, toks in field_tokens.items()}
            docs.append(
                {
                    "origin": origin,
                    "root": root,
                    "path": rel,
                    "abs_path": str(fp),
                    "stem": fp.stem,
                    "title": title,
                    "aliases": [str(a) for a in aliases],
                    "tags": [str(t) for t in tags],
                    "type": str(meta.get("type") or "").strip(),
                    "group": infer_note_group(rel, meta),
                    "status": status,
                    "trust_tier": trust_tier,
                    "is_raw": is_raw,
                    "body": body,
                    "field_tokens": field_tokens,
                    "field_counts": field_counts,
                    "title_tokens": set(field_tokens["title"]) | set(field_tokens["aliases"]),
                }
            )
    return docs


def search_vault(
    vault_root: Path,
    query: str,
    top_k: int = 10,
    include_raw: bool = False,
    federated_dirs: list[Path] | None = None,
    extra_excludes: set[str] | None = None,
) -> dict[str, Any]:
    docs = _collect_documents(
        vault_root,
        include_raw=include_raw,
        extra_excludes=extra_excludes,
        federated_dirs=federated_dirs,
    )
    q_tokens = tokenize(query)
    q_unique = list(dict.fromkeys(q_tokens))
    q_set = set(q_unique)
    n_docs = len(docs)

    if n_docs == 0 or not q_unique:
        return {
            "vault": str(vault_root),
            "query": query,
            "total_docs": n_docs,
            "results": [],
        }

    # Compute document frequencies across union of tokens per doc and average field lengths
    df: Counter[str] = Counter()
    avg_len: dict[str, float] = {}
    for field in FIELD_WEIGHTS:
        avg_len[field] = sum(len(d["field_tokens"][field]) for d in docs) / n_docs or 1.0

    for d in docs:
        doc_vocab: set[str] = set()
        for field in FIELD_WEIGHTS:
            doc_vocab.update(d["field_counts"][field].keys())
        for tok in doc_vocab:
            df[tok] += 1

    scored: list[tuple[float, dict[str, Any]]] = []
    for d in docs:
        score = 0.0
        for field, weight in FIELD_WEIGHTS.items():
            counts = d["field_counts"][field]
            flen = len(d["field_tokens"][field])
            if flen == 0:
                continue
            norm = 1.0 - BM25_B + BM25_B * (flen / avg_len[field])
            for tok in q_unique:
                tf = counts.get(tok, 0)
                if tf == 0:
                    continue
                doc_freq = df.get(tok, 0)
                idf = math.log(1.0 + (n_docs - doc_freq + 0.5) / (doc_freq + 0.5))
                tf_norm = (tf * (BM25_K1 + 1.0)) / (tf + BM25_K1 * norm)
                score += weight * idf * tf_norm

        if score <= 0.0:
            continue
        if d["status"] in HISTORICAL_STATUSES:
            score *= DEPRECATED_FACTOR
        if d["is_raw"]:
            score *= RAW_WEIGHT_FACTOR
        scored.append((score, d))

    scored.sort(key=lambda item: (-item[0], item[1]["path"]))
    results = []
    for score, d in scored[: max(1, top_k)]:
        results.append(
            {
                "path": d["path"],
                "origin": d["origin"],
                "title": d["title"],
                "type": d["type"],
                "group": d["group"],
                "status": d["status"],
                "trust_tier": d["trust_tier"],
                "tags": d["tags"],
                "is_raw": d["is_raw"],
                "score": round(score, 4),
                "snippet": _extract_snippet(d["body"], q_set, d["is_raw"], d["path"]),
            }
        )

    return {
        "vault": str(vault_root),
        "query": query,
        "total_docs": n_docs,
        "results": results,
    }


def check_duplicate(
    vault_root: Path,
    candidate: str,
    top_k: int = 5,
    extra_excludes: set[str] | None = None,
) -> dict[str, Any]:
    docs = _collect_documents(vault_root, include_raw=False, extra_excludes=extra_excludes)
    cand_norm = _normalize_name(candidate)
    cand_tokens = {t for t in tokenize(candidate) if len(t) >= 2 or "\u4e00" <= t <= "\u9fff"}

    exact_matches: list[dict[str, Any]] = []
    overlap_candidates: list[tuple[float, dict[str, Any]]] = []

    for d in docs:
        names = [d["title"], d["stem"], *d["aliases"]]
        normalized_names = [_normalize_name(n) for n in names if n]
        if cand_norm and cand_norm in normalized_names:
            exact_matches.append(
                {
                    "path": d["path"],
                    "title": d["title"],
                    "group": d["group"],
                    "match_reason": "exact_title_or_alias",
                    "jaccard": 1.0,
                }
            )
            continue
        title_toks = d["title_tokens"]
        if cand_tokens and title_toks:
            inter = cand_tokens & title_toks
            union = cand_tokens | title_toks
            jaccard = len(inter) / len(union)
            containment = len(inter) / min(len(cand_tokens), len(title_toks))
            sub_match = any(
                cand_norm and n and (cand_norm in n or n in cand_norm) and min(len(cand_norm), len(n)) >= 4
                for n in normalized_names
            )
            combined = max(jaccard, 0.75 * containment if sub_match else 0.0)
            if combined >= 0.42:
                overlap_candidates.append((combined, d))

    bm25_out = search_vault(vault_root, candidate, top_k=top_k, include_raw=False, extra_excludes=extra_excludes)
    overlap_candidates.sort(key=lambda x: (-x[0], x[1]["path"]))

    if exact_matches:
        safety = "exists"
        matches = exact_matches[:top_k]
    elif overlap_candidates and overlap_candidates[0][0] >= 0.55:
        safety = "probable"
        matches = [
            {
                "path": d["path"],
                "title": d["title"],
                "group": d["group"],
                "match_reason": "title_overlap",
                "jaccard": round(score, 3),
            }
            for score, d in overlap_candidates[:top_k]
        ]
    elif bm25_out["results"] and bm25_out["results"][0]["score"] >= 12.0:
        safety = "probable"
        matches = [
            {
                "path": r["path"],
                "title": r["title"],
                "group": r["group"],
                "match_reason": "high_bm25",
                "score": r["score"],
            }
            for r in bm25_out["results"][:top_k]
        ]
    else:
        safety = "unknown"
        matches = [
            {
                "path": r["path"],
                "title": r["title"],
                "group": r["group"],
                "match_reason": "related",
                "score": r["score"],
            }
            for r in bm25_out["results"][:top_k]
        ]

    return {
        "vault": str(vault_root),
        "candidate": candidate,
        "create_safety": safety,
        "matches": matches,
        "bm25_top": bm25_out["results"],
    }


def main(argv: list[str] | None = None) -> int:
    configure_utf8_stdio()
    parser = argparse.ArgumentParser(
        description="Zero-index Okapi BM25 vault search and pre-ingest duplicate detector."
    )
    parser.add_argument("query", help="Search query or candidate note title/topic")
    parser.add_argument("--vault", default=None, help="Vault root path (auto-discovered if omitted)")
    parser.add_argument("--top-k", type=int, default=10, help="Maximum results to return")
    parser.add_argument("--include-raw", action="store_true", help="Include raw/ sources at 0.7x weight")
    parser.add_argument("--federated", action="append", default=[], help="Additional shared OKF repo root")
    parser.add_argument("--exclude", action="append", default=[], help="Additional directory/file name to exclude")
    parser.add_argument("--check-duplicate", action="store_true", help="Evaluate pre-ingest overlap (exists|probable|unknown)")
    parser.add_argument("--json", action="store_true", help="Emit JSON output")
    args = parser.parse_args(argv)

    try:
        vault_root = find_vault_root(args.vault)
    except FileNotFoundError as exc:
        print(json.dumps({"error": str(exc)}), file=sys.stderr)
        return 2

    excludes = {x for x in args.exclude if x}
    federated = [Path(p).expanduser().resolve() for p in args.federated if p]

    if args.check_duplicate:
        payload = check_duplicate(vault_root, args.query, top_k=args.top_k, extra_excludes=excludes)
        if args.json:
            print(json.dumps(payload, ensure_ascii=False, indent=2))
        else:
            print(f"create_safety: {payload['create_safety']} ({len(payload['matches'])} matches)")
            for m in payload["matches"]:
                print(f"  - [{m['group']}] {m['title']} ({m['path']}) [{m['match_reason']}]")
        return 0

    payload = search_vault(
        vault_root,
        args.query,
        top_k=args.top_k,
        include_raw=args.include_raw,
        federated_dirs=federated,
        extra_excludes=excludes,
    )
    if args.json:
        print(json.dumps(payload, ensure_ascii=False, indent=2))
    else:
        print(f"Vault: {payload['vault']} | Docs scanned: {payload['total_docs']} | Hits: {len(payload['results'])}")
        for idx, r in enumerate(payload["results"], 1):
            print(f"{idx}. [{r['score']}] {r['title']} ({r['path']}) [{r['group']} | {r['trust_tier']}]")
            if r["snippet"]:
                print(f"   {r['snippet']}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
