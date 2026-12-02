#!/usr/bin/env python3
"""Minimal deterministic ingest helper: extract mixed docs (HTML/DOCX/PPTX/XLSX/EPUB), fetch URLs, parse AI sessions (stdlib only)."""

from __future__ import annotations

import argparse
import json
import re
import sys
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET
import zipfile
from datetime import datetime, timezone
from html.parser import HTMLParser
from pathlib import Path


def utc_now_iso() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def slugify(text: str) -> str:
    s = re.sub(r"['’]", "", text.lower())
    s = re.sub(r"[^\w\s-]", "", s, flags=re.UNICODE)
    s = re.sub(r"[\s_]+", "-", s)
    return re.sub(r"-+", "-", s).strip("-") or "source"


class MarkdownHTMLParser(HTMLParser):
    SKIP_TAGS = {"script", "style", "noscript", "svg", "nav", "footer"}

    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self.skip_depth = 0
        self.in_title = False
        self.title_parts: list[str] = []
        self.chunks: list[str] = []
        self.in_pre = False

    def handle_starttag(self, tag: str, attrs) -> None:
        t = tag.lower()
        if t in self.SKIP_TAGS:
            self.skip_depth += 1
            return
        if self.skip_depth:
            return
        if t == "title":
            self.in_title = True
        elif t in ("h1", "h2", "h3", "h4", "h5", "h6"):
            self.chunks.append(f"\n\n{'#' * int(t[1])} ")
        elif t in ("p", "div", "section", "article", "blockquote", "tr"):
            self.chunks.append("\n\n")
        elif t in ("td", "th"):
            self.chunks.append(" | ")
        elif t == "br":
            self.chunks.append("\n")
        elif t == "li":
            self.chunks.append("\n- ")
        elif t == "pre":
            self.in_pre = True
            self.chunks.append("\n\n```\n")
        elif t == "code" and not self.in_pre:
            self.chunks.append("`")

    def handle_endtag(self, tag: str) -> None:
        t = tag.lower()
        if t in self.SKIP_TAGS:
            self.skip_depth = max(0, self.skip_depth - 1)
            return
        if self.skip_depth:
            return
        if t == "title":
            self.in_title = False
        elif t in ("h1", "h2", "h3", "h4", "h5", "h6", "p", "tr"):
            self.chunks.append("\n\n")
        elif t == "pre":
            self.in_pre = False
            self.chunks.append("\n```\n\n")
        elif t == "code" and not self.in_pre:
            self.chunks.append("`")

    def handle_data(self, data: str) -> None:
        if self.in_title:
            self.title_parts.append(data)
        if not self.skip_depth:
            self.chunks.append(data if self.in_pre else re.sub(r"[ \t\r\n]+", " ", data))

    def render(self) -> tuple[str, str]:
        title = re.sub(r"\s+", " ", "".join(self.title_parts)).strip()
        body = re.sub(r"[ \t]+\n", "\n", "".join(self.chunks))
        return title, re.sub(r"\n{3,}", "\n\n", body).strip()


def _extract_docx(path: Path) -> str:
    ns = {"w": "http://schemas.openxmlformats.org/wordprocessingml/2006/main"}
    with zipfile.ZipFile(path) as zf:
        root = ET.fromstring(zf.read("word/document.xml"))
    paras = []
    for p in root.findall(".//w:body/w:p", ns):
        txt = "".join(t.text or "" for t in p.findall(".//w:t", ns)).strip()
        if not txt:
            continue
        pstyle = p.find("./w:pPr/w:pStyle", ns)
        val = pstyle.attrib.get(f"{{{ns['w']}}}val", "") if pstyle is not None else ""
        m = re.match(r"Heading(\d+)", val, flags=re.IGNORECASE)
        paras.append(f"{'#' * min(6, int(m.group(1)))} {txt}" if m else txt)
    for tbl in root.findall(".//w:body/w:tbl", ns):
        rows = []
        for tr in tbl.findall("./w:tr", ns):
            cells = ["".join(t.text or "" for t in tc.findall(".//w:t", ns)).strip().replace("|", "\\|") for tc in tr.findall("./w:tc", ns)]
            if any(cells):
                rows.append("| " + " | ".join(cells) + " |")
        if rows:
            ncols = rows[0].count("|") - 1
            if len(rows) > 1:
                rows.insert(1, "| " + " | ".join(["---"] * max(1, ncols)) + " |")
            paras.append("\n".join(rows))
    return "\n\n".join(paras)


