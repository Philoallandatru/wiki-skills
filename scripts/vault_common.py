#!/usr/bin/env python3
"""Shared pure-stdlib utilities for wiki-skills (OKF v0.3 + loose multi-level vaults)."""

from __future__ import annotations

import hashlib
import os
import re
import sys
import tempfile
import urllib.parse
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

SUPPORTED_OKF_VERSION = "0.3"

DEFAULT_EXCLUDED_DIRS = frozenset(
    {
        "private",
        "diary",
        "node_modules",
        "__pycache__",
        ".git",
        ".obsidian",
        ".agents",
        ".gemini",
        ".llmwiki",
        ".venv",
    }
)

RESERVED_FILENAMES = frozenset(
    {
        "index.md",
        "readme.md",
        "log.md",
        "purpose.md",
        "gemini.md",
        "agents.md",
        "claude.md",
        "skill.md",
        "hooks.json",
        "plugin.json",
    }
)

HISTORICAL_DIRS = frozenset(
    {
        "raw",
        "archive",
        "meetings",
        "1-1",
        "journal",
        "incidents",
        "private",
        "diary",
    }
)

HISTORICAL_STATUSES = frozenset(
    {"superseded", "archived", "completed", "deprecated", "done"}
)

MAX_FRONTMATTER_BYTES = 16 * 1024

_FRONTMATTER_RE = re.compile(
    r"\A\ufeff?---[ \t]*(\r?\n)(?:([\s\S]*?)\r?\n)?---[ \t]*(\r?\n|\Z)([\s\S]*)\Z"
)
_FENCED_CODE_RE = re.compile(r"(^|\r?\n)([`~]{3,})[^\n]*\r?\n[\s\S]*?\r?\n\2[ \t]*(?=\r?\n|\Z)")
_HTML_COMMENT_RE = re.compile(r"<!--[\s\S]*?-->")
_INLINE_CODE_RE = re.compile(r"(?<!`)(`+)(?!`)[^\n`]*?(?<!`)\1(?!`)")
_WIKILINK_OR_EMBED_RE = re.compile(r"!?\[\[[^\]\n]+\]\]")
_MD_LINK_OR_IMAGE_RE = re.compile(r"!?\[[^\]\n]*\]\([^)\n]+\)")
_URL_RE = re.compile(r"https?://[^\s<>\[\]()\"']+")

_WIKILINK_EXTRACT_RE = re.compile(r"(?<!!)\[\[([^\]\n]+)\]\]")
_MD_LINK_EXTRACT_RE = re.compile(r"(?<!!)\[([^\]\n]*)\]\(([^)\n]+)\)")

_YAML_ANCHOR_RE = re.compile(r"(?:^|[:\[,\s])&[A-Za-z_][A-Za-z0-9_-]*(?:\s|$)", re.MULTILINE)
_YAML_ALIAS_RE = re.compile(r"(?:^|[:\[,\s])\*[A-Za-z_][A-Za-z0-9_-]*(?:\s|$)", re.MULTILINE)


class CASConflictError(RuntimeError):
    """Raised when pre-write SHA-256 verification fails."""


def configure_utf8_stdio() -> None:
    """Ensure stdout/stderr use UTF-8 on Windows without failing when redirected."""
    for stream in (sys.stdout, sys.stderr):
        reconfig = getattr(stream, "reconfigure", None)
        if callable(reconfig):
            try:
                reconfig(encoding="utf-8", errors="replace")
            except Exception:
                pass


def normalize_excludes(extra_excludes: set[str] | list[str] | tuple[str, ...] | None) -> set[str]:
    merged = set(DEFAULT_EXCLUDED_DIRS)
    if extra_excludes:
        for item in extra_excludes:
            cleaned = str(item).strip().lower()
            if cleaned:
                merged.add(cleaned)
    return merged


def is_excluded_path(rel_path: Path, extra_excludes: set[str] | None = None) -> bool:
    """Return True if any segment is excluded, hidden (.), or draft-prefixed (_)."""
    excludes = normalize_excludes(extra_excludes)
    for part in rel_path.parts:
        if not part or part == ".":
            continue
        if part.startswith(".") or part.startswith("_"):
            return True
        if part.lower() in excludes:
            return True
    return False


