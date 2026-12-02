#!/usr/bin/env python3
"""Deterministic status, lint, and eval across flat or hierarchical sub-wiki vaults (stdlib only)."""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from collections import defaultdict
from datetime import datetime, timezone
from pathlib import Path

CITATION_RE = re.compile(r"\^\[([^\]]+)\]")
COLON_MULTI_RE = re.compile(r"^(?P<file>[^:#]+):(?P<lines>\d+(?:-\d+)?(?:\s*,\s*\d+(?:-\d+)?)+)$")
SPAN_SUFFIX_RE = re.compile(
    r"^(?P<file>[^:#]+)(?:(?::(?P<cs>\d+)(?:-\s*(?P<ce>\d+))?)|(?:#L(?P<hs>\d+)(?:-L(?P<he>\d+))?))?$"
)
MD_LINK_RE = re.compile(r"(?<!!)\[[^\]]+\]\(([^)\s]+)\)")
DEFAULT_MIN_LINKS = {"concept": 0, "entity": 1, "comparison": 2, "overview": 3}
ERROR_DEDUCTIONS = {"broken-wikilink", "broken-md-link", "broken-citation", "duplicate-concept"}
PROVIDER_RULES = {"low-confidence", "contradicted-page"}


def utc_now_iso() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def slugify(title: str) -> str:
    s = re.sub(r"['’]", "", title.lower())
    s = re.sub(r"[^\w\s-]", "", s, flags=re.UNICODE)
    s = re.sub(r"[\s_]+", "-", s)
    return re.sub(r"-+", "-", s).strip("-")


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 16), b""):
            h.update(chunk)
    return h.hexdigest()


def split_frontmatter(content: str) -> tuple[dict, str]:
    m = re.match(r"^---\r?\n([\s\S]*?)\r?\n---\r?\n?([\s\S]*)$", content)
    if not m:
        return {}, content
    meta: dict = {}
    lines = m.group(1).splitlines()
    i = 0
    while i < len(lines):
        line = lines[i]
        if not line.strip() or line.lstrip().startswith("#") or ":" not in line or line[0].isspace():
            i += 1
            continue
        k, rest = line.split(":", 1)
        k, val = k.strip(), rest.strip()
        if val == "":
            items = []
            j = i + 1
            while j < len(lines) and (lines[j].startswith("  ") or lines[j].startswith("- ") or not lines[j].strip()):
                sub = lines[j].strip()
                if sub.startswith("- "):
                    items.append(sub[2:].strip().strip("\"'"))
                j += 1
            meta[k] = items
            i = j
        elif val.startswith("[") and val.endswith("]"):
            meta[k] = [x.strip().strip("\"'") for x in val[1:-1].split(",") if x.strip()]
            i += 1
        else:
            raw = val.strip().strip("\"'")
            if raw == "true":
                meta[k] = True
            elif raw == "false":
                meta[k] = False
            else:
                try:
                    meta[k] = float(raw) if "." in raw else int(raw)
                except ValueError:
                    meta[k] = raw
            i += 1
    return meta, m.group(2)


def strip_code(text: str) -> str:
    text = re.sub(r"```[\s\S]*?```", lambda m: "\n" * m.group(0).count("\n"), text)
    return re.sub(r"`[^`\n]+`", "", text)


SKIP_DIRS = {".obsidian", ".git", ".llmwiki", "node_modules", "sources", "dist", "__pycache__"}


def resolve_content_root(root: Path, all_dirs: bool = False) -> Path:
    if not all_dirs and (root / "wiki").is_dir():
        return root / "wiki"
    return root


def collect_wiki(root: Path, all_dirs: bool = False) -> tuple[list[dict], set[str], Path]:
    croot = resolve_content_root(root, all_dirs)
    if not croot.is_dir():
        return [], set(), croot
    pages, all_rel_targets = [], set()
    for p in sorted(croot.rglob("*.md")):
        rel = p.relative_to(croot)
        if any(part.startswith(".") or part in SKIP_DIRS for part in rel.parts):
            continue
        rel_posix = rel.as_posix()
        no_ext = rel_posix[:-3]
        all_rel_targets.add(no_ext.lower())
        all_rel_targets.add(rel_posix.lower())
        if p.name.lower() in ("index.md", "readme.md", "log.md"):
            continue
        raw = p.read_text(encoding="utf-8")
        meta, body = split_frontmatter(raw)
        pages.append({
            "pageId": no_ext,
            "slug": p.stem,
            "relPath": p.relative_to(root).as_posix(),
            "abs": p,
            "meta": meta,
            "body": body,
        })
    return pages, all_rel_targets, croot


