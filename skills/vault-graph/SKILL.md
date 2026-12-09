---
name: vault-graph
description: >-
  Generates a zero-CDN interactive 2D force-directed and 3D perspective trackball knowledge graph HTML artifact or launches a loopback HTTP graph viewer (127.0.0.1:8765) for OKF v0.3 and loose multi-level vaults. Excludes private/, diary/, and dot/underscore-prefixed paths. Use when visualizing vault topology, exporting a standalone interactive graph, or inspecting note connectivity (/vault-graph, /graph). Don't use for hosting the full Markdown documentation site (use wiki-serve).
---

# Interactive 2D/3D Knowledge Graph (`/vault-graph`)

Zero-CDN client-side Canvas graph visualizer for exploring links, domain clusters, bridge hubs, and isolated orphan notes across any vault (`private/`, `diary/`, `.` and `_` prefixes excluded).

---

## Execution Modes

### 1. Export Standalone Self-Contained HTML
```bash
python ../../scripts/vault_graph.py <vault> --export <output.html>
```
Produces a portable single HTML file (zero external CDN scripts/styles) with:
- Instant toggle between **2D Force Layout** and **3D Trackball Orbit**
- Domain/group filter chips, **Hide Orphans**, and **Ego 1-Hop** isolation
- Fuzzy search (`/`), neighborhood spotlight on hover/click, and slide-out Markdown & connection drawer

### 2. Launch Loopback HTTP Viewer (`127.0.0.1:8765`)
```bash
python ../../scripts/vault_graph.py <vault> --serve --port 8765
```
If the user wants to view or interact with the live page in the browser, delegate opening `http://127.0.0.1:8765/` to the `browser` subagent immediately after starting the server (do not probe it with `curl`).

### 3. JSON Graph Summary
```bash
python ../../scripts/vault_graph.py <vault>
```
Prints `node_count`, `edge_count`, and discovered domain `groups` without starting a server.
