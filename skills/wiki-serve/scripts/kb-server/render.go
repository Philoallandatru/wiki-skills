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
	calloutRe  = regexp.MustCompile(`(?is)^<p>\[!(note|info|tip|hint|important|abstract|summary|tldr|warning|caution|danger|bug|error|example|question|faq|todo|quote|cite)\]([+-])?(?:[ \t]+(.*?))?(?:\n|</p>)`)
	mdEngine   = goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
			extension.Footnote,
			extension.DefinitionList,
		),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(gmhtml.WithUnsafe()),
	)
)

func mathBlockHTML(expr string) string {
	return `<div class="math-block" data-math="` + html.EscapeString(strings.TrimSpace(expr)) + `"></div>`
}

func mathInlineHTML(expr string) string {
	return `<span class="math-inline" data-math="` + html.EscapeString(strings.TrimSpace(expr)) + `"></span>`
}

func isASCIIAlnum(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func findBacktickSpanEnd(s string, start int) int {
	n := len(s)
	ticks := 0
	for start+ticks < n && s[start+ticks] == '`' {
		ticks++
	}
	i := start + ticks
	for i < n {
		if s[i] == '`' {
			run := 0
			for i+run < n && s[i+run] == '`' {
				run++
			}
			if run == ticks {
				return i + run
			}
			i += run
			continue
		}
		i++
	}
	return -1
}

func findMathCloseDelim(s string, from int, delim string) int {
	n := len(s)
	dl := len(delim)
	for i := from; i+dl <= n; i++ {
		if s[i:i+dl] == delim {
			bs := 0
			for j := i - 1; j >= 0 && s[j] == '\\'; j-- {
				bs++
			}
			if bs%2 == 0 {
				return i
			}
		}
	}
	return -1
}

func findInlineDollarClose(s string, openEnd int) int {
	n := len(s)
	for i := openEnd; i < n; i++ {
		if s[i] == '`' {
			return -1
		}
		if s[i] == '$' {
			bs := 0
			for j := i - 1; j >= 0 && s[j] == '\\'; j-- {
				bs++
			}
			if bs%2 == 1 {
				continue
			}
			prev := s[i-1]
			if prev == ' ' || prev == '\t' || prev == '$' {
				continue
			}
			if i+1 < n {
				next := s[i+1]
				if isASCIIAlnum(next) || next == '$' {
					continue
				}
			}
			return i
		}
	}
	return -1
}

func preprocessMarkdown(body []byte, currentDir string, store *Store) string {
	lines := strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n")
	var out []string

	inFence := false
	fenceMarker := ""
	fenceIsMath := false
	var mathBuf []string

	inDisplayBlock := false
	displayClose := ""

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if inDisplayBlock {
			if displayClose == "$$" && (trimmed == "$$" || strings.HasSuffix(trimmed, "$$")) {
				if trimmed != "$$" {
					before := strings.TrimSuffix(trimmed, "$$")
					if strings.TrimSpace(before) != "" {
						mathBuf = append(mathBuf, before)
					}
				}
				out = append(out, "", mathBlockHTML(strings.Join(mathBuf, "\n")), "")
				mathBuf = nil
				inDisplayBlock = false
				displayClose = ""
				continue
			}
			if displayClose == `\]` && (trimmed == `\]` || strings.HasSuffix(trimmed, `\]`)) {
				if trimmed != `\]` {
					before := strings.TrimSuffix(trimmed, `\]`)
					if strings.TrimSpace(before) != "" {
						mathBuf = append(mathBuf, before)
					}
				}
				out = append(out, "", mathBlockHTML(strings.Join(mathBuf, "\n")), "")
				mathBuf = nil
				inDisplayBlock = false
				displayClose = ""
				continue
			}
			mathBuf = append(mathBuf, line)
			continue
		}

		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			marker := trimmed[:3]
			if !inFence {
				lang := strings.ToLower(strings.TrimSpace(trimmed[3:]))
				if lang == "math" || lang == "latex" || lang == "katex" {
					inFence = true
					fenceMarker = marker
					fenceIsMath = true
					mathBuf = nil
					continue
				}
				inFence = true
				fenceMarker = marker
				fenceIsMath = false
				out = append(out, line)
				continue
			} else if marker == fenceMarker && strings.TrimSpace(trimmed[3:]) == "" {
				if fenceIsMath {
					out = append(out, "", mathBlockHTML(strings.Join(mathBuf, "\n")), "")
					mathBuf = nil
				} else {
					out = append(out, line)
				}
				inFence = false
				fenceMarker = ""
				fenceIsMath = false
				continue
			}
		}

		if inFence {
			if fenceIsMath {
				mathBuf = append(mathBuf, line)
			} else {
				out = append(out, line)
			}
			continue
		}

		// Multi-line $$ block
		if strings.HasPrefix(trimmed, "$$") {
			rest := trimmed[2:]
			if idx := strings.Index(rest, "$$"); idx >= 0 {
				after := strings.TrimSpace(rest[idx+2:])
				if after == "" {
					out = append(out, "", mathBlockHTML(rest[:idx]), "")
					continue
				}
			} else {
				inDisplayBlock = true
				displayClose = "$$"
				mathBuf = nil
				if strings.TrimSpace(rest) != "" {
					mathBuf = append(mathBuf, rest)
				}
				continue
			}
		}

		// Multi-line \[ block
		if trimmed == `\[` || (strings.HasPrefix(trimmed, `\[`) && !strings.Contains(trimmed[2:], `\]`)) {
			inDisplayBlock = true
			displayClose = `\]`
			mathBuf = nil
			rest := strings.TrimSpace(trimmed[2:])
			if rest != "" {
				mathBuf = append(mathBuf, rest)
			}
			continue
		}

		out = append(out, rewriteInlineLine(line, currentDir, store))
	}

	// Unclosed block fallback: preserve raw content safely
	if len(mathBuf) > 0 {
		out = append(out, mathBlockHTML(strings.Join(mathBuf, "\n")))
	}
	return strings.Join(out, "\n")
}

func rewriteInlineLine(line, currentDir string, store *Store) string {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, `\[`) && strings.HasSuffix(trimmed, `\]`) && len(trimmed) > 4 {
		return mathBlockHTML(trimmed[2 : len(trimmed)-2])
	}

	var out strings.Builder
	segStart := 0
	flushSeg := func(end int) {
		if end > segStart {
			out.WriteString(rewriteSegment(line[segStart:end], currentDir, store))
		}
	}

	i := 0
	n := len(line)
	for i < n {
		if line[i] == '`' {
			end := findBacktickSpanEnd(line, i)
			if end < 0 {
				break
			}
			flushSeg(i)
			out.WriteString(line[i:end])
			i = end
			segStart = i
			continue
		}

		// Escaped dollar or backslash sequence
		if line[i] == '\\' && i+1 < n {
			next := line[i+1]
			if next == '(' {
				if closeIdx := findMathCloseDelim(line, i+2, `\)`); closeIdx >= 0 {
					flushSeg(i)
					out.WriteString(mathInlineHTML(line[i+2 : closeIdx]))
					i = closeIdx + 2
					segStart = i
					continue
				}
			} else if next == '[' {
				if closeIdx := findMathCloseDelim(line, i+2, `\]`); closeIdx >= 0 {
					flushSeg(i)
					out.WriteString(mathBlockHTML(line[i+2 : closeIdx]))
					i = closeIdx + 2
					segStart = i
					continue
				}
			} else if next == '$' {
				i += 2
				continue
			}
			i++
			continue
		}

		// Inline $$...$$
		if i+1 < n && line[i] == '$' && line[i+1] == '$' {
			if closeIdx := findMathCloseDelim(line, i+2, "$$"); closeIdx >= 0 {
				expr := strings.TrimSpace(line[i+2 : closeIdx])
				if expr != "" {
					flushSeg(i)
					out.WriteString(mathInlineHTML(expr))
					i = closeIdx + 2
					segStart = i
					continue
				}
			}
			i += 2
			continue
		}

		// Inline $...$
		if line[i] == '$' {
			if i+1 < n && line[i+1] != ' ' && line[i+1] != '\t' && line[i+1] != '$' {
				if closeIdx := findInlineDollarClose(line, i+1); closeIdx > i+1 {
					flushSeg(i)
					out.WriteString(mathInlineHTML(line[i+1 : closeIdx]))
					i = closeIdx + 1
					segStart = i
					continue
				}
			}
		}
		i++
	}
	flushSeg(n)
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

