#!/usr/bin/env python3
"""Zero-CDN 2D/3D interactive knowledge graph HTML exporter and loopback HTTP viewer."""

from __future__ import annotations

import argparse
import hashlib
import html
import json
import posixpath
import sys
import urllib.parse
from collections import defaultdict
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any

_SCRIPT_DIR = Path(__file__).resolve().parent
if str(_SCRIPT_DIR) not in sys.path:
    sys.path.insert(0, str(_SCRIPT_DIR))

from vault_common import (  # noqa: E402
    RESERVED_FILENAMES,
    configure_utf8_stdio,
    derive_trust_tier,
    extract_links,
    find_vault_root,
    infer_note_group,
    is_excluded_path,
    iter_vault_markdown,
    split_frontmatter,
    strip_code_preserve_lines,
)

GROUP_PALETTE = [
    "#38bdf8",
    "#34d399",
    "#fbbf24",
    "#a78bfa",
    "#fb7185",
    "#2dd4bf",
    "#f97316",
    "#60a5fa",
]


def _color_for_group(group: str) -> str:
    idx = int(hashlib.sha256(group.encode("utf-8")).hexdigest(), 16) % len(GROUP_PALETTE)
    return GROUP_PALETTE[idx]


def build_graph_payload(
    vault_root: Path,
    extra_excludes: set[str] | None = None,
) -> dict[str, Any]:
    excludes = set(extra_excludes or set())
    files = iter_vault_markdown(
        vault_root, include_raw=False, extra_excludes=excludes, include_root_reserved=False
    )

    records: list[dict[str, Any]] = []
    by_rel: dict[str, dict[str, Any]] = {}
    by_stem: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_alias: dict[str, list[dict[str, Any]]] = defaultdict(list)

    for fp in files:
        if fp.name.lower() in RESERVED_FILENAMES:
            continue
        rel = fp.relative_to(vault_root).as_posix()
        raw = fp.read_text(encoding="utf-8", errors="replace")
        meta, _, body, _ = split_frontmatter(raw)
        title = str(meta.get("title") or fp.stem).strip()
        tags = meta.get("tags") or []
        if isinstance(tags, str):
            tags = [tags]
        aliases = meta.get("aliases") or []
        if isinstance(aliases, str):
            aliases = [aliases]
        group = infer_note_group(rel, meta)
        trust_tier, _ = derive_trust_tier(meta)
        clean_lines = [ln.strip() for ln in strip_code_preserve_lines(body).splitlines() if ln.strip() and not ln.strip().startswith("#")]
        excerpt = (clean_lines[0][:220] if clean_lines else "")

        rec = {
            "id": rel,
            "path": rel,
            "stem": fp.stem,
            "title": title,
            "group": group,
            "type": str(meta.get("type") or group),
            "status": str(meta.get("status") or "stable").lower(),
            "trust_tier": trust_tier,
            "tags": [str(t) for t in tags],
            "aliases": [str(a) for a in aliases],
            "meta": meta,
            "body": body,
            "excerpt": excerpt,
        }
        records.append(rec)
        by_rel[rel.lower()] = rec
        by_stem[fp.stem.lower()].append(rec)
        for a in rec["aliases"]:
            by_alias[a.strip().lower()].append(rec)

    def _resolve(src_rel: str, target: str, is_wiki: bool) -> str | None:
        base = target.split("#", 1)[0].strip().replace("\\", "/")
        if not base:
            return None
        if is_wiki:
            norm = base.lstrip("./")
            cand = norm if norm.lower().endswith(".md") else norm + ".md"
            src_dir = posixpath.dirname(src_rel)
            for c in (
                cand,
                posixpath.join("wiki", cand) if not cand.startswith("wiki/") else cand,
                posixpath.normpath(posixpath.join(src_dir, cand)).replace("\\", "/"),
            ):
                if c.lower() in by_rel:
                    return by_rel[c.lower()]["id"]
            stem_k = Path(norm).stem.lower() if "/" in norm else norm.lower()
            if by_stem.get(stem_k):
                return by_stem[stem_k][0]["id"]
            if by_alias.get(norm.lower()):
                return by_alias[norm.lower()][0]["id"]
            return None

        src_dir = posixpath.dirname(src_rel)
        if base.startswith("/"):
            res = posixpath.normpath(base.lstrip("/")).replace("\\", "/")
        else:
            res = posixpath.normpath(posixpath.join(src_dir, base)).replace("\\", "/")
        if res.lower() in by_rel:
            return by_rel[res.lower()]["id"]
        return None

    edges: list[dict[str, str]] = []
    seen_edges: set[tuple[str, str, str]] = set()
    inbound_map: dict[str, list[str]] = defaultdict(list)
    outbound_map: dict[str, list[str]] = defaultdict(list)

    for rec in records:
        wikis, mds = extract_links(rec["body"])
        for tgt, _, _ in wikis:
            dst = _resolve(rec["id"], tgt, True)
            if dst and dst != rec["id"] and (rec["id"], dst, "wikilink") not in seen_edges:
                seen_edges.add((rec["id"], dst, "wikilink"))
                edges.append({"source": rec["id"], "target": dst, "kind": "wikilink"})
                outbound_map[rec["id"]].append(dst)
                inbound_map[dst].append(rec["id"])
        for tgt, _, _ in mds:
            dst = _resolve(rec["id"], tgt, False)
            if dst and dst != rec["id"] and (rec["id"], dst, "markdown") not in seen_edges:
                seen_edges.add((rec["id"], dst, "markdown"))
                edges.append({"source": rec["id"], "target": dst, "kind": "markdown"})
                outbound_map[rec["id"]].append(dst)
                inbound_map[dst].append(rec["id"])
        sup = rec["meta"].get("superseded_by")
        if sup:
            dst = _resolve(rec["id"], str(sup), False)
            if dst and dst != rec["id"] and (rec["id"], dst, "supersedes") not in seen_edges:
                seen_edges.add((rec["id"], dst, "supersedes"))
                edges.append({"source": rec["id"], "target": dst, "kind": "supersedes"})
                outbound_map[rec["id"]].append(dst)
                inbound_map[dst].append(rec["id"])

    groups_sorted = sorted({r["group"] for r in records})
    group_colors = {g: _color_for_group(g) for g in groups_sorted}

    nodes = []
    for r in records:
        in_list = sorted(set(inbound_map[r["id"]]))
        out_list = sorted(set(outbound_map[r["id"]]))
        nodes.append(
            {
                "id": r["id"],
                "path": r["path"],
                "title": r["title"],
                "group": r["group"],
                "color": group_colors[r["group"]],
                "type": r["type"],
                "status": r["status"],
                "trust_tier": r["trust_tier"],
                "tags": r["tags"],
                "degree": len(in_list) + len(out_list),
                "inbound": in_list,
                "outbound": out_list,
                "excerpt": r["excerpt"],
                "markdown": r["body"] if len(records) <= 250 else None,
            }
        )

    return {
        "vault": str(vault_root),
        "title": vault_root.name or "Knowledge Vault",
        "node_count": len(nodes),
        "edge_count": len(edges),
        "groups": groups_sorted,
        "group_colors": group_colors,
        "nodes": nodes,
        "edges": edges,
    }


