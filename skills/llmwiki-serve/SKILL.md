---
name: llmwiki-serve
description: Serve, cross-compile, and deploy a lightweight single-binary Go web viewer (goldmark + LRU memory cache + SQLite FTS5 trigram search) for flat, hierarchical sub-wiki, or loose Markdown vaults. Use when the user wants to host, preview locally, cross-compile for Linux, or deploy their wiki/sub-wiki as a low-latency website (部署网站、本地预览、交叉编译服务器、托管知识库).
---

# llmwiki-serve

Serve any Markdown vault or sub-wiki with sub-millisecond cached page delivery using the self-contained Go module in [scripts/kb-server](scripts/kb-server/main.go). Zero CGO, single executable, 6 switchable light/dark themes, reading layout controls (`narrow`/`normal`/`wide`, font size/family, `[`/`]` focus mode), KaTeX LaTeX math, interactive Mermaid/Graphviz/SVG diagram stage with fullscreen lightbox, Obsidian/GitHub callouts, footnotes, offline syntax highlighting, live sidebar filtering, directory card grids, prev/next navigation, and built-in `.` + `_` + `private/`/`diary/` exclusion.

## Prerequisites (Build Machine Only)

- Building from source requires **Go 1.27.4+** (matching `go.mod`). Target deployment servers **do not need Go** if you copy over a compiled binary.
- Quick install: Windows `winget install GoLang.Go`, macOS `brew install go`, or official tarball from `https://go.dev/dl/`. If module download is slow in China, set `go env -w GOPROXY=https://goproxy.cn,direct`.

## Workflows

1. **Run locally (no pre-build step needed if `go` is installed, or run compiled binary)**:
   ```bash
   cd <skill-dir>/scripts/kb-server
   go run . --root <wiki-dir> --addr 127.0.0.1:8787 --title "My Wiki"
   ```
   Or build once and run anywhere:
   ```bash
   go build -ldflags="-s -w" -o kb-server .
   ./kb-server --root <wiki-dir> --addr 127.0.0.1:8787
   ```
   When started for live browser preview, delegate opening `http://127.0.0.1:<port>` to the browser subagent rather than probing with curl.

2. **Cross-compile for a Linux server (`amd64` / `arm64`, zero CGO)**:
   ```powershell
   $env:GOOS = "linux"; $env:GOARCH = "amd64"
   go build -ldflags="-s -w" -o kb-server-linux .
   ```
   Copy the single `kb-server-linux` binary onto the server alongside your synced vault (e.g. `Ficus-KB/wiki`).

3. **Run in production**:
   - Start with `--addr 127.0.0.1:8787` behind Caddy or Nginx (automatic HTTPS + compression), or directly on `--addr 0.0.0.0:8787`.
   - Use `--exclude` to hide sensitive folders (defaults already skip `.` and `_`-prefixed files/folders, plus `private`, `diary`, `.obsidian`, `.git`, `.llmwiki`, `node_modules`).
   - Use `--scan-interval 5s` (default) so Git/Nutstore sync changes appear within seconds without restarting.

See [REFERENCE.md](REFERENCE.md) for all CLI flags, HTTP endpoints, `systemd` unit, and Caddy reverse-proxy config.
