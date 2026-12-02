#!/usr/bin/env python3
"""Deterministic portable export and OKF round-trip tool for flat or hierarchical sub-wikis (stdlib only)."""

from __future__ import annotations

import argparse
import hashlib
import html
import json
import re
import shutil
import sys
from datetime import datetime, timezone
from pathlib import Path

PAGE_KINDS = {"concept", "entity", "comparison", "overview"}
CITATION_RE = re.compile(r"\^\[([^\]]+)\]")
COLON_MULTI_RE = re.compile(r"^(?P<file>[^:#]+):(?P<lines>\d+(?:-\d+)?(?:\s*,\s*\d+(?:-\d+)?)+)$")
SPAN_SUFFIX_RE = re.compile(
    r"^(?P<file>[^:#]+)(?:(?::(?P<cs>\d+)(?:-\s*(?P<ce>\d+))?)|(?:#L(?P<hs>\d+)(?:-L(?P<he>\d+))?))?$"
)
OKF_LINK_RE = re.compile(r"\[([^\]]+)\]\(/([^)]+?\.md)\)")
DERIVED_CITATIONS_RE = re.compile(r"\n+#\s+Citations\b[\s\S]*$")


def utc_now_iso() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def slugify(title: str) -> str:
    s = re.sub(r"['’]", "", title.lower())
    s = re.sub(r"[^\w\s-]", "", s, flags=re.UNICODE)
    s = re.sub(r"[\s_]+", "-", s)
    return re.sub(r"-+", "-", s).strip("-")


def sha256_text(text: str) -> str:
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def _split_flow(inner: str) -> list[str]:
    parts, buf, depth, quote = [], [], 0, None
    for ch in inner:
        if quote:
            buf.append(ch)
            if ch == quote:
                quote = None
        elif ch in ('"', "'"):
            quote = ch
            buf.append(ch)
        elif ch in ("{", "["):
            depth += 1
            buf.append(ch)
        elif ch in ("}", "]"):
            depth = max(0, depth - 1)
            buf.append(ch)
        elif ch == "," and depth == 0:
            item = "".join(buf).strip()
            if item:
                parts.append(item)
            buf = []
        else:
            buf.append(ch)
    tail = "".join(buf).strip()
    if tail:
        parts.append(tail)
    return parts


def parse_yaml_scalar(val: str):
    if (val.startswith('"') and val.endswith('"')) or (val.startswith("'") and val.endswith("'")):
        return val[1:-1].replace('\\"', '"').replace("\\\\", "\\")
    if val == "true":
        return True
    if val == "false":
        return False
    if val in ("null", "~"):
        return None
    if val.startswith("[") and val.endswith("]"):
        inner = val[1:-1].strip()
        return [parse_yaml_scalar(x) for x in _split_flow(inner)] if inner else []
    if val.startswith("{") and val.endswith("}"):
        try:
            return json.loads(val)
        except Exception:
            inner = val[1:-1].strip()
            if not inner:
                return {}
            obj = {}
            for pair in _split_flow(inner):
                if ":" in pair:
                    fk, fv = pair.split(":", 1)
                    obj[fk.strip().strip("\"'")] = parse_yaml_scalar(fv.strip())
            return obj if obj else val
    try:
        return float(val) if "." in val else int(val)
    except ValueError:
        return val


