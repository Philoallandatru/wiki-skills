package main

import (
	"bytes"
	"fmt"
	"html"
	"path"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	gmhtml "github.com/yuin/goldmark/renderer/html"
)

var (
	wikiLinkRe = regexp.MustCompile(`\[\[([^\]]+)\]\]`)
	mdLinkRe   = regexp.MustCompile(`(!?\[[^\]]*\])\(([^)\s]+)\)`)
	mdEngine   = goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(gmhtml.WithUnsafe()),
	)
)

func preprocessMarkdown(body []byte, currentDir string, store *Store) string {
	lines := strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n")
	inFence := false
	fenceMarker := ""

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			marker := trimmed[:3]
			if !inFence {
				inFence = true
				fenceMarker = marker
			} else if marker == fenceMarker {
				inFence = false
				fenceMarker = ""
			}
			continue
		}
		if inFence {
			continue
		}
		lines[i] = rewriteInlineLine(line, currentDir, store)
	}
	return strings.Join(lines, "\n")
}

func rewriteInlineLine(line, currentDir string, store *Store) string {
	var out strings.Builder
	i := 0
	for i < len(line) {
		tick := strings.IndexByte(line[i:], '`')
		if tick < 0 {
			out.WriteString(rewriteSegment(line[i:], currentDir, store))
			break
		}
		if tick > 0 {
			out.WriteString(rewriteSegment(line[i:i+tick], currentDir, store))
		}
		start := i + tick
		endRel := strings.IndexByte(line[start+1:], '`')
		if endRel < 0 {
			out.WriteString(line[start:])
			break
		}
		end := start + 1 + endRel + 1
		out.WriteString(line[start:end])
		i = end
	}
	return out.String()
}

func rewriteSegment(seg, currentDir string, store *Store) string {
	seg = wikiLinkRe.ReplaceAllStringFunc(seg, func(m string) string {
		inner := m[2 : len(m)-2]
		target, label := inner, inner
		if bar := strings.IndexByte(inner, '|'); bar >= 0 {
			target = strings.TrimSpace(inner[:bar])
			disp := strings.TrimSpace(inner[bar+1:])
			if disp != "" {
				label = disp
			}
		}
		if href, ok := store.ResolveWikilink(currentDir, target); ok {
			return fmt.Sprintf(`<a class="wikilink" href="%s">%s</a>`, html.EscapeString(href), html.EscapeString(label))
		}
		return fmt.Sprintf(`<span class="wikilink-missing" title="未找到目标页面">%s</span>`, html.EscapeString(label))
	})

	seg = mdLinkRe.ReplaceAllStringFunc(seg, func(m string) string {
		sub := mdLinkRe.FindStringSubmatch(m)
		if len(sub) != 3 {
			return m
		}
		prefix, href := sub[1], sub[2]
		if strings.HasPrefix(prefix, "!") || strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") ||
			strings.HasPrefix(href, "mailto:") || strings.HasPrefix(href, "#") || strings.HasPrefix(href, "/") {
			return m
		}
		clean := href
		anchor := ""
		if idx := strings.Index(href, "#"); idx >= 0 {
			clean = href[:idx]
			anchor = href[idx:]
		}
		baseDir := currentDir
		if baseDir == "." {
			baseDir = ""
		}
		resolved := strings.TrimPrefix(path.Clean("/"+baseDir+"/"+clean), "/")
		return fmt.Sprintf("%s(/%s%s)", prefix, resolved, anchor)
	})
	return seg
}

func RenderMarkdownPage(siteTitle string, doc *DocMeta, raw []byte, store *Store) ([]byte, error) {
	_, body := parseFrontmatter(raw)
	curDir := path.Dir(doc.RelPath)
	if curDir == "." {
		curDir = ""
	}
	pre := preprocessMarkdown(body, curDir, store)
	var rendered bytes.Buffer
	if err := mdEngine.Convert([]byte(pre), &rendered); err != nil {
		return nil, err
	}
	bodyHTML := rendered.String()
	hasMermaid := strings.Contains(bodyHTML, `class="language-mermaid"`)
	showDesc := doc.Description != "" && !bodyStartsWithDesc(body, doc.Description)
	return renderShell(siteTitle, doc, showDesc, bodyHTML, store.Tree(), store.Backlinks(doc.RelPath), store.DocCount(), hasMermaid), nil
}