def in_scope(page: dict, scope: str | None) -> bool:
    if not scope:
        return True
    s = scope.strip("/").replace("\\", "/")
    return page["pageId"] == s or page["pageId"].startswith(s + "/")


def list_sources(root: Path) -> dict[str, Path]:
    sdir = root / "sources"
    if not sdir.is_dir():
        return {}
    return {
        p.relative_to(sdir).as_posix(): p
        for p in sorted(sdir.rglob("*"))
        if p.is_file() and not any(part.startswith(".") for part in p.relative_to(sdir).parts)
    }


def load_state(root: Path) -> tuple[dict, bool]:
    sp = root / ".llmwiki" / "state.json"
    if not sp.is_file():
        return {"version": 1, "sources": {}}, True
    try:
        return json.loads(sp.read_text(encoding="utf-8")), True
    except Exception:
        return {"version": 1, "sources": {}}, False


def freshness_of(page: dict, live_hashes: dict[str, str], recorded: dict) -> tuple[str, list[str]]:
    meta = page["meta"]
    if meta.get("orphaned") is True:
        return "orphaned", []
    srcs = [str(s) for s in (meta.get("sources") or []) if isinstance(s, str)]
    local_refs = [s for s in srcs if not s.startswith(("okf:", "http://", "https://", "session:")) and "/" not in s or s in live_hashes]
    # Only evaluate sources/ staleness when project actually tracks sources/
    if not live_hashes and not recorded:
        return "unverified", []
    existing = [s for s in local_refs if s in live_hashes]
    if local_refs and not existing and any(s in recorded for s in local_refs):
        return "orphaned", []
    stale = [s for s in existing if not isinstance(recorded.get(s), dict) or recorded[s].get("hash") != live_hashes[s]]
    return ("stale", stale) if stale else ("fresh" if existing else "unverified", [])


