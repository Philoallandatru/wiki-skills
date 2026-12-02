package main

import (
	"bytes"
	"fmt"
	"html"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"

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

func countReadableUnits(body []byte) (units int, minutes int) {
	s := string(body)
	inWord := false
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			units++
			inWord = false
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !inWord {
				units++
				inWord = true
			}
		} else {
			inWord = false
		}
	}
	if units == 0 {
		return 0, 1
	}
	minutes = (units + 349) / 350
	if minutes < 1 {
		minutes = 1
	}
	return units, minutes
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
	units, mins := countReadableUnits(body)
	prevDoc, nextDoc := store.Neighbors(doc.RelPath)
	return renderShell(shellInput{
		SiteTitle:  siteTitle,
		Doc:        doc,
		ShowDesc:   showDesc,
		BodyHTML:   bodyHTML,
		Tree:       store.Tree(),
		Backlinks:  store.Backlinks(doc.RelPath),
		PrevDoc:    prevDoc,
		NextDoc:    nextDoc,
		TotalDocs:  store.DocCount(),
		HasMermaid: hasMermaid,
		WordCount:  units,
		ReadMins:   mins,
	}), nil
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
	svgMenu    = `<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M4 7h16M4 12h16M4 17h16"/></svg>`
	svgDoc     = `<svg class="doc-ico" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8Z"/><path d="M14 2v6h6"/></svg>`
	svgFolder  = `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/></svg>`
	svgUp      = `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m18 15-6-6-6 6"/></svg>`
)

type shellInput struct {
	SiteTitle  string
	Doc        *DocMeta
	ShowDesc   bool
	BodyHTML   string
	Tree       *TreeNode
	Backlinks  []*DocMeta
	PrevDoc    *DocMeta
	NextDoc    *DocMeta
	TotalDocs  int
	HasMermaid bool
	WordCount  int
	ReadMins   int
}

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
			rest.WriteString(fmt.Sprintf(`<details class="dir-group"%s data-dir="%s"><summary>%s<a href="/%s/">%s</a><span class="cnt">%d</span></summary><ul>%s</ul></details>`,
				openAttr, html.EscapeString(strings.ToLower(ch.Name)), svgChevron, html.EscapeString(ch.RelPath), html.EscapeString(ch.Name), ch.Count, renderSidebar(ch, currentRel, depth+1)))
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
			item := fmt.Sprintf(`<li data-nav-item data-search="%s"><a%s href="/%s" title="%s">%s<span>%s</span></a></li>`,
				html.EscapeString(strings.ToLower(label+" "+ch.RelPath)), active, html.EscapeString(ch.RelPath), html.EscapeString(label), icon, html.EscapeString(label))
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

func renderPagerHTML(prevDoc, nextDoc *DocMeta) string {
	if prevDoc == nil && nextDoc == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<nav class="doc-pager" aria-label="相邻文档">`)
	if prevDoc != nil {
		b.WriteString(fmt.Sprintf(`<a class="pager-card prev" href="/%s"><span class="pager-dir">← 上一篇</span><span class="pager-title">%s</span><span class="pager-path">%s</span></a>`,
			html.EscapeString(prevDoc.RelPath), html.EscapeString(prevDoc.Title), html.EscapeString(prevDoc.RelPath)))
	} else {
		b.WriteString(`<div></div>`)
	}
	if nextDoc != nil {
		b.WriteString(fmt.Sprintf(`<a class="pager-card next" href="/%s"><span class="pager-dir">下一篇 →</span><span class="pager-title">%s</span><span class="pager-path">%s</span></a>`,
			html.EscapeString(nextDoc.RelPath), html.EscapeString(nextDoc.Title), html.EscapeString(nextDoc.RelPath)))
	} else {
		b.WriteString(`<div></div>`)
	}
	b.WriteString(`</nav>`)
	return b.String()
}

func renderShell(in shellInput) []byte {
	var metaChips strings.Builder
	if in.Doc != nil {
		if in.Doc.Type != "" {
			metaChips.WriteString(fmt.Sprintf(`<span class="chip type">%s</span>`, html.EscapeString(in.Doc.Type)))
		}
		for _, t := range in.Doc.Tags {
			metaChips.WriteString(fmt.Sprintf(`<span class="chip">#%s</span>`, html.EscapeString(t)))
		}
	}

	title := in.SiteTitle
	relPath := ""
	descHTML := ""
	metaBarHTML := ""
	if in.Doc != nil {
		title = in.Doc.Title + " — " + in.SiteTitle
		relPath = in.Doc.RelPath
		if in.ShowDesc {
			descHTML = `<p class="lead-desc">` + html.EscapeString(in.Doc.Description) + `</p>`
		}
		var stats strings.Builder
		if in.WordCount > 0 {
			stats.WriteString(fmt.Sprintf(`<span>约 %d 分钟阅读</span><span class="dot">·</span><span>%d 字</span>`, in.ReadMins, in.WordCount))
		}
		if in.Doc.ModTime > 0 {
			updated := time.Unix(0, in.Doc.ModTime).Format("2006-01-02")
			if stats.Len() > 0 {
				stats.WriteString(`<span class="dot">·</span>`)
			}
			stats.WriteString(fmt.Sprintf(`<span>更新于 %s</span>`, updated))
		}
		if metaChips.Len() > 0 || stats.Len() > 0 {
			metaBarHTML = `<div class="doc-header-meta">`
			if metaChips.Len() > 0 {
				metaBarHTML += `<div class="chips">` + metaChips.String() + `</div>`
			}
			if stats.Len() > 0 {
				metaBarHTML += `<div class="read-stats">` + stats.String() + `</div>`
			}
			metaBarHTML += `</div>`
		}
	}

	mermaidScript := ""
	if in.HasMermaid {
		mermaidScript = `<script type="module">
import mermaid from 'https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs';
const darkThemes = new Set(['obsidian', 'midnight', 'plum']);
function curIsDark() {
  const t = document.documentElement.dataset.theme || 'auto';
  if (t === 'auto') return matchMedia('(prefers-color-scheme: dark)').matches;
  return darkThemes.has(t);
}
const blocks = [];
document.querySelectorAll('pre > code.language-mermaid').forEach(el => {
  const div = document.createElement('div');
  div.className = 'mermaid';
  div.dataset.src = el.textContent;
  div.textContent = el.textContent;
  el.parentElement.replaceWith(div);
  blocks.push(div);
});
async function renderMermaid() {
  mermaid.initialize({ startOnLoad: false, theme: curIsDark() ? 'dark' : 'neutral' });
  for (const b of blocks) {
    b.removeAttribute('data-processed');
    b.textContent = b.dataset.src;
  }
  await mermaid.run({ nodes: blocks });
}
renderMermaid();
window.addEventListener('kb-theme-change', () => renderMermaid());
</script>`
	}

	repl := strings.NewReplacer(
		"{{TITLE}}", html.EscapeString(title),
		"{{SVG_MENU}}", svgMenu,
		"{{SVG_LEAF}}", svgLeaf,
		"{{SITE_TITLE}}", html.EscapeString(in.SiteTitle),
		"{{TOTAL_DOCS}}", fmt.Sprintf("%d", in.TotalDocs),
		"{{BREADCRUMBS}}", renderBreadcrumbs(in.SiteTitle, relPath),
		"{{SVG_SEARCH}}", svgSearch,
		"{{SVG_UP}}", svgUp,
		"{{SIDEBAR}}", renderSidebar(in.Tree, relPath, 0),
		"{{META_BAR}}", metaBarHTML,
		"{{DESC_HTML}}", descHTML,
		"{{BODY_HTML}}", in.BodyHTML,
		"{{BACKLINKS}}", renderBacklinksHTML(in.Backlinks),
		"{{PAGER}}", renderPagerHTML(in.PrevDoc, in.NextDoc),
		"{{MERMAID_SCRIPT}}", mermaidScript,
	)
	return []byte(repl.Replace(pageShellTemplate))
}