func bodyStartsWithDesc(body []byte, desc string) bool {
	trimmed := strings.TrimSpace(string(body))
	for _, line := range strings.Split(trimmed, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		s = strings.TrimPrefix(s, "**")
		s = strings.TrimSuffix(s, "**")
		return strings.EqualFold(s, desc) || strings.Contains(s, desc)
	}
	return false
}

const (
	svgChevron = `<svg class="chev" width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M6 4l4 4-4 4"/></svg>`
	svgLeaf    = `<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M11 20A7 7 0 0 1 9.8 6.1C15.5 5 17 4.48 19 2c1 2 2 4.18 2 8 0 5.5-4.78 10-10 10Z"/><path d="M2 21c0-3 1.85-5.36 5.08-6C9.5 14.52 12 13 13 12"/></svg>`
	svgSearch  = `<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg>`
	svgSun     = `<svg class="icon-sun" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41"/></svg>`
	svgMoon    = `<svg class="icon-moon" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"/></svg>`
	svgMenu    = `<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M4 7h16M4 12h16M4 17h16"/></svg>`
	svgDoc     = `<svg class="doc-ico" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8Z"/><path d="M14 2v6h6"/></svg>`
)

func renderSidebar(node *TreeNode, currentRel string, depth int) string {
	if node == nil {
		return ""
	}
	var rootFiles strings.Builder
	var rest strings.Builder
	for _, ch := range node.Children {
		if ch.IsDir {
			openAttr := ""
			if (currentRel == "" && depth == 0) || strings.HasPrefix(currentRel, ch.RelPath+"/") {
				openAttr = " open"
			}
			rest.WriteString(fmt.Sprintf(`<details class="dir-group"%s><summary>%s<a href="/%s/">%s</a><span class="cnt">%d</span></summary><ul>%s</ul></details>`,
				openAttr, svgChevron, html.EscapeString(ch.RelPath), html.EscapeString(ch.Name), ch.Count, renderSidebar(ch, currentRel, depth+1)))
		} else {
			active := ""
			if ch.RelPath == currentRel {
				active = ` class="active"`
			}
			label := ch.Title
			if label == "" {
				label = ch.Name
			}
			isIdx := strings.EqualFold(ch.Name, "index.md") || strings.EqualFold(ch.Name, "readme.md")
			icon := ""
			if depth == 0 || isIdx {
				icon = svgDoc
			}
			item := fmt.Sprintf(`<li><a%s href="/%s" title="%s">%s<span>%s</span></a></li>`,
				active, html.EscapeString(ch.RelPath), html.EscapeString(label), icon, html.EscapeString(label))
			if depth == 0 {
				rootFiles.WriteString(item)
			} else {
				rest.WriteString(item)
			}
		}
	}
	if depth == 0 && rootFiles.Len() > 0 {
		return fmt.Sprintf(`<ul class="nav-root-files">%s</ul>%s`, rootFiles.String(), rest.String())
	}
	return rest.String()
}

func renderBreadcrumbs(siteTitle, relPath string) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<a href="/">%s</a>`, html.EscapeString(siteTitle)))
	if relPath == "" {
		return b.String()
	}
	parts := strings.Split(relPath, "/")
	acc := ""
	for i, part := range parts {
		if acc == "" {
			acc = part
		} else {
			acc = acc + "/" + part
		}
		b.WriteString(`<span class="sep">/</span>`)
		if i == len(parts)-1 {
			b.WriteString(fmt.Sprintf(`<span class="crumb-cur">%s</span>`, html.EscapeString(part)))
		} else {
			b.WriteString(fmt.Sprintf(`<a href="/%s/">%s</a>`, html.EscapeString(acc), html.EscapeString(part)))
		}
	}
	return b.String()
}

func renderBacklinksHTML(backlinks []*DocMeta) string {
	if len(backlinks) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<section class="backlinks"><h2>引用本文的页面 <span class="cnt">%d</span></h2><div class="bl-grid">`, len(backlinks)))
	for _, bl := range backlinks {
		b.WriteString(fmt.Sprintf(`<a class="bl-item" href="/%s"><span class="bl-title">%s</span><span class="bl-path">%s</span></a>`,
			html.EscapeString(bl.RelPath), html.EscapeString(bl.Title), html.EscapeString(bl.RelPath)))
	}
	b.WriteString(`</div></section>`)
	return b.String()
}

