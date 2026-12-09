#!/usr/bin/env python3
"""Pure-stdlib mixed-format source extractor with ZIP-bomb guards, asset unpacking, and SHA-256 caching."""

from __future__ import annotations

import argparse
import csv
import hashlib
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
from pathlib import Path, PurePosixPath
from typing import Any

_SCRIPT_DIR = Path(__file__).resolve().parent
if str(_SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(_SCRIPT_DIR))

from vault_common import configure_utf8_stdio, is_excluded_path  # noqa: E402

MAX_ZIP_ENTRIES = 2000
MAX_ZIP_MEMBER_BYTES = 100 * 1024 * 1024
MAX_ZIP_TOTAL_BYTES = 500 * 1024 * 1024
MAX_ZIP_COMPRESSION_RATIO = 100.0
MAX_URL_BYTES = 20 * 1024 * 1024

SAFE_MEDIA_EXTENSIONS = frozenset(
    {".png", ".jpg", ".jpeg", ".gif", ".svg", ".bmp", ".webp", ".tiff"}
)
SUPPORTED_INPUT_EXTENSIONS = frozenset(
    {".md", ".txt", ".csv", ".html", ".htm", ".docx", ".pptx", ".xlsx", ".epub"}
)


class ZipSecurityError(ValueError):
    """Raised when an OOXML/EPUB archive violates path or size safety checks."""


def utc_now_iso() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def slugify(text: str) -> str:
    s = re.sub(r"['’]", "", text.lower())
    s = re.sub(r"[^\w\s-]", "", s, flags=re.UNICODE)
    s = re.sub(r"[\s_]+", "-", s)
    return re.sub(r"-+", "-", s).strip("-") or "source"


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


class MarkdownHTMLParser(HTMLParser):
    SKIP_TAGS = {"script", "style", "noscript", "svg", "nav", "footer"}

    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self.skip_depth = 0
        self.in_title = False
        self.title_parts: list[str] = []
        self.chunks: list[str] = []
        self.in_pre = False
        self._link_href: str | None = None
        self._link_text: list[str] = []

    def handle_starttag(self, tag: str, attrs) -> None:
        t = tag.lower()
        if t in self.SKIP_TAGS:
            self.skip_depth += 1
            return
        if self.skip_depth:
            return
        attr_map = dict(attrs)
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
        elif t == "a" and attr_map.get("href"):
            self._link_href = attr_map["href"]
            self._link_text = []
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
        elif t == "a" and self._link_href is not None:
            label = "".join(self._link_text).strip() or self._link_href
            self.chunks.append(f"[{label}]({self._link_href})")
            self._link_href = None
            self._link_text = []
        elif t == "pre":
            self.in_pre = False
            self.chunks.append("\n```\n\n")
        elif t == "code" and not self.in_pre:
            self.chunks.append("`")

    def handle_data(self, data: str) -> None:
        if self.in_title:
            self.title_parts.append(data)
        if self.skip_depth:
            return
        normalized = data if self.in_pre else re.sub(r"[ \t\r\n]+", " ", data)
        if self._link_href is not None:
            self._link_text.append(normalized)
        else:
            self.chunks.append(normalized)

    def render(self) -> tuple[str, str]:
        title = re.sub(r"\s+", " ", "".join(self.title_parts)).strip()
        body = "".join(self.chunks)
        body = re.sub(r"[ \t]+\n", "\n", body)
        body = re.sub(r"\n{3,}", "\n\n", body).strip()
        return title, body


def _validate_zip_archive(zf: zipfile.ZipFile) -> None:
    infos = zf.infolist()
    if len(infos) > MAX_ZIP_ENTRIES:
        raise ZipSecurityError(
            f"Archive entry count {len(infos)} exceeds MAX_ZIP_ENTRIES ({MAX_ZIP_ENTRIES})"
        )
    total_uncompressed = 0
    for info in infos:
        name = info.filename.replace("\\", "/")
        if name.startswith("/") or ".." in PurePosixPath(name).parts or re.match(r"^[A-Za-z]:", name):
            raise ZipSecurityError(f"Unsafe ZIP member path detected: {info.filename}")
        if info.file_size > MAX_ZIP_MEMBER_BYTES:
            raise ZipSecurityError(
                f"ZIP member {info.filename} exceeds MAX_ZIP_MEMBER_BYTES ({MAX_ZIP_MEMBER_BYTES})"
            )
        total_uncompressed += info.file_size
        if total_uncompressed > MAX_ZIP_TOTAL_BYTES:
            raise ZipSecurityError(
                f"Archive total size exceeds MAX_ZIP_TOTAL_BYTES ({MAX_ZIP_TOTAL_BYTES})"
            )
        if info.compress_size > 0 and (info.file_size / info.compress_size) > MAX_ZIP_COMPRESSION_RATIO:
            raise ZipSecurityError(
                f"Suspicious compression ratio on ZIP member {info.filename}"
            )