def _extract_pptx(path: Path) -> str:
    ns = {"a": "http://schemas.openxmlformats.org/drawingml/2006/main"}
    with zipfile.ZipFile(path) as zf:
        slides = sorted(
            [n for n in zf.namelist() if re.match(r"^ppt/slides/slide\d+\.xml$", n)],
            key=lambda n: int(re.search(r"(\d+)", n).group(1)),
        )
        out = []
        for idx, sname in enumerate(slides, 1):
            root = ET.fromstring(zf.read(sname))
            texts = ["".join(t.text or "" for t in p.findall(".//a:t", ns)).strip() for p in root.findall(".//a:p", ns)]
            texts = [t for t in texts if t]
            if texts:
                out.append(f"## Slide {idx}\n\n" + "\n\n".join(texts))
    return "\n\n".join(out)


def _extract_xlsx(path: Path) -> str:
    with zipfile.ZipFile(path) as zf:
        shared: list[str] = []
        if "xl/sharedStrings.xml" in zf.namelist():
            sroot = ET.fromstring(zf.read("xl/sharedStrings.xml"))
            shared = ["".join(t.text or "" for t in si.iter() if t.tag.endswith("}t")) for si in sroot]
        sheets = sorted(n for n in zf.namelist() if re.match(r"^xl/worksheets/sheet\d+\.xml$", n))
        out = []
        for idx, sname in enumerate(sheets, 1):
            root = ET.fromstring(zf.read(sname))
            rows = []
            for row in root.iter():
                if not row.tag.endswith("}row"):
                    continue
                vals = []
                for c in row:
                    if not c.tag.endswith("}c"):
                        continue
                    ctype = c.attrib.get("t", "")
                    vnode = next((ch for ch in c if ch.tag.endswith("}v")), None)
                    raw = vnode.text if (vnode is not None and vnode.text is not None) else ""
                    if ctype == "s" and raw.isdigit() and int(raw) < len(shared):
                        vals.append(shared[int(raw)])
                    else:
                        vals.append(raw)
                if any(vals):
                    rows.append("| " + " | ".join(v.replace("|", "\\|") for v in vals) + " |")
            if rows:
                if len(rows) > 1:
                    ncols = rows[0].count("|") - 1
                    rows.insert(1, "| " + " | ".join(["---"] * max(1, ncols)) + " |")
                out.append(f"## Sheet {idx}\n\n" + "\n".join(rows))
    return "\n\n".join(out)


def _extract_epub(path: Path) -> str:
    parts = []
    with zipfile.ZipFile(path) as zf:
        docs = sorted(n for n in zf.namelist() if n.lower().endswith((".xhtml", ".html", ".htm")))
        for n in docs:
            p = MarkdownHTMLParser()
            p.feed(zf.read(n).decode("utf-8", errors="replace"))
            _, body = p.render()
            if body:
                parts.append(body)
    return "\n\n".join(parts)