def _parse_yaml_block(lines: list[tuple[int, str]], idx: int, indent: int):
    if idx >= len(lines):
        return {}, idx
    if lines[idx][1].startswith("- "):
        arr = []
        while idx < len(lines) and lines[idx][0] == indent and lines[idx][1].startswith("- "):
            rest = lines[idx][1][2:].strip()
            if not rest:
                val, idx = _parse_yaml_block(lines, idx + 1, indent + 2)
                arr.append(val)
            elif ":" in rest and not rest.startswith(("'", '"', "{", "[")):
                k, v = rest.split(":", 1)
                obj: dict = {}
                if v.strip():
                    obj[k.strip()] = parse_yaml_scalar(v.strip())
                    idx += 1
                else:
                    sub, idx = _parse_yaml_block(lines, idx + 1, indent + 4)
                    obj[k.strip()] = sub
                while idx < len(lines) and lines[idx][0] > indent:
                    sub_map, idx = _parse_yaml_block(lines, idx, lines[idx][0])
                    if isinstance(sub_map, dict):
                        obj.update(sub_map)
                arr.append(obj)
            else:
                arr.append(parse_yaml_scalar(rest))
                idx += 1
        return arr, idx

    mapping: dict = {}
    while idx < len(lines):
        cur_indent, text = lines[idx]
        if cur_indent < indent:
            break
        if cur_indent > indent or text.startswith("- ") or ":" not in text:
            idx += 1
            continue
        k, rest = text.split(":", 1)
        k, v = k.strip().strip("\"'"), rest.strip()
        if v == "":
            if idx + 1 < len(lines) and (lines[idx + 1][0] > cur_indent or (lines[idx + 1][0] == cur_indent and lines[idx + 1][1].startswith("- "))):
                child, idx = _parse_yaml_block(lines, idx + 1, lines[idx + 1][0])
                mapping[k] = child
            else:
                mapping[k] = None
                idx += 1
        else:
            mapping[k] = parse_yaml_scalar(v)
            idx += 1
    return mapping, idx


def split_frontmatter(content: str) -> tuple[dict, str]:
    m = re.match(r"^---\r?\n([\s\S]*?)\r?\n---\r?\n?([\s\S]*)$", content)
    if not m:
        return {}, content
    raw_lines = [(len(ln) - len(ln.lstrip(" ")), ln.strip()) for ln in m.group(1).splitlines() if ln.strip() and not ln.lstrip().startswith("#")]
    if not raw_lines:
        return {}, m.group(2)
    parsed, _ = _parse_yaml_block(raw_lines, 0, raw_lines[0][0])
    return (parsed if isinstance(parsed, dict) else {}), m.group(2)


def yaml_scalar(v) -> str:
    if isinstance(v, bool):
        return "true" if v else "false"
    if isinstance(v, (int, float)):
        return str(v)
    s = str(v)
    if not s or any(c in s for c in ":#\"'\n[]{}") or s.lower() in ("true", "false", "null") or re.match(r"^\d{4}-\d{2}-\d{2}", s):
        return '"' + s.replace("\\", "\\\\").replace('"', '\\"') + '"'
    return s


def _dump_yaml_lines(obj, indent: int = 0) -> list[str]:
    pad = " " * indent
    lines: list[str] = []
    if isinstance(obj, dict):
        for k, v in obj.items():
            if v is None or v == {} or v == []:
                continue
            if isinstance(v, (dict, list)):
                lines.append(f"{pad}{k}:")
                lines.extend(_dump_yaml_lines(v, indent + 2))
            else:
                lines.append(f"{pad}{k}: {yaml_scalar(v)}")
    elif isinstance(obj, list):
        for item in obj:
            if isinstance(item, dict):
                items = [(ik, iv) for ik, iv in item.items() if iv is not None]
                if not items:
                    continue
                fk, fv = items[0]
                if isinstance(fv, (dict, list)):
                    lines.append(f"{pad}- {fk}:")
                    lines.extend(_dump_yaml_lines(fv, indent + 4))
                else:
                    lines.append(f"{pad}- {fk}: {yaml_scalar(fv)}")
                for rk, rv in items[1:]:
                    if isinstance(rv, (dict, list)):
                        lines.append(f"{pad}  {rk}:")
                        lines.extend(_dump_yaml_lines(rv, indent + 4))
                    else:
                        lines.append(f"{pad}  {rk}: {yaml_scalar(rv)}")
            else:
                lines.append(f"{pad}- {yaml_scalar(item)}")
    return lines


def dump_frontmatter(fields: dict) -> str:
    return "\n".join(["---", *_dump_yaml_lines(fields), "---"])


def canonical_body(body: str) -> str:
    return DERIVED_CITATIONS_RE.sub("", body).rstrip() + "\n"