def run_lint(root: Path, scope: str | None = None, all_dirs: bool = False, strict: bool = False) -> list[dict]:
    all_pages, all_rel_targets, croot = collect_wiki(root, all_dirs)
    scoped = [p for p in all_pages if in_scope(p, scope)]
    live_sources = list_sources(root)
    live_hashes = {rel: sha256_file(p) for rel, p in live_sources.items()}
    state, _ = load_state(root)
    recorded = state.get("sources", {})
    is_loose = not (root / ".llmwiki" / "schema.json").is_file() and not (root / "wiki" / "concepts").is_dir()

    min_links = dict(DEFAULT_MIN_LINKS)
    sp = root / ".llmwiki" / "schema.json"
    if sp.is_file():
        try:
            for k, v in (json.loads(sp.read_text(encoding="utf-8")).get("kinds") or {}).items():
                if k in min_links and isinstance(v, dict) and isinstance(v.get("minWikilinks"), int):
                    min_links[k] = v["minWikilinks"]
        except Exception:
            pass

    known_targets = set(all_rel_targets)
    for p in all_pages:
        known_targets.add(p["slug"].lower())
        if isinstance(p["meta"].get("title"), str) and slugify(p["meta"]["title"]):
            known_targets.add(slugify(p["meta"]["title"]))
        for a in (p["meta"].get("aliases") or []):
            if isinstance(a, str) and slugify(a):
                known_targets.add(slugify(a))

    pending = set()
    cdir = root / ".llmwiki" / "candidates"
    if cdir.is_dir():
        for cp in cdir.glob("*.json"):
            try:
                cd = json.loads(cp.read_text(encoding="utf-8"))
                if isinstance(cd.get("slug"), str):
                    pending.add(cd["slug"].lower())
            except Exception:
                pass

    results: list[dict] = []
    line_cache: dict[str, int] = {}
    title_owners: dict[str, list[str]] = defaultdict(list)

    for p in scoped:
        meta, body, fpath = p["meta"], p["body"], p["relPath"]
        if isinstance(meta.get("title"), str) and meta["title"] and not p["pageId"].startswith("queries/"):
            title_owners[slugify(meta["title"])].append(fpath)

        summary = meta.get("summary") or meta.get("description")
        if (strict or not is_loose) and (not isinstance(summary, str) or not summary.strip()):
            results.append({"rule": "missing-summary", "severity": "warning", "file": fpath, "message": "Missing summary/description"})
        if (strict or not is_loose) and len(body.strip()) < 50:
            results.append({"rule": "empty-page", "severity": "warning", "file": fpath, "message": "Page body < 50 chars"})

        fr, _ = freshness_of(p, live_hashes, recorded)
        if fr == "orphaned":
            results.append({"rule": "orphaned-page", "severity": "warning", "file": fpath, "message": "Page is orphaned"})
        elif fr == "stale":
            results.append({"rule": "stale-page", "severity": "warning", "file": fpath, "message": "Page is stale — owning source changed"})

        conf = meta.get("confidence")
        if isinstance(conf, (int, float)) and not isinstance(conf, bool) and conf < 0.5:
            results.append({"rule": "low-confidence", "severity": "warning", "file": fpath, "message": f"Low confidence ({conf} < 0.5)"})
        cby = meta.get("contradictedBy")
        if isinstance(cby, list) and cby:
            results.append({"rule": "contradicted-page", "severity": "warning", "file": fpath, "message": f"Contradicted by {len(cby)} entry(ies)"})

        clean = strip_code(body)
        link_count = 0
        page_dir = p["abs"].parent
        rel_dir_in_wiki = p["abs"].parent.relative_to(croot)
        for line_no, ln in enumerate(clean.splitlines(), 1):
            for m in re.finditer(r"(?<!\\)\[\[([^\]]+)\]\]", ln):
                link_count += 1
                inner = m.group(1)
                tgt = inner.split("|", 1)[0].split("#", 1)[0].strip()
                if not tgt:
                    continue
                rel_cand = (rel_dir_in_wiki / tgt).as_posix().lower() if "/" in tgt else ""
                candidates = {tgt.lower(), slugify(tgt)}
                if rel_cand:
                    candidates.add(rel_cand)
                if not (candidates & known_targets):
                    if slugify(tgt) in pending:
                        results.append({"rule": "pending-target", "severity": "info", "file": fpath, "line": line_no, "message": f"[[{inner}]] points to pending candidate"})
                    else:
                        results.append({"rule": "broken-wikilink", "severity": "error", "file": fpath, "line": line_no, "message": f"Broken wikilink [[{inner}]]"})

            for m in MD_LINK_RE.finditer(ln):
                tgt = m.group(1)
                if tgt.startswith(("http://", "https://", "mailto:", "#", "/")):
                    continue
                link_count += 1
                clean_tgt = tgt.split("#", 1)[0]
                if not clean_tgt:
                    continue
                resolved = (page_dir / clean_tgt).resolve()
                if not resolved.exists():
                    results.append({"rule": "broken-md-link", "severity": "error", "file": fpath, "line": line_no, "message": f"Broken relative link ({tgt})"})

        kind = str(meta.get("kind") or "concept").lower()
        if link_count < min_links.get(kind, 0):
            results.append({"rule": "schema-crosslink", "severity": "warning", "file": fpath, "message": f"Kind '{kind}' requires >= {min_links[kind]} links (found {link_count})"})

        if meta.get("provenanceState") != "imported":
            for line_no, ln in enumerate(clean.splitlines(), 1):
                for m in CITATION_RE.finditer(ln):
                    for part in re.split(r",(?!\s*\d+(?:-\d+)?\s*(?:,|$))", m.group(1)):
                        entry = part.strip()
                        if not entry:
                            continue
                        multi = COLON_MULTI_RE.match(entry)
                        single = None if multi else SPAN_SUFFIX_RE.match(entry)
                        if not multi and not single:
                            results.append({"rule": "malformed-claim-citation", "severity": "error", "file": fpath, "line": line_no, "message": f"Malformed citation ^[{entry}]"})
                            continue
                        fname = (multi.group("file") if multi else single.group("file")).strip()
                        sp_file = live_sources.get(fname)
                        if sp_file is None:
                            results.append({"rule": "broken-citation", "severity": "error", "file": fpath, "line": line_no, "message": f"Broken citation ^[{fname}] — source missing"})
                            continue
                        ranges = []
                        if multi:
                            for tok in multi.group("lines").split(","):
                                a, *b = tok.strip().split("-", 1)
                                ranges.append((int(a), int(b[0]) if b else int(a)))
                        elif single.group("cs") or single.group("hs"):
                            s_i = int(single.group("cs") or single.group("hs"))
                            e_s = single.group("ce") or single.group("he")
                            ranges.append((s_i, int(e_s) if e_s else s_i))
                        if any(s < 1 or e < s for s, e in ranges):
                            results.append({"rule": "malformed-claim-citation", "severity": "error", "file": fpath, "line": line_no, "message": f"Impossible range in ^[{entry}]"})
                        elif ranges:
                            line_cache.setdefault(fname, len(sp_file.read_text(encoding="utf-8").splitlines()))
                            if any(e > line_cache[fname] for _, e in ranges):
                                results.append({"rule": "broken-citation", "severity": "warning", "file": fpath, "line": line_no, "message": f"Out-of-bounds citation ^[{entry}] (file has {line_cache[fname]} lines)"})

    for _, owners in title_owners.items():
        if len(owners) > 1:
            results.append({"rule": "duplicate-concept", "severity": "error", "file": owners[1], "message": f"Duplicate title across: {', '.join(owners)}"})
    return results