func renderSearchPage(siteTitle, query string, hits []SearchHit, tree *TreeNode, totalDocs int) []byte {
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<h1>搜索：%s</h1><p class="lead-desc">共找到 %d 条匹配文档</p>`, html.EscapeString(query), len(hits)))
	if len(hits) == 0 {
		b.WriteString(`<div class="empty-state">没有找到匹配内容，试试换个关键词，或使用 <code>Ctrl + K</code> 实时检索。</div>`)
	} else {
		b.WriteString(`<div class="hit-list">`)
		for _, h := range hits {
			typeBadge := ""
			if h.Type != "" {
				typeBadge = fmt.Sprintf(`<span class="chip type">%s</span>`, html.EscapeString(h.Type))
			}
			b.WriteString(fmt.Sprintf(`<a class="hit-card" href="/%s"><div class="hit-top"><span class="hit-title">%s</span>%s</div><small>%s</small><p>%s</p></a>`,
				html.EscapeString(h.RelPath), html.EscapeString(h.Title), typeBadge, html.EscapeString(h.RelPath), h.Snippet))
		}
		b.WriteString(`</div>`)
	}
	return renderShell(shellInput{
		SiteTitle: siteTitle,
		BodyHTML:  b.String(),
		Tree:      tree,
		TotalDocs: totalDocs,
	})
}

func renderDirPage(siteTitle, rel, abs string, store *Store) []byte {
	node := store.DirNode(rel)
	heading := "/" + rel
	if rel == "" {
		heading = siteTitle
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf(`<h1>%s</h1>`, html.EscapeString(heading)))
	if node != nil {
		b.WriteString(fmt.Sprintf(`<p class="lead-desc">该目录下共有 %d 篇 Markdown 文档</p>`, node.Count))
		var dirs, docs []*TreeNode
		for _, ch := range node.Children {
			if ch.IsDir {
				dirs = append(dirs, ch)
			} else {
				docs = append(docs, ch)
			}
		}
		if len(dirs) > 0 {
			b.WriteString(`<h2>子目录</h2><div class="dir-grid">`)
			for _, d := range dirs {
				b.WriteString(fmt.Sprintf(`<a class="dir-card" href="/%s/"><span class="dir-card-ico">%s</span><span class="dir-card-name">%s</span><span class="cnt">%d</span></a>`,
					html.EscapeString(d.RelPath), svgFolder, html.EscapeString(d.Name), d.Count))
			}
			b.WriteString(`</div>`)
		}
		if len(docs) > 0 {
			b.WriteString(`<h2>文档列表</h2><div class="doc-grid">`)
			for _, d := range docs {
				meta, _ := store.GetDoc(d.RelPath)
				title := d.Title
				if title == "" {
					title = d.Name
				}
				desc := ""
				typePill := ""
				if meta != nil {
					if meta.Type != "" {
						typePill = fmt.Sprintf(`<span class="chip type">%s</span>`, html.EscapeString(meta.Type))
					}
					if meta.Description != "" {
						desc = fmt.Sprintf(`<span class="doc-card-desc">%s</span>`, html.EscapeString(meta.Description))
					}
				}
				b.WriteString(fmt.Sprintf(`<a class="doc-card" href="/%s"><div class="doc-card-top"><span class="doc-card-title">%s</span>%s</div>%s<span class="doc-card-path">%s</span></a>`,
					html.EscapeString(d.RelPath), html.EscapeString(title), typePill, desc, html.EscapeString(d.Name)))
			}
			b.WriteString(`</div>`)
		}
	}

	// Include non-markdown files (e.g. HTML handbooks, PDFs, images) if present on disk
	if entries, err := os.ReadDir(abs); err == nil {
		var assets []string
		for _, e := range entries {
			if e.IsDir() || strings.HasPrefix(e.Name(), ".") || strings.EqualFold(path.Ext(e.Name()), ".md") {
				continue
			}
			candRel := strings.TrimPrefix(rel+"/"+e.Name(), "/")
			if store.IsExcludedRel(candRel) {
				continue
			}
			assets = append(assets, e.Name())
		}
		if len(assets) > 0 {
			b.WriteString(`<h2>附件与静态页面</h2><div class="dir-grid">`)
			for _, name := range assets {
				href := "/" + strings.TrimPrefix(rel+"/"+name, "/")
				b.WriteString(fmt.Sprintf(`<a class="dir-card" href="%s"><span class="dir-card-ico">%s</span><span class="dir-card-name">%s</span></a>`,
					html.EscapeString(href), svgDoc, html.EscapeString(name)))
			}
			b.WriteString(`</div>`)
		}
	}

	return renderShell(shellInput{
		SiteTitle: siteTitle,
		BodyHTML:  b.String(),
		Tree:      store.Tree(),
		TotalDocs: store.DocCount(),
	})
}

const pageShellTemplate = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{TITLE}}</title>
<script>
(() => {
  const legacy = { light: 'washi', dark: 'obsidian' };
  const valid = new Set(['auto', 'washi', 'porcelain', 'sepia', 'obsidian', 'midnight', 'plum']);
  let saved = localStorage.getItem('kb-theme') || 'auto';
  if (legacy[saved]) saved = legacy[saved];
  if (!valid.has(saved)) saved = 'auto';
  document.documentElement.dataset.theme = saved;
})();
</script>
<style>
:root,
:root[data-theme="washi"]{
  color-scheme:light;
  --bg:#f4f1ea;
  --bg-glow:rgba(24,96,73,.05);
  --surface:#fcfbf8;
  --sidebar:#ede9df;
  --fg:#1d1c18;
  --fg-heading:#11100c;
  --muted:#68635a;
  --border:#e3ddd1;
  --border-strong:#cdc4b2;
  --accent:#186049;
  --accent-hover:#114836;
  --accent-soft:rgba(24,96,73,.10);
  --accent-glow:rgba(24,96,73,.18);
  --code-bg:#f2efe6;
  --code-head:#e8e3d6;
  --mark-bg:#fde68a;
  --warn:#b42318;
  --hover-tint:rgba(29,28,24,.045);
  --shadow-paper:0 1px 2px rgba(27,26,23,.04),0 10px 30px rgba(27,26,23,.045);
  --shadow-pop:0 12px 36px rgba(27,26,23,.14),0 2px 8px rgba(27,26,23,.06);
}
:root[data-theme="porcelain"]{
  color-scheme:light;
  --bg:#f2f5fa;
  --bg-glow:rgba(37,87,214,.055);
  --surface:#ffffff;
  --sidebar:#eaedf5;
  --fg:#18202c;
  --fg-heading:#0b121e;
  --muted:#5b6779;
  --border:#dde4ef;
  --border-strong:#c4cfe0;
  --accent:#2557d6;
  --accent-hover:#1c44b0;
  --accent-soft:rgba(37,87,214,.09);
  --accent-glow:rgba(37,87,214,.18);
  --code-bg:#f4f7fc;
  --code-head:#e7edf7;
  --mark-bg:#fef08a;
  --warn:#c81e1e;
  --hover-tint:rgba(24,32,44,.045);
  --shadow-paper:0 1px 2px rgba(15,23,42,.04),0 10px 30px rgba(15,23,42,.05);
  --shadow-pop:0 12px 36px rgba(15,23,42,.14),0 2px 8px rgba(15,23,42,.06);
}
:root[data-theme="sepia"]{
  color-scheme:light;
  --bg:#f2e8d4;
  --bg-glow:rgba(159,66,24,.055);
  --surface:#fbf4e6;
  --sidebar:#e9dbc2;
  --fg:#2f2419;
  --fg-heading:#1e150c;
  --muted:#735f49;
  --border:#decfb3;
  --border-strong:#c9b490;
  --accent:#a04318;
  --accent-hover:#7d320f;
  --accent-soft:rgba(160,67,24,.10);
  --accent-glow:rgba(160,67,24,.18);
  --code-bg:#f1e6d0;
  --code-head:#e6d8be;
  --mark-bg:#fcd34d;
  --warn:#b91c1c;
  --hover-tint:rgba(47,36,25,.05);
  --shadow-paper:0 1px 2px rgba(47,36,25,.04),0 10px 28px rgba(47,36,25,.06);
  --shadow-pop:0 12px 36px rgba(47,36,25,.16),0 2px 8px rgba(47,36,25,.08);
}
@media(prefers-color-scheme:dark){
  :root:not([data-theme]),
  :root[data-theme="auto"]{
    color-scheme:dark;
    --bg:#0f110f;
    --bg-glow:rgba(94,194,163,.055);
    --surface:#171a17;
    --sidebar:#131513;
    --fg:#e6e2d8;
    --fg-heading:#f6f3eb;
    --muted:#979286;
    --border:#262a25;
    --border-strong:#383d35;
    --accent:#5ec2a3;
    --accent-hover:#7ed6bb;
    --accent-soft:rgba(94,194,163,.13);
    --accent-glow:rgba(94,194,163,.22);
    --code-bg:#1c201c;
    --code-head:#232823;
    --mark-bg:rgba(250,204,21,.26);
    --warn:#f87171;
    --hover-tint:rgba(255,255,255,.05);
    --shadow-paper:0 1px 2px rgba(0,0,0,.3),0 12px 32px rgba(0,0,0,.28);
    --shadow-pop:0 16px 42px rgba(0,0,0,.52),0 2px 10px rgba(0,0,0,.3);
  }
}
:root[data-theme="obsidian"]{
  color-scheme:dark;
  --bg:#0f110f;
  --bg-glow:rgba(94,194,163,.055);
  --surface:#171a17;
  --sidebar:#131513;
  --fg:#e6e2d8;
  --fg-heading:#f6f3eb;
  --muted:#979286;
  --border:#262a25;
  --border-strong:#383d35;
  --accent:#5ec2a3;
  --accent-hover:#7ed6bb;
  --accent-soft:rgba(94,194,163,.13);
  --accent-glow:rgba(94,194,163,.22);
  --code-bg:#1c201c;
  --code-head:#232823;
  --mark-bg:rgba(250,204,21,.26);
  --warn:#f87171;
  --hover-tint:rgba(255,255,255,.05);
  --shadow-paper:0 1px 2px rgba(0,0,0,.3),0 12px 32px rgba(0,0,0,.28);
  --shadow-pop:0 16px 42px rgba(0,0,0,.52),0 2px 10px rgba(0,0,0,.3);
}
:root[data-theme="midnight"]{
  color-scheme:dark;
  --bg:#0b0f17;
  --bg-glow:rgba(122,162,247,.065);
  --surface:#121823;
  --sidebar:#0e131c;
  --fg:#dce3ef;
  --fg-heading:#f1f5fc;
  --muted:#8795ab;
  --border:#212b3b;
  --border-strong:#324056;
  --accent:#7aa2f7;
  --accent-hover:#9ab8fa;
  --accent-soft:rgba(122,162,247,.14);
  --accent-glow:rgba(122,162,247,.24);
  --code-bg:#171f2e;
  --code-head:#1e293c;
  --mark-bg:rgba(250,204,21,.24);
  --warn:#f7768e;
  --hover-tint:rgba(255,255,255,.055);
  --shadow-paper:0 1px 2px rgba(0,0,0,.34),0 14px 36px rgba(0,0,0,.32);
  --shadow-pop:0 16px 42px rgba(0,0,0,.58),0 2px 10px rgba(0,0,0,.35);
}
:root[data-theme="plum"]{
  color-scheme:dark;
  --bg:#110e18;
  --bg-glow:rgba(207,159,255,.06);
  --surface:#191522;
  --sidebar:#14101c;
  --fg:#eae3f2;
  --fg-heading:#f7f2fd;
  --muted:#9b8fad;
  --border:#2b2339;
  --border-strong:#3f3453;
  --accent:#cf9fff;
  --accent-hover:#dfbaff;
  --accent-soft:rgba(207,159,255,.14);
  --accent-glow:rgba(207,159,255,.24);
  --code-bg:#201b2c;
  --code-head:#292238;
  --mark-bg:rgba(250,204,21,.24);
  --warn:#fb7185;
  --hover-tint:rgba(255,255,255,.055);
  --shadow-paper:0 1px 2px rgba(0,0,0,.34),0 14px 36px rgba(0,0,0,.32);
  --shadow-pop:0 16px 42px rgba(0,0,0,.58),0 2px 10px rgba(0,0,0,.35);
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
  background:radial-gradient(1200px 520px at 65% -120px,var(--bg-glow),transparent 70%),var(--bg);
  color:var(--fg);
  line-height:1.76;
  font-size:15.5px;
  -webkit-font-smoothing:antialiased;
  transition:background-color .22s ease,color .22s ease;
}
:focus-visible{outline:2px solid var(--accent);outline-offset:2px;border-radius:5px}

/* Topbar */
.topbar{
  position:sticky;top:0;z-index:40;height:54px;
  display:flex;align-items:center;justify-content:space-between;gap:14px;
  padding:0 20px;
  background:color-mix(in srgb,var(--bg) 82%,transparent);
  backdrop-filter:blur(14px);
  -webkit-backdrop-filter:blur(14px);
  border-bottom:1px solid var(--border);
}
.read-progress{
  position:absolute;left:0;bottom:-1px;height:2px;width:0%;
  background:linear-gradient(90deg,var(--accent),color-mix(in srgb,var(--accent) 55%,#fff));
  border-radius:0 2px 2px 0;
  pointer-events:none;transition:width .08s linear;
}
.topbar-left{display:flex;align-items:center;gap:10px;min-width:0}
.menu-btn{display:none;background:var(--surface);border:1px solid var(--border);color:var(--fg);border-radius:8px;padding:5px 7px;cursor:pointer}
.brand-inline{
  display:inline-flex;align-items:center;gap:8px;
  color:var(--accent);text-decoration:none;font-weight:700;font-size:14.5px;letter-spacing:-.01em;flex-shrink:0;
}
.brand-inline span.title{color:var(--fg-heading)}
.doc-pill{
  font-size:11px;font-variant-numeric:tabular-nums;
  padding:1px 8px;border-radius:999px;
  background:var(--accent-soft);color:var(--accent);font-weight:600;
}
.breadcrumb{display:flex;align-items:center;gap:6px;font-size:12.5px;color:var(--muted);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.breadcrumb a{color:var(--muted);text-decoration:none;transition:color .15s}
.breadcrumb a:hover{color:var(--accent)}
.breadcrumb .sep{opacity:.4}
.breadcrumb .crumb-cur{color:var(--fg);font-weight:500;overflow:hidden;text-overflow:ellipsis}

.topbar-right{display:flex;align-items:center;gap:8px;flex-shrink:0;position:relative}
.search-trigger{
  display:inline-flex;align-items:center;gap:8px;height:34px;
  padding:0 11px;border-radius:9px;
  background:var(--surface);border:1px solid var(--border);
  color:var(--muted);font-size:13px;cursor:pointer;font-family:inherit;
  transition:border-color .15s,color .15s,box-shadow .15s;
}
.search-trigger:hover{border-color:var(--border-strong);color:var(--fg);box-shadow:0 2px 8px rgba(0,0,0,.04)}
.kbd{
  font-family:ui-monospace,Consolas,monospace;font-size:11px;
  padding:1px 5px;border-radius:4px;border:1px solid var(--border);
  background:var(--bg);color:var(--muted);
}

/* Theme Switcher Pill & Popover */
.theme-wrap{position:relative}
.theme-trigger{
  display:inline-flex;align-items:center;gap:7px;height:34px;
  padding:0 11px;border-radius:9px;
  background:var(--surface);border:1px solid var(--border);
  color:var(--fg);font-size:12.5px;font-weight:500;cursor:pointer;font-family:inherit;
  transition:border-color .15s,background-color .15s,box-shadow .15s;
}
.theme-trigger:hover{border-color:var(--border-strong);box-shadow:0 2px 8px rgba(0,0,0,.04)}
.theme-trigger .swatch-dot{
  width:13px;height:13px;border-radius:50%;flex-shrink:0;
  background:linear-gradient(135deg,var(--surface) 48%,var(--accent) 52%);
  border:1.5px solid var(--border-strong);
}
.theme-trigger .caret{color:var(--muted);transition:transform .16s ease}
.theme-trigger[aria-expanded="true"] .caret{transform:rotate(180deg)}

.theme-popover{
  position:absolute;right:0;top:calc(100% + 8px);width:308px;z-index:60;
  padding:12px;border-radius:14px;
  background:var(--surface);border:1px solid var(--border-strong);
  box-shadow:var(--shadow-pop);
  transform-origin:top right;
  animation:popIn .14s ease-out;
}
.theme-popover[hidden]{display:none}
@keyframes popIn{from{opacity:0;transform:translateY(-4px) scale(.97)}to{opacity:1;transform:translateY(0) scale(1)}}

.tp-head{display:flex;align-items:center;justify-content:space-between;margin-bottom:10px;padding:0 2px}
.tp-title{font-size:12px;font-weight:700;color:var(--fg-heading);letter-spacing:.02em}
.tp-auto{
  font-size:11.5px;padding:3px 9px;border-radius:999px;
  border:1px solid var(--border);background:var(--bg);color:var(--muted);
  cursor:pointer;font-family:inherit;transition:all .15s;
}
.tp-auto:hover{color:var(--fg);border-color:var(--border-strong)}
.tp-auto.active{background:var(--accent-soft);color:var(--accent);border-color:color-mix(in srgb,var(--accent) 40%,transparent);font-weight:600}

.tp-group-label{font-size:11px;font-weight:600;color:var(--muted);margin:8px 2px 6px;letter-spacing:.03em}
.tp-grid{display:grid;grid-template-columns:1fr;gap:5px}
.tp-opt{
  display:flex;align-items:center;justify-content:space-between;gap:10px;width:100%;
  padding:7px 9px;border-radius:10px;
  border:1px solid transparent;background:var(--bg);
  color:var(--fg);cursor:pointer;text-align:left;font-family:inherit;
  transition:border-color .14s,background-color .14s,transform .12s;
}
.tp-opt:hover{border-color:var(--border-strong);transform:translateX(1px)}
.tp-opt.active{border-color:var(--accent);background:var(--accent-soft)}
.tp-opt-left{display:flex;align-items:center;gap:10px;min-width:0}
.tp-preview{
  display:inline-flex;align-items:center;justify-content:center;gap:3px;
  width:38px;height:24px;border-radius:7px;flex-shrink:0;
  background:var(--sw-bg);border:1px solid var(--sw-bd);
  box-shadow:inset 0 1px 0 rgba(255,255,255,.15);
}
.tp-preview i{display:block;width:10px;height:10px;border-radius:50%}
.tp-preview .sw-sf{background:var(--sw-sf);border:1px solid var(--sw-bd)}
.tp-preview .sw-ac{background:var(--sw-ac)}
.tp-meta{display:flex;flex-direction:column;line-height:1.25}
.tp-name{font-size:12.5px;font-weight:600;color:var(--fg-heading)}
.tp-sub{font-size:11px;color:var(--muted)}
.tp-check{font-size:12px;color:var(--accent);font-weight:700;opacity:0}
.tp-opt.active .tp-check{opacity:1}

/* 3-Column Layout */
.layout{display:grid;grid-template-columns:288px minmax(0,1fr) 232px;max-width:1460px;margin:0 auto;align-items:start}

/* Sidebar */
aside.sidebar{
  position:sticky;top:54px;height:calc(100vh - 54px);
  overflow-y:auto;padding:14px 12px 32px;
  border-right:1px solid var(--border);
  background:color-mix(in srgb,var(--sidebar) 88%,transparent);
}
.side-search{
  display:flex;align-items:center;gap:6px;
  background:var(--surface);border:1px solid var(--border);border-radius:9px;
  padding:0 8px 0 10px;margin-bottom:10px;
  transition:border-color .15s,box-shadow .15s;
}
.side-search:focus-within{border-color:var(--accent);box-shadow:0 0 0 3px var(--accent-soft)}
.side-search svg{color:var(--muted);flex-shrink:0}
.side-search input{width:100%;border:0;background:transparent;color:var(--fg);padding:7px 0;font-size:12.5px;outline:none;font-family:inherit}
.side-clear{
  display:none;border:0;background:var(--hover-tint);color:var(--muted);
  width:18px;height:18px;border-radius:50%;font-size:12px;line-height:1;
  cursor:pointer;align-items:center;justify-content:center;padding:0;flex-shrink:0;
}
.side-clear.show{display:inline-flex}
.side-clear:hover{color:var(--fg)}

.side-tools{
  display:flex;align-items:center;justify-content:space-between;
  padding:2px 6px 8px;margin-bottom:4px;
  font-size:11px;font-weight:600;color:var(--muted);letter-spacing:.03em;
}
.side-fold-btn{
  border:0;background:transparent;color:var(--muted);font-size:11px;
  padding:2px 6px;border-radius:5px;cursor:pointer;font-family:inherit;
  transition:background .12s,color .12s;
}
.side-fold-btn:hover{background:var(--hover-tint);color:var(--fg)}

.dir-group{margin:2px 0}
.dir-group summary{
  list-style:none;display:flex;align-items:center;gap:6px;
  padding:5px 6px;border-radius:7px;cursor:pointer;
  font-size:13px;font-weight:600;color:var(--fg-heading);
  transition:background .12s;
}
.dir-group summary::-webkit-details-marker{display:none}
.dir-group summary:hover{background:var(--hover-tint)}
.dir-group .chev{color:var(--muted);flex-shrink:0;transition:transform .16s ease}
.dir-group[open] > summary .chev{transform:rotate(90deg)}
.dir-group summary a{color:inherit;text-decoration:none;flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.cnt{
  font-size:11px;font-variant-numeric:tabular-nums;color:var(--muted);
  padding:0 6px;border-radius:999px;background:var(--hover-tint);font-weight:500;
}
.dir-group ul{list-style:none;margin:2px 0 6px 13px;padding:0 0 0 8px;border-left:1px solid var(--border)}
.nav-root-files{list-style:none;margin:0 0 10px;padding:0 0 10px;border-bottom:1px solid var(--border)}
aside.sidebar li{list-style:none}
aside.sidebar li a{
  position:relative;
  display:flex;align-items:center;gap:7px;padding:4.5px 9px;margin:1.5px 0;
  font-size:13px;color:var(--muted);text-decoration:none;border-radius:7px;
  transition:background .12s,color .12s;
}
aside.sidebar li a span{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.doc-ico{flex-shrink:0;opacity:.7}
.nav-root-files li a{padding:5.5px 9px;font-weight:500;color:var(--fg)}
aside.sidebar li a:hover{color:var(--fg);background:var(--hover-tint)}
aside.sidebar li a.active{
  color:var(--accent);background:var(--accent-soft);font-weight:600;
}
aside.sidebar li a.active::before{
  content:"";position:absolute;left:0;top:6px;bottom:6px;width:3px;
  border-radius:0 3px 3px 0;background:var(--accent);
}
.side-empty{display:none;padding:18px 8px;text-align:center;font-size:12.5px;color:var(--muted)}
.sidebar-backdrop{display:none;position:fixed;inset:54px 0 0 0;background:rgba(0,0,0,.35);backdrop-filter:blur(2px);z-index:24}
.sidebar-backdrop.open{display:block}

/* Main Reader Paper */
main.reader-wrap{padding:28px 36px 72px;min-width:0}
.paper{
  max-width:75ch;margin:0 auto;
  background:var(--surface);
  border:1px solid var(--border);
  border-radius:16px;
  padding:38px 46px 46px;
  box-shadow:var(--shadow-paper);
  transition:background-color .22s ease,border-color .22s ease;
}
.doc-header-meta{
  display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:10px;
  margin-bottom:16px;padding-bottom:12px;border-bottom:1px dashed var(--border);
}
.chips{display:flex;flex-wrap:wrap;gap:6px}
.chip{
  font-size:11.5px;padding:2px 9px;border-radius:999px;
  border:1px solid var(--border);color:var(--muted);background:var(--bg);font-weight:500;
}
.chip.type{color:var(--accent);border-color:transparent;background:var(--accent-soft);font-weight:600}
.read-stats{display:flex;align-items:center;gap:6px;font-size:12px;color:var(--muted);font-variant-numeric:tabular-nums}
.read-stats .dot{opacity:.45}
.lead-desc{
  color:var(--muted);font-size:15px;margin:0 0 24px;
  padding:11px 15px;border-radius:10px;
  background:var(--bg);border-left:3px solid var(--accent);
}

/* Article Typography */
article{font-size:15.5px}
article h1,article h2,article h3,article h4{color:var(--fg-heading);scroll-margin-top:72px;position:relative}
article > h1:first-child{margin-top:0;font-size:1.92rem;line-height:1.26;letter-spacing:-.025em;text-wrap:balance;margin-bottom:18px}
article h1{font-size:1.58rem;line-height:1.32;letter-spacing:-.02em;margin:2.1rem 0 .85rem;text-wrap:balance}
article h2{font-size:1.27rem;line-height:1.36;letter-spacing:-.015em;margin:2rem 0 .8rem;padding-bottom:7px;border-bottom:1px solid var(--border);text-wrap:balance}
article h3{font-size:1.07rem;line-height:1.42;margin:1.5rem 0 .55rem}
.h-anchor{
  margin-left:7px;font-weight:500;font-size:.88em;
  color:var(--muted);text-decoration:none;opacity:0;
  transition:opacity .15s,color .15s;
}
article h2:hover .h-anchor,article h3:hover .h-anchor,.h-anchor:focus-visible{opacity:1}
.h-anchor:hover{color:var(--accent)}

article p{margin:.88rem 0}
article ul,article ol{padding-left:1.45rem;margin:.82rem 0}
article li{margin:.32rem 0}
article li::marker{color:var(--accent)}
article input[type="checkbox"]{accent-color:var(--accent);margin-right:6px;transform:translateY(1px)}
article hr{border:0;height:1px;background:linear-gradient(90deg,transparent,var(--border-strong),transparent);margin:2rem 0}
article a{
  color:var(--accent);text-decoration:underline;
  text-decoration-color:color-mix(in srgb,var(--accent) 42%,transparent);
  text-underline-offset:3px;transition:text-decoration-color .15s,color .15s;
}
article a:hover{color:var(--accent-hover);text-decoration-color:var(--accent)}
article blockquote{
  margin:1.2rem 0;padding:10px 16px;
  background:color-mix(in srgb,var(--accent-soft) 45%,var(--bg));
  border-left:3px solid var(--accent);border-radius:0 10px 10px 0;color:var(--muted);
}
article blockquote p{margin:.3rem 0}
article img{max-width:100%;border-radius:10px;border:1px solid var(--border);box-shadow:0 4px 16px rgba(0,0,0,.06)}

/* Code Blocks with Header Bar */
article pre{
  position:relative;background:var(--code-bg);
  padding:0;border-radius:12px;border:1px solid var(--border);
  margin:1.25rem 0;overflow:hidden;
}
.code-bar{
  display:flex;align-items:center;justify-content:space-between;
  padding:6px 12px;background:var(--code-head);border-bottom:1px solid var(--border);
  font-size:11px;color:var(--muted);user-select:none;
}
.code-lang{font-family:"JetBrains Mono","Cascadia Mono",ui-monospace,Consolas,monospace;font-weight:600;text-transform:uppercase;letter-spacing:.05em}
article pre > code{
  display:block;padding:14px 18px;overflow-x:auto;line-height:1.56;
}
article code{font-family:"JetBrains Mono","Cascadia Mono",ui-monospace,SFMono-Regular,Consolas,monospace;font-size:.865em}
article :not(pre)>code{
  background:var(--code-bg);padding:2px 6px;border-radius:5px;border:1px solid var(--border);
  color:var(--fg-heading);
}
.copy-btn{
  font-size:11px;padding:2px 9px;border-radius:6px;font-family:inherit;
  border:1px solid var(--border);background:var(--surface);color:var(--muted);
  cursor:pointer;transition:border-color .15s,color .15s,background-color .15s;
}
.copy-btn:hover{color:var(--fg);border-color:var(--border-strong)}
.copy-btn.copied{color:var(--accent);border-color:var(--accent)}

/* Tables */
article table{
  display:block;overflow-x:auto;border-collapse:separate;border-spacing:0;width:100%;
  margin:1.3rem 0;border:1px solid var(--border);border-radius:11px;
  font-variant-numeric:tabular-nums;font-size:14px;
}
article th{background:var(--code-head);color:var(--fg-heading);font-weight:600;text-align:left;padding:9px 14px;border-bottom:1px solid var(--border)}
article td{padding:8px 14px;border-bottom:1px solid var(--border)}
article th:first-child,article td:first-child{min-width:110px}
article tr:last-child td{border-bottom:0}
article tbody tr:hover td{background:var(--hover-tint)}
.wikilink-missing{color:var(--warn);border-bottom:1px dashed var(--warn);cursor:help}

/* Directory & Search Cards */
.dir-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(200px,1fr));gap:10px;margin:12px 0 24px}
.dir-card{
  display:flex;align-items:center;gap:9px;padding:11px 13px;border-radius:11px;
  border:1px solid var(--border);background:var(--bg);color:var(--fg-heading);
  text-decoration:none !important;font-weight:600;font-size:13.5px;
  transition:border-color .15s,transform .15s,background-color .15s;
}
.dir-card:hover{border-color:var(--accent);transform:translateY(-1px);background:var(--accent-soft)}
.dir-card-ico{color:var(--accent);display:inline-flex;flex-shrink:0}
.dir-card-name{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.doc-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(250px,1fr));gap:12px;margin-top:12px}
.doc-card{
  display:flex;flex-direction:column;gap:6px;padding:13px 15px;border-radius:12px;
  border:1px solid var(--border);background:var(--bg);text-decoration:none !important;
  transition:border-color .15s,transform .15s,box-shadow .15s;
}
.doc-card:hover{border-color:var(--accent);transform:translateY(-2px);box-shadow:0 6px 18px rgba(0,0,0,.06)}
.doc-card-top{display:flex;align-items:flex-start;justify-content:space-between;gap:8px}
.doc-card-title{font-weight:600;font-size:14px;color:var(--fg-heading);line-height:1.35}
.doc-card-desc{font-size:12.5px;color:var(--muted);line-height:1.45;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
.doc-card-path{font-size:11px;color:var(--muted);opacity:.85;margin-top:auto}

.hit-list{display:flex;flex-direction:column;gap:10px}
.hit-card{
  display:flex;flex-direction:column;gap:4px;padding:13px 16px;border-radius:12px;
  border:1px solid var(--border);background:var(--bg);text-decoration:none !important;
  transition:border-color .15s,transform .12s;
}
.hit-card:hover{border-color:var(--accent);transform:translateY(-1px)}
.hit-top{display:flex;align-items:center;justify-content:space-between;gap:8px}
.hit-title{font-size:15px;font-weight:600;color:var(--accent)}
.hit-card small{color:var(--muted);font-size:12px}
.hit-card p{margin:4px 0 0;font-size:13.5px;color:var(--fg)}
.empty-state{padding:28px;border-radius:12px;background:var(--bg);border:1px dashed var(--border-strong);text-align:center;color:var(--muted);font-size:14px}
mark{background:var(--mark-bg);color:inherit;padding:0 3px;border-radius:3px}

/* Backlinks & Prev/Next Pager */
.backlinks{margin-top:36px;padding-top:22px;border-top:1px solid var(--border)}
.backlinks h2{font-size:13.5px;color:var(--muted);font-weight:600;margin:0 0 12px;display:flex;align-items:center;gap:8px}
.bl-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(220px,1fr));gap:10px}
.bl-item{
  display:flex;flex-direction:column;gap:2px;padding:10px 13px;border-radius:10px;
  border:1px solid var(--border);background:var(--bg);text-decoration:none;
  transition:border-color .15s,transform .15s;
}
.bl-item:hover{border-color:var(--accent);transform:translateY(-1px)}
.bl-title{font-size:13.5px;font-weight:600;color:var(--fg-heading)}
.bl-path{font-size:11.5px;color:var(--muted);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}

.doc-pager{
  display:grid;grid-template-columns:1fr 1fr;gap:12px;
  margin-top:28px;padding-top:20px;border-top:1px solid var(--border);
}
.pager-card{
  display:flex;flex-direction:column;gap:3px;padding:12px 14px;border-radius:11px;
  border:1px solid var(--border);background:var(--bg);text-decoration:none;
  transition:border-color .15s,transform .15s;
}
.pager-card.next{text-align:right;align-items:flex-end}
.pager-card:hover{border-color:var(--accent);transform:translateY(-1px)}
.pager-dir{font-size:11.5px;color:var(--accent);font-weight:600}
.pager-title{font-size:13.5px;font-weight:600;color:var(--fg-heading);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:100%}
.pager-path{font-size:11px;color:var(--muted);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;max-width:100%}

/* Right TOC */
aside.toc{
  position:sticky;top:54px;max-height:calc(100vh - 54px);
  overflow-y:auto;padding:28px 18px 28px 6px;
}
.toc-title{font-size:11px;font-weight:700;letter-spacing:.05em;text-transform:uppercase;color:var(--muted);margin:0 0 10px 10px}
.toc-list{list-style:none;margin:0;padding:0;border-left:1px solid var(--border)}
.toc-list a{
  display:block;padding:4px 0 4px 12px;margin-left:-1px;
  font-size:12.5px;line-height:1.42;color:var(--muted);text-decoration:none;
  border-left:2px solid transparent;transition:color .12s,border-color .12s;
}
.toc-list a:hover{color:var(--fg)}
.toc-list a.active{color:var(--accent);border-left-color:var(--accent);font-weight:600}
.toc-list li.lvl-3 a{padding-left:22px;font-size:12px}

/* Back-to-top floating pill */
.back-top{
  position:fixed;right:24px;bottom:24px;z-index:35;
  display:inline-flex;align-items:center;gap:5px;
  padding:8px 12px;border-radius:999px;
  border:1px solid var(--border-strong);background:var(--surface);color:var(--fg);
  font-size:12px;font-weight:500;cursor:pointer;font-family:inherit;
  box-shadow:var(--shadow-pop);
  opacity:0;pointer-events:none;transform:translateY(8px);
  transition:opacity .18s,transform .18s,border-color .15s,color .15s;
}
.back-top.visible{opacity:1;pointer-events:auto;transform:translateY(0)}
.back-top:hover{border-color:var(--accent);color:var(--accent)}

/* Search Command Palette */
dialog.palette{
  width:min(660px,92vw);max-height:76vh;padding:0;margin:10vh auto 0;
  border:1px solid var(--border-strong);border-radius:16px;
  background:var(--surface);color:var(--fg);box-shadow:var(--shadow-pop);
  overflow:hidden;
}
dialog.palette::backdrop{background:rgba(12,14,18,.52);backdrop-filter:blur(5px)}
.pal-head{display:flex;align-items:center;gap:10px;padding:13px 16px;border-bottom:1px solid var(--border)}
.pal-head svg{color:var(--muted)}
.pal-head input{flex:1;border:0;background:transparent;color:var(--fg);font-size:15px;outline:none;font-family:inherit}
.pal-results{max-height:calc(76vh - 96px);overflow-y:auto;padding:8px}
.pal-item{display:flex;flex-direction:column;gap:3px;padding:10px 12px;border-radius:9px;text-decoration:none;color:var(--fg);transition:background-color .1s}
.pal-item:hover,.pal-item.sel{background:var(--accent-soft)}
.pal-item .pal-top{display:flex;align-items:center;justify-content:space-between;gap:8px}
.pal-item .pal-title{font-weight:600;font-size:14px;color:var(--accent)}
.pal-item .pal-path{font-size:11.5px;color:var(--muted)}
.pal-item .pal-snip{font-size:12.5px;color:var(--muted);overflow:hidden;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical}
.pal-empty{padding:26px;text-align:center;color:var(--muted);font-size:13.5px}
.pal-foot{
  display:flex;align-items:center;justify-content:space-between;gap:10px;
  padding:8px 16px;border-top:1px solid var(--border);background:var(--bg);
  font-size:11.5px;color:var(--muted);
}

@media(max-width:1180px){
  .layout{grid-template-columns:272px minmax(0,1fr)}
  aside.toc{display:none}
}
@media(max-width:860px){
  .menu-btn{display:inline-flex}
  .breadcrumb,.search-trigger .kbd{display:none}
  .layout{grid-template-columns:1fr}
  aside.sidebar{
    display:none;position:fixed;left:0;top:54px;width:296px;z-index:26;
    background:var(--sidebar);box-shadow:0 12px 32px rgba(0,0,0,.25);
  }
  aside.sidebar.open{display:block}
  main.reader-wrap{padding:16px 14px 56px}
  .paper{padding:24px 20px 30px;border-radius:12px}
  .doc-pager{grid-template-columns:1fr}
}
</style>
</head>
<body>
<header class="topbar">
  <div class="topbar-left">
    <button class="menu-btn" id="menuBtn" type="button" aria-label="切换目录">{{SVG_MENU}}</button>
    <a class="brand-inline" href="/">{{SVG_LEAF}}<span class="title">{{SITE_TITLE}}</span><span class="doc-pill">{{TOTAL_DOCS}} 篇</span></a>
    <div class="breadcrumb">{{BREADCRUMBS}}</div>
  </div>
  <div class="topbar-right">
    <button class="search-trigger" id="searchTrigger" type="button">{{SVG_SEARCH}}<span>搜索文档</span><span class="kbd">Ctrl K</span></button>
    <div class="theme-wrap" id="themeWrap">
      <button class="theme-trigger" id="themeTrigger" type="button" aria-haspopup="true" aria-expanded="false" aria-label="切换配色主题">
        <span class="swatch-dot" aria-hidden="true"></span>
        <span id="themeLabel">和纸苔绿</span>
        <svg class="caret" width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M4 6l4 4 4-4"/></svg>
      </button>
      <div class="theme-popover" id="themePopover" role="menu" hidden>
        <div class="tp-head">
          <span class="tp-title">阅读配色方案</span>
          <button class="tp-auto" type="button" data-pick="auto">跟随系统</button>
        </div>
        <div class="tp-group-label">浅色 · 日间阅读</div>
        <div class="tp-grid">
          <button class="tp-opt" type="button" data-pick="washi" style="--sw-bg:#f4f1ea;--sw-sf:#fcfbf8;--sw-bd:#cfc6b3;--sw-ac:#186049">
            <span class="tp-opt-left"><span class="tp-preview"><i class="sw-sf"></i><i class="sw-ac"></i></span><span class="tp-meta"><span class="tp-name">和纸苔绿</span><span class="tp-sub">温润米白 · 沉静苔青</span></span></span>
            <span class="tp-check">✓</span>
          </button>
          <button class="tp-opt" type="button" data-pick="porcelain" style="--sw-bg:#f2f5fa;--sw-sf:#ffffff;--sw-bd:#c4cfe0;--sw-ac:#2557d6">
            <span class="tp-opt-left"><span class="tp-preview"><i class="sw-sf"></i><i class="sw-ac"></i></span><span class="tp-meta"><span class="tp-name">晴空钴蓝</span><span class="tp-sub">通透冷白 · 清晰工程感</span></span></span>
            <span class="tp-check">✓</span>
          </button>
          <button class="tp-opt" type="button" data-pick="sepia" style="--sw-bg:#f2e8d4;--sw-sf:#fbf4e6;--sw-bd:#c9b490;--sw-ac:#a04318">
            <span class="tp-opt-left"><span class="tp-preview"><i class="sw-sf"></i><i class="sw-ac"></i></span><span class="tp-meta"><span class="tp-name">暖杏羊皮</span><span class="tp-sub">低蓝光纸感 · 久读护眼</span></span></span>
            <span class="tp-check">✓</span>
          </button>
        </div>
        <div class="tp-group-label">深色 · 夜间专注</div>
        <div class="tp-grid">
          <button class="tp-opt" type="button" data-pick="obsidian" style="--sw-bg:#0f110f;--sw-sf:#171a17;--sw-bd:#383d35;--sw-ac:#5ec2a3">
            <span class="tp-opt-left"><span class="tp-preview"><i class="sw-sf"></i><i class="sw-ac"></i></span><span class="tp-meta"><span class="tp-name">墨砚松烟</span><span class="tp-sub">深邃黑灰 · 翡翠高对比</span></span></span>
            <span class="tp-check">✓</span>
          </button>
          <button class="tp-opt" type="button" data-pick="midnight" style="--sw-bg:#0b0f17;--sw-sf:#121823;--sw-bd:#324056;--sw-ac:#7aa2f7">
            <span class="tp-opt-left"><span class="tp-preview"><i class="sw-sf"></i><i class="sw-ac"></i></span><span class="tp-meta"><span class="tp-name">午夜靛青</span><span class="tp-sub">深海蓝黑 · 极客夜间</span></span></span>
            <span class="tp-check">✓</span>
          </button>
          <button class="tp-opt" type="button" data-pick="plum" style="--sw-bg:#110e18;--sw-sf:#191522;--sw-bd:#3f3453;--sw-ac:#cf9fff">
            <span class="tp-opt-left"><span class="tp-preview"><i class="sw-sf"></i><i class="sw-ac"></i></span><span class="tp-meta"><span class="tp-name">绛紫星云</span><span class="tp-sub">微醺暗紫 · 柔焦星辉</span></span></span>
            <span class="tp-check">✓</span>
          </button>
        </div>
      </div>
    </div>
  </div>
  <div class="read-progress" id="readProgress"></div>
</header>

<div class="sidebar-backdrop" id="sideBackdrop"></div>

<div class="layout">
  <aside class="sidebar" id="sidebar">
    <form class="side-search" action="/search" method="get">
      {{SVG_SEARCH}}
      <input id="sideFilter" type="search" name="q" placeholder="筛选目录或 Enter 全文搜索..." autocomplete="off">
      <button class="side-clear" id="sideClear" type="button" aria-label="清除筛选">×</button>
    </form>
    <div class="side-tools">
      <span id="sideCount">知识目录</span>
      <button class="side-fold-btn" id="toggleDirsBtn" type="button">全部折叠</button>
    </div>
    <nav id="sideNav">{{SIDEBAR}}</nav>
    <div class="side-empty" id="sideEmpty">未匹配到标题，按 Enter 全文检索</div>
  </aside>

  <main class="reader-wrap">
    <div class="paper">
      {{META_BAR}}
      {{DESC_HTML}}
      <article id="article">{{BODY_HTML}}</article>
      {{BACKLINKS}}
      {{PAGER}}
    </div>
  </main>

  <aside class="toc" id="tocRail" hidden>
    <div class="toc-title">本页大纲</div>
    <ul class="toc-list" id="tocList"></ul>
  </aside>
</div>

<button class="back-top" id="backTopBtn" type="button" aria-label="回到顶部">{{SVG_UP}}<span>顶部</span></button>

<dialog class="palette" id="palDialog">
  <div class="pal-head">
    {{SVG_SEARCH}}
    <input id="palInput" type="search" placeholder="输入关键词搜索标题或全文（支持中文）..." autocomplete="off">
    <span class="kbd">ESC</span>
  </div>
  <div class="pal-results" id="palResults">
    <div class="pal-empty">输入关键词即可检索标题与正文</div>
  </div>
  <div class="pal-foot">
    <span>↑↓ 选择 · Enter 打开 · Esc 关闭</span>
    <span>快捷键 <span class="kbd">/</span> 或 <span class="kbd">Ctrl K</span></span>
  </div>
</dialog>

<script>
(() => {
  // Multi-theme switcher
  const THEME_LABELS = {
    auto: '跟随系统',
    washi: '和纸苔绿',
    porcelain: '晴空钴蓝',
    sepia: '暖杏羊皮',
    obsidian: '墨砚松烟',
    midnight: '午夜靛青',
    plum: '绛紫星云'
  };
  const themeWrap = document.getElementById('themeWrap');
  const themeTrigger = document.getElementById('themeTrigger');
  const themePopover = document.getElementById('themePopover');
  const themeLabel = document.getElementById('themeLabel');
  const themePicks = Array.from(document.querySelectorAll('[data-pick]'));

  function resolvedAutoLabel() {
    return matchMedia('(prefers-color-scheme: dark)').matches ? '自动 · 墨砚' : '自动 · 和纸';
  }
  function applyTheme(choice, persist) {
    document.documentElement.dataset.theme = choice;
    if (persist) localStorage.setItem('kb-theme', choice);
    themeLabel.textContent = choice === 'auto' ? resolvedAutoLabel() : (THEME_LABELS[choice] || choice);
    themePicks.forEach(btn => btn.classList.toggle('active', btn.dataset.pick === choice));
    window.dispatchEvent(new CustomEvent('kb-theme-change', { detail: choice }));
  }
  applyTheme(document.documentElement.dataset.theme || 'auto', false);

  matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
    if ((document.documentElement.dataset.theme || 'auto') === 'auto') {
      applyTheme('auto', false);
    }
  });

  function closeThemePopover() {
    if (!themePopover.hidden) {
      themePopover.hidden = true;
      themeTrigger.setAttribute('aria-expanded', 'false');
    }
  }
  themeTrigger.addEventListener('click', e => {
    e.stopPropagation();
    const open = themePopover.hidden;
    themePopover.hidden = !open;
    themeTrigger.setAttribute('aria-expanded', String(open));
  });
  themePicks.forEach(btn => {
    btn.addEventListener('click', () => {
      applyTheme(btn.dataset.pick, true);
      closeThemePopover();
    });
  });
  document.addEventListener('click', e => {
    if (!themeWrap.contains(e.target)) closeThemePopover();
  });

  // Mobile sidebar drawer + backdrop
  const menuBtn = document.getElementById('menuBtn');
  const sidebar = document.getElementById('sidebar');
  const sideBackdrop = document.getElementById('sideBackdrop');
  function toggleMobileDrawer(force) {
    const next = typeof force === 'boolean' ? force : !sidebar.classList.contains('open');
    sidebar.classList.toggle('open', next);
    sideBackdrop.classList.toggle('open', next);
  }
  if (menuBtn) menuBtn.addEventListener('click', () => toggleMobileDrawer());
  if (sideBackdrop) sideBackdrop.addEventListener('click', () => toggleMobileDrawer(false));

  // Sidebar live filter + expand/collapse all
  const sideFilter = document.getElementById('sideFilter');
  const sideClear = document.getElementById('sideClear');
  const sideEmpty = document.getElementById('sideEmpty');
  const sideCount = document.getElementById('sideCount');
  const toggleDirsBtn = document.getElementById('toggleDirsBtn');
  const dirGroups = Array.from(document.querySelectorAll('#sideNav details.dir-group'));
  const navItems = Array.from(document.querySelectorAll('#sideNav li[data-nav-item]'));
  const initialOpen = dirGroups.map(d => d.open);

  function syncFoldLabel() {
    const anyOpen = dirGroups.some(d => d.open);
    toggleDirsBtn.textContent = anyOpen ? '全部折叠' : '全部展开';
  }
  syncFoldLabel();
  toggleDirsBtn.addEventListener('click', () => {
    const openAll = !dirGroups.some(d => d.open);
    dirGroups.forEach(d => { d.open = openAll; });
    syncFoldLabel();
  });

  function applySideFilter() {
    const q = sideFilter.value.trim().toLowerCase();
    sideClear.classList.toggle('show', q.length > 0);
    if (!q) {
      navItems.forEach(li => { li.style.display = ''; });
      dirGroups.forEach((d, idx) => {
        d.style.display = '';
        d.open = initialOpen[idx];
      });
      sideCount.textContent = '知识目录';
      sideEmpty.style.display = 'none';
      syncFoldLabel();
      return;
    }
    let matched = 0;
    navItems.forEach(li => {
      const ok = (li.dataset.search || '').includes(q);
      li.style.display = ok ? '' : 'none';
      if (ok) matched++;
    });
    // Show directory if its own name matches or any descendant nav item is visible
    for (let i = dirGroups.length - 1; i >= 0; i--) {
      const d = dirGroups[i];
      const selfMatch = (d.dataset.dir || '').includes(q);
      const childVisible = Array.from(d.querySelectorAll('li[data-nav-item]')).some(li => li.style.display !== 'none');
      if (selfMatch) {
        d.style.display = '';
        d.open = true;
        d.querySelectorAll('details.dir-group').forEach(sub => { sub.style.display = ''; });
        d.querySelectorAll('li[data-nav-item]').forEach(li => { li.style.display = ''; });
      } else if (childVisible) {
        d.style.display = '';
        d.open = true;
      } else {
        d.style.display = 'none';
      }
    }
    sideCount.textContent = '匹配 ' + matched + ' 项';
    sideEmpty.style.display = matched === 0 && !dirGroups.some(d => d.style.display !== 'none') ? 'block' : 'none';
  }
  sideFilter.addEventListener('input', applySideFilter);
  sideClear.addEventListener('click', () => { sideFilter.value = ''; applySideFilter(); sideFilter.focus(); });

  // Code block header bar + copy button
  document.querySelectorAll('article pre').forEach(pre => {
    const codeEl = pre.querySelector('code');
    if (codeEl && codeEl.classList.contains('language-mermaid')) return;
    let lang = 'text';
    if (codeEl) {
      const m = codeEl.className.match(/language-([a-zA-Z0-9_+-]+)/);
      if (m) lang = m[1];
    }
    const bar = document.createElement('div');
    bar.className = 'code-bar';
    const langSpan = document.createElement('span');
    langSpan.className = 'code-lang';
    langSpan.textContent = lang;
    const btn = document.createElement('button');
    btn.className = 'copy-btn';
    btn.type = 'button';
    btn.textContent = '复制';
    btn.addEventListener('click', async () => {
      const code = codeEl ? codeEl.innerText : pre.innerText;
      await navigator.clipboard.writeText(code);
      btn.textContent = '已复制';
      btn.classList.add('copied');
      setTimeout(() => {
        btn.textContent = '复制';
        btn.classList.remove('copied');
      }, 1500);
    });
    bar.appendChild(langSpan);
    bar.appendChild(btn);
    pre.prepend(bar);
  });

  // Heading anchor links & Right TOC rail
  const tocRail = document.getElementById('tocRail');
  const tocList = document.getElementById('tocList');
  const headings = Array.from(document.querySelectorAll('#article h2, #article h3'));
  const headingLabels = headings.map(h => h.textContent.trim());
  headings.forEach(h => {
    if (!h.id) return;
    const anc = document.createElement('a');
    anc.className = 'h-anchor';
    anc.href = '#' + h.id;
    anc.textContent = '#';
    anc.setAttribute('aria-label', '章节锚点');
    h.appendChild(anc);
  });
  if (headings.length >= 2) {
    tocRail.hidden = false;
    headings.forEach((h, idx) => {
      if (!h.id) return;
      const li = document.createElement('li');
      li.className = h.tagName === 'H3' ? 'lvl-3' : 'lvl-2';
      const a = document.createElement('a');
      a.href = '#' + h.id;
      a.textContent = headingLabels[idx];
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
    }, { rootMargin: '-64px 0px -72% 0px' });
    headings.forEach(h => io.observe(h));
  }

  // Reading progress bar & Back-to-top button
  const readProgress = document.getElementById('readProgress');
  const backTopBtn = document.getElementById('backTopBtn');
  let rafId = 0;
  function updateScrollUI() {
    rafId = 0;
    const docEl = document.documentElement;
    const maxScroll = docEl.scrollHeight - window.innerHeight;
    const pct = maxScroll > 0 ? Math.min(100, Math.max(0, (window.scrollY / maxScroll) * 100)) : 0;
    readProgress.style.width = pct.toFixed(1) + '%';
    backTopBtn.classList.toggle('visible', window.scrollY > 360);
  }
  window.addEventListener('scroll', () => {
    if (!rafId) rafId = requestAnimationFrame(updateScrollUI);
  }, { passive: true });
  updateScrollUI();
  backTopBtn.addEventListener('click', () => window.scrollTo({ top: 0, behavior: 'smooth' }));

  // Ctrl+K / '/' Search Palette
  const dlg = document.getElementById('palDialog');
  const palInput = document.getElementById('palInput');
  const palRes = document.getElementById('palResults');
  let timer = null, selIdx = -1;

  function openPalette() {
    closeThemePopover();
    if (!dlg.open) dlg.showModal();
    palInput.focus();
    palInput.select();
  }
  document.getElementById('searchTrigger').addEventListener('click', openPalette);
  dlg.addEventListener('click', e => { if (e.target === dlg) dlg.close(); });
  document.addEventListener('keydown', e => {
    if (e.key === 'Escape') closeThemePopover();
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); openPalette(); }
    else if (e.key === '/' && !['INPUT','TEXTAREA'].includes(document.activeElement.tagName) && !dlg.open) { e.preventDefault(); openPalette(); }
  });

  function esc(s) { return (s || '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c])); }
  function renderResults(hits, q) {
    selIdx = -1;
    if (!q.trim()) { palRes.innerHTML = '<div class="pal-empty">输入关键词即可检索标题与正文</div>'; return; }
    if (!hits || hits.length === 0) { palRes.innerHTML = '<div class="pal-empty">未找到匹配文档</div>'; return; }
    palRes.innerHTML = hits.map((h, i) =>
      '<a class="pal-item' + (i === 0 ? ' sel' : '') + '" href="/' + esc(h.relPath) + '">' +
        '<div class="pal-top"><span class="pal-title">' + esc(h.title) + '</span><span class="pal-path">' + esc(h.relPath) + '</span></div>' +
        (h.snippet ? '<div class="pal-snip">' + h.snippet + '</div>' : '') +
      '</a>'
    ).join('');
    selIdx = 0;
  }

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
    if (e.key === 'ArrowDown') { e.preventDefault(); selIdx = (selIdx + 1) % items.length; }
    else if (e.key === 'ArrowUp') { e.preventDefault(); selIdx = (selIdx - 1 + items.length) % items.length; }
    else if (e.key === 'Enter' && selIdx >= 0) { e.preventDefault(); location.href = items[selIdx].getAttribute('href'); return; }
    else return;
    items.forEach((it, idx) => it.classList.toggle('sel', idx === selIdx));
    items[selIdx].scrollIntoView({ block: 'nearest' });
  });
})();
</script>
{{MERMAID_SCRIPT}}
</body>
</html>`