type calloutSpec struct {
	Kind  string
	Label string
	Icon  string
}

func lookupCalloutSpec(rawType string) calloutSpec {
	switch strings.ToLower(rawType) {
	case "tip", "hint":
		return calloutSpec{"tip", "提示", `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 14c.2-1 .7-1.7 1.5-2.5 1-.9 1.5-2.2 1.5-3.5A6 6 0 0 0 6 8c0 1 .2 2.2 1.5 3.5.7.7 1.3 1.5 1.5 2.5"/><path d="M9 18h6M10 22h4"/></svg>`}
	case "important", "abstract", "summary", "tldr":
		return calloutSpec{"important", "要点", `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 2l2.4 7.2H22l-6 4.6 2.3 7.2L12 16.5 5.7 21 8 13.8 2 9.2h7.6Z"/></svg>`}
	case "warning", "caution":
		return calloutSpec{"warning", "注意", `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3Z"/><path d="M12 9v4M12 17h.01"/></svg>`}
	case "danger", "bug", "error":
		return calloutSpec{"danger", "警告", `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><path d="m15 9-6 6M9 9l6 6"/></svg>`}
	case "example":
		return calloutSpec{"example", "示例", `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="16 18 22 12 16 6"/><polyline points="8 6 2 12 8 18"/></svg>`}
	case "question", "faq", "todo":
		return calloutSpec{"question", "问题", `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><path d="M9.09 9a3 3 0 0 1 5.83 1c0 2-3 3-3 3"/><path d="M12 17h.01"/></svg>`}
	case "quote", "cite":
		return calloutSpec{"quote", "引用", `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 21c3 0 7-1 7-8V5c0-1.25-.756-2.017-2-2H4c-1.25 0-2 .75-2 1.972V11c0 1.25.75 2 2 2 1 0 1 0 1 1v1c0 1-1 2-2 2s-1 .008-1 1.031V20c0 1 0 1 1 1z"/><path d="M15 21c3 0 7-1 7-8V5c0-1.25-.757-2.017-2-2h-4c-1.25 0-2 .75-2 1.972V11c0 1.25.75 2 2 2h.75c0 2.25.25 4-2.75 4v3c0 1 0 1 1 1z"/></svg>`}
	default:
		return calloutSpec{"note", "说明", `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><path d="M12 16v-4M12 8h.01"/></svg>`}
	}
}