def render_graph_html(payload: dict[str, Any], live_server: bool = False) -> str:
    safe_title = html.escape(payload.get("title") or "Knowledge Graph")
    data_json = json.dumps(payload, ensure_ascii=False).replace("</", "<\\/")
    live_flag = "true" if live_server else "false"
    return f"""<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8"/>
<meta name="viewport" content="width=device-width, initial-scale=1"/>
<title>{safe_title} — 2D/3D Knowledge Graph</title>
<style>
:root {{
  --bg: #0b1120;
  --panel: rgba(15, 23, 42, 0.88);
  --border: rgba(148, 163, 184, 0.2);
  --text: #e2e8f0;
  --muted: #94a3b8;
  --accent: #38bdf8;
}}
* {{ box-sizing: border-box; }}
html, body {{
  margin: 0; padding: 0; width: 100%; height: 100%;
  background: radial-gradient(circle at 25% 20%, #16223d 0%, var(--bg) 65%);
  color: var(--text); font-family: ui-sans-serif, system-ui, -apple-system, sans-serif;
  overflow: hidden;
}}
#canvas {{ width: 100%; height: 100%; display: block; cursor: grab; }}
#canvas:active {{ cursor: grabbing; }}
.hud {{
  position: fixed; top: 14px; left: 14px; z-index: 10;
  width: min(360px, calc(100vw - 28px));
  background: var(--panel); backdrop-filter: blur(12px);
  border: 1px solid var(--border); border-radius: 12px; padding: 12px 14px;
  box-shadow: 0 18px 40px rgba(0, 0, 0, 0.45);
}}
.hud-head {{ display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-bottom: 10px; }}
.hud-title {{ font-size: 14px; font-weight: 700; letter-spacing: 0.01em; }}
.stats {{ font-size: 12px; color: var(--muted); }}
.controls {{ display: flex; gap: 6px; flex-wrap: wrap; margin-bottom: 10px; }}
input[type="search"] {{
  width: 100%; padding: 7px 10px; border-radius: 8px; border: 1px solid var(--border);
  background: rgba(2, 6, 23, 0.65); color: var(--text); font-size: 13px; margin-bottom: 8px;
}}
button {{
  background: rgba(30, 41, 59, 0.9); color: var(--text);
  border: 1px solid var(--border); border-radius: 7px; padding: 5px 10px;
  font-size: 12px; cursor: pointer;
}}
button.active {{ background: rgba(56, 189, 248, 0.22); border-color: var(--accent); color: #bae6fd; }}
.chips {{ display: flex; flex-wrap: wrap; gap: 5px; max-height: 92px; overflow: auto; }}
.chip {{
  display: inline-flex; align-items: center; gap: 5px; font-size: 11px;
  padding: 3px 8px; border-radius: 999px; border: 1px solid var(--border);
  cursor: pointer; user-select: none; background: rgba(15, 23, 42, 0.6);
}}
.chip.off {{ opacity: 0.4; }}
.dot {{ width: 8px; height: 8px; border-radius: 50%; display: inline-block; }}
.drawer {{
  position: fixed; top: 14px; right: 14px; bottom: 14px; z-index: 12;
  width: min(440px, calc(100vw - 28px));
  background: var(--panel); backdrop-filter: blur(14px);
  border: 1px solid var(--border); border-radius: 12px;
  display: none; flex-direction: column; overflow: hidden;
  box-shadow: 0 22px 48px rgba(0, 0, 0, 0.55);
}}
.drawer.open {{ display: flex; }}
.drawer-head {{ padding: 12px 16px; border-bottom: 1px solid var(--border); display: flex; justify-content: space-between; align-items: start; gap: 8px; }}
.drawer-body {{ padding: 14px 16px; overflow: auto; font-size: 13px; line-height: 1.55; }}
.badge {{ display: inline-block; font-size: 11px; padding: 2px 7px; border-radius: 6px; border: 1px solid var(--border); margin: 0 4px 6px 0; color: #cbd5e1; }}
.link-chip {{ display: inline-block; font-size: 11px; padding: 3px 8px; margin: 2px; border-radius: 6px; background: rgba(56, 189, 248, 0.14); color: #7dd3fc; border: 1px solid rgba(56, 189, 248, 0.3); cursor: pointer; }}
pre.md-preview {{ white-space: pre-wrap; word-break: break-word; background: rgba(2, 6, 23, 0.55); border: 1px solid var(--border); border-radius: 8px; padding: 10px; font-family: ui-monospace, Consolas, monospace; font-size: 12px; color: #cbd5e1; }}
</style>
</head>
<body>
<canvas id="canvas"></canvas>
<div class="hud">
  <div class="hud-head">
    <div>
      <div class="hud-title">{safe_title}</div>
      <div class="stats" id="stats"></div>
    </div>
    <div style="display:flex;gap:5px;">
      <button id="btn2d" class="active">2D</button>
      <button id="btn3d">3D Orbit</button>
    </div>
  </div>
  <input id="search" type="search" placeholder="Search notes, paths, tags (press /)..." />
  <div class="controls">
    <button id="btnOrphans">Hide Orphans</button>
    <button id="btnEgo">Ego 1-Hop</button>
    <button id="btnFit">Fit View</button>
  </div>
  <div class="chips" id="chips"></div>
</div>
<div class="drawer" id="drawer">
  <div class="drawer-head">
    <div>
      <div id="dTitle" style="font-weight:700;font-size:15px;"></div>
      <div id="dPath" style="font-size:11px;color:var(--muted);margin-top:2px;"></div>
    </div>
    <button id="dClose">Close</button>
  </div>
  <div class="drawer-body" id="dBody"></div>
</div>
<script>
const GRAPH = {data_json};
const LIVE = {live_flag};
const canvas = document.getElementById("canvas");
const ctx = canvas.getContext("2d");
const statsEl = document.getElementById("stats");
const chipsEl = document.getElementById("chips");
const searchEl = document.getElementById("search");
const drawer = document.getElementById("drawer");
const dTitle = document.getElementById("dTitle");
const dPath = document.getElementById("dPath");
const dBody = document.getElementById("dBody");

let mode3D = false, hideOrphans = false, egoOnly = false, selectedId = null, hoverId = null;
let enabledGroups = new Set(GRAPH.groups);
let zoom = 1.0, panX = 0, panY = 0, rotY = 0.4, rotX = 0.25;
let dragging = false, moved = false, lastX = 0, lastY = 0;

const nodeMap = new Map();
const adj = new Map();
GRAPH.nodes.forEach((n, i) => {{
  const angle = i * 2.39996323;
  const r = 40 + 18 * Math.sqrt(i + 1);
  n.x = Math.cos(angle) * r;
  n.y = Math.sin(angle) * r;
  n.z = ((i % 13) - 6) * 24;
  n.vx = 0; n.vy = 0; n.vz = 0;
  nodeMap.set(n.id, n);
  adj.set(n.id, new Set());
}});
GRAPH.edges.forEach(e => {{
  if (adj.has(e.source) && adj.has(e.target)) {{
    adj.get(e.source).add(e.target);
    adj.get(e.target).add(e.source);
  }}
}});

function resize() {{
  const dpr = window.devicePixelRatio || 1;
  canvas.width = window.innerWidth * dpr;
  canvas.height = window.innerHeight * dpr;
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
}}
window.addEventListener("resize", resize);
resize();

function renderChips() {{
  chipsEl.innerHTML = "";
  GRAPH.groups.forEach(g => {{
    const el = document.createElement("span");
    el.className = "chip" + (enabledGroups.has(g) ? "" : " off");
    el.innerHTML = `<span class="dot" style="background:${{GRAPH.group_colors[g]}}"></span>${{g}}`;
    el.onclick = () => {{
      if (enabledGroups.has(g)) enabledGroups.delete(g); else enabledGroups.add(g);
      renderChips();
    }};
    chipsEl.appendChild(el);
  }});
}}
renderChips();

function visibleSet() {{
  const q = searchEl.value.trim().toLowerCase();
  const focus = selectedId || hoverId;
  const vis = new Set();
  for (const n of GRAPH.nodes) {{
    if (!enabledGroups.has(n.group)) continue;
    if (hideOrphans && n.degree === 0) continue;
    if (q) {{
      const hay = (n.title + " " + n.path + " " + n.tags.join(" ")).toLowerCase();
      if (!hay.includes(q)) continue;
    }}
    if (egoOnly && selectedId) {{
      if (n.id !== selectedId && !adj.get(selectedId)?.has(n.id)) continue;
    }}
    vis.add(n.id);
  }}
  return vis;
}}

function project(n) {{
  const cx = window.innerWidth / 2 + panX;
  const cy = window.innerHeight / 2 + panY;
  if (!mode3D) {{
    return {{ sx: cx + n.x * zoom, sy: cy + n.y * zoom, depth: 0, scale: zoom }};
  }}
  const cosY = Math.cos(rotY), sinY = Math.sin(rotY);
  const cosX = Math.cos(rotX), sinX = Math.sin(rotX);
  const x1 = n.x * cosY - n.z * sinY;
  const z1 = n.x * sinY + n.z * cosY;
  const y2 = n.y * cosX - z1 * sinX;
  const z2 = n.y * sinX + z1 * cosX;
  const fov = 560;
  const persp = fov / Math.max(120, fov + z2);
  return {{ sx: cx + x1 * persp * zoom, sy: cy + y2 * persp * zoom, depth: z2, scale: persp * zoom }};
}}

function tickPhysics() {{
  const nodes = GRAPH.nodes;
  const nLen = nodes.length;
  const repulse = nLen > 120 ? 1100 : 2200;
  const step = nLen > 180 ? 2 : 1;
  for (let i = 0; i < nLen; i++) {{
    const a = nodes[i];
    a.vx += -a.x * 0.0025;
    a.vy += -a.y * 0.0025;
    a.vz += -a.z * 0.0025;
    for (let j = i + step; j < nLen; j += step) {{
      const b = nodes[j];
      let dx = a.x - b.x, dy = a.y - b.y, dz = a.z - b.z;
      let d2 = dx * dx + dy * dy + dz * dz + 16;
      if (d2 > 90000) continue;
      let f = repulse / d2;
      a.vx += dx * f; a.vy += dy * f; a.vz += dz * f;
      b.vx -= dx * f; b.vy -= dy * f; b.vz -= dz * f;
    }}
  }}
  for (const e of GRAPH.edges) {{
    const a = nodeMap.get(e.source), b = nodeMap.get(e.target);
    if (!a || !b) continue;
    let dx = b.x - a.x, dy = b.y - a.y, dz = b.z - a.z;
    let d = Math.sqrt(dx * dx + dy * dy + dz * dz) || 1;
    let pull = (d - 75) * 0.014;
    let fx = (dx / d) * pull, fy = (dy / d) * pull, fz = (dz / d) * pull;
    a.vx += fx; a.vy += fy; a.vz += fz;
    b.vx -= fx; b.vy -= fy; b.vz -= fz;
  }}
  for (const n of nodes) {{
    n.vx *= 0.84; n.vy *= 0.84; n.vz *= 0.84;
    n.x += Math.max(-12, Math.min(12, n.vx));
    n.y += Math.max(-12, Math.min(12, n.vy));
    n.z += Math.max(-12, Math.min(12, n.vz));
  }}
}}

let projectedCache = [];
function draw() {{
  tickPhysics();
  ctx.clearRect(0, 0, window.innerWidth, window.innerHeight);
  const vis = visibleSet();
  const focus = hoverId || selectedId;
  statsEl.textContent = `${{vis.size}}/${{GRAPH.node_count}} notes · ${{GRAPH.edge_count}} links`;

  projectedCache = [];
  const projMap = new Map();
  for (const n of GRAPH.nodes) {{
    if (!vis.has(n.id)) continue;
    const p = project(n);
    const item = {{ n, ...p }};
    projectedCache.push(item);
    projMap.set(n.id, item);
  }}
  if (mode3D) projectedCache.sort((a, b) => b.depth - a.depth);

  // Edges
  for (const e of GRAPH.edges) {{
    const a = projMap.get(e.source), b = projMap.get(e.target);
    if (!a || !b) continue;
    const hot = focus && (e.source === focus || e.target === focus);
    ctx.beginPath();
    ctx.moveTo(a.sx, a.sy);
    ctx.lineTo(b.sx, b.sy);
    ctx.strokeStyle = hot ? "rgba(56, 189, 248, 0.8)" : (focus ? "rgba(148, 163, 184, 0.07)" : "rgba(148, 163, 184, 0.24)");
    ctx.lineWidth = hot ? 1.8 : 0.9;
    ctx.stroke();
  }}

  // Nodes
  for (const item of projectedCache) {{
    const n = item.n;
    const isSel = n.id === selectedId || n.id === hoverId;
    const isNbr = focus && adj.get(focus)?.has(n.id);
    const dim = focus && !isSel && !isNbr;
    const r = Math.max(3.5, (4.5 + Math.min(10, Math.sqrt(n.degree + 1) * 2.2)) * item.scale * 0.72);
    ctx.globalAlpha = dim ? 0.2 : 1.0;
    ctx.beginPath();
    ctx.arc(item.sx, item.sy, r, 0, Math.PI * 2);
    ctx.fillStyle = n.color;
    ctx.fill();
    if (isSel) {{
      ctx.lineWidth = 2.2;
      ctx.strokeStyle = "#f8fafc";
      ctx.stroke();
    }}
    if (isSel || isNbr || (item.scale > 0.85 && (n.degree >= 2 || projectedCache.length < 45))) {{
      ctx.font = "11px ui-sans-serif, system-ui, sans-serif";
      ctx.fillStyle = "#e2e8f0";
      ctx.fillText(n.title.slice(0, 34), item.sx + r + 5, item.sy + 3);
    }}
  }}
  ctx.globalAlpha = 1.0;
  requestAnimationFrame(draw);
}}

async function openDrawer(nodeId) {{
  const n = nodeMap.get(nodeId);
  if (!n) return;
  selectedId = nodeId;
  dTitle.textContent = n.title;
  dPath.textContent = n.path;
  let md = n.markdown || n.excerpt || "";
  if (LIVE && !n.markdown) {{
    try {{
      const resp = await fetch(`/api/note?path=${{encodeURIComponent(n.path)}}`);
      if (resp.ok) {{
        const data = await resp.json();
        md = data.markdown || md;
      }}
    }} catch (_) {{}}
  }}
  const badges = [n.group, n.type, n.status, n.trust_tier, ...n.tags]
    .filter(Boolean)
    .map(b => `<span class="badge">${{String(b).replace(/</g, "&lt;")}}</span>`)
    .join("");
  const linkBtns = (label, arr) => arr.length
    ? `<div style="margin:8px 0;"><strong>${{label}} (${{arr.length}})</strong><br/>` +
      arr.map(id => `<span class="link-chip" data-id="${{id}}">${{(nodeMap.get(id)?.title || id).replace(/</g, "&lt;")}}</span>`).join("") +
      `</div>`
    : "";
  dBody.innerHTML = `<div>${{badges}}</div>` +
    linkBtns("Inbound", n.inbound) +
    linkBtns("Outbound", n.outbound) +
    `<pre class="md-preview">${{String(md).replace(/</g, "&lt;")}}</pre>`;
  dBody.querySelectorAll(".link-chip").forEach(el => {{
    el.onclick = () => openDrawer(el.getAttribute("data-id"));
  }});
  drawer.classList.add("open");
}}

function hitTest(x, y) {{
  for (let i = projectedCache.length - 1; i >= 0; i--) {{
    const item = projectedCache[i];
    const dx = item.sx - x, dy = item.sy - y;
    if (dx * dx + dy * dy <= 160) return item.n.id;
  }}
  return null;
}}

canvas.addEventListener("mousedown", e => {{ dragging = true; moved = false; lastX = e.clientX; lastY = e.clientY; }});
window.addEventListener("mousemove", e => {{
  if (dragging) {{
    const dx = e.clientX - lastX, dy = e.clientY - lastY;
    if (Math.abs(dx) + Math.abs(dy) > 2) moved = true;
    if (mode3D) {{ rotY += dx * 0.008; rotX += dy * 0.008; }}
    else {{ panX += dx; panY += dy; }}
    lastX = e.clientX; lastY = e.clientY;
  }} else {{
    hoverId = hitTest(e.clientX, e.clientY);
  }}
}});
window.addEventListener("mouseup", e => {{
  if (dragging && !moved) {{
    const hit = hitTest(e.clientX, e.clientY);
    if (hit) openDrawer(hit);
  }}
  dragging = false;
}});
canvas.addEventListener("wheel", e => {{
  e.preventDefault();
  zoom = Math.max(0.2, Math.min(4.0, zoom * (e.deltaY < 0 ? 1.1 : 0.9)));
}}, {{ passive: false }});

document.getElementById("btn2d").onclick = e => {{ mode3D = false; e.target.classList.add("active"); document.getElementById("btn3d").classList.remove("active"); }};
document.getElementById("btn3d").onclick = e => {{ mode3D = true; e.target.classList.add("active"); document.getElementById("btn2d").classList.remove("active"); }};
document.getElementById("btnOrphans").onclick = e => {{ hideOrphans = !hideOrphans; e.target.classList.toggle("active", hideOrphans); }};
document.getElementById("btnEgo").onclick = e => {{ egoOnly = !egoOnly; e.target.classList.toggle("active", egoOnly); }};
document.getElementById("btnFit").onclick = () => {{ zoom = 1.0; panX = 0; panY = 0; rotY = 0.4; rotX = 0.25; }};
document.getElementById("dClose").onclick = () => {{ drawer.classList.remove("open"); selectedId = null; }};
window.addEventListener("keydown", e => {{ if (e.key === "/" && document.activeElement !== searchEl) {{ e.preventDefault(); searchEl.focus(); }} }});

requestAnimationFrame(draw);
</script>
</body>
</html>
"""