def safe_ref_name(file: str) -> str:
    clean = re.sub(r"[^\w.\-]+", "_", re.sub(r"[/\\]+", "__", re.sub(r"^[./\\]+", "", file)))
    digest = sha256_text(file)[:8]
    p = Path(clean)
    return f"{p.stem}-{digest}{p.suffix}" if p.suffix else f"{clean}-{digest}"


def parse_flat_citations(body: str) -> list[dict]:
    out: list[dict] = []
    for m in CITATION_RE.finditer(body):
        for part in re.split(r",(?!\s*\d+(?:-\d+)?\s*(?:,|$))", m.group(1)):
            e = part.strip()
            if not e:
                continue
            multi = COLON_MULTI_RE.match(e)
            single = None if multi else SPAN_SUFFIX_RE.match(e)
            if multi:
                fn = multi.group("file").strip()
                for tok in multi.group("lines").split(","):
                    a, *b = tok.strip().split("-", 1)
                    out.append({"file": fn, "start": int(a), "end": int(b[0]) if b else int(a)})
            elif single:
                fn = single.group("file").strip()
                if single.group("cs") or single.group("hs"):
                    s_i = int(single.group("cs") or single.group("hs"))
                    e_s = single.group("ce") or single.group("he")
                    out.append({"file": fn, "start": s_i, "end": int(e_s) if e_s else s_i})
                else:
                    out.append({"file": fn})
    return out


SKIP_DIRS = {".obsidian", ".git", ".llmwiki", "node_modules", "sources", "dist", "__pycache__"}


def resolve_content_root(root: Path, all_dirs: bool = False) -> Path:
    if not all_dirs and (root / "wiki").is_dir():
        return root / "wiki"
    return root


def collect_pages(root: Path, scope: str | None = None, all_dirs: bool = False) -> list[dict]:
    croot = resolve_content_root(root, all_dirs)
    if not croot.is_dir():
        return []
    sc = scope.strip("/").replace("\\", "/") if scope else None
    pages = []
    for p in sorted(croot.rglob("*.md")):
        rel = p.relative_to(croot)
        if any(part.startswith(".") or part in SKIP_DIRS for part in rel.parts) or p.name.lower() in ("index.md", "readme.md", "log.md"):
            continue
        rel_posix = rel.as_posix()
        page_id = rel_posix[:-3]
        if sc and page_id != sc and not page_id.startswith(sc + "/"):
            continue
        meta, body = split_frontmatter(p.read_text(encoding="utf-8"))
        if meta.get("orphaned") is True:
            continue
        top_dir = rel.parts[0] if len(rel.parts) > 1 else "concepts"
        pages.append({
            "pageId": page_id,
            "relInWiki": rel_posix,
            "relFromRoot": p.relative_to(root).as_posix(),
            "slug": p.stem,
            "pageDirectory": top_dir,
            "title": str(meta.get("title") or p.stem),
            "summary": str(meta.get("summary") or meta.get("description") or ""),
            "kind": str(meta.get("kind") or meta.get("type") or ("query" if top_dir == "queries" else "concept")),
            "sources": [s for s in (meta.get("sources") or []) if isinstance(s, str)],
            "tags": [str(t) for t in (meta.get("tags") or []) if isinstance(t, str)],
            "aliases": [str(a) for a in (meta.get("aliases") or []) if isinstance(a, str)],
            "confidence": meta.get("confidence") if isinstance(meta.get("confidence"), (int, float)) else None,
            "provenanceState": meta.get("provenanceState"),
            "contradictedBy": meta.get("contradictedBy") or [],
            "updatedAt": meta.get("updatedAt") if isinstance(meta.get("updatedAt"), str) else None,
            "xOkf": meta.get("x-okf") if isinstance(meta.get("x-okf"), dict) else None,
            "citations": parse_flat_citations(body),
            "body": body,
            "contentHash": sha256_text(canonical_body(body)),
        })
    pages.sort(key=lambda x: x["title"].lower())
    return pages