def cmd_status(args: argparse.Namespace) -> int:
    root = Path(args.root).resolve()
    pages, _, croot = collect_wiki(root, args.all_dirs)
    scoped = [p for p in pages if in_scope(p, args.scope)]
    live = list_sources(root)
    hashes = {r: sha256_file(p) for r, p in live.items()}
    state, ok = load_state(root)
    rec = state.get("sources", {})
    stale_sources: set[str] = set()
    stale_pages, orphan_pages = [], []
    for p in scoped:
        st, owners = freshness_of(p, hashes, rec)
        if st == "stale":
            stale_pages.append(p["pageId"])
            stale_sources.update(owners)
        elif st == "orphaned":
            orphan_pages.append(p["pageId"])
    cdir = root / ".llmwiki" / "candidates"
    print(json.dumps({
        "root": str(root),
        "contentRoot": str(croot),
        "scope": args.scope,
        "sources": len(live),
        "pages": len(scoped),
        "pendingCandidates": len(list(cdir.glob("*.json"))) if cdir.is_dir() else 0,
        "stalePages": stale_pages,
        "staleSources": sorted(stale_sources),
        "orphanedPages": orphan_pages,
        "stateHealthy": ok,
    }, indent=2, ensure_ascii=False))
    return 0


def cmd_lint(args: argparse.Namespace) -> int:
    root = Path(args.root).resolve()
    res = run_lint(root, args.scope, args.all_dirs, args.strict)
    errs = sum(1 for r in res if r["severity"] == "error")
    warns = sum(1 for r in res if r["severity"] == "warning")
    if args.tiered:
        out = {
            "errors": errs,
            "warnings": warns,
            "tiers": {
                "deterministic": [r for r in res if r["rule"] not in PROVIDER_RULES],
                "provider-judgement": [r for r in res if r["rule"] in PROVIDER_RULES],
            },
        }
        print(json.dumps(out, indent=2, ensure_ascii=False))
    elif args.json:
        print(json.dumps({"errors": errs, "warnings": warns, "results": res}, indent=2, ensure_ascii=False))
    else:
        for r in res:
            loc = f"{r['file']}:{r['line']}" if "line" in r else r["file"]
            print(f"[{r['severity'].upper()}] {r['rule']} ({loc}): {r['message']}")
        print(f"Summary: {errs} error(s), {warns} warning(s)")
    return 1 if errs > 0 else 0