def serve_graph(vault_root: Path, port: int, extra_excludes: set[str] | None = None) -> None:
    excludes = set(extra_excludes or set())

    class GraphHandler(BaseHTTPRequestHandler):
        def log_message(self, format: str, *args: Any) -> None:
            return

        def _send_bytes(self, code: int, ctype: str, data: bytes) -> None:
            self.send_response(code)
            self.send_header("Content-Type", ctype)
            self.send_header("Content-Length", str(len(data)))
            self.send_header("Cache-Control", "no-store")
            self.end_headers()
            self.wfile.write(data)

        def do_GET(self) -> None:
            parsed = urllib.parse.urlparse(self.path)
            if parsed.path == "/":
                payload = build_graph_payload(vault_root, extra_excludes=excludes)
                html_text = render_graph_html(payload, live_server=True)
                self._send_bytes(200, "text/html; charset=utf-8", html_text.encode("utf-8"))
                return
            if parsed.path == "/api/graph":
                payload = build_graph_payload(vault_root, extra_excludes=excludes)
                self._send_bytes(200, "application/json; charset=utf-8", json.dumps(payload, ensure_ascii=False).encode("utf-8"))
                return
            if parsed.path == "/api/note":
                qs = urllib.parse.parse_qs(parsed.query)
                rel_str = (qs.get("path") or [""])[0].strip().lstrip("/")
                rel_path = Path(rel_str)
                if not rel_str or rel_path.is_absolute() or ".." in rel_path.parts or is_excluded_path(rel_path, excludes):
                    self._send_bytes(403, "application/json; charset=utf-8", b'{"error":"forbidden"}')
                    return
                target = (vault_root / rel_path).resolve()
                if not str(target).startswith(str(vault_root.resolve())) or target.is_symlink() or not target.is_file():
                    self._send_bytes(404, "application/json; charset=utf-8", b'{"error":"not found"}')
                    return
                raw = target.read_text(encoding="utf-8", errors="replace")
                self._send_bytes(
                    200,
                    "application/json; charset=utf-8",
                    json.dumps({"path": rel_str, "markdown": raw}, ensure_ascii=False).encode("utf-8"),
                )
                return
            self._send_bytes(404, "text/plain; charset=utf-8", b"Not Found")

    server = ThreadingHTTPServer(("127.0.0.1", port), GraphHandler)
    print(f"Serving Knowledge Graph at http://127.0.0.1:{port}/ (vault: {vault_root})")
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()


