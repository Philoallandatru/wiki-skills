# llmwiki-serve Reference

Go source lives in [main.go](scripts/kb-server/main.go), [index.go](scripts/kb-server/index.go), [render.go](scripts/kb-server/render.go), and [lru.go](scripts/kb-server/lru.go).

## CLI Flags

| Flag | Default | Description |
|---|---|---|
| `--root` | `.` | Root directory to serve (vault root, `wiki/` subdir, or standalone sub-wiki) |
| `--addr` | `127.0.0.1:8787` | Listen `host:port` |
| `--title` | folder basename | Site title shown in header and `<title>` |
| `--cache-size` | `2048` | Max pre-rendered HTML pages kept in LRU memory cache |
| `--scan-interval` | `5s` | Background incremental mtime/size refresh interval (`0` disables) |
| `--exclude` | `private,diary,.obsidian,.git,.llmwiki,node_modules` | Repeatable directory/segment exclusions (files/folders starting with `.` or `_` are always skipped) |

## Endpoints

- `/` — Root `index.md` / `README.md` or directory listing
- `/*` — Markdown pages (LRU cached, `X-Cache: HIT|MISS`) and static assets (`.html`, `.svg`, `.png`, etc.)
- `/search?q=...` — HTML search results via SQLite FTS5 `trigram` (with `LIKE` fallback for 1–2 char queries)
- `/api/search?q=...` — JSON search API used by the `Ctrl+K` / `/` search palette
- `/healthz` — JSON stats (`docs`, `cacheEntries`, `cacheHits`, `cacheMisses`)

## Web Reader UI & Built-in Themes

- **6 switchable color palettes** (+ `auto` OS sync, persisted in `localStorage` `kb-theme`):
  - Light: `washi` (和纸苔绿), `porcelain` (晴空钴蓝), `sepia` (暖杏羊皮)
  - Dark: `obsidian` (墨砚松烟), `midnight` (午夜靛青), `plum` (绛紫星云)
- **Navigation & Reading UX**: live sidebar filter (`Enter` submits full-text search), collapse/expand all directories, right TOC rail, scroll reading-progress bar, code block language header + copy button, reading time/word count/updated date strip, backlinks grid, prev/next sibling pager, and styled directory card grids for folders without `index.md`/`README.md`.

## Linux Production Deployment (`systemd` + Caddy)

```ini
# /etc/systemd/system/kb-server.service
[Unit]
Description=Markdown Knowledge Base Server
After=network.target

[Service]
ExecStart=/usr/local/bin/kb-server --root /srv/Ficus-KB/wiki --addr 127.0.0.1:8787 --title "Ficus-KB"
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
```

```caddyfile
kb.example.com {
    reverse_proxy 127.0.0.1:8787
}
```