func renderShell(siteTitle string, doc *DocMeta, showDesc bool, bodyHTML string, tree *TreeNode, backlinks []*DocMeta, totalDocs int, hasMermaid bool) []byte {
	var metaChips strings.Builder
	if doc != nil {
		if doc.Type != "" {
			metaChips.WriteString(fmt.Sprintf(`<span class="chip type">%s</span>`, html.EscapeString(doc.Type)))
		}
		for _, t := range doc.Tags {
			metaChips.WriteString(fmt.Sprintf(`<span class="chip">#%s</span>`, html.EscapeString(t)))
		}
	}
	title := siteTitle
	relPath := ""
	descHTML := ""
	if doc != nil {
		title = doc.Title + " — " + siteTitle
		relPath = doc.RelPath
		if showDesc {
			descHTML = `<p class="lead-desc">` + html.EscapeString(doc.Description) + `</p>`
		}
	}
	chipsHTML := ""
	if metaChips.Len() > 0 {
		chipsHTML = `<div class="chips">` + metaChips.String() + `</div>`
	}

	mermaidScript := ""
	if hasMermaid {
		mermaidScript = `<script type="module">
import mermaid from 'https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs';
const isDark = document.documentElement.dataset.theme === 'dark' || (!document.documentElement.dataset.theme && matchMedia('(prefers-color-scheme: dark)').matches);
mermaid.initialize({ startOnLoad: false, theme: isDark ? 'dark' : 'neutral' });
document.querySelectorAll('pre > code.language-mermaid').forEach(el => {
  const div = document.createElement('div');
  div.className = 'mermaid';
  div.textContent = el.textContent;
  el.parentElement.replaceWith(div);
});
mermaid.run();
</script>`
	}

	page := fmt.Sprintf(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title>
<script>
(() => {
  const saved = localStorage.getItem('kb-theme');
  if (saved === 'dark' || saved === 'light') document.documentElement.dataset.theme = saved;
})();
</script>
<style>
:root{
  --bg:#f5f2eb;
  --surface:#fcfbf8;
  --sidebar:#efece3;
  --fg:#1b1a17;
  --muted:#676259;
  --border:#e2ddd2;
  --border-strong:#cfc8b8;
  --accent:#1a5c49;
  --accent-hover:#134637;
  --accent-soft:#e6f1ed;
  --code-bg:#f2efe7;
  --mark-bg:#fde68a;
  --warn:#b42318;
  --shadow:0 1px 2px rgba(27,26,23,.04),0 8px 24px rgba(27,26,23,.04);
}
@media(prefers-color-scheme:dark){
  :root:not([data-theme="light"]){
    --bg:#111210;
    --surface:#181916;
    --sidebar:#141512;
    --fg:#eae6dc;
    --muted:#9c978c;
    --border:#292b25;
    --border-strong:#3a3d34;
    --accent:#5ec2a3;
    --accent-hover:#7bd4b8;
    --accent-soft:rgba(94,194,163,.13);
    --code-bg:#1f211c;
    --mark-bg:rgba(250,204,21,.28);
    --warn:#f87171;
    --shadow:0 1px 2px rgba(0,0,0,.25),0 10px 28px rgba(0,0,0,.22);
  }
}
:root[data-theme="dark"]{
  --bg:#111210;
  --surface:#181916;
  --sidebar:#141512;
  --fg:#eae6dc;
  --muted:#9c978c;
  --border:#292b25;
  --border-strong:#3a3d34;
  --accent:#5ec2a3;
  --accent-hover:#7bd4b8;
  --accent-soft:rgba(94,194,163,.13);
  --code-bg:#1f211c;
  --mark-bg:rgba(250,204,21,.28);
  --warn:#f87171;
  --shadow:0 1px 2px rgba(0,0,0,.25),0 10px 28px rgba(0,0,0,.22);
}
*{box-sizing:border-box}
::selection{background:var(--accent-soft);color:var(--accent)}
::-webkit-scrollbar{width:6px;height:6px}
::-webkit-scrollbar-track{background:transparent}
::-webkit-scrollbar-thumb{background:var(--border-strong);border-radius:999px}
::-webkit-scrollbar-thumb:hover{background:var(--muted)}
html{scroll-behavior:smooth}
body{
  margin:0;
  font-family:"PingFang SC","Microsoft YaHei UI","Hiragino Sans GB","Noto Sans SC",-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;
  background:var(--bg);
  color:var(--fg);
  line-height:1.75;
  font-size:15.5px;
  -webkit-font-smoothing:antialiased;
}
:focus-visible{outline:2px solid var(--accent);outline-offset:2px;border-radius:4px}

.topbar{
  position:sticky;top:0;z-index:30;height:52px;
  display:flex;align-items:center;justify-content:space-between;gap:12px;
  padding:0 20px;
  background:color-mix(in srgb,var(--bg) 86%%,transparent);
  backdrop-filter:blur(12px);
  border-bottom:1px solid var(--border);
}
.topbar-left{display:flex;align-items:center;gap:10px;min-width:0}
.menu-btn{display:none;background:none;border:1px solid var(--border);color:var(--fg);border-radius:8px;padding:5px 7px;cursor:pointer}
.brand-inline{display:inline-flex;align-items:center;gap:8px;color:var(--accent);text-decoration:none;font-weight:700;font-size:14.5px;letter-spacing:-.01em;flex-shrink:0}
.brand-inline span.title{color:var(--fg)}
.doc-pill{font-size:11.5px;font-variant-numeric:tabular-nums;padding:1px 7px;border-radius:999px;background:var(--accent-soft);color:var(--accent);font-weight:600}
.breadcrumb{display:flex;align-items:center;gap:6px;font-size:12.5px;color:var(--muted);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.breadcrumb a{color:var(--muted);text-decoration:none;transition:color .15s}
.breadcrumb a:hover{color:var(--accent)}
.breadcrumb .sep{opacity:.45}
.breadcrumb .crumb-cur{color:var(--fg);font-weight:500;overflow:hidden;text-overflow:ellipsis}

.topbar-right{display:flex;align-items:center;gap:8px;flex-shrink:0}
.search-trigger{
  display:inline-flex;align-items:center;gap:8px;
  padding:6px 11px;border-radius:8px;
  background:var(--surface);border:1px solid var(--border);
  color:var(--muted);font-size:13px;cursor:pointer;
  transition:border-color .15s,color .15s;
}
.search-trigger:hover{border-color:var(--border-strong);color:var(--fg)}
.kbd{font-family:ui-monospace,Consolas,monospace;font-size:11px;padding:1px 5px;border-radius:4px;border:1px solid var(--border);background:var(--bg);color:var(--muted)}
.theme-btn{
  display:inline-flex;align-items:center;justify-content:center;
  width:34px;height:34px;border-radius:8px;
  background:var(--surface);border:1px solid var(--border);
  color:var(--muted);cursor:pointer;transition:border-color .15s,color .15s;
}
.theme-btn:hover{border-color:var(--border-strong);color:var(--fg)}
.icon-sun{display:none}
:root[data-theme="dark"] .icon-sun{display:block}
:root[data-theme="dark"] .icon-moon{display:none}
@media(prefers-color-scheme:dark){
  :root:not([data-theme="light"]) .icon-sun{display:block}
  :root:not([data-theme="light"]) .icon-moon{display:none}
}

.layout{display:grid;grid-template-columns:284px minmax(0,1fr) 224px;max-width:1440px;margin:0 auto;align-items:start}
aside.sidebar{
  position:sticky;top:52px;height:calc(100vh - 52px);
  overflow-y:auto;padding:16px 14px 28px;
  border-right:1px solid var(--border);
  background:var(--sidebar);
}
.side-search{display:flex;align-items:center;gap:6px;background:var(--surface);border:1px solid var(--border);border-radius:8px;padding:0 10px;margin-bottom:14px}
.side-search svg{color:var(--muted);flex-shrink:0}
.side-search input{width:100%%;border:0;background:transparent;color:var(--fg);padding:7px 0;font-size:13px;outline:none}
.dir-group{margin:2px 0}
.dir-group summary{
  list-style:none;display:flex;align-items:center;gap:6px;
  padding:5px 6px;border-radius:6px;cursor:pointer;
  font-size:13px;font-weight:600;color:var(--fg);
  transition:background .12s;
}
.dir-group summary::-webkit-details-marker{display:none}
.dir-group summary:hover{background:rgba(128,128,128,.08)}
.dir-group .chev{color:var(--muted);flex-shrink:0;transition:transform .16s ease}
.dir-group[open] > summary .chev{transform:rotate(90deg)}
.dir-group summary a{color:inherit;text-decoration:none;flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.cnt{font-size:11px;font-variant-numeric:tabular-nums;color:var(--muted);padding:0 6px;border-radius:999px;background:rgba(128,128,128,.1);font-weight:500}
.dir-group ul{list-style:none;margin:2px 0 6px 13px;padding:0 0 0 8px;border-left:1px solid var(--border)}
.nav-root-files{list-style:none;margin:0 0 10px;padding:0 0 10px;border-bottom:1px solid var(--border)}
aside.sidebar li{list-style:none}
aside.sidebar li a{
  display:flex;align-items:center;gap:7px;padding:4px 8px;margin:1px 0;
  font-size:13px;color:var(--muted);text-decoration:none;
  border-radius:6px;
  transition:background .12s,color .12s;
}
aside.sidebar li a span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.doc-ico{flex-shrink:0;opacity:.72}
.nav-root-files li a{padding:5px 8px;font-weight:500;color:var(--fg)}
aside.sidebar li a:hover{color:var(--fg);background:rgba(128,128,128,.08)}
aside.sidebar li a.active{color:var(--accent);background:var(--accent-soft);font-weight:600}

main.reader-wrap{padding:28px 36px 64px;min-width:0}
.paper{
  max-width:74ch;margin:0 auto;
  background:var(--surface);
  border:1px solid var(--border);
  border-radius:14px;
  padding:36px 44px 44px;
}
.chips{display:flex;flex-wrap:wrap;gap:6px;margin-bottom:14px}
.chip{font-size:11.5px;padding:2px 9px;border-radius:999px;border:1px solid var(--border);color:var(--muted);background:var(--bg);font-weight:500}
.chip.type{color:var(--accent);border-color:transparent;background:var(--accent-soft);font-weight:600}
.lead-desc{color:var(--muted);font-size:15px;margin:0 0 22px;padding-bottom:16px;border-bottom:1px solid var(--border)}

article{font-size:15.5px}
article > h1:first-child{margin-top:0;font-size:1.85rem;line-height:1.28;letter-spacing:-.025em;text-wrap:balance;margin-bottom:18px}
article h1{font-size:1.55rem;line-height:1.32;letter-spacing:-.02em;margin:2.1rem 0 .85rem;text-wrap:balance}
article h2{font-size:1.25rem;line-height:1.35;letter-spacing:-.015em;margin:1.9rem 0 .75rem;padding-bottom:6px;border-bottom:1px solid var(--border);text-wrap:balance}
article h3{font-size:1.06rem;line-height:1.4;margin:1.45rem 0 .5rem}
article p{margin:.85rem 0}
article ul,article ol{padding-left:1.4rem;margin:.8rem 0}
article li{margin:.3rem 0}
article a{color:var(--accent);text-decoration:underline;text-decoration-color:color-mix(in srgb,var(--accent) 42%%,transparent);text-underline-offset:3px;transition:text-decoration-color .15s}
article a:hover{text-decoration-color:var(--accent)}
article blockquote{margin:1.1rem 0;padding:8px 16px;background:var(--bg);border-left:2px solid var(--accent);border-radius:0 8px 8px 0;color:var(--muted)}
article blockquote p{margin:.3rem 0}
article img{max-width:100%%;border-radius:8px;border:1px solid var(--border)}
article pre{position:relative;background:var(--code-bg);padding:14px 16px;border-radius:10px;overflow-x:auto;border:1px solid var(--border);margin:1.1rem 0;line-height:1.5}
article code{font-family:"JetBrains Mono","Cascadia Mono",ui-monospace,SFMono-Regular,Consolas,monospace;font-size:.87em}
article :not(pre)>code{background:var(--code-bg);padding:2px 6px;border-radius:5px;border:1px solid var(--border)}
.copy-btn{
  position:absolute;top:8px;right:8px;
  font-size:11px;padding:3px 8px;border-radius:6px;
  border:1px solid var(--border);background:var(--surface);color:var(--muted);
  cursor:pointer;opacity:0;transition:opacity .15s,color .15s;
}
article pre:hover .copy-btn,.copy-btn:focus-visible{opacity:1}
.copy-btn:hover{color:var(--fg);border-color:var(--border-strong)}
article table{display:block;overflow-x:auto;border-collapse:separate;border-spacing:0;width:100%%;margin:1.2rem 0;border:1px solid var(--border);border-radius:10px;font-variant-numeric:tabular-nums;font-size:14px}
article th{background:var(--bg);font-weight:600;text-align:left;padding:9px 14px;border-bottom:1px solid var(--border)}
article td{padding:8px 14px;border-bottom:1px solid var(--border)}
article th:first-child,article td:first-child{min-width:110px}
article tr:last-child td{border-bottom:0}
article tr:hover td{background:color-mix(in srgb,var(--bg) 55%%,transparent)}
.wikilink-missing{color:var(--warn);border-bottom:1px dashed var(--warn);cursor:help}

.backlinks{margin-top:34px;padding-top:22px;border-top:1px solid var(--border)}
.backlinks h2{font-size:13.5px;color:var(--muted);font-weight:600;margin:0 0 12px;display:flex;align-items:center;gap:8px}
.bl-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(220px,1fr));gap:10px}
.bl-item{display:flex;flex-direction:column;gap:2px;padding:10px 12px;border-radius:10px;border:1px solid var(--border);background:var(--bg);text-decoration:none;transition:border-color .15s,transform .15s}
.bl-item:hover{border-color:var(--accent);transform:translateY(-1px)}
.bl-title{font-size:13.5px;font-weight:600;color:var(--fg)}
.bl-path{font-size:11.5px;color:var(--muted);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}

aside.toc{
  position:sticky;top:52px;max-height:calc(100vh - 52px);
  overflow-y:auto;padding:28px 18px 28px 6px;
}
.toc-title{font-size:11.5px;font-weight:700;letter-spacing:.04em;text-transform:uppercase;color:var(--muted);margin:0 0 10px 10px}
.toc-list{list-style:none;margin:0;padding:0;border-left:1px solid var(--border)}
.toc-list a{
  display:block;padding:4px 0 4px 12px;margin-left:-1px;
  font-size:12.5px;line-height:1.4;color:var(--muted);text-decoration:none;
  border-left:2px solid transparent;transition:color .12s,border-color .12s;
}
.toc-list a:hover{color:var(--fg)}
.toc-list a.active{color:var(--accent);border-left-color:var(--accent);font-weight:600}
.toc-list li.lvl-3 a{padding-left:22px;font-size:12px}

.hit{padding:14px 0;border-bottom:1px solid var(--border)}
.hit:last-child{border-bottom:0}
.hit a{font-size:15.5px;font-weight:600;color:var(--accent);text-decoration:none}
.hit a:hover{text-decoration:underline}
.hit small{display:block;color:var(--muted);font-size:12px;margin-top:2px}
.hit p{margin:6px 0 0;font-size:13.5px;color:var(--fg)}
mark{background:var(--mark-bg);color:inherit;padding:0 3px;border-radius:3px}

dialog.palette{
  width:min(640px,92vw);max-height:76vh;padding:0;margin:10vh auto 0;
  border:1px solid var(--border-strong);border-radius:14px;
  background:var(--surface);color:var(--fg);box-shadow:0 24px 60px rgba(0,0,0,.28);
  overflow:hidden;
}
dialog.palette::backdrop{background:rgba(17,18,16,.48);backdrop-filter:blur(4px)}
.pal-head{display:flex;align-items:center;gap:10px;padding:12px 16px;border-bottom:1px solid var(--border)}
.pal-head svg{color:var(--muted)}
.pal-head input{flex:1;border:0;background:transparent;color:var(--fg);font-size:15px;outline:none}
.pal-results{max-height:calc(76vh - 54px);overflow-y:auto;padding:6px}
.pal-item{display:flex;flex-direction:column;gap:3px;padding:10px 12px;border-radius:8px;text-decoration:none;color:var(--fg)}
.pal-item:hover,.pal-item.sel{background:var(--accent-soft)}
.pal-item .pal-top{display:flex;align-items:center;justify-content:space-between;gap:8px}
.pal-item .pal-title{font-weight:600;font-size:14px;color:var(--accent)}
.pal-item .pal-path{font-size:11.5px;color:var(--muted)}
.pal-item .pal-snip{font-size:12.5px;color:var(--muted);overflow:hidden;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical}
.pal-empty{padding:24px;text-align:center;color:var(--muted);font-size:13.5px}

@media(max-width:1180px){
  .layout{grid-template-columns:270px minmax(0,1fr)}
  aside.toc{display:none}
}
@media(max-width:860px){
  .menu-btn{display:inline-flex}
  .layout{grid-template-columns:1fr}
  aside.sidebar{
    display:none;position:fixed;left:0;top:52px;width:290px;z-index:25;
    box-shadow:0 12px 32px rgba(0,0,0,.2);
  }
  aside.sidebar.open{display:block}
  main.reader-wrap{padding:16px 14px 48px}
  .paper{padding:22px 20px 28px;border-radius:10px}
}
</style>
</head>
<body>
<header class="topbar">
  <div class="topbar-left">
    <button class="menu-btn" id="menuBtn" type="button" aria-label="切换目录">%s</button>
    <a class="brand-inline" href="/">%s<span class="title">%s</span><span class="doc-pill">%d</span></a>
    <div class="breadcrumb">%s</div>
  </div>
  <div class="topbar-right">
    <button class="search-trigger" id="searchTrigger" type="button">%s<span>搜索文档</span><span class="kbd">Ctrl K</span></button>
    <button class="theme-btn" id="themeBtn" type="button" aria-label="切换明暗主题">%s%s</button>
  </div>
</header>

<div class="layout">
  <aside class="sidebar" id="sidebar">
    <form class="side-search" action="/search" method="get">
      %s
      <input type="search" name="q" placeholder="筛选或按 Enter 搜索..." autocomplete="off">
    </form>
    <nav>%s</nav>
  </aside>

  <main class="reader-wrap">
    <div class="paper">
      %s
      %s
      <article id="article">%s</article>
      %s
    </div>
  </main>

  <aside class="toc" id="tocRail" hidden>
    <div class="toc-title">本页目录</div>
    <ul class="toc-list" id="tocList"></ul>
  </aside>
</div>

<dialog class="palette" id="palDialog">
  <div class="pal-head">
    %s
    <input id="palInput" type="search" placeholder="输入关键词搜索标题或全文（支持中文）..." autocomplete="off">
    <span class="kbd">ESC</span>
  </div>
  <div class="pal-results" id="palResults">
    <div class="pal-empty">输入 2 个以上字符开始检索</div>
  </div>
</dialog>

<script>
(() => {
  const themeBtn = document.getElementById('themeBtn');
  themeBtn.addEventListener('click', () => {
    const sysDark = matchMedia('(prefers-color-scheme: dark)').matches;
    const cur = document.documentElement.dataset.theme || (sysDark ? 'dark' : 'light');
    const next = cur === 'dark' ? 'light' : 'dark';
    document.documentElement.dataset.theme = next;
    localStorage.setItem('kb-theme', next);
  });

  const menuBtn = document.getElementById('menuBtn');
  const sidebar = document.getElementById('sidebar');
  if (menuBtn) menuBtn.addEventListener('click', () => sidebar.classList.toggle('open'));

  // Code copy buttons
  document.querySelectorAll('article pre').forEach(pre => {
    if (pre.querySelector('code.language-mermaid')) return;
    const btn = document.createElement('button');
    btn.className = 'copy-btn';
    btn.type = 'button';
    btn.textContent = '复制';
    btn.addEventListener('click', async () => {
      const code = pre.querySelector('code')?.innerText ?? pre.innerText;
      await navigator.clipboard.writeText(code);
      btn.textContent = '已复制';
      setTimeout(() => { btn.textContent = '复制'; }, 1400);
    });
    pre.appendChild(btn);
  });

  // Auto-generate right-rail TOC
  const tocRail = document.getElementById('tocRail');
  const tocList = document.getElementById('tocList');
  const headings = Array.from(document.querySelectorAll('#article h2, #article h3'));
  if (headings.length >= 2) {
    tocRail.hidden = false;
    headings.forEach(h => {
      if (!h.id) return;
      const li = document.createElement('li');
      li.className = h.tagName === 'H3' ? 'lvl-3' : 'lvl-2';
      const a = document.createElement('a');
      a.href = '#' + h.id;
      a.textContent = h.textContent;
      li.appendChild(a);
      tocList.appendChild(li);
    });
    const links = Array.from(tocList.querySelectorAll('a'));
    const io = new IntersectionObserver(entries => {
      for (const e of entries) {
        if (e.isIntersecting) {
          links.forEach(l => l.classList.toggle('active', l.getAttribute('href') === '#' + e.target.id));
        }
      }
    }, { rootMargin: '-60px 0px -75%% 0px' });
    headings.forEach(h => io.observe(h));
  }

  // Ctrl+K / '/' Search Palette
  const dlg = document.getElementById('palDialog');
  const palInput = document.getElementById('palInput');
  const palRes = document.getElementById('palResults');
  let timer = null, selIdx = -1;

  function openPalette() {
    if (!dlg.open) dlg.showModal();
    palInput.focus();
    palInput.select();
  }
  document.getElementById('searchTrigger').addEventListener('click', openPalette);
  dlg.addEventListener('click', e => { if (e.target === dlg) dlg.close(); });
  document.addEventListener('keydown', e => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); openPalette(); }
    else if (e.key === '/' && !['INPUT','TEXTAREA'].includes(document.activeElement.tagName) && !dlg.open) { e.preventDefault(); openPalette(); }
  });

  function renderResults(hits, q) {
    selIdx = -1;
    if (!q.trim()) { palRes.innerHTML = '<div class="pal-empty">输入关键词开始检索</div>'; return; }
    if (!hits || hits.length === 0) { palRes.innerHTML = '<div class="pal-empty">未找到匹配文档</div>'; return; }
    palRes.innerHTML = hits.map((h, i) =>
      '<a class="pal-item' + (i === 0 ? ' sel' : '') + '" href="/' + h.relPath + '">' +
        '<div class="pal-top"><span class="pal-title">' + esc(h.title) + '</span><span class="pal-path">' + esc(h.relPath) + '</span></div>' +
        (h.snippet ? '<div class="pal-snip">' + h.snippet + '</div>' : '') +
      '</a>'
    ).join('');
    selIdx = 0;
  }
  function esc(s) { return (s || '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c])); }

  palInput.addEventListener('input', () => {
    clearTimeout(timer);
    const q = palInput.value;
    timer = setTimeout(async () => {
      if (!q.trim()) { renderResults([], ''); return; }
      const r = await fetch('/api/search?q=' + encodeURIComponent(q));
      const data = await r.json();
      renderResults(data.hits, q);
    }, 110);
  });
  palInput.addEventListener('keydown', e => {
    const items = Array.from(palRes.querySelectorAll('.pal-item'));
    if (!items.length) return;
    if (e.key === 'ArrowDown') { e.preventDefault(); selIdx = (selIdx + 1) %% items.length; }
    else if (e.key === 'ArrowUp') { e.preventDefault(); selIdx = (selIdx - 1 + items.length) %% items.length; }
    else if (e.key === 'Enter' && selIdx >= 0) { e.preventDefault(); location.href = items[selIdx].getAttribute('href'); return; }
    else return;
    items.forEach((it, idx) => it.classList.toggle('sel', idx === selIdx));
    items[selIdx].scrollIntoView({ block: 'nearest' });
  });
})();
</script>
%s
</body>
</html>`,
		html.EscapeString(title),
		svgMenu,
		svgLeaf,
		html.EscapeString(siteTitle),
		totalDocs,
		renderBreadcrumbs(siteTitle, relPath),
		svgSearch,
		svgSun,
		svgMoon,
		svgSearch,
		renderSidebar(tree, relPath, 0),
		chipsHTML,
		descHTML,
		bodyHTML,
		renderBacklinksHTML(backlinks),
		svgSearch,
		mermaidScript,
	)
	return []byte(page)
}

func renderSearchPage(siteTitle, query string, hits []SearchHit, tree *TreeNode, totalDocs int) []byte {
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<h1>搜索：%s</h1><p class="lead-desc">共找到 %d 条匹配文档</p>`, html.EscapeString(query), len(hits)))
	for _, h := range hits {
		b.WriteString(fmt.Sprintf(`<div class="hit"><a href="/%s">%s</a><small>%s</small><p>%s</p></div>`,
			html.EscapeString(h.RelPath), html.EscapeString(h.Title), html.EscapeString(h.RelPath), h.Snippet))
	}
	return renderShell(siteTitle, nil, false, b.String(), tree, nil, totalDocs, false)
}