def main(argv: list[str] | None = None) -> int:
    configure_utf8_stdio()
    parser = argparse.ArgumentParser(
        description="Export or serve a zero-CDN interactive 2D/3D knowledge graph viewer."
    )
    parser.add_argument("vault", nargs="?", default=None, help="Vault root path")
    parser.add_argument("--export", default="", help="Write standalone zero-CDN HTML to path")
    parser.add_argument("--serve", action="store_true", help="Run loopback HTTP server on 127.0.0.1")
    parser.add_argument("--port", type=int, default=8765, help="Port for --serve (default: 8765)")
    parser.add_argument("--exclude", action="append", default=[], help="Additional folder/file exclusions")
    args = parser.parse_args(argv)

    try:
        vault_root = find_vault_root(args.vault)
    except FileNotFoundError as exc:
        print(json.dumps({"error": str(exc)}), file=sys.stderr)
        return 2

    excludes = {x for x in args.exclude if x}
    if args.export:
        payload = build_graph_payload(vault_root, extra_excludes=excludes)
        html_text = render_graph_html(payload, live_server=False)
        out_path = Path(args.export).expanduser().resolve()
        out_path.parent.mkdir(parents=True, exist_ok=True)
        out_path.write_text(html_text, encoding="utf-8")
        print(
            json.dumps(
                {
                    "status": "exported",
                    "output": str(out_path),
                    "node_count": payload["node_count"],
                    "edge_count": payload["edge_count"],
                },
                ensure_ascii=False,
                indent=2,
            )
        )
        return 0

    if args.serve:
        serve_graph(vault_root, args.port, extra_excludes=excludes)
        return 0

    payload = build_graph_payload(vault_root, extra_excludes=excludes)
    print(
        json.dumps(
            {
                "vault": payload["vault"],
                "node_count": payload["node_count"],
                "edge_count": payload["edge_count"],
                "groups": payload["groups"],
            },
            ensure_ascii=False,
            indent=2,
        )
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