def find_vault_root(explicit: str | None = None) -> Path:
    """Locate vault root via explicit arg -> env vars -> upward walk from CWD."""
    if explicit:
        candidate = Path(explicit).expanduser().resolve()
        if not candidate.exists() or not candidate.is_dir():
            raise FileNotFoundError(f"Vault path does not exist or is not a directory: {candidate}")
        return candidate

    for env_key in ("KC_VAULT_PATH", "OBSIDIAN_VAULT_PATH"):
        env_val = os.environ.get(env_key, "").strip()
        if env_val:
            candidate = Path(env_val).expanduser().resolve()
            if candidate.exists() and candidate.is_dir():
                return candidate

    cwd = Path.cwd().resolve()
    parents = [cwd, *cwd.parents]
    for base in parents:
        if (base / "index.md").is_file() and (base / "wiki").is_dir():
            return base
    for base in parents:
        if (base / "wiki").is_dir():
            return base
    for base in parents:
        if (base / "index.md").is_file() or (base / "README.md").is_file():
            return base
    return cwd


def _walk_markdown(
    root_dir: Path,
    vault_root: Path,
    excludes: set[str],
    include_raw: bool,
) -> list[Path]:
    found: list[Path] = []
    if not root_dir.is_dir():
        return found
    for current, dirnames, filenames in os.walk(root_dir, followlinks=False):
        cur_path = Path(current)
        kept_dirs: list[str] = []
        for d in sorted(dirnames):
            dp = cur_path / d
            if dp.is_symlink():
                continue
            rel = dp.relative_to(vault_root)
            if not include_raw and rel.parts and rel.parts[0].lower() == "raw":
                continue
            if is_excluded_path(rel, excludes):
                continue
            kept_dirs.append(d)
        dirnames[:] = kept_dirs

        for fn in sorted(filenames):
            if not fn.lower().endswith(".md"):
                continue
            fp = cur_path / fn
            if fp.is_symlink():
                continue
            rel = fp.relative_to(vault_root)
            if not include_raw and rel.parts and rel.parts[0].lower() == "raw":
                continue
            if is_excluded_path(rel, excludes):
                continue
            found.append(fp)
    return found


def iter_vault_markdown(
    vault_root: Path,
    include_raw: bool = False,
    extra_excludes: set[str] | None = None,
    include_root_reserved: bool = False,
) -> list[Path]:
    """Iterate non-excluded Markdown notes across wiki/ + loose or flat vaults."""
    excludes = normalize_excludes(extra_excludes)
    wiki_dir = vault_root / "wiki"
    files: list[Path] = []
    seen: set[Path] = set()

    if wiki_dir.is_dir() and not wiki_dir.is_symlink():
        for p in _walk_markdown(wiki_dir, vault_root, excludes, include_raw=include_raw):
            if p not in seen:
                seen.add(p)
                files.append(p)
        if include_raw:
            raw_dir = vault_root / "raw"
            if raw_dir.is_dir() and not raw_dir.is_symlink():
                for p in _walk_markdown(raw_dir, vault_root, excludes, include_raw=True):
                    if p not in seen:
                        seen.add(p)
                        files.append(p)
        if include_root_reserved:
            for name in ("index.md", "log.md", "README.md", "purpose.md"):
                rp = vault_root / name
                if rp.is_file() and not rp.is_symlink() and rp not in seen:
                    seen.add(rp)
                    files.append(rp)
        return sorted(files, key=lambda p: p.relative_to(vault_root).as_posix().lower())

    for p in _walk_markdown(vault_root, vault_root, excludes, include_raw=include_raw):
        if p not in seen:
            seen.add(p)
            files.append(p)
    return sorted(files, key=lambda p: p.relative_to(vault_root).as_posix().lower())


def _split_flow_items(inner: str) -> list[str]:
    items: list[str] = []
    buf: list[str] = []
    depth = 0
    quote: str | None = None
    escaped = False
    for ch in inner:
        if escaped:
            buf.append(ch)
            escaped = False
            continue
        if ch == "\\" and quote is not None:
            buf.append(ch)
            escaped = True
            continue
        if quote is not None:
            buf.append(ch)
            if ch == quote:
                quote = None
            continue
        if ch in ('"', "'"):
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
                items.append(item)
            buf = []
        else:
            buf.append(ch)
    tail = "".join(buf).strip()
    if tail:
        items.append(tail)
    return items