def cmd_eval(args: argparse.Namespace) -> int:
    root = Path(args.root).resolve()
    res = run_lint(root, args.scope, args.all_dirs, args.strict)
    ded = sum(0 if r["rule"] == "pending-target" else (4 if r["rule"] in ERROR_DEDUCTIONS else (2 if r["rule"] == "contradicted-page" else 1)) for r in res)
    score = max(0, 100 - ded)

    pages, _, _ = collect_wiki(root, args.all_dirs)
    scoped = [p for p in pages if in_scope(p, args.scope)]
    live = list_sources(root)
    total_paras = cited_paras = total_cits = valid_cits = precise_cits = 0
    cited_srcs: set[str] = set()
    for p in scoped:
        clean = re.sub(r"```[\s\S]*?```", "", p["body"])
        for blk in re.split(r"\n\s*\n", clean):
            t = blk.strip()
            if not t or t.startswith(("#", "-", "*", ">", "|", "---")) or re.match(r"^\d+\.\s", t):
                continue
            total_paras += 1
            if CITATION_RE.search(t):
                cited_paras += 1
        for m in CITATION_RE.finditer(strip_code(p["body"])):
            for part in re.split(r",(?!\s*\d+(?:-\d+)?\s*(?:,|$))", m.group(1)):
                e = part.strip()
                if not e:
                    continue
                total_cits += 1
                multi = COLON_MULTI_RE.match(e)
                single = None if multi else SPAN_SUFFIX_RE.match(e)
                if multi or single:
                    fn = (multi.group("file") if multi else single.group("file")).strip()
                    if fn in live:
                        valid_cits += 1
                        cited_srcs.add(fn)
                    if multi or (single and (single.group("cs") or single.group("hs"))):
                        precise_cits += 1

    report = {
        "timestamp": utc_now_iso(),
        "scope": args.scope,
        "health": {"score": score, "maxScore": 100, "findingCount": len(res)},
        "citationCoverage": {
            "totalProseParagraphs": total_paras,
            "citedParagraphs": cited_paras,
            "coveragePercent": round((cited_paras / total_paras * 100) if total_paras else 100.0, 2),
            "precisionPercent": round((valid_cits / total_cits * 100) if total_cits else 100.0, 2),
        },
        "citationDepth": {"preciseCitations": precise_cits, "totalCitations": total_cits, "claimLevelRate": round((precise_cits / total_cits) if total_cits else 0.0, 4)},
        "sourceUtilization": {"citedSources": len(cited_srcs), "totalSources": len(live), "utilizationRate": round(len(cited_srcs) / len(live), 4) if live else None},
    }
    if args.record:
        eval_dir = root / ".llmwiki" / "eval"
        eval_dir.mkdir(parents=True, exist_ok=True)
        with (eval_dir / "history.jsonl").open("a", encoding="utf-8") as fh:
            fh.write(json.dumps(report, ensure_ascii=False) + "\n")
    print(json.dumps(report, indent=2, ensure_ascii=False))
    return 0


def main() -> int:
    ap = argparse.ArgumentParser(description="Deterministic status/lint/eval across flat, sub-wiki, or loose vaults.")
    sub = ap.add_subparsers(dest="cmd", required=True)
    for name, fn in (("status", cmd_status), ("lint", cmd_lint), ("eval", cmd_eval)):
        sp = sub.add_parser(name)
        sp.add_argument("--root", default=".")
        sp.add_argument("--scope", help="Sub-folder path under content root (e.g. llm/kv-cache-ecosystem)")
        sp.add_argument("--all-dirs", action="store_true", help="Scan all non-hidden directories under root even if wiki/ exists")
        sp.add_argument("--strict", action="store_true", help="Enforce summary/min-length warnings even on loose notes")
        if name == "lint":
            sp.add_argument("--tiered", action="store_true")
            sp.add_argument("--json", action="store_true")
        if name == "eval":
            sp.add_argument("--record", action="store_true", help="Append snapshot to .llmwiki/eval/history.jsonl")
        sp.set_defaults(func=fn)
    args = ap.parse_args()
    try:
        return args.func(args)
    except Exception as exc:
        print(f"Error: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