def is_safe_okf_path(okf_path) -> bool:
    if not isinstance(okf_path, str) or not okf_path or Path(okf_path).is_absolute():
        return False
    if not re.match(r"^[A-Za-z0-9._/-]+$", okf_path):
        return False
    segs = re.split(r"[/\\]+", okf_path)
    if ".." in segs or "." in segs or not okf_path.endswith(".md"):
        return False
    if okf_path in ("index.md", "log.md") or okf_path == "references" or okf_path.startswith("references/"):
        return False
    return True


def export_okf(root: Path, out_dir: Path, pages: list[dict]) -> dict:
    out_dir.mkdir(parents=True, exist_ok=True)
    used, paths, warnings = set(), {}, []
    for p in sorted(pages, key=lambda x: ((x.get("xOkf") or {}).get("okfPath") or "~", x["relInWiki"])):
        okf_path = (p.get("xOkf") or {}).get("okfPath")
        fallback = p["relInWiki"]
        if isinstance(okf_path, str):
            if is_safe_okf_path(okf_path) and okf_path not in used:
                paths[p["pageId"]] = okf_path
                used.add(okf_path)
            else:
                paths[p["pageId"]] = fallback
                used.add(fallback)
                warnings.append(f"OKF export: {okf_path} not restorable; using {fallback}")
        else:
            paths[p["pageId"]] = fallback
            used.add(fallback)

    by_id = {p["pageId"].lower(): {"path": paths[p["pageId"]], "title": p["title"]} for p in pages}
    slug_counts: dict[str, int] = {}
    for p in pages:
        slug_counts[p["slug"].lower()] = slug_counts.get(p["slug"].lower(), 0) + 1
    by_unique_slug = {p["slug"].lower(): {"path": paths[p["pageId"]], "title": p["title"]} for p in pages if slug_counts[p["slug"].lower()] == 1}
    sources_dir, refs_out, ref_map = root / "sources", out_dir / "references", {}
    for p in pages:
        for cit in p["citations"]:
            fn = cit["file"]
            if fn not in ref_map and (sources_dir / fn).is_file():
                rname = safe_ref_name(fn)
                refs_out.mkdir(parents=True, exist_ok=True)
                shutil.copy2(sources_dir / fn, refs_out / rname)
                ref_map[fn] = rname

    for p in pages:
        rel_out = paths[p["pageId"]]
        x_llmwiki = {"schemaVersion": "0.1", "contentHash": p["contentHash"], "pageDirectory": p["pageDirectory"]}
        for k in ("sources", "provenanceState", "contradictedBy", "aliases", "citations"):
            if p.get(k):
                x_llmwiki[k] = p[k]
        if p.get("confidence") is not None:
            x_llmwiki["confidence"] = p["confidence"]

        x_okf = p.get("xOkf")
        if x_okf and isinstance(x_okf.get("originalFrontmatter"), dict):
            orig = dict(x_okf["originalFrontmatter"])
            raw_type = orig.get("type") if isinstance(orig.get("type"), str) and orig["type"].strip() else (x_okf.get("type") or "concept")
            for sk in ("type", "title", "description", "tags", "timestamp", "x-llmwiki", "x-okf"):
                orig.pop(sk, None)
            fm: dict = {**orig, "type": raw_type, "x-llmwiki": x_llmwiki}
        else:
            fm = {"type": p["kind"], "x-llmwiki": x_llmwiki}

        if p["title"]:
            fm["title"] = p["title"]
        if p["summary"]:
            fm["description"] = p["summary"]
        if p["tags"]:
            fm["tags"] = p["tags"]
        if p["updatedAt"]:
            fm["timestamp"] = p["updatedAt"]

        canon = canonical_body(p["body"])
        protected = [m.span() for pat in (r"```[\s\S]*?```", r"`[^`\n]+`", r"\[[^\]]*\]\([^\)]*\)") for m in re.finditer(pat, canon)]
        pieces, last = [], 0
        for m in re.finditer(r"\[\[([^\]]+)\]\]", canon):
            if any(not (m.end() <= s or m.start() >= e) for s, e in protected):
                continue
            inner = m.group(1)
            tgt, disp = inner.split("|", 1) if "|" in inner else (inner, None)
            key = tgt.strip().lower()
            res = by_id.get(key) or by_unique_slug.get(slugify(tgt.strip()))
            if res:
                pieces.append(canon[last:m.start()])
                pieces.append(f"[{disp or res['title']}](/{res['path']})")
                last = m.end()
        pieces.append(canon[last:])
        rewritten = "".join(pieces)

        cit_sec = ""
        if p["citations"]:
            clines = []
            for idx, c in enumerate(p["citations"], 1):
                span = f":{c['start']}" + (f"-{c['end']}" if "end" in c and c["end"] != c["start"] else "") if "start" in c else ""
                lbl = f"{c['file']}{span}"
                rn = ref_map.get(c["file"])
                clines.append(f"{idx}. [{lbl}](/references/{rn})" if rn else f"{idx}. {lbl}")
            cit_sec = "\n# Citations\n\n" + "\n".join(clines) + "\n"

        tf = (out_dir / rel_out).resolve()
        tf.relative_to(out_dir.resolve())
        tf.parent.mkdir(parents=True, exist_ok=True)
        tf.write_text(f"{dump_frontmatter(fm)}\n{rewritten}{cit_sec}", encoding="utf-8")

    idx = ["---", "type: index", f"title: {yaml_scalar(root.name)}", f"timestamp: {yaml_scalar(utc_now_iso())}", "---", "", "# Knowledge Bundle", ""]
    idx += [f"- [{p['title']}](/{paths[p['pageId']]}) — {p['summary']}" for p in pages]
    (out_dir / "index.md").write_text("\n".join(idx) + "\n", encoding="utf-8")
    if (root / "log.md").is_file():
        shutil.copy2(root / "log.md", out_dir / "log.md")
    return {"target": "okf", "out": str(out_dir), "pagesWritten": len(pages), "referencesCopied": len(ref_map), "warnings": warnings}