def _xml_text_elements(root: ET.Element, tag_names: tuple[str, ...]) -> str:
    texts: list[str] = []
    for elem in root.iter():
        local = elem.tag.rsplit("}", 1)[-1]
        if local in tag_names and elem.text:
            texts.append(elem.text)
    return "".join(texts).strip()


def _extract_media_from_zip(
    zf: zipfile.ZipFile,
    media_prefix: str,
    assets_dir: Path | None,
    slug: str,
) -> list[str]:
    if assets_dir is None:
        return []
    saved: list[str] = []
    target_dir = assets_dir / slug
    for info in zf.infolist():
        norm = info.filename.replace("\\", "/")
        if not norm.startswith(media_prefix) or info.is_dir():
            continue
        ext = Path(norm).suffix.lower()
        if ext not in SAFE_MEDIA_EXTENSIONS:
            continue
        safe_name = Path(norm).name
        if not safe_name:
            continue
        target_dir.mkdir(parents=True, exist_ok=True)
        dest = target_dir / safe_name
        dest.write_bytes(zf.read(info))
        saved.append(f"{slug}/{safe_name}")
    return saved


def extract_docx(path: Path, assets_dir: Path | None, slug: str) -> tuple[str, str, list[str]]:
    with zipfile.ZipFile(path) as zf:
        _validate_zip_archive(zf)
        xml_bytes = zf.read("word/document.xml")
        assets = _extract_media_from_zip(zf, "word/media/", assets_dir, slug)
    root = ET.fromstring(xml_bytes)
    lines: list[str] = []
    for elem in root.iter():
        local = elem.tag.rsplit("}", 1)[-1]
        if local == "p":
            txt = _xml_text_elements(elem, ("t",))
            if txt:
                lines.append(txt)
        elif local == "tbl":
            rows: list[list[str]] = []
            for row in elem:
                if row.tag.rsplit("}", 1)[-1] != "tr":
                    continue
                cells = [
                    _xml_text_elements(cell, ("t",)).replace("|", "/")
                    for cell in row
                    if cell.tag.rsplit("}", 1)[-1] == "tc"
                ]
                if cells:
                    rows.append(cells)
            if rows:
                lines.append("| " + " | ".join(rows[0]) + " |")
                lines.append("|" + "|".join(["---"] * len(rows[0])) + "|")
                for r in rows[1:]:
                    lines.append("| " + " | ".join(r) + " |")
    return path.stem, "\n\n".join(lines), assets


def extract_pptx(path: Path, assets_dir: Path | None, slug: str) -> tuple[str, str, list[str]]:
    def _slide_num(name: str) -> int:
        m = re.search(r"(\d+)\.xml$", name)
        return int(m.group(1)) if m else 0

    with zipfile.ZipFile(path) as zf:
        _validate_zip_archive(zf)
        slides = sorted(
            [n for n in zf.namelist() if re.fullmatch(r"ppt/slides/slide\d+\.xml", n)],
            key=_slide_num,
        )
        notes_map = {
            _slide_num(n): n
            for n in zf.namelist()
            if re.fullmatch(r"ppt/notesSlides/notesSlide\d+\.xml", n)
        }
        assets = _extract_media_from_zip(zf, "ppt/media/", assets_dir, slug)

        sections: list[str] = []
        for idx, sname in enumerate(slides, 1):
            s_num = _slide_num(sname)
            root = ET.fromstring(zf.read(sname))
            paras = [
                txt
                for p in root.iter()
                if p.tag.rsplit("}", 1)[-1] == "p"
                for txt in [_xml_text_elements(p, ("t",))]
                if txt
            ]
            body = "\n".join(paras) if paras else "(no slide text)"
            note_name = notes_map.get(s_num)
            if note_name:
                nroot = ET.fromstring(zf.read(note_name))
                note_paras = [
                    txt
                    for p in nroot.iter()
                    if p.tag.rsplit("}", 1)[-1] == "p"
                    for txt in [_xml_text_elements(p, ("t",))]
                    if txt and not txt.isdigit()
                ]
                if note_paras:
                    body += "\n\n**Speaker Notes:** " + " ".join(note_paras)
            sections.append(f"## Slide {idx}\n\n{body}")

    if assets:
        asset_lines = [f"- `{a}`" for a in assets]
        sections.append("## Extracted Visual Assets\n\n" + "\n".join(asset_lines))
    return path.stem, "\n\n".join(sections), assets