def _strip_inline_comment(val: str) -> str:
    quote: str | None = None
    escaped = False
    for idx, ch in enumerate(val):
        if escaped:
            escaped = False
            continue
        if ch == "\\" and quote is not None:
            escaped = True
            continue
        if quote is not None:
            if ch == quote:
                quote = None
            continue
        if ch in ('"', "'"):
            quote = ch
        elif ch == "#" and (idx == 0 or val[idx - 1].isspace()):
            return val[:idx].rstrip()
    return val.rstrip()


def _parse_yaml_value(val: str) -> Any:
    raw = _strip_inline_comment(val.strip())
    if not raw or raw in ("null", "~"):
        return None
    if len(raw) >= 2 and raw[0] == raw[-1] and raw[0] in ('"', "'"):
        inner = raw[1:-1]
        if raw[0] == '"':
            inner = inner.replace('\\"', '"').replace("\\\\", "\\")
        else:
            inner = inner.replace("''", "'")
        return inner
    lowered = raw.lower()
    if lowered == "true":
        return True
    if lowered == "false":
        return False
    if raw.startswith("[") and raw.endswith("]"):
        inner = raw[1:-1].strip()
        if not inner:
            return []
        return [_parse_yaml_value(x) for x in _split_flow_items(inner)]
    if raw.startswith("{") and raw.endswith("}"):
        inner = raw[1:-1].strip()
        if not inner:
            return {}
        obj: dict[str, Any] = {}
        for pair in _split_flow_items(inner):
            if ":" in pair:
                pk, pv = pair.split(":", 1)
                obj[pk.strip().strip("\"'")] = _parse_yaml_value(pv)
        return obj
    if re.fullmatch(r"-?\d+", raw):
        try:
            return int(raw)
        except ValueError:
            return raw
    if re.fullmatch(r"-?\d+\.\d+", raw):
        try:
            return float(raw)
        except ValueError:
            return raw
    return raw


def _indent_of(line: str) -> int:
    return len(line) - len(line.lstrip(" "))


def parse_yaml_mapping(raw_yaml: str) -> dict[str, Any]:
    """Parse a practical YAML 1.2 frontmatter subset using pure Python stdlib."""
    lines = raw_yaml.splitlines()
    meta: dict[str, Any] = {}
    i = 0
    n = len(lines)
    while i < n:
        line = lines[i]
        stripped = line.strip()
        if not stripped or stripped.startswith("#"):
            i += 1
            continue
        if _indent_of(line) > 0 or ":" not in line:
            i += 1
            continue
        key_part, rest = line.split(":", 1)
        key = key_part.strip().strip("\"'")
        val_str = _strip_inline_comment(rest.strip())

        if val_str in ("|", ">", "|-", ">-"):
            block_lines: list[str] = []
            j = i + 1
            base_indent: int | None = None
            while j < n:
                nxt = lines[j]
                if not nxt.strip():
                    block_lines.append("")
                    j += 1
                    continue
                ind = _indent_of(nxt)
                if ind == 0:
                    break
                if base_indent is None:
                    base_indent = ind
                block_lines.append(nxt[base_indent:] if len(nxt) >= base_indent else nxt.lstrip())
                j += 1
            joiner = "\n" if val_str.startswith("|") else " "
            meta[key] = joiner.join(block_lines).strip()
            i = j
            continue

        if val_str:
            meta[key] = _parse_yaml_value(val_str)
            i += 1
            continue

        # Empty inline value -> look ahead for block list or nested mapping
        j = i + 1
        while j < n and (not lines[j].strip() or lines[j].lstrip().startswith("#")):
            j += 1
        if j >= n or _indent_of(lines[j]) == 0 and not lines[j].lstrip().startswith("- "):
            meta[key] = None
            i = j
            continue

        if lines[j].lstrip().startswith("- ") or lines[j].lstrip() == "-":
            items: list[Any] = []
            list_indent = _indent_of(lines[j])
            while j < n:
                cur = lines[j]
                cstrip = cur.strip()
                if not cstrip or cstrip.startswith("#"):
                    j += 1
                    continue
                cind = _indent_of(cur)
                if cind < list_indent:
                    break
                if cind == list_indent and cur.lstrip().startswith("-"):
                    after_dash = cur.lstrip()[1:].strip()
                    if not after_dash:
                        item_obj: dict[str, Any] = {}
                        j += 1
                        while j < n:
                            sub = lines[j]
                            sstrip = sub.strip()
                            if not sstrip or sstrip.startswith("#"):
                                j += 1
                                continue
                            sind = _indent_of(sub)
                            if sind <= list_indent:
                                break
                            if ":" in sstrip:
                                sk, sv = sstrip.split(":", 1)
                                item_obj[sk.strip().strip("\"'")] = _parse_yaml_value(sv)
                            j += 1
                        items.append(item_obj)
                    elif ":" in after_dash and not after_dash.startswith(("{", "[", '"', "'", "http:", "https:")):
                        item_obj = {}
                        sk, sv = after_dash.split(":", 1)
                        item_obj[sk.strip().strip("\"'")] = _parse_yaml_value(sv)
                        j += 1
                        while j < n:
                            sub = lines[j]
                            sstrip = sub.strip()
                            if not sstrip or sstrip.startswith("#"):
                                j += 1
                                continue
                            sind = _indent_of(sub)
                            if sind <= list_indent:
                                break
                            if ":" in sstrip:
                                nk, nv = sstrip.split(":", 1)
                                item_obj[nk.strip().strip("\"'")] = _parse_yaml_value(nv)
                            j += 1
                        items.append(item_obj)
                    else:
                        items.append(_parse_yaml_value(after_dash))
                        j += 1
                else:
                    break
            meta[key] = items
            i = j
        else:
            nested: dict[str, Any] = {}
            map_indent = _indent_of(lines[j])
            while j < n:
                cur = lines[j]
                cstrip = cur.strip()
                if not cstrip or cstrip.startswith("#"):
                    j += 1
                    continue
                if _indent_of(cur) < map_indent:
                    break
                if ":" in cstrip:
                    nk, nv = cstrip.split(":", 1)
                    nested[nk.strip().strip("\"'")] = _parse_yaml_value(nv)
                j += 1
            meta[key] = nested
            i = j

    return meta