def cmd_export(args: argparse.Namespace) -> int:
    root = Path(args.root).resolve()
    pages = collect_pages(root, args.scope, args.all_dirs)
    out = Path(args.out).resolve()
    if args.target == "okf":
        print(json.dumps(export_okf(root, out, pages), indent=2, ensure_ascii=False))
        return 0
    out.parent.mkdir(parents=True, exist_ok=True)
    if args.target in ("llms-txt", "llms-full"):
        lines = [f"# {root.name}", "", f"> {len(pages)} pages — exported {utc_now_iso()}", ""]
        lines += [f"- [{p['title']}]({p['relFromRoot']}): {p['summary']}" for p in pages]
        if args.target == "llms-full":
            for p in pages:
                lines.extend(["", "---", f"## {p['title']}", f"> {p['summary']}", "", p["body"].strip()])
        out.write_text("\n".join(lines) + "\n", encoding="utf-8")
    elif args.target == "json":
        env = {"schemaVersion": 1, "exportedAt": utc_now_iso(), "pageCount": len(pages), **({"projectId": args.project_id} if args.project_id else {}), "pages": pages}
        out.write_text(json.dumps(env, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    elif args.target == "json-ld":
        graph = [{"@id": f"urn:llmwiki:{p['pageId']}", "@type": p["kind"], "name": p["title"], "description": p["summary"], "keywords": p["tags"], "text": p["body"].strip()} for p in pages]
        out.write_text(json.dumps({"@context": "https://schema.org", "@graph": graph}, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    elif args.target == "graphml":
        slugs = {p["slug"] for p in pages}
        xml = ['<?xml version="1.0" encoding="UTF-8"?>', '<graphml xmlns="http://graphml.graphdrawing.org/xmlns">', '  <key id="title" for="node" attr.name="title" attr.type="string"/>', '  <graph id="llmwiki" edgedefault="directed">']
        for p in pages:
            xml.append(f'    <node id="{html.escape(p["slug"])}"><data key="title">{html.escape(p["title"])}</data></node>')
        eid = 0
        for p in pages:
            for m in re.finditer(r"\[\[([^\]]+)\]\]", p["body"]):
                tgt = slugify(m.group(1).split("|", 1)[0].strip())
                if tgt in slugs and tgt != p["slug"]:
                    eid += 1
                    xml.append(f'    <edge id="e{eid}" source="{html.escape(p["slug"])}" target="{html.escape(tgt)}"/>')
        xml.extend(["  </graph>", "</graphml>"])
        out.write_text("\n".join(xml) + "\n", encoding="utf-8")
    elif args.target == "marp":
        slides = ["---", "marp: true", f"title: {yaml_scalar(root.name)}", "---", "", f"# {root.name}", f"_{len(pages)} pages_"]
        for p in pages:
            slides.extend(["", "---", "", f"## {p['title']}", "", f"_{p['summary']}_", "", p["body"].strip()])
        out.write_text("\n".join(slides) + "\n", encoding="utf-8")
    print(json.dumps({"target": args.target, "out": str(out), "pageCount": len(pages)}))
    return 0


def cmd_import_okf(args: argparse.Namespace) -> int:
    root = Path(args.root).resolve()
    bundle = Path(args.bundle).resolve()
    if not bundle.is_dir():
        raise FileNotFoundError(f"Bundle not found: {bundle}")
    bundle_id = slugify(bundle.name) or "bundle"
    target_sub = args.target_dir.strip("/").replace("\\", "/") if args.target_dir else None

    docs, skipped = [], []
    for p in sorted(bundle.rglob("*.md")):
        rel = p.relative_to(bundle).as_posix()
        if any(part.startswith(".") for part in Path(rel).parts) or rel in ("index.md", "log.md") or rel.startswith("references/"):
            continue
        meta, body = split_frontmatter(p.read_text(encoding="utf-8"))
        rt = meta.get("type")
        if not isinstance(rt, str) or not rt.strip():
            skipped.append({"relPath": rel, "reason": "missing-type"})
            continue
        docs.append({"relPath": rel, "meta": meta, "body": body})

    def slug_for(rel_p: str) -> str:
        return slugify(re.sub(r"[/\\]+", "-", re.sub(r"^(concepts|queries)/", "", re.sub(r"\.md$", "", rel_p, flags=re.I))))

    titles = {slug_for(d["relPath"]): d["meta"]["title"] for d in docs if isinstance(d["meta"].get("title"), str)}
    pending = set()
    cdir = root / ".llmwiki" / "candidates"
    if cdir.is_dir():
        for cp in cdir.glob("*.json"):
            try:
                pending.add(json.loads(cp.read_text(encoding="utf-8")).get("slug"))
            except Exception:
                pass

    mapped, seen = [], set()
    now = utc_now_iso()
    for d in docs:
        meta, rel = d["meta"], d["relPath"]
        slug = slug_for(rel)
        if not slug:
            skipped.append({"relPath": rel, "reason": "empty-slug"})
            continue
        x = meta.get("x-llmwiki") if isinstance(meta.get("x-llmwiki"), dict) else {}
        if target_sub:
            base = target_sub if (target_sub.startswith("wiki/") or not (root / "wiki").is_dir()) else f"wiki/{target_sub}"
            dest_rel = f"{base}/{rel}" if "/" in rel else f"{base}/{slug}.md"
        else:
            tdir = x.get("pageDirectory") if x.get("pageDirectory") in ("concepts", "queries") else ("queries" if rel.startswith("queries/") else "concepts")
            prefix = "wiki/" if ((root / "wiki").is_dir() or not any(root.glob("*.md"))) else ""
            dest_rel = f"{prefix}{tdir}/{slug}.md"
        if dest_rel in seen or (root / dest_rel).exists() or slug in pending:
            skipped.append({"relPath": rel, "reason": "collision", "targetPath": dest_rel})
            continue
        seen.add(dest_rel)

        raw_type = meta["type"].strip()
        orig_srcs = [s for s in (x.get("sources") or []) if isinstance(s, str) and not s.startswith("okf:")]
        x_okf = {"okfPath": rel, "originalFrontmatter": meta, **({"type": raw_type} if raw_type not in PAGE_KINDS else {})}
        fields = {
            "title": str(meta.get("title") or slug.replace("-", " ").title()),
            "summary": str(meta.get("description") or ""),
            "sources": list(dict.fromkeys([*orig_srcs, f"okf:{bundle_id}"])),
            "kind": raw_type if raw_type in PAGE_KINDS else "concept",
            "createdAt": now,
            **({"updatedAt": meta["timestamp"]} if isinstance(meta.get("timestamp"), str) and meta["timestamp"] else {}),
            **({"tags": [str(t) for t in meta["tags"]]} if isinstance(meta.get("tags"), list) else {}),
            **({"confidence": x["confidence"]} if isinstance(x.get("confidence"), (int, float)) else {}),
            "provenanceState": "imported",
            "x-okf": x_okf,
        }
        body = d["body"]
        if "x-llmwiki" in meta:
            body = canonical_body(body)
            body = OKF_LINK_RE.sub(lambda m: f"[[{slug_for(m.group(2)+'.md')}]]" if titles.get(slug_for(m.group(2)+'.md')) == m.group(1) else (f"[[{slug_for(m.group(2)+'.md')}|{m.group(1)}]]" if slug_for(m.group(2)+'.md') in titles else m.group(0)), body)
        mapped.append({"slug": slug, "title": fields["title"], "summary": fields["summary"], "sources": fields["sources"], "targetPath": dest_rel, "okfPath": rel, "body": f"{dump_frontmatter(fields)}\n{body}"})

    if args.dry_run:
        print(json.dumps({"dryRun": True, "wouldImport": [{"slug": m["slug"], "targetPath": m["targetPath"], "okfPath": m["okfPath"]} for m in mapped], "skipped": skipped}, indent=2, ensure_ascii=False))
        return 0
    if args.trusted:
        for m in mapped:
            tp = root / m["targetPath"]
            tp.parent.mkdir(parents=True, exist_ok=True)
            tp.write_text(m["body"], encoding="utf-8")
        print(json.dumps({"trusted": True, "imported": [m["targetPath"] for m in mapped], "skipped": skipped}, indent=2, ensure_ascii=False))
        return 0

    cdir.mkdir(parents=True, exist_ok=True)
    staged = []
    for m in mapped:
        cid = f"{m['slug']}-{sha256_text(m['okfPath'] + now)[:8]}"
        cand = {
            "id": cid, "title": m["title"], "slug": m["slug"], "summary": m["summary"], "sources": m["sources"],
            "body": m["body"], "generatedAt": now, "reviewMode": "imported",
            "heldReasons": [{"code": "imported-okf", "message": f"Imported from OKF bundle '{bundle_id}'"}],
            "targetPath": m["targetPath"], "okfPath": m["okfPath"],
        }
        (cdir / f"{cid}.json").write_text(json.dumps(cand, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        staged.append(cid)
    print(json.dumps({"staged": staged, "skipped": skipped}, indent=2, ensure_ascii=False))
    return 0


def main() -> int:
    ap = argparse.ArgumentParser(description="Portable export and OKF round-trip across flat or hierarchical sub-wikis.")
    sub = ap.add_subparsers(dest="cmd", required=True)
    pe = sub.add_parser("export")
    pe.add_argument("--root", default=".")
    pe.add_argument("--scope", help="Sub-folder path under content root (e.g. llm/kv-cache-ecosystem)")
    pe.add_argument("--all-dirs", action="store_true", help="Scan all non-hidden directories under root even if wiki/ exists")
    pe.add_argument("--target", required=True, choices=["llms-txt", "llms-full", "json", "json-ld", "graphml", "marp", "okf"])
    pe.add_argument("--out", required=True)
    pe.add_argument("--project-id")
    pe.set_defaults(func=cmd_export)

    pi = sub.add_parser("import-okf")
    pi.add_argument("bundle")
    pi.add_argument("--root", default=".")
    pi.add_argument("--target-dir", help="Optional sub-wiki path under wiki/ (e.g. llm/new-topic)")
    pi.add_argument("--dry-run", action="store_true")
    pi.add_argument("--trusted", action="store_true")
    pi.set_defaults(func=cmd_import_okf)

    args = ap.parse_args()
    try:
        return args.func(args)
    except Exception as exc:
        print(f"Error: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