def extract_xlsx(path: Path, assets_dir: Path | None, slug: str) -> tuple[str, str, list[str]]:
    with zipfile.ZipFile(path) as zf:
        _validate_zip_archive(zf)
        assets = _extract_media_from_zip(zf, "xl/media/", assets_dir, slug)
        shared: list[str] = []
        if "xl/sharedStrings.xml" in zf.namelist():
            sroot = ET.fromstring(zf.read("xl/sharedStrings.xml"))
            for si in sroot:
                shared.append(_xml_text_elements(si, ("t",)))
        sheets = sorted(n for n in zf.namelist() if re.fullmatch(r"xl/worksheets/sheet\d+\.xml", n))
        sections: list[str] = []
        for idx, sname in enumerate(sheets, 1):
            root = ET.fromstring(zf.read(sname))
            rows: list[list[str]] = []
            for row in root.iter():
                if row.tag.rsplit("}", 1)[-1] != "row":
                    continue
                vals: list[str] = []
                for cell in row:
                    if cell.tag.rsplit("}", 1)[-1] != "c":
                        continue
                    ctype = cell.attrib.get("t")
                    raw = _xml_text_elements(cell, ("v", "t"))
                    if ctype == "s" and raw.isdigit() and int(raw) < len(shared):
                        vals.append(shared[int(raw)].replace("|", "/"))
                    else:
                        vals.append(raw.replace("|", "/"))
                if any(vals):
                    rows.append(vals)
            if not rows:
                continue
            width = max(len(r) for r in rows)
            norm = [r + [""] * (width - len(r)) for r in rows]
            md = [
                f"## Sheet {idx}",
                "| " + " | ".join(norm[0]) + " |",
                "|" + "|".join(["---"] * width) + "|",
            ]
            for r in norm[1:]:
                md.append("| " + " | ".join(r) + " |")
            sections.append("\n".join(md))
    return path.stem, "\n\n".join(sections), assets


def extract_epub(path: Path) -> tuple[str, str, list[str]]:
    with zipfile.ZipFile(path) as zf:
        _validate_zip_archive(zf)
        html_files = sorted(n for n in zf.namelist() if n.lower().endswith((".xhtml", ".html", ".htm")))
        chunks: list[str] = []
        book_title = path.stem
        for hf in html_files:
            parser = MarkdownHTMLParser()
            parser.feed(zf.read(hf).decode("utf-8", errors="replace"))
            t, body = parser.render()
            if t and book_title == path.stem:
                book_title = t
            if body:
                chunks.append(body)
    return book_title, "\n\n---\n\n".join(chunks), []


def extract_csv(path: Path) -> tuple[str, str, list[str]]:
    raw = path.read_text(encoding="utf-8", errors="replace")
    rows = list(csv.reader(raw.splitlines()))
    if not rows:
        return path.stem, "", []
    width = max(len(r) for r in rows)
    norm = [r + [""] * (width - len(r)) for r in rows]
    lines = [
        "| " + " | ".join(c.replace("|", "/") for c in norm[0]) + " |",
        "|" + "|".join(["---"] * width) + "|",
    ]
    for r in norm[1:]:
        lines.append("| " + " | ".join(c.replace("|", "/") for c in r) + " |")
    return path.stem, "\n".join(lines), []


def _format_raw_note(title: str, source_ref: str, digest: str, body: str) -> str:
    fm = (
        "---\n"
        f'title: "{title.replace(chr(34), chr(92) + chr(34))}"\n'
        "type: source-raw\n"
        f'source: "{source_ref}"\n'
        f'source_sha256: "{digest}"\n'
        f'fetched_at: "{utc_now_iso()}"\n'
        "---\n\n"
    )
    return fm + body.strip() + "\n"


def _load_cache(cache_path: Path | None) -> dict[str, Any]:
    if cache_path and cache_path.is_file():
        try:
            data = json.loads(cache_path.read_text(encoding="utf-8"))
            if isinstance(data, dict):
                return data
        except Exception:
            pass
    return {}