def inspect_frontmatter(raw_yaml: str) -> dict[str, Any]:
    """Validate structural limits of raw YAML frontmatter (OKF v0.3 §4)."""
    byte_len = len(raw_yaml.encode("utf-8"))
    # Mask quoted scalars before scanning for YAML anchors/aliases
    unquoted = re.sub(r'"(?:\\.|[^"\\])*"|\'(?:[^\']|\'\')*\'', "", raw_yaml)
    has_anchors = bool(_YAML_ANCHOR_RE.search(unquoted) or _YAML_ALIAS_RE.search(unquoted))
    return {
        "bytes": byte_len,
        "oversized": byte_len > MAX_FRONTMATTER_BYTES,
        "has_anchors_or_aliases": has_anchors,
    }


def split_frontmatter(text: str) -> tuple[dict[str, Any], str, str, bool]:
    """Return (meta, raw_yaml, body, has_fm)."""
    m = _FRONTMATTER_RE.match(text)
    if not m:
        body = text[1:] if text.startswith("\ufeff") else text
        return {}, "", body, False
    raw_yaml = m.group(2) or ""
    body = m.group(4) or ""
    meta = parse_yaml_mapping(raw_yaml)
    return meta, raw_yaml, body, True


def _pick_sentinel(text: str) -> str:
    prefix = "__KC_MASK_"
    idx = 0
    while f"{prefix}{idx}_" in text:
        idx += 1
    return f"{prefix}{idx}_"


def mask_protected_spans(body: str) -> tuple[str, list[str]]:
    """Mask fenced code, inline code, HTML comments, wikilinks, MD links, and URLs."""
    sentinel = _pick_sentinel(body)
    placeholders: list[str] = []

    def _mask(pattern: re.Pattern[str], source: str) -> str:
        def _repl(m: re.Match[str]) -> str:
            token = f"{sentinel}{len(placeholders)}__"
            placeholders.append(m.group(0))
            return token

        return pattern.sub(_repl, source)

    out = body
    out = _mask(_FENCED_CODE_RE, out)
    out = _mask(_HTML_COMMENT_RE, out)
    out = _mask(_INLINE_CODE_RE, out)
    out = _mask(_WIKILINK_OR_EMBED_RE, out)
    out = _mask(_MD_LINK_OR_IMAGE_RE, out)
    out = _mask(_URL_RE, out)
    return out, placeholders