func transformCallouts(bodyHTML string) string {
	const openTag = "<blockquote>"
	const closeTag = "</blockquote>"
	var out strings.Builder
	pos := 0
	for {
		idx := strings.Index(bodyHTML[pos:], openTag)
		if idx < 0 {
			out.WriteString(bodyHTML[pos:])
			break
		}
		absStart := pos + idx
		out.WriteString(bodyHTML[pos:absStart])

		// Find matching </blockquote> counting nested blockquotes
		depth := 1
		scan := absStart + len(openTag)
		endPos := -1
		for scan < len(bodyHTML) {
			nextOpen := strings.Index(bodyHTML[scan:], openTag)
			nextClose := strings.Index(bodyHTML[scan:], closeTag)
			if nextClose < 0 {
				break
			}
			if nextOpen >= 0 && nextOpen < nextClose {
				depth++
				scan += nextOpen + len(openTag)
				continue
			}
			depth--
			if depth == 0 {
				endPos = scan + nextClose
				break
			}
			scan += nextClose + len(closeTag)
		}
		if endPos < 0 {
			out.WriteString(bodyHTML[absStart:])
			break
		}

		inner := bodyHTML[absStart+len(openTag) : endPos]
		trimmed := strings.TrimSpace(inner)
		m := calloutRe.FindStringSubmatchIndex(trimmed)
		if m == nil {
			out.WriteString(openTag)
			out.WriteString(transformCallouts(inner))
			out.WriteString(closeTag)
			pos = endPos + len(closeTag)
			continue
		}

		rawType := trimmed[m[2]:m[3]]
		fold := ""
		if m[4] >= 0 {
			fold = trimmed[m[4]:m[5]]
		}
		customTitle := ""
		if m[6] >= 0 {
			customTitle = strings.TrimSpace(trimmed[m[6]:m[7]])
		}
		spec := lookupCalloutSpec(rawType)
		title := customTitle
		if title == "" {
			title = spec.Label
		}

		matchedStr := trimmed[:m[1]]
		rest := trimmed[m[1]:]
		if !strings.HasSuffix(matchedStr, "</p>") && rest != "" {
			rest = "<p>" + rest
		}
		rest = transformCallouts(rest)

		if fold == "-" || fold == "+" {
			openAttr := ""
			if fold == "+" {
				openAttr = " open"
			}
			out.WriteString(fmt.Sprintf(`<details class="callout callout-%s"%s><summary class="callout-title"><span class="co-ico">%s</span><span>%s</span>%s</summary><div class="callout-body">%s</div></details>`,
				spec.Kind, openAttr, spec.Icon, title, svgChevron, rest))
		} else {
			out.WriteString(fmt.Sprintf(`<div class="callout callout-%s"><div class="callout-title"><span class="co-ico">%s</span><span>%s</span></div><div class="callout-body">%s</div></div>`,
				spec.Kind, spec.Icon, title, rest))
		}
		pos = endPos + len(closeTag)
	}
	return out.String()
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
	bodyHTML := transformCallouts(rendered.String())
	hasMermaid := strings.Contains(bodyHTML, `class="language-mermaid"`)
	hasGraphviz := strings.Contains(bodyHTML, `class="language-dot"`) || strings.Contains(bodyHTML, `class="language-graphviz"`)
	hasSVGCode := strings.Contains(bodyHTML, `class="language-svg"`)
	hasMath := strings.Contains(bodyHTML, `class="math-block"`) || strings.Contains(bodyHTML, `class="math-inline"`)
	showDesc := doc.Description != "" && !bodyStartsWithDesc(body, doc.Description)
	units, mins := countReadableUnits(body)
	prevDoc, nextDoc := store.Neighbors(doc.RelPath)
	return renderShell(shellInput{
		SiteTitle:   siteTitle,
		Doc:         doc,
		ShowDesc:    showDesc,
		BodyHTML:    bodyHTML,
		Tree:        store.Tree(),
		Backlinks:   store.Backlinks(doc.RelPath),
		PrevDoc:     prevDoc,
		NextDoc:     nextDoc,
		TotalDocs:   store.DocCount(),
		HasMermaid:  hasMermaid,
		HasGraphviz: hasGraphviz,
		HasSVGCode:  hasSVGCode,
		HasMath:     hasMath,
		WordCount:   units,
		ReadMins:    mins,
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
	svgLayout  = `<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="18" height="18" rx="2"/><path d="M9 3v18M15 3v18"/></svg>`
)

type shellInput struct {
	SiteTitle   string
	Doc         *DocMeta
	ShowDesc    bool
	BodyHTML    string
	Tree        *TreeNode
	Backlinks   []*DocMeta
	PrevDoc     *DocMeta
	NextDoc     *DocMeta
	TotalDocs   int
	HasMermaid  bool
	HasGraphviz bool
	HasSVGCode  bool
	HasMath     bool
	WordCount   int
	ReadMins    int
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

	katexHead := ""
	var extraScripts strings.Builder
	if in.HasMath {
		katexHead = `<link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/katex@0.16.11/dist/katex.min.css" crossorigin="anonymous">`
		extraScripts.WriteString(`<script defer src="https://cdn.jsdelivr.net/npm/katex@0.16.11/dist/katex.min.js" crossorigin="anonymous"></script>
<script>
window.addEventListener('DOMContentLoaded', () => {
  function renderAllMath() {
    const blocks = document.querySelectorAll('.math-block[data-math]');
    const inlines = document.querySelectorAll('.math-inline[data-math]');
    if (!window.katex) {
      blocks.forEach(el => { el.classList.add('math-fallback'); el.textContent = el.dataset.math; });
      inlines.forEach(el => { el.classList.add('math-fallback'); el.textContent = el.dataset.math; });
      return;
    }
    inlines.forEach(el => {
      try {
        window.katex.render(el.dataset.math, el, { displayMode: false, throwOnError: false, strict: false });
      } catch {
        el.textContent = el.dataset.math;
      }
    });
    blocks.forEach(el => {
      const src = el.dataset.math || '';
      const inner = document.createElement('div');
      inner.className = 'math-render';
      try {
        window.katex.render(src, inner, { displayMode: true, throwOnError: false, strict: false });
      } catch {
        inner.textContent = src;
      }
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'math-copy';
      btn.textContent = '复制 LaTeX';
      btn.addEventListener('click', async () => {
        await navigator.clipboard.writeText(src);
        btn.textContent = '已复制 ✓';
        setTimeout(() => { btn.textContent = '复制 LaTeX'; }, 1400);
      });
      el.replaceChildren(inner, btn);
    });
  }
  if (window.katex) renderAllMath();
  else window.addEventListener('load', renderAllMath, { once: true });
});
</script>`)
	}

	if in.HasMermaid || in.HasGraphviz || in.HasSVGCode {
		hasMmdStr := "false"
		if in.HasMermaid {
			hasMmdStr = "true"
		}
		hasDotStr := "false"
		if in.HasGraphviz {
			hasDotStr = "true"
		}
		hasSvgStr := "false"
		if in.HasSVGCode {
			hasSvgStr = "true"
		}
		extraScripts.WriteString(`<script type="module">
const darkThemes = new Set(['obsidian', 'midnight', 'plum']);
function curIsDark() {
  const t = document.documentElement.dataset.theme || 'auto';
  if (t === 'auto') return matchMedia('(prefers-color-scheme: dark)').matches;
  return darkThemes.has(t);
}
function detectMermaidKind(src) {
  const first = (src.trim().split('\n')[0] || '').trim().toLowerCase();
  if (first.startsWith('flowchart') || first.startsWith('graph')) return 'MERMAID · FLOWCHART';
  if (first.startsWith('sequencediagram')) return 'MERMAID · SEQUENCE';
  if (first.startsWith('classdiagram')) return 'MERMAID · CLASS';
  if (first.startsWith('statediagram')) return 'MERMAID · STATE';
  if (first.startsWith('erdiagram')) return 'MERMAID · ER';
  if (first.startsWith('gantt')) return 'MERMAID · GANTT';
  if (first.startsWith('mindmap')) return 'MERMAID · MINDMAP';
  if (first.startsWith('timeline')) return 'MERMAID · TIMELINE';
  return 'MERMAID · DIAGRAM';
}
function createDiagramStage(preEl, label, src) {
  const stage = document.createElement('div');
  stage.className = 'diagram-stage';
  stage.dataset.zoom = '1';

  const bar = document.createElement('div');
  bar.className = 'diagram-bar';
  const badge = document.createElement('span');
  badge.className = 'diagram-badge';
  badge.textContent = label;

  const actions = document.createElement('div');
  actions.className = 'diagram-actions';

  const mkBtn = (txt, title) => {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'dg-btn';
    b.textContent = txt;
    if (title) b.title = title;
    return b;
  };
  const bOut = mkBtn('−', '缩小');
  const bReset = mkBtn('100%', '重置缩放');
  const bIn = mkBtn('+', '放大');
  const bFull = mkBtn('全屏', '全屏查看与拖拽缩放');
  const bSrc = mkBtn('源码', '查看/隐藏源码');
  const bCopy = mkBtn('复制', '复制源码');
  const bSvg = mkBtn('SVG', '下载 SVG 矢量图');
  actions.append(bOut, bReset, bIn, bFull, bSrc, bCopy, bSvg);
  bar.append(badge, actions);

  const canvas = document.createElement('div');
  canvas.className = 'diagram-canvas';
  const inner = document.createElement('div');
  inner.className = 'diagram-inner';
  canvas.appendChild(inner);

  const srcBox = document.createElement('pre');
  srcBox.className = 'diagram-source';
  srcBox.hidden = true;
  const srcCode = document.createElement('code');
  srcCode.textContent = src;
  srcBox.appendChild(srcCode);

  stage.append(bar, canvas, srcBox);
  preEl.replaceWith(stage);

  function setZoom(z) {
    const clamped = Math.min(2.6, Math.max(0.45, Math.round(z * 100) / 100));
    stage.dataset.zoom = String(clamped);
    inner.style.transform = clamped === 1 ? '' : 'scale(' + clamped + ')';
    bReset.textContent = Math.round(clamped * 100) + '%';
  }
  bOut.addEventListener('click', () => setZoom(parseFloat(stage.dataset.zoom) - 0.15));
  bIn.addEventListener('click', () => setZoom(parseFloat(stage.dataset.zoom) + 0.15));
  bReset.addEventListener('click', () => setZoom(1));
  bSrc.addEventListener('click', () => {
    srcBox.hidden = !srcBox.hidden;
    bSrc.classList.toggle('active', !srcBox.hidden);
  });
  bCopy.addEventListener('click', async () => {
    await navigator.clipboard.writeText(src);
    bCopy.textContent = '已复制';
    setTimeout(() => { bCopy.textContent = '复制'; }, 1400);
  });
  bSvg.addEventListener('click', () => {
    const svg = inner.querySelector('svg');
    if (!svg) return;
    const xml = new XMLSerializer().serializeToString(svg);
    const blob = new Blob([xml], { type: 'image/svg+xml;charset=utf-8' });
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = 'diagram.svg';
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  });
  bFull.addEventListener('click', () => {
    const svg = inner.querySelector('svg');
    if (svg && window.__kbOpenLightboxSVG) {
      window.__kbOpenLightboxSVG(svg, label);
    }
  });
  return { stage, inner, src };
}

async function bootDiagrams() {
  if (` + hasMmdStr + `) {
    const mmdEls = Array.from(document.querySelectorAll('article pre > code.language-mermaid'));
    if (mmdEls.length) {
      const stages = mmdEls.map(codeEl => createDiagramStage(codeEl.parentElement, detectMermaidKind(codeEl.textContent), codeEl.textContent));
      try {
        const { default: mermaid } = await import('https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs');
        let seq = 0;
        const renderMermaids = async () => {
          mermaid.initialize({ startOnLoad: false, theme: curIsDark() ? 'dark' : 'neutral', securityLevel: 'loose' });
          for (const st of stages) {
            try {
              const id = 'mmd-' + (++seq) + '-' + Date.now();
              const { svg } = await mermaid.render(id, st.src);
              st.inner.innerHTML = svg;
              const svgEl = st.inner.querySelector('svg');
              if (svgEl) {
                const vb = svgEl.viewBox && svgEl.viewBox.baseVal;
                const w = vb && vb.width ? vb.width : 0;
                svgEl.style.width = w > 0 ? Math.round(Math.max(w, 460)) + 'px' : '100%';
                svgEl.style.maxWidth = '100%';
                svgEl.style.height = 'auto';
              }
            } catch (err) {
              st.inner.innerHTML = '<div class="diagram-error">Mermaid 渲染失败：' + String(err?.message || err) + '</div>';
              st.stage.querySelector('.diagram-source').hidden = false;
            }
          }
        };
        await renderMermaids();
        window.addEventListener('kb-theme-change', renderMermaids);
      } catch (err) {
        stages.forEach(st => {
          st.inner.innerHTML = '<div class="diagram-error">Mermaid 加载失败（可点击「源码」查看原始内容）</div>';
          st.stage.querySelector('.diagram-source').hidden = false;
        });
      }
    }
  }
  if (` + hasDotStr + `) {
    const dotEls = Array.from(document.querySelectorAll('article pre > code.language-dot, article pre > code.language-graphviz'));
    if (dotEls.length) {
      const stages = dotEls.map(codeEl => createDiagramStage(codeEl.parentElement, 'GRAPHVIZ · DOT', codeEl.textContent));
      try {
        const vizMod = await import('https://cdn.jsdelivr.net/npm/@viz-js/viz@3/+esm');
        const viz = await vizMod.instance();
        for (const st of stages) {
          try {
            const svgEl = viz.renderSVGElement(st.src);
            st.inner.replaceChildren(svgEl);
          } catch (err) {
            st.inner.innerHTML = '<div class="diagram-error">Graphviz 渲染失败：' + String(err?.message || err) + '</div>';
            st.stage.querySelector('.diagram-source').hidden = false;
          }
        }
      } catch {
        stages.forEach(st => {
          st.inner.innerHTML = '<div class="diagram-error">Graphviz 模块加载失败（可点击「源码」查看原始内容）</div>';
          st.stage.querySelector('.diagram-source').hidden = false;
        });
      }
    }
  }
  if (` + hasSvgStr + `) {
    document.querySelectorAll('article pre > code.language-svg').forEach(codeEl => {
      const src = codeEl.textContent;
      const st = createDiagramStage(codeEl.parentElement, 'SVG · VECTOR', src);
      const doc = new DOMParser().parseFromString(src, 'image/svg+xml');
      const svg = doc.documentElement;
      if (svg && svg.nodeName.toLowerCase() === 'svg' && !doc.querySelector('parsererror')) {
        st.inner.replaceChildren(document.importNode(svg, true));
      } else {
        st.inner.innerHTML = '<div class="diagram-error">SVG 解析失败</div>';
        st.stage.querySelector('.diagram-source').hidden = false;
      }
    });
  }
}
bootDiagrams();
</script>`)
	}

	repl := strings.NewReplacer(
		"{{TITLE}}", html.EscapeString(title),
		"{{KATEX_HEAD}}", katexHead,
		"{{SVG_MENU}}", svgMenu,
		"{{SVG_LEAF}}", svgLeaf,
		"{{SITE_TITLE}}", html.EscapeString(in.SiteTitle),
		"{{TOTAL_DOCS}}", fmt.Sprintf("%d", in.TotalDocs),
		"{{BREADCRUMBS}}", renderBreadcrumbs(in.SiteTitle, relPath),
		"{{SVG_SEARCH}}", svgSearch,
		"{{SVG_LAYOUT}}", svgLayout,
		"{{SVG_UP}}", svgUp,
		"{{SIDEBAR}}", renderSidebar(in.Tree, relPath, 0),
		"{{META_BAR}}", metaBarHTML,
		"{{DESC_HTML}}", descHTML,
		"{{BODY_HTML}}", in.BodyHTML,
		"{{BACKLINKS}}", renderBacklinksHTML(in.Backlinks),
		"{{PAGER}}", renderPagerHTML(in.PrevDoc, in.NextDoc),
		"{{EXTRA_SCRIPTS}}", extraScripts.String(),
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
{{KATEX_HEAD}}
<script>
(() => {
  const legacy = { light: 'washi', dark: 'obsidian' };
  const valid = new Set(['auto', 'washi', 'porcelain', 'sepia', 'obsidian', 'midnight', 'plum']);
  let saved = localStorage.getItem('kb-theme') || 'auto';
  if (legacy[saved]) saved = legacy[saved];
  if (!valid.has(saved)) saved = 'auto';
  document.documentElement.dataset.theme = saved;

  try {
    const rawL = localStorage.getItem('kb-layout');
    if (rawL) {
      const l = JSON.parse(rawL);
      if (['narrow','normal','wide'].includes(l.width)) document.documentElement.dataset.width = l.width;
      if (['sm','md','lg'].includes(l.font)) document.documentElement.dataset.font = l.font;
      if (['sans','serif'].includes(l.family)) document.documentElement.dataset.family = l.family;
      if (['open','collapsed'].includes(l.sidebar)) document.documentElement.dataset.sidebar = l.sidebar;
      if (['open','hidden'].includes(l.toc)) document.documentElement.dataset.toc = l.toc;
    }
  } catch {}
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
  --syn-kw:#7c3aed;--syn-str:#0f766e;--syn-num:#b45309;--syn-com:#7c766c;--syn-fn:#1d4ed8;--syn-type:#9a3412;--syn-add:#15803d;--syn-del:#b91c1c;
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
  --syn-kw:#7c3aed;--syn-str:#047857;--syn-num:#c2410c;--syn-com:#6b778c;--syn-fn:#1d4ed8;--syn-type:#0e7490;--syn-add:#15803d;--syn-del:#b91c1c;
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
  --syn-kw:#7e22ce;--syn-str:#15803d;--syn-num:#b45309;--syn-com:#8a755e;--syn-fn:#1d4ed8;--syn-type:#9a3412;--syn-add:#15803d;--syn-del:#b91c1c;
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
    --syn-kw:#c084fc;--syn-str:#6ee7b7;--syn-num:#fbbf24;--syn-com:#7c857a;--syn-fn:#93c5fd;--syn-type:#fdba74;--syn-add:#86efac;--syn-del:#fca5a5;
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
  --syn-kw:#c084fc;--syn-str:#6ee7b7;--syn-num:#fbbf24;--syn-com:#7c857a;--syn-fn:#93c5fd;--syn-type:#fdba74;--syn-add:#86efac;--syn-del:#fca5a5;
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
  --syn-kw:#bb9af7;--syn-str:#9ece6a;--syn-num:#ff9e64;--syn-com:#6b7892;--syn-fn:#7aa2f7;--syn-type:#7dcfff;--syn-add:#9ece6a;--syn-del:#f7768e;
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
  --syn-kw:#f472b6;--syn-str:#86efac;--syn-num:#fdba74;--syn-com:#7c6f91;--syn-fn:#a5b4fc;--syn-type:#67e8f9;--syn-add:#86efac;--syn-del:#fda4af;
}

:root{
  --col-side:276px;
  --col-toc:224px;
  --paper-max:1020px;
  --reader-font-size:15.5px;
  --reader-font-family:"PingFang SC","Microsoft YaHei UI","Hiragino Sans GB","Noto Sans SC",-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;
}
:root[data-width="narrow"]{--paper-max:840px}
:root[data-width="normal"]{--paper-max:1020px}
:root[data-width="wide"]{--paper-max:100%}
:root[data-font="sm"]{--reader-font-size:14.5px}
:root[data-font="md"]{--reader-font-size:15.5px}
:root[data-font="lg"]{--reader-font-size:17px}
:root[data-family="serif"]{--reader-font-family:Georgia,"Noto Serif SC","Songti SC","Source Han Serif SC","SimSun",serif}
:root[data-sidebar="collapsed"]{--col-side:0px}
:root[data-toc="hidden"]{--col-toc:0px}

*{box-sizing:border-box}
::selection{background:var(--accent-soft);color:var(--accent)}
::-webkit-scrollbar{width:6px;height:6px}
::-webkit-scrollbar-track{background:transparent}
::-webkit-scrollbar-thumb{background:var(--border-strong);border-radius:999px}
::-webkit-scrollbar-thumb:hover{background:var(--muted)}
html{scroll-behavior:smooth}
body{
  margin:0;
  font-family:var(--reader-font-family);
  background:var(--surface);
  color:var(--fg);
  line-height:1.76;
  font-size:var(--reader-font-size);
  -webkit-font-smoothing:antialiased;
  transition:background-color .22s ease,color .22s ease;
}
:focus-visible{outline:2px solid var(--accent);outline-offset:2px;border-radius:5px}

/* Topbar */
.topbar{
  position:sticky;top:0;z-index:100;height:54px;
  display:flex;align-items:center;justify-content:space-between;gap:14px;
  padding:0 20px;
  background:color-mix(in srgb,var(--surface) 86%,transparent);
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
.search-trigger,.layout-trigger{
  display:inline-flex;align-items:center;gap:7px;height:34px;
  padding:0 11px;border-radius:9px;
  background:var(--surface);border:1px solid var(--border);
  color:var(--muted);font-size:12.5px;font-weight:500;cursor:pointer;font-family:inherit;
  transition:border-color .15s,color .15s,box-shadow .15s;
}
.search-trigger:hover,.layout-trigger:hover{border-color:var(--border-strong);color:var(--fg);box-shadow:0 2px 8px rgba(0,0,0,.04)}
.layout-trigger[aria-expanded="true"]{border-color:var(--accent);color:var(--accent);background:var(--accent-soft)}
.kbd{
  font-family:ui-monospace,Consolas,monospace;font-size:11px;
  padding:1px 5px;border-radius:4px;border:1px solid var(--border);
  background:var(--bg);color:var(--muted);
}

/* Theme & Layout Popovers (Fixed outside topbar) */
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

.theme-popover,.layout-popover{
  position:fixed;right:20px;top:62px;width:308px;z-index:200;
  padding:13px;border-radius:14px;
  background:var(--surface);border:1px solid var(--border-strong);
  box-shadow:var(--shadow-pop);
}
.layout-popover{right:138px;width:316px}
.theme-popover[hidden],.layout-popover[hidden]{display:none}
@media(max-width:640px){.layout-popover{right:14px;width:min(316px,calc(100vw - 28px))}}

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

.lp-row{display:flex;flex-direction:column;gap:6px;margin-bottom:11px}
.lp-row:last-child{margin-bottom:0}
.lp-label{display:flex;justify-content:space-between;align-items:center;font-size:11.5px;font-weight:600;color:var(--muted)}
.lp-segs{display:grid;grid-auto-flow:column;grid-auto-columns:1fr;gap:4px;padding:3px;border-radius:9px;background:var(--bg);border:1px solid var(--border)}
.lp-btn{
  border:0;border-radius:7px;padding:5px 6px;background:transparent;color:var(--muted);
  font-size:12px;font-weight:500;cursor:pointer;font-family:inherit;transition:all .14s;white-space:nowrap;
}
.lp-btn:hover{color:var(--fg)}
.lp-btn.active{background:var(--surface);color:var(--accent);font-weight:600;box-shadow:0 1px 3px rgba(0,0,0,.08)}
.lp-toggles{display:grid;grid-template-columns:1fr 1fr;gap:6px}
.lp-toggle{
  display:flex;align-items:center;justify-content:space-between;gap:6px;
  padding:7px 9px;border-radius:9px;border:1px solid var(--border);background:var(--bg);
  color:var(--fg);font-size:12px;cursor:pointer;font-family:inherit;transition:all .14s;
}
.lp-toggle:hover{border-color:var(--border-strong)}
.lp-toggle.active{background:var(--accent-soft);border-color:var(--accent);color:var(--accent);font-weight:600}

/* 3-Column Open Layout */
.layout{display:grid;grid-template-columns:var(--col-side) minmax(0,1fr) var(--col-toc);width:100%;min-height:calc(100vh - 54px);align-items:start}

/* Sidebar */
aside.sidebar{
  grid-column:1;
  position:sticky;top:54px;height:calc(100vh - 54px);
  overflow-y:auto;padding:16px 14px 32px;
  border-right:1px solid var(--border);
  background:var(--sidebar);
}
:root[data-sidebar="collapsed"] aside.sidebar{display:none}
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
aside.sidebar li a.active{color:var(--accent);background:var(--accent-soft);font-weight:600}
aside.sidebar li a.active::before{
  content:"";position:absolute;left:0;top:6px;bottom:6px;width:3px;
  border-radius:0 3px 3px 0;background:var(--accent);
}
.side-empty{display:none;padding:18px 8px;text-align:center;font-size:12.5px;color:var(--muted)}
.sidebar-backdrop{display:none;position:fixed;inset:54px 0 0 0;background:rgba(0,0,0,.35);backdrop-filter:blur(2px);z-index:24}
.sidebar-backdrop.open{display:block}

/* Main Open Reader Canvas */
main.reader-wrap{
  grid-column:2;
  padding:36px clamp(24px,5vw,64px) 84px;
  min-width:0;
  background:radial-gradient(960px 420px at 50% -140px,var(--bg-glow),transparent 70%),var(--surface);
}
.paper{
  max-width:var(--paper-max);margin:0 auto;
  background:transparent;border:0;border-radius:0;padding:0;box-shadow:none;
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
article{font-size:var(--reader-font-size)}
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
article img{max-width:100%;border-radius:10px;border:1px solid var(--border);box-shadow:0 4px 16px rgba(0,0,0,.06);cursor:zoom-in;transition:transform .16s}
article img:hover{transform:scale(1.004)}

/* Definition Lists & Footnotes */
article dl{margin:1.1rem 0;border-left:2px solid var(--border-strong);padding-left:14px}
article dt{font-weight:700;color:var(--fg-heading);margin-top:.7rem}
article dd{margin:.2rem 0 .6rem 0;color:var(--muted)}
.footnotes{margin-top:34px;padding-top:16px;border-top:1px dashed var(--border-strong);font-size:13.5px;color:var(--muted)}
.footnotes ol{padding-left:1.4rem;margin:0}
.footnotes li{margin:.4rem 0}
.footnotes p{margin:.2rem 0}
sup a.footnote-ref{font-size:.78em;font-weight:600;padding:0 3px;text-decoration:none}

/* Callouts */
.callout{
  --co-color:var(--accent);
  margin:1.25rem 0;border-radius:12px;
  border:1px solid color-mix(in srgb,var(--co-color) 28%,var(--border));
  background:color-mix(in srgb,var(--co-color) 7%,var(--bg));
  overflow:hidden;
}
.callout-tip{--co-color:#0d9488}
.callout-important{--co-color:#7c3aed}
.callout-warning{--co-color:#d97706}
.callout-danger{--co-color:#dc2626}
.callout-example{--co-color:#2563eb}
.callout-question{--co-color:#0284c7}
.callout-quote{--co-color:var(--muted)}
.callout-title{
  display:flex;align-items:center;gap:8px;padding:9px 14px;
  font-size:13px;font-weight:700;color:var(--co-color);
  background:color-mix(in srgb,var(--co-color) 9%,transparent);
  list-style:none;
}
summary.callout-title{cursor:pointer;user-select:none}
summary.callout-title::-webkit-details-marker{display:none}
summary.callout-title .chev{margin-left:auto;transition:transform .16s ease}
details.callout[open] > summary.callout-title .chev{transform:rotate(90deg)}
.co-ico{display:inline-flex;align-items:center}
.callout-body{padding:10px 15px 12px;font-size:14.5px}
.callout-body > :first-child{margin-top:0}
.callout-body > :last-child{margin-bottom:0}

/* KaTeX & Math Blocks */
.math-block{
  position:relative;margin:1.3rem 0;padding:18px 22px;
  border-radius:12px;border:1px solid var(--border);background:var(--bg);
  overflow-x:auto;text-align:center;
}
.math-block .math-render{min-width:min-content}
.math-block .katex-display{margin:0}
.math-copy{
  position:absolute;top:8px;right:8px;
  font-size:11px;padding:2px 8px;border-radius:6px;font-family:inherit;
  border:1px solid var(--border);background:var(--surface);color:var(--muted);
  cursor:pointer;opacity:0;transition:opacity .15s,color .15s;
}
.math-block:hover .math-copy,.math-copy:focus-visible{opacity:1}
.math-copy:hover{color:var(--accent);border-color:var(--accent)}
.math-inline{padding:0 2px}
.math-fallback{font-family:"JetBrains Mono",Consolas,monospace;font-size:.9em;color:var(--fg-heading)}

/* Interactive Diagram Stage (Mermaid / Graphviz / SVG) */
.diagram-stage{
  margin:1.35rem 0;border-radius:14px;border:1px solid var(--border);
  background:var(--bg);overflow:hidden;box-shadow:0 2px 10px rgba(0,0,0,.03);
}
.diagram-bar{
  display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;
  padding:7px 12px;background:var(--code-head);border-bottom:1px solid var(--border);
}
.diagram-badge{
  font-family:"JetBrains Mono",ui-monospace,monospace;font-size:11px;font-weight:700;
  letter-spacing:.05em;color:var(--accent);
}
.diagram-actions{display:flex;align-items:center;gap:4px;flex-wrap:wrap}
.dg-btn{
  font-size:11px;padding:2px 8px;border-radius:6px;font-family:inherit;
  border:1px solid var(--border);background:var(--surface);color:var(--muted);
  cursor:pointer;transition:all .14s;
}
.dg-btn:hover,.dg-btn.active{color:var(--accent);border-color:var(--accent);background:var(--accent-soft)}
.diagram-canvas{
  padding:20px;overflow:auto;min-height:110px;text-align:center;
  background-image:radial-gradient(color-mix(in srgb,var(--fg) 10%,transparent) 1px,transparent 1px);
  background-size:18px 18px;
}
.diagram-inner{
  display:block;width:100%;transform-origin:top center;transition:transform .14s ease;
}
.diagram-inner svg{max-width:100%;height:auto;display:block;margin:0 auto}
.diagram-source{
  margin:0;padding:14px 16px;border-top:1px solid var(--border);
  background:var(--code-bg);overflow-x:auto;font-size:12.5px;
  font-family:"JetBrains Mono",Consolas,monospace;
}
.diagram-error{padding:12px 16px;border-radius:8px;color:var(--warn);font-size:13px;background:var(--surface);border:1px dashed var(--warn)}

/* Lightbox Dialog */
dialog.lightbox{
  width:min(94vw,1260px);height:min(88vh,860px);max-width:none;max-height:none;
  padding:0;border:1px solid var(--border-strong);border-radius:16px;
  background:var(--surface);color:var(--fg);box-shadow:var(--shadow-pop);
  overflow:hidden;flex-direction:column;
}
dialog.lightbox[open]{display:flex}
dialog.lightbox::backdrop{background:rgba(10,12,16,.68);backdrop-filter:blur(6px)}
.lb-bar{
  display:flex;align-items:center;justify-content:space-between;gap:12px;
  padding:10px 16px;background:var(--code-head);border-bottom:1px solid var(--border);
}
.lb-title{font-family:"JetBrains Mono",monospace;font-size:12px;font-weight:700;color:var(--fg-heading)}
.lb-controls{display:flex;align-items:center;gap:6px}
.lb-stage{
  flex:1;overflow:hidden;display:grid;place-items:center;padding:24px;cursor:grab;
  background-image:radial-gradient(color-mix(in srgb,var(--fg) 10%,transparent) 1px,transparent 1px);
  background-size:20px 20px;user-select:none;
}
.lb-stage.dragging{cursor:grabbing}
.lb-content{display:flex;align-items:center;justify-content:center;transform-origin:center center;transition:transform .08s ease-out}
.lb-content img{max-width:85vw;max-height:74vh;width:auto;height:auto;display:block;border-radius:8px}
.lb-content svg{display:block;border-radius:8px}

/* Code Blocks with Header Bar & Syntax Highlighting */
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
article pre > code{display:block;padding:14px 18px;overflow-x:auto;line-height:1.58}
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
.tok-kw{color:var(--syn-kw);font-weight:600}
.tok-str{color:var(--syn-str)}
.tok-num{color:var(--syn-num)}
.tok-com{color:var(--syn-com);font-style:italic}
.tok-fn{color:var(--syn-fn)}
.tok-type{color:var(--syn-type)}
.tok-add{color:var(--syn-add)}
.tok-del{color:var(--syn-del)}

/* Tables */
.table-wrap{
  margin:1.3rem 0;overflow-x:auto;
  border:1px solid var(--border);border-radius:12px;background:var(--surface);
}
.table-wrap table{margin:0;border:0;border-radius:0;display:table;width:100%}
article table{
  display:block;overflow-x:auto;border-collapse:separate;border-spacing:0;width:100%;
  margin:1.3rem 0;border:1px solid var(--border);border-radius:12px;
  font-variant-numeric:tabular-nums;font-size:14px;
}
article th{background:var(--code-head);color:var(--fg-heading);font-weight:600;text-align:left;padding:10px 14px;border-bottom:1px solid var(--border)}
article td{padding:9px 14px;border-bottom:1px solid var(--border);vertical-align:top}
article th:first-child,article td:first-child{min-width:110px}
article tr:last-child td{border-bottom:0}
article tbody tr:nth-child(even) td{background:color-mix(in srgb,var(--bg) 42%,transparent)}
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
  grid-column:3;
  position:sticky;top:54px;z-index:10;max-height:calc(100vh - 54px);
  overflow-y:auto;padding:36px 20px 32px 8px;
}
:root[data-toc="hidden"] aside.toc{display:none}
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
  .layout{grid-template-columns:var(--col-side) minmax(0,1fr)}
  aside.toc{display:none}
}
@media(max-width:860px){
  .menu-btn{display:inline-flex}
  .breadcrumb,.search-trigger .kbd,.layout-trigger .l-text{display:none}
  .layout{grid-template-columns:minmax(0,1fr)}
  aside.sidebar{
    display:none;position:fixed;left:0;top:54px;width:296px;z-index:26;
    background:var(--sidebar);box-shadow:0 12px 32px rgba(0,0,0,.25);
  }
  aside.sidebar.open{display:block !important}
  main.reader-wrap{grid-column:1;padding:20px 18px 64px}
  .paper{padding:0}
  .doc-pager{grid-template-columns:1fr}
}
@media print{
  .topbar,.sidebar-backdrop,aside.sidebar,aside.toc,.back-top,.code-bar,.diagram-bar,.math-copy,.doc-pager,.theme-popover,.layout-popover,dialog{display:none !important}
  .layout{display:block !important}
  main.reader-wrap{padding:0 !important;background:#fff !important}
  .paper{max-width:100% !important}
  body{background:#fff !important;color:#111 !important}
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
    <button class="layout-trigger" id="layoutTrigger" type="button" aria-haspopup="true" aria-expanded="false" aria-label="版式与视图设置" title="版式与视图设置">{{SVG_LAYOUT}}<span class="l-text">版式</span></button>
    <div class="theme-wrap" id="themeWrap">
      <button class="theme-trigger" id="themeTrigger" type="button" aria-haspopup="true" aria-expanded="false" aria-label="切换配色主题">
        <span class="swatch-dot" aria-hidden="true"></span>
        <span id="themeLabel">和纸苔绿</span>
        <svg class="caret" width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M4 6l4 4 4-4"/></svg>
      </button>
    </div>
  </div>
  <div class="read-progress" id="readProgress"></div>
</header>

<div class="layout-popover" id="layoutPopover" role="dialog" aria-label="版式设置" hidden>
  <div class="tp-head">
    <span class="tp-title">阅读版式与专注视图</span>
    <button class="tp-auto" id="focusModeBtn" type="button">专注阅读</button>
  </div>
  <div class="lp-row">
    <span class="lp-label">正文宽度</span>
    <div class="lp-segs">
      <button class="lp-btn" type="button" data-lkey="width" data-lval="narrow">标准 840</button>
      <button class="lp-btn" type="button" data-lkey="width" data-lval="normal">宽幅 1020</button>
      <button class="lp-btn" type="button" data-lkey="width" data-lval="wide">全宽 100%</button>
    </div>
  </div>
  <div class="lp-row">
    <span class="lp-label">正文字号</span>
    <div class="lp-segs">
      <button class="lp-btn" type="button" data-lkey="font" data-lval="sm">紧凑 14.5</button>
      <button class="lp-btn" type="button" data-lkey="font" data-lval="md">默认 15.5</button>
      <button class="lp-btn" type="button" data-lkey="font" data-lval="lg">舒适 17</button>
    </div>
  </div>
  <div class="lp-row">
    <span class="lp-label">字体风格</span>
    <div class="lp-segs">
      <button class="lp-btn" type="button" data-lkey="family" data-lval="sans">现代无衬线</button>
      <button class="lp-btn" type="button" data-lkey="family" data-lval="serif">书卷衬线</button>
    </div>
  </div>
  <div class="lp-row">
    <span class="lp-label"><span>侧边栏开关</span><span class="kbd">[ / ]</span></span>
    <div class="lp-toggles">
      <button class="lp-toggle" id="toggleSidebarBtn" type="button"><span>左侧目录</span><span>显示</span></button>
      <button class="lp-toggle" id="toggleTocBtn" type="button"><span>右侧大纲</span><span>显示</span></button>
    </div>
  </div>
</div>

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

<dialog class="lightbox" id="lightboxDialog">
  <div class="lb-bar">
    <span class="lb-title" id="lbTitle">图表全屏预览</span>
    <div class="lb-controls">
      <button class="dg-btn" id="lbOutBtn" type="button">−</button>
      <button class="dg-btn" id="lbResetBtn" type="button">100%</button>
      <button class="dg-btn" id="lbInBtn" type="button">+</button>
      <button class="dg-btn" id="lbCloseBtn" type="button">关闭 ESC</button>
    </div>
  </div>
  <div class="lb-stage" id="lbStage">
    <div class="lb-content" id="lbContent"></div>
  </div>
</dialog>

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
    <span>快捷键 <span class="kbd">/</span> 或 <span class="kbd">Ctrl K</span> · 栏位 <span class="kbd">[</span> <span class="kbd">]</span></span>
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
    if ((document.documentElement.dataset.theme || 'auto') === 'auto') applyTheme('auto', false);
  });

  // Layout controls popover
  const layoutTrigger = document.getElementById('layoutTrigger');
  const layoutPopover = document.getElementById('layoutPopover');
  const focusModeBtn = document.getElementById('focusModeBtn');
  const toggleSidebarBtn = document.getElementById('toggleSidebarBtn');
  const toggleTocBtn = document.getElementById('toggleTocBtn');

  const layoutState = {
    width: document.documentElement.dataset.width || 'normal',
    font: document.documentElement.dataset.font || 'md',
    family: document.documentElement.dataset.family || 'sans',
    sidebar: document.documentElement.dataset.sidebar || 'open',
    toc: document.documentElement.dataset.toc || 'open'
  };
  function syncLayoutUI(persist) {
    document.documentElement.dataset.width = layoutState.width;
    document.documentElement.dataset.font = layoutState.font;
    document.documentElement.dataset.family = layoutState.family;
    document.documentElement.dataset.sidebar = layoutState.sidebar;
    document.documentElement.dataset.toc = layoutState.toc;
    if (persist) localStorage.setItem('kb-layout', JSON.stringify(layoutState));
    layoutPopover.querySelectorAll('[data-lkey]').forEach(btn => {
      btn.classList.toggle('active', layoutState[btn.dataset.lkey] === btn.dataset.lval);
    });
    const sideShown = layoutState.sidebar !== 'collapsed';
    const tocShown = layoutState.toc !== 'hidden';
    toggleSidebarBtn.classList.toggle('active', sideShown);
    toggleSidebarBtn.lastElementChild.textContent = sideShown ? '显示' : '隐藏';
    toggleTocBtn.classList.toggle('active', tocShown);
    toggleTocBtn.lastElementChild.textContent = tocShown ? '显示' : '隐藏';
    const isFocus = !sideShown && !tocShown;
    focusModeBtn.classList.toggle('active', isFocus);
    focusModeBtn.textContent = isFocus ? '退出专注' : '专注阅读';
  }
  syncLayoutUI(false);

  function closeThemePopover() {
    if (!themePopover.hidden) {
      themePopover.hidden = true;
      themeTrigger.setAttribute('aria-expanded', 'false');
    }
  }
  function closeLayoutPopover() {
    if (!layoutPopover.hidden) {
      layoutPopover.hidden = true;
      layoutTrigger.setAttribute('aria-expanded', 'false');
    }
  }
  themeTrigger.addEventListener('click', e => {
    e.stopPropagation();
    closeLayoutPopover();
    const open = themePopover.hidden;
    themePopover.hidden = !open;
    themeTrigger.setAttribute('aria-expanded', String(open));
  });
  layoutTrigger.addEventListener('click', e => {
    e.stopPropagation();
    closeThemePopover();
    const open = layoutPopover.hidden;
    layoutPopover.hidden = !open;
    layoutTrigger.setAttribute('aria-expanded', String(open));
  });
  themePopover.addEventListener('click', e => {
    e.stopPropagation();
    const btn = e.target.closest('[data-pick]');
    if (!btn) return;
    applyTheme(btn.dataset.pick, true);
    closeThemePopover();
  });
  layoutPopover.addEventListener('click', e => {
    e.stopPropagation();
    const seg = e.target.closest('[data-lkey]');
    if (seg) {
      layoutState[seg.dataset.lkey] = seg.dataset.lval;
      syncLayoutUI(true);
    }
  });
  toggleSidebarBtn.addEventListener('click', () => {
    layoutState.sidebar = layoutState.sidebar === 'collapsed' ? 'open' : 'collapsed';
    syncLayoutUI(true);
  });
  toggleTocBtn.addEventListener('click', () => {
    layoutState.toc = layoutState.toc === 'hidden' ? 'open' : 'hidden';
    syncLayoutUI(true);
  });
  focusModeBtn.addEventListener('click', () => {
    const enterFocus = !(layoutState.sidebar === 'collapsed' && layoutState.toc === 'hidden');
    layoutState.sidebar = enterFocus ? 'collapsed' : 'open';
    layoutState.toc = enterFocus ? 'hidden' : 'open';
    syncLayoutUI(true);
  });
  document.addEventListener('click', e => {
    if (!themeTrigger.contains(e.target) && !themePopover.contains(e.target)) closeThemePopover();
    if (!layoutTrigger.contains(e.target) && !layoutPopover.contains(e.target)) closeLayoutPopover();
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
      dirGroups.forEach((d, idx) => { d.style.display = ''; d.open = initialOpen[idx]; });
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

  // Wrap tables safely for horizontal scrolling
  document.querySelectorAll('article > table, .callout-body > table').forEach(tbl => {
    const wrap = document.createElement('div');
    wrap.className = 'table-wrap';
    tbl.replaceWith(wrap);
    wrap.appendChild(tbl);
  });

  // Offline syntax highlighter + code header bar
  const KW_SETS = {
    go: new Set(['package','import','func','return','if','else','for','range','switch','case','default','break','continue','type','struct','interface','map','chan','go','defer','select','var','const','true','false','nil']),
    c: new Set(['if','else','for','while','do','switch','case','default','return','break','continue','struct','enum','union','typedef','class','public','private','protected','const','static','virtual','override','auto','void','int','float','double','char','bool','true','false','nullptr','NULL','template','typename','namespace','using','include','size_t','uint32_t','uint64_t']),
    py: new Set(['def','class','return','if','elif','else','for','while','in','not','and','or','is','import','from','as','with','try','except','finally','raise','yield','async','await','lambda','pass','break','continue','True','False','None','self']),
    js: new Set(['function','return','if','else','for','while','of','in','switch','case','default','break','continue','const','let','var','class','extends','import','export','from','async','await','try','catch','finally','throw','new','typeof','true','false','null','undefined']),
    sh: new Set(['if','then','else','elif','fi','for','do','done','while','case','esac','in','function','return','export','local','echo','exit','cd','mkdir','rm','cp','mv','grep','curl','git','go','node','python']),
    sql: new Set(['SELECT','FROM','WHERE','INSERT','INTO','VALUES','UPDATE','SET','DELETE','CREATE','TABLE','VIRTUAL','USING','INDEX','IF','NOT','EXISTS','JOIN','LEFT','RIGHT','ON','AND','OR','ORDER','BY','GROUP','LIMIT','AS','DISTINCT','MATCH','NULL','DEFAULT','PRIMARY','KEY']),
    rust: new Set(['fn','let','mut','const','struct','enum','impl','trait','for','in','while','loop','if','else','match','return','use','pub','mod','crate','async','await','true','false','Some','None','Ok','Err'])
  };
  KW_SETS.cpp = KW_SETS.c; KW_SETS['c++'] = KW_SETS.c; KW_SETS.ts = KW_SETS.js; KW_SETS.tsx = KW_SETS.js; KW_SETS.jsx = KW_SETS.js;
  KW_SETS.python = KW_SETS.py; KW_SETS.bash = KW_SETS.sh; KW_SETS.zsh = KW_SETS.sh; KW_SETS.powershell = KW_SETS.sh; KW_SETS.ps1 = KW_SETS.sh;

  function highlightCode(codeEl, rawLang) {
    const lang = (rawLang || '').toLowerCase();
    const kws = KW_SETS[lang];
    const isStructured = lang === 'json' || lang === 'yaml' || lang === 'yml' || lang === 'diff';
    if (!kws && !isStructured) return;
    const text = codeEl.textContent || '';
    if (text.length > 60000) return;

    const frag = document.createDocumentFragment();
    const addTok = (cls, str) => {
      if (!cls) { frag.appendChild(document.createTextNode(str)); return; }
      const sp = document.createElement('span');
      sp.className = cls;
      sp.textContent = str;
      frag.appendChild(sp);
    };

    if (lang === 'diff') {
      text.split('\n').forEach((ln, idx, arr) => {
        const cls = ln.startsWith('+') && !ln.startsWith('+++') ? 'tok-add' : ln.startsWith('-') && !ln.startsWith('---') ? 'tok-del' : ln.startsWith('@@') ? 'tok-kw' : '';
        addTok(cls, ln + (idx < arr.length - 1 ? '\n' : ''));
      });
      codeEl.replaceChildren(frag);
      return;
    }

    const tokenRe = /(\/\/[^\n]*|\/\*[\s\S]*?\*\/|#[^\n]*|--[^\n]*|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|\x60(?:\\.|[^\x60\\])*\x60|\b\d+(?:\.\d+)?\b|\b[A-Za-z_][A-Za-z0-9_]*\b)/g;
    let last = 0, m;
    while ((m = tokenRe.exec(text)) !== null) {
      if (m.index > last) addTok('', text.slice(last, m.index));
      const t = m[0];
      let cls = '';
      if (t.startsWith('//') || t.startsWith('/*') || (t.startsWith('#') && !['c','cpp','c++'].includes(lang)) || (t.startsWith('--') && lang === 'sql')) {
        cls = 'tok-com';
      } else if (t.startsWith('"') || t.startsWith("'") || t.startsWith('\x60')) {
        cls = 'tok-str';
      } else if (/^\d/.test(t)) {
        cls = 'tok-num';
      } else if (kws && (kws.has(t) || (lang === 'sql' && kws.has(t.toUpperCase())))) {
        cls = 'tok-kw';
      } else if (/^[A-Z][A-Za-z0-9_]*$/.test(t) && t.length > 1) {
        cls = 'tok-type';
      } else if (text[tokenRe.lastIndex] === '(') {
        cls = 'tok-fn';
      }
      addTok(cls, t);
      last = tokenRe.lastIndex;
    }
    if (last < text.length) addTok('', text.slice(last));
    codeEl.replaceChildren(frag);
  }

  document.querySelectorAll('article pre').forEach(pre => {
    const codeEl = pre.querySelector('code');
    if (codeEl && (codeEl.classList.contains('language-mermaid') || codeEl.classList.contains('language-dot') || codeEl.classList.contains('language-graphviz') || codeEl.classList.contains('language-svg'))) return;
    let lang = 'text';
    if (codeEl) {
      const m = codeEl.className.match(/language-([a-zA-Z0-9_+-]+)/);
      if (m) lang = m[1];
      highlightCode(codeEl, lang);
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
      setTimeout(() => { btn.textContent = '复制'; btn.classList.remove('copied'); }, 1500);
    });
    bar.appendChild(langSpan);
    bar.appendChild(btn);
    pre.prepend(bar);
  });

  // Lightbox for Diagrams & Images
  const lbDlg = document.getElementById('lightboxDialog');
  const lbTitle = document.getElementById('lbTitle');
  const lbStage = document.getElementById('lbStage');
  const lbContent = document.getElementById('lbContent');
  const lbResetBtn = document.getElementById('lbResetBtn');
  let lbScale = 1, lbX = 0, lbY = 0, dragging = false, sx = 0, sy = 0;

  function applyLbTransform() {
    lbContent.style.transform = 'translate(' + lbX + 'px,' + lbY + 'px) scale(' + lbScale + ')';
    lbResetBtn.textContent = Math.round(lbScale * 100) + '%';
  }
  function openLightbox(node, titleText) {
    lbTitle.textContent = titleText || '全屏查看';
    lbContent.replaceChildren(node);
    lbScale = 1; lbX = 0; lbY = 0;
    applyLbTransform();
    if (!lbDlg.open) lbDlg.showModal();
  }
  window.__kbOpenLightboxSVG = (svgEl, label) => {
    const clone = svgEl.cloneNode(true);
    const vb = svgEl.viewBox && svgEl.viewBox.baseVal;
    const rect = svgEl.getBoundingClientRect();
    const nw = (vb && vb.width) ? vb.width : (rect.width || 640);
    const nh = (vb && vb.height) ? vb.height : (rect.height || 360);
    const fit = Math.min((window.innerWidth * 0.82) / nw, (window.innerHeight * 0.72) / nh, 2.8);
    const dw = Math.max(240, Math.round(nw * fit));
    const dh = Math.max(120, Math.round(nh * fit));
    clone.removeAttribute('style');
    clone.setAttribute('width', String(dw));
    clone.setAttribute('height', String(dh));
    clone.style.width = dw + 'px';
    clone.style.height = dh + 'px';
    clone.style.display = 'block';
    openLightbox(clone, label);
  };

  document.querySelectorAll('#article img').forEach(img => {
    img.addEventListener('click', () => {
      const clone = document.createElement('img');
      clone.src = img.src;
      clone.alt = img.alt || '';
      openLightbox(clone, img.alt || '图片预览');
    });
  });
  document.getElementById('lbOutBtn').addEventListener('click', () => { lbScale = Math.max(0.4, lbScale - 0.2); applyLbTransform(); });
  document.getElementById('lbInBtn').addEventListener('click', () => { lbScale = Math.min(4, lbScale + 0.2); applyLbTransform(); });
  lbResetBtn.addEventListener('click', () => { lbScale = 1; lbX = 0; lbY = 0; applyLbTransform(); });
  document.getElementById('lbCloseBtn').addEventListener('click', () => lbDlg.close());
  lbDlg.addEventListener('click', e => { if (e.target === lbDlg) lbDlg.close(); });
  lbStage.addEventListener('wheel', e => {
    e.preventDefault();
    lbScale = Math.min(4, Math.max(0.4, lbScale + (e.deltaY < 0 ? 0.12 : -0.12)));
    applyLbTransform();
  }, { passive: false });
  lbStage.addEventListener('mousedown', e => { dragging = true; sx = e.clientX - lbX; sy = e.clientY - lbY; lbStage.classList.add('dragging'); });
  window.addEventListener('mousemove', e => { if (!dragging) return; lbX = e.clientX - sx; lbY = e.clientY - sy; applyLbTransform(); });
  window.addEventListener('mouseup', () => { dragging = false; lbStage.classList.remove('dragging'); });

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

  // Ctrl+K / '/' Search Palette & '[' / ']' side panel shortcuts
  const dlg = document.getElementById('palDialog');
  const palInput = document.getElementById('palInput');
  const palRes = document.getElementById('palResults');
  let timer = null, selIdx = -1;

  function openPalette() {
    closeThemePopover();
    closeLayoutPopover();
    if (!dlg.open) dlg.showModal();
    palInput.focus();
    palInput.select();
  }
  document.getElementById('searchTrigger').addEventListener('click', openPalette);
  dlg.addEventListener('click', e => { if (e.target === dlg) dlg.close(); });
  document.addEventListener('keydown', e => {
    if (e.key === 'Escape') { closeThemePopover(); closeLayoutPopover(); }
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); openPalette(); return; }
    const typing = ['INPUT','TEXTAREA'].includes(document.activeElement.tagName);
    if (!typing && !dlg.open && !lbDlg.open) {
      if (e.key === '/') { e.preventDefault(); openPalette(); }
      else if (e.key === '[') { layoutState.sidebar = layoutState.sidebar === 'collapsed' ? 'open' : 'collapsed'; syncLayoutUI(true); }
      else if (e.key === ']') { layoutState.toc = layoutState.toc === 'hidden' ? 'open' : 'hidden'; syncLayoutUI(true); }
    }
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
{{EXTRA_SCRIPTS}}
</body>
</html>`