def _save_cache(cache_path: Path | None, data: dict[str, Any]) -> None:
    if cache_path:
        cache_path.parent.mkdir(parents=True, exist_ok=True)
        cache_path.write_text(json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")


def extract_single_file(
    src: Path,
    out_dir: Path,
    assets_dir: Path | None = None,
    cache_path: Path | None = None,
    force: bool = False,
) -> dict[str, Any]:
    raw_bytes = src.read_bytes()
    digest = sha256_bytes(raw_bytes)
    cache = _load_cache(cache_path)
    cache_key = str(src.resolve())
    slug = slugify(src.stem)
    out_path = out_dir / f"{slug}.md"

    cached_entry = cache.get(cache_key)
    if (
        not force
        and isinstance(cached_entry, dict)
        and cached_entry.get("sha256") == digest
        and out_path.is_file()
    ):
        return {
            "status": "cached",
            "source": str(src),
            "sha256": digest,
            "markdown_path": str(out_path),
            "assets": cached_entry.get("assets", []),
            "chars": len(out_path.read_text(encoding="utf-8")),
        }

    ext = src.suffix.lower()
    assets: list[str] = []
    if ext in (".html", ".htm"):
        parser = MarkdownHTMLParser()
        parser.feed(raw_bytes.decode("utf-8", errors="replace"))
        title, body = parser.render()
        title = title or src.stem
    elif ext == ".docx":
        title, body, assets = extract_docx(src, assets_dir, slug)
    elif ext == ".pptx":
        title, body, assets = extract_pptx(src, assets_dir, slug)
    elif ext == ".xlsx":
        title, body, assets = extract_xlsx(src, assets_dir, slug)
    elif ext == ".epub":
        title, body, assets = extract_epub(src)
    elif ext == ".csv":
        title, body, assets = extract_csv(src)
    elif ext in (".md", ".txt"):
        title = src.stem
        body = raw_bytes.decode("utf-8", errors="replace")
    else:
        raise ValueError(f"Unsupported extension '{ext}' for {src}")

    out_dir.mkdir(parents=True, exist_ok=True)
    rendered = _format_raw_note(title, src.as_posix(), digest, body)
    out_path.write_text(rendered, encoding="utf-8")

    cache[cache_key] = {
        "sha256": digest,
        "markdown_path": str(out_path),
        "assets": assets,
        "updated_at": utc_now_iso(),
    }
    _save_cache(cache_path, cache)
    return {
        "status": "extracted",
        "source": str(src),
        "sha256": digest,
        "markdown_path": str(out_path),
        "assets": assets,
        "chars": len(rendered),
    }


def fetch_url(
    url: str,
    out_dir: Path,
    cache_path: Path | None = None,
    force: bool = False,
) -> dict[str, Any]:
    parsed = urllib.parse.urlparse(url)
    if parsed.scheme not in ("http", "https"):
        raise ValueError(f"Only http/https URLs supported: {url}")
    req = urllib.request.Request(
        url,
        headers={"User-Agent": "wiki-skills/2.0 (OKF knowledge compiler)"},
    )
    with urllib.request.urlopen(req, timeout=20) as resp:
        data = resp.read(MAX_URL_BYTES + 1)
    if len(data) > MAX_URL_BYTES:
        raise ValueError(f"URL payload exceeds MAX_URL_BYTES ({MAX_URL_BYTES})")

    digest = sha256_bytes(data)
    text = data.decode("utf-8", errors="replace")
    parser = MarkdownHTMLParser()
    parser.feed(text)
    title, body = parser.render()
    title = title or Path(parsed.path).name or parsed.netloc
    slug = slugify(title)
    out_dir.mkdir(parents=True, exist_ok=True)
    out_path = out_dir / f"{slug}.md"

    cache = _load_cache(cache_path)
    if not force and isinstance(cache.get(url), dict) and cache[url].get("sha256") == digest and out_path.is_file():
        return {
            "status": "cached",
            "source": url,
            "sha256": digest,
            "markdown_path": str(out_path),
            "assets": [],
            "chars": len(out_path.read_text(encoding="utf-8")),
        }

    rendered = _format_raw_note(title, url, digest, body)
    out_path.write_text(rendered, encoding="utf-8")
    cache[url] = {"sha256": digest, "markdown_path": str(out_path), "updated_at": utc_now_iso()}
    _save_cache(cache_path, cache)
    return {
        "status": "extracted",
        "source": url,
        "sha256": digest,
        "markdown_path": str(out_path),
        "assets": [],
        "chars": len(rendered),
    }


def extract_session(src: Path, out_dir: Path) -> dict[str, Any]:
    raw_bytes = src.read_bytes()
    digest = sha256_bytes(raw_bytes)
    text = raw_bytes.decode("utf-8", errors="replace").strip()
    turns: list[tuple[str, str]] = []
    if text.startswith("[") or text.startswith("{"):
        try:
            obj = json.loads(text)
            rows = obj if isinstance(obj, list) else obj.get("messages", [obj])
        except json.JSONDecodeError:
            rows = [json.loads(line) for line in text.splitlines() if line.strip()]
    else:
        rows = [json.loads(line) for line in text.splitlines() if line.strip()]

    for row in rows:
        if not isinstance(row, dict):
            continue
        role = str(row.get("role") or row.get("type") or row.get("author") or "message")
        content = row.get("content") or row.get("text") or row.get("message") or ""
        if isinstance(content, list):
            parts = [
                str(p.get("text", p)) if isinstance(p, dict) else str(p)
                for p in content
            ]
            content_str = "\n".join(parts)
        else:
            content_str = str(content)
        if content_str.strip():
            turns.append((role, content_str.strip()))

    body = "\n\n".join(f"### {role}\n\n{msg}" for role, msg in turns)
    out_dir.mkdir(parents=True, exist_ok=True)
    slug = slugify(f"session-{src.stem}")
    out_path = out_dir / f"{slug}.md"
    rendered = _format_raw_note(f"Session {src.stem}", src.as_posix(), digest, body)
    out_path.write_text(rendered, encoding="utf-8")
    return {
        "status": "extracted",
        "source": str(src),
        "sha256": digest,
        "markdown_path": str(out_path),
        "turns": len(turns),
        "chars": len(rendered),
    }


def main(argv: list[str] | None = None) -> int:
    configure_utf8_stdio()
    parser = argparse.ArgumentParser(
        description="Pure-stdlib multi-format extractor with SHA-256 caching and asset unpacking."
    )
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_ext = sub.add_parser("extract", help="Extract a file or directory into raw Markdown.")
    p_ext.add_argument("target", help="Input file or directory")
    p_ext.add_argument("--out", required=True, help="Output directory for Markdown")
    p_ext.add_argument("--assets-dir", default="", help="Directory for unpacked embedded media")
    p_ext.add_argument("--cache", default="", help="Path to .ingest_cache.json")
    p_ext.add_argument("--force", action="store_true", help="Ignore SHA-256 cache")

    p_url = sub.add_parser("url", help="Fetch and convert a public HTTP/HTTPS page.")
    p_url.add_argument("target", help="URL to fetch")
    p_url.add_argument("--out", required=True, help="Output directory")
    p_url.add_argument("--cache", default="", help="Path to .ingest_cache.json")
    p_url.add_argument("--force", action="store_true", help="Ignore SHA-256 cache")

    p_sess = sub.add_parser("session", help="Convert a JSON/JSONL transcript into readable Markdown.")
    p_sess.add_argument("target", help="Path to transcript JSON/JSONL")
    p_sess.add_argument("--out", required=True, help="Output directory")

    args = parser.parse_args(argv)
    out_dir = Path(args.out).expanduser().resolve()

    try:
        if args.cmd == "extract":
            target = Path(args.target).expanduser().resolve()
            assets_dir = Path(args.assets_dir).expanduser().resolve() if args.assets_dir else (out_dir / "assets")
            cache_path = Path(args.cache).expanduser().resolve() if args.cache else (out_dir / ".ingest_cache.json")
            if target.is_dir():
                results = []
                for p in sorted(target.rglob("*")):
                    if not p.is_file() or p.is_symlink():
                        continue
                    rel = p.relative_to(target)
                    if is_excluded_path(rel):
                        continue
                    if p.suffix.lower() not in SUPPORTED_INPUT_EXTENSIONS:
                        continue
                    results.append(extract_single_file(p, out_dir, assets_dir, cache_path, args.force))
                print(json.dumps({"results": results, "count": len(results)}, ensure_ascii=False, indent=2))
                return 0
            if not target.is_file():
                print(json.dumps({"error": f"Target not found: {target}"}), file=sys.stderr)
                return 2
            res = extract_single_file(target, out_dir, assets_dir, cache_path, args.force)
            print(json.dumps(res, ensure_ascii=False, indent=2))
            return 0

        if args.cmd == "url":
            cache_path = Path(args.cache).expanduser().resolve() if args.cache else (out_dir / ".ingest_cache.json")
            res = fetch_url(args.target, out_dir, cache_path, args.force)
            print(json.dumps(res, ensure_ascii=False, indent=2))
            return 0

        if args.cmd == "session":
            target = Path(args.target).expanduser().resolve()
            if not target.is_file():
                print(json.dumps({"error": f"Transcript not found: {target}"}), file=sys.stderr)
                return 2
            res = extract_session(target, out_dir)
            print(json.dumps(res, ensure_ascii=False, indent=2))
            return 0
    except (ZipSecurityError, ValueError, urllib.error.URLError) as exc:
        print(json.dumps({"error": str(exc)}, ensure_ascii=False), file=sys.stderr)
        return 1

    return 2


if __name__ == "__main__":
    raise SystemExit(main())