def cmd_extract(args: argparse.Namespace) -> int:
    src = Path(args.file).resolve()
    if not src.is_file():
        raise FileNotFoundError(f"File not found: {src}")
    ext = src.suffix.lower()
    title = src.stem
    if ext in (".html", ".htm"):
        p = MarkdownHTMLParser()
        p.feed(src.read_text(encoding="utf-8", errors="replace"))
        ht, body = p.render()
        title = ht or title
    elif ext == ".docx":
        body = _extract_docx(src)
    elif ext == ".pptx":
        body = _extract_pptx(src)
    elif ext == ".xlsx":
        body = _extract_xlsx(src)
    elif ext == ".epub":
        body = _extract_epub(src)
    else:
        print(f"Extension '{ext}' is not handled by extract; use Agent read_file (multimodal for PDF/images).", file=sys.stderr)
        return 2

    doc = (
        f'---\ntitle: "{title.replace(chr(34), chr(39))}"\n'
        f'source: {src.name}\nsourceType: file\ningestedAt: "{utc_now_iso()}"\n---\n\n'
        f"# {title}\n\n{body}\n"
    )
    if args.out:
        out = Path(args.out).resolve()
        out.parent.mkdir(parents=True, exist_ok=True)
        out.write_text(doc, encoding="utf-8")
        print(json.dumps({"saved": str(out), "title": title, "chars": len(doc)}, ensure_ascii=False))
    else:
        print(doc)
    return 0


def cmd_url(args: argparse.Namespace) -> int:
    req = urllib.request.Request(args.url, headers={"User-Agent": "llmwiki-ingest/2.0"})
    try:
        with urllib.request.urlopen(req, timeout=args.timeout) as resp:
            ctype = resp.headers.get("Content-Type", "")
            charset = resp.headers.get_content_charset() or "utf-8"
            raw = resp.read().decode(charset, errors="replace")
    except (urllib.error.URLError, TimeoutError) as exc:
        print(f"Error fetching {args.url}: {exc}", file=sys.stderr)
        return 1
    if "html" in ctype.lower() or "<html" in raw[:500].lower():
        p = MarkdownHTMLParser()
        p.feed(raw)
        title, body = p.render()
    else:
        title, body = "", raw.strip()
    title = title or urllib.parse.urlparse(args.url).path.strip("/").split("/")[-1] or "web-source"
    doc = (
        f'---\ntitle: "{title.replace(chr(34), chr(39))}"\n'
        f'source: {args.url}\nsourceType: web\ningestedAt: "{utc_now_iso()}"\n---\n\n'
        f"# {title}\n\n{body}\n"
    )
    out = Path(args.out).resolve()
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(doc, encoding="utf-8")
    print(json.dumps({"saved": str(out), "title": title, "chars": len(doc)}, ensure_ascii=False))
    return 0


def _claude_text(content) -> str:
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "\n".join(str(b.get("text", "")) for b in content if isinstance(b, dict) and b.get("type") == "text")
    return ""