def unmask_protected_spans(text: str, placeholders: list[str]) -> str:
    """Restore masked spans back into text in reverse placeholder order."""
    if not placeholders:
        return text
    # Find whichever sentinel tag appears
    m = re.search(r"__KC_MASK_\d+_\d+__", text)
    if not m:
        return text
    prefix = re.match(r"(__KC_MASK_\d+_)", m.group(0)).group(1)
    out = text
    for idx in range(len(placeholders) - 1, -1, -1):
        out = out.replace(f"{prefix}{idx}__", placeholders[idx])
    return out


def strip_code_preserve_lines(body: str) -> str:
    """Replace fenced/inline code & HTML comments with spaces/newlines preserving line numbers."""
    def _blank(m: re.Match[str]) -> str:
        return "\n" * m.group(0).count("\n")

    out = _FENCED_CODE_RE.sub(_blank, body)
    out = _HTML_COMMENT_RE.sub(_blank, out)
    out = _INLINE_CODE_RE.sub(lambda m: " " * len(m.group(0)), out)
    return out


def extract_links(body: str) -> tuple[list[tuple[str, str, int]], list[tuple[str, str, int]]]:
    """Extract (target, alias_or_label, line_no) for [[wikilinks]] and relative [label](target)."""
    cleaned = strip_code_preserve_lines(body)
    wikilinks: list[tuple[str, str, int]] = []
    mdlinks: list[tuple[str, str, int]] = []

    for line_no, line in enumerate(cleaned.splitlines(), start=1):
        for wm in _WIKILINK_EXTRACT_RE.finditer(line):
            raw = wm.group(1).strip()
            if "|" in raw:
                tgt, alias = raw.split("|", 1)
                wikilinks.append((tgt.strip(), alias.strip(), line_no))
            else:
                wikilinks.append((raw, "", line_no))

        for mm in _MD_LINK_EXTRACT_RE.finditer(line):
            label = mm.group(1).strip()
            raw_target = mm.group(2).strip()
            if raw_target.startswith("<") and ">" in raw_target:
                raw_target = raw_target[1 : raw_target.index(">")].strip()
            else:
                # Strip optional link title after whitespace
                raw_target = raw_target.split()[0] if raw_target.split() else ""
            if not raw_target:
                continue
            low = raw_target.lower()
            if low.startswith(("http://", "https://", "mailto:", "tel:", "data:", "javascript:", "#")):
                continue
            mdlinks.append((urllib.parse.unquote(raw_target), label, line_no))

    return wikilinks, mdlinks


def infer_note_group(rel_posix: str, meta: dict[str, Any]) -> str:
    """Determine conceptual group/category across Google 4-bucket or domain folders."""
    parts = [p for p in rel_posix.split("/") if p]
    if len(parts) >= 3 and parts[0].lower() == "wiki":
        return parts[1].lower()
    if len(parts) >= 2 and parts[0].lower() != "wiki":
        return parts[0].lower()
    note_type = str(meta.get("type") or "").strip().lower()
    if note_type:
        return note_type
    if parts and parts[0].lower() == "wiki":
        return "wiki"
    return "root"


def parse_iso_datetime(val: Any) -> datetime | None:
    """Parse RFC 3339 (requiring explicit offset or Z) or YYYY-MM-DD (UTC midnight)."""
    if val is None:
        return None
    s = str(val).strip()
    if not s:
        return None
    if re.fullmatch(r"\d{4}-\d{2}-\d{2}", s):
        try:
            dt = datetime.strptime(s, "%Y-%m-%d")
            return dt.replace(tzinfo=timezone.utc)
        except ValueError:
            return None
    # RFC 3339 datetime requires Z or +/-HH:MM offset
    if "T" not in s and " " not in s:
        return None
    norm = s.replace(" ", "T")
    if norm.endswith(("Z", "z")):
        norm = norm[:-1] + "+00:00"
    elif not re.search(r"[+-]\d{2}:\d{2}$", norm):
        return None
    try:
        dt = datetime.fromisoformat(norm)
        return dt.astimezone(timezone.utc)
    except ValueError:
        return None