def parse_session(path: Path, adapter: str) -> dict | None:
    if adapter in ("claude", "auto") and path.suffix.lower() == ".jsonl":
        lines = [ln for ln in path.read_text(encoding="utf-8").splitlines() if ln.strip()]
        if lines:
            first = json.loads(lines[0])
            if first.get("type") in {"user", "assistant", "system", "tool_use", "tool_result"}:
                turns = []
                for ln in lines:
                    ev = json.loads(ln)
                    msg = ev.get("message")
                    if isinstance(msg, dict) and msg.get("role") in ("user", "assistant"):
                        txt = _claude_text(msg.get("content")).strip()
                        if txt:
                            turns.append({"role": msg["role"], "content": txt, "timestamp": ev.get("timestamp")})
                if turns:
                    title = next((t["content"].splitlines()[0][:80] for t in turns if t["role"] == "user"), "Claude Session")
                    return {"adapter": "claude", "title": title, "turns": turns}
    if path.suffix.lower() == ".json":
        raw = json.loads(path.read_text(encoding="utf-8"))
        if adapter in ("codex", "auto") and isinstance(raw, list) and raw and isinstance(raw[0], dict) and isinstance(raw[0].get("mapping"), dict):
            conv = raw[0]
            turns = []
            for node in conv["mapping"].values():
                msg = (node or {}).get("message") if isinstance(node, dict) else None
                if not isinstance(msg, dict):
                    continue
                role = (msg.get("author") or {}).get("role")
                if role not in ("user", "assistant"):
                    continue
                txt = "\n".join(str(x) for x in ((msg.get("content") or {}).get("parts") or []) if isinstance(x, str)).strip()
                if txt:
                    ct = msg.get("create_time")
                    ts = datetime.fromtimestamp(ct, tz=timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ") if isinstance(ct, (int, float)) else None
                    turns.append({"role": role, "content": txt, "timestamp": ts})
            turns.sort(key=lambda t: t.get("timestamp") or "")
            if turns:
                title = str(conv.get("title") or "").strip() or turns[0]["content"].splitlines()[0][:80]
                return {"adapter": "codex", "title": title, "turns": turns}
        if adapter in ("cursor", "auto") and isinstance(raw, dict) and (isinstance(raw.get("tabs"), list) or isinstance(raw.get("messages"), list)):
            tab = raw["tabs"][0] if isinstance(raw.get("tabs"), list) and raw["tabs"] else raw
            turns = [
                {"role": m["role"], "content": str(m.get("content") or "").strip(), "timestamp": m.get("timestamp")}
                for m in (tab.get("messages") or [])
                if isinstance(m, dict) and m.get("role") in ("user", "assistant") and str(m.get("content") or "").strip()
            ]
            if turns:
                title = str(tab.get("title") or "").strip() or turns[0]["content"].splitlines()[0][:80]
                return {"adapter": "cursor", "title": title, "turns": turns}
    return None


def cmd_session(args: argparse.Namespace) -> int:
    target = Path(args.path).resolve()
    out_dir = Path(args.out_dir).resolve()
    out_dir.mkdir(parents=True, exist_ok=True)
    files = sorted(target.rglob("*")) if target.is_dir() else [target]
    imported = []
    for f in files:
        if not f.is_file() or f.suffix.lower() not in (".jsonl", ".json"):
            continue
        sess = parse_session(f, args.adapter)
        if not sess:
            continue
        lines = [
            "---",
            f'title: "{sess["title"].replace(chr(34), chr(39))}"',
            f"source: {f.name}",
            "sourceType: transcript",
            f"adapter: {sess['adapter']}",
            f'ingestedAt: "{utc_now_iso()}"',
            "---",
            "",
            f"# {sess['title']}",
            "",
        ]
        for idx, t in enumerate(sess["turns"], 1):
            ts = f" ({t['timestamp']})" if t.get("timestamp") else ""
            lines.extend([f"## Turn {idx} — {t['role'].title()}{ts}", "", t["content"], ""])
        dest = out_dir / f"session-{sess['adapter']}-{slugify(f.stem)}.md"
        dest.write_text("\n".join(lines), encoding="utf-8")
        imported.append({"saved": str(dest), "adapter": sess["adapter"], "turns": len(sess["turns"])})
    if not imported:
        print(f"No matching session exports found at {target}", file=sys.stderr)
        return 1
    print(json.dumps({"imported": imported}, ensure_ascii=False, indent=2))
    return 0


def main() -> int:
    p = argparse.ArgumentParser(description="Extract mixed documents, fetch URLs, and parse AI session exports.")
    sub = p.add_subparsers(dest="cmd", required=True)

    pe = sub.add_parser("extract", help="Convert HTML/DOCX/PPTX/XLSX/EPUB to Markdown")
    pe.add_argument("file")
    pe.add_argument("--out", help="Output .md path (prints to stdout if omitted)")
    pe.set_defaults(func=cmd_extract)

    pu = sub.add_parser("url", help="Fetch static web URL to Markdown")
    pu.add_argument("url")
    pu.add_argument("--out", required=True)
    pu.add_argument("--timeout", type=int, default=20)
    pu.set_defaults(func=cmd_url)

    ps = sub.add_parser("session", help="Convert Claude/Codex/Cursor session export(s)")
    ps.add_argument("path")
    ps.add_argument("--out-dir", required=True)
    ps.add_argument("--adapter", choices=["auto", "claude", "codex", "cursor"], default="auto")
    ps.set_defaults(func=cmd_session)

    args = p.parse_args()
    try:
        return args.func(args)
    except Exception as exc:
        print(f"Error: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