def derive_trust_tier(meta: dict[str, Any]) -> tuple[str, bool]:
    """Derive OKF v0.3 §5.3 trust tier -> (tier, has_stale_verification)."""
    gen = meta.get("generated")
    gen_dt = parse_iso_datetime(gen.get("at")) if isinstance(gen, dict) else None

    verified_raw = meta.get("verified")
    entries: list[dict[str, Any]] = []
    if isinstance(verified_raw, dict):
        entries = [verified_raw]
    elif isinstance(verified_raw, list):
        entries = [x for x in verified_raw if isinstance(x, dict)]

    stale_verification = False
    has_human = False
    has_machine = False

    for entry in entries:
        by = str(entry.get("by") or "").strip()
        at_dt = parse_iso_datetime(entry.get("at"))
        if not by or at_dt is None:
            continue
        if gen_dt is not None and at_dt < gen_dt:
            stale_verification = True
            continue
        if by.startswith("human:"):
            has_human = True
        elif by.startswith(("process:", "team:")) or "/" in by:
            has_machine = True

    if has_human:
        return "human-reviewed", stale_verification
    if has_machine:
        return "machine-confirmed", stale_verification
    return "unverified", stale_verification


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def sha256_file(path: Path) -> str:
    return sha256_bytes(path.read_bytes())


def atomic_write_cas(
    path: Path,
    new_content: str,
    expected_sha256: str | None = None,
) -> str:
    """Atomically write UTF-8 text after optional SHA-256 compare-and-swap check."""
    if expected_sha256 is not None:
        if not path.exists():
            raise CASConflictError(f"Expected file missing during CAS write: {path}")
        actual = sha256_file(path)
        if actual != expected_sha256:
            raise CASConflictError(
                f"SHA-256 CAS conflict on {path}: expected {expected_sha256}, got {actual}"
            )

    path.parent.mkdir(parents=True, exist_ok=True)
    encoded = new_content.encode("utf-8")
    fd, tmp_name = tempfile.mkstemp(
        dir=str(path.parent),
        prefix=f".{path.name}.",
        suffix=".tmp",
    )
    try:
        with os.fdopen(fd, "wb") as fh:
            fh.write(encoded)
            fh.flush()
            os.fsync(fh.fileno())
        os.replace(tmp_name, path)
    except Exception:
        try:
            os.unlink(tmp_name)
        except OSError:
            pass
        raise
    return sha256_bytes(encoded)


def prepend_log_entry(
    vault_root: Path,
    action: str,
    summary: str,
    details: list[str] | None = None,
) -> Path:
    """Prepend a bullet under today's `## YYYY-MM-DD` heading in frontmatter-free log.md."""
    log_path = vault_root / "log.md"
    today = datetime.now(timezone.utc).strftime("%Y-%m-%d")
    heading = f"## {today}"
    bullet_lines = [f"- **{action}** | {summary}"]
    if details:
        for d in details:
            bullet_lines.append(f"  - {d}")
    block = "\n".join(bullet_lines)

    if not log_path.exists():
        content = f"# Directory Update Log\n\n{heading}\n\n{block}\n"
        atomic_write_cas(log_path, content)
        return log_path

    raw_bytes = log_path.read_bytes()
    raw = raw_bytes.decode("utf-8", errors="replace")
    nl = "\r\n" if "\r\n" in raw else "\n"
    expected_sha = sha256_bytes(raw_bytes)

    # Strip accidental YAML frontmatter only if someone added it previously? No, leave existing untouched.
    lines = raw.splitlines()
    # Find first ## heading
    first_date_idx: int | None = None
    for idx, line in enumerate(lines):
        if line.startswith("## "):
            first_date_idx = idx
            break

    block_lines = block.splitlines()
    if first_date_idx is None:
        new_lines = lines + ([""] if lines and lines[-1].strip() else []) + [heading, ""] + block_lines
    elif lines[first_date_idx].strip() == heading:
        insert_at = first_date_idx + 1
        while insert_at < len(lines) and not lines[insert_at].strip():
            insert_at += 1
        new_lines = lines[:insert_at] + block_lines + lines[insert_at:]
    else:
        new_lines = lines[:first_date_idx] + [heading, ""] + block_lines + [""] + lines[first_date_idx:]

    new_content = nl.join(new_lines).rstrip() + nl
    atomic_write_cas(log_path, new_content, expected_sha256=expected_sha)
    return log_path
