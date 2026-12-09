package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFicusKBIntegrationAndExclusions(t *testing.T) {
	ficusWiki := `C:\Users\Administrator\Documents\ChatGPT\我的坚果云\Ficus-KB\wiki`
	if _, err := os.Stat(ficusWiki); err != nil {
		t.Skip("Ficus-KB not present")
	}

	cache := NewLRUCache(512)
	store, err := NewStore(ficusWiki, []string{"private", "diary", ".obsidian", ".git", ".llmwiki"}, cache)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer store.Close()

	if store.DocCount() < 60 {
		t.Fatalf("expected >=60 docs in Ficus-KB/wiki, got %d", store.DocCount())
	}

	h := buildHandler("Ficus-KB", store, cache)

	// Cold request -> MISS
	req1 := httptest.NewRequest("GET", "/llm/kv-cache-tiering-principles.md", nil)
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK || rec1.Header().Get("X-Cache") != "MISS" {
		t.Fatalf("unexpected cold response: code=%d cache=%s", rec1.Code, rec1.Header().Get("X-Cache"))
	}
	if !strings.Contains(rec1.Body.String(), "KV Cache") {
		t.Fatalf("missing expected content")
	}

	// Warm request -> HIT
	req2 := httptest.NewRequest("GET", "/llm/kv-cache-tiering-principles.md", nil)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK || rec2.Header().Get("X-Cache") != "HIT" {
		t.Fatalf("unexpected warm response: code=%d cache=%s", rec2.Code, rec2.Header().Get("X-Cache"))
	}

	// Chinese FTS5 trigram search
	hits, err := store.Search("链路", 10)
	if err != nil || len(hits) == 0 {
		t.Fatalf("expected Chinese short search hits, got %d err=%v", len(hits), err)
	}
	hits3, err := store.Search("显存装不下", 10)
	if err != nil || len(hits3) == 0 {
		t.Fatalf("expected Chinese FTS5 trigram search hits, got %d err=%v", len(hits3), err)
	}

	// Static HTML asset inside nested sub-wiki
	reqAsset := httptest.NewRequest("GET", "/llm/llamacpp-research/llamacpp-parameters-handbook.zh-CN.html", nil)
	recAsset := httptest.NewRecorder()
	h.ServeHTTP(recAsset, reqAsset)
	if recAsset.Code != http.StatusOK {
		t.Fatalf("expected 200 for static html asset, got %d", recAsset.Code)
	}
}

func TestExcludedDirsAndHotReload(t *testing.T) {
	tmp := t.TempDir()
	_ = os.MkdirAll(filepath.Join(tmp, "private"), 0o755)
	_ = os.MkdirAll(filepath.Join(tmp, "diary"), 0o755)
	_ = os.MkdirAll(filepath.Join(tmp, "_archive"), 0o755)
	_ = os.MkdirAll(filepath.Join(tmp, "specs", "_wip"), 0o755)
	_ = os.WriteFile(filepath.Join(tmp, "private", "secret.md"), []byte("# Secret"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "diary", "2026.md"), []byte("# Diary"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "_root_draft.md"), []byte("# RootDraft"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "_archive", "old.md"), []byte("# OldArchive"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "specs", "_hidden.md"), []byte("# HiddenSpec"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "specs", "_asset.txt"), []byte("hidden asset"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "specs", "_wip", "note.md"), []byte("# WipNote"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "specs", "a.md"), []byte("---\ntitle: Alpha\n---\n\nSee [[b]]."), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "specs", "b.md"), []byte("---\ntitle: Beta\n---\n\nBeta body."), 0o644)

	cache := NewLRUCache(64)
	store, err := NewStore(tmp, []string{"private", "diary"}, cache)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if store.DocCount() != 2 {
		t.Fatalf("expected 2 docs (private/diary excluded), got %d", store.DocCount())
	}

	h := buildHandler("Test", store, cache)
	for _, blocked := range []string{"/private/secret.md", "/_root_draft.md", "/_archive/old.md", "/specs/_hidden.md", "/specs/_asset.txt", "/specs/_wip/note.md", "/specs/_wip/"} {
		recPriv := httptest.NewRecorder()
		h.ServeHTTP(recPriv, httptest.NewRequest("GET", blocked, nil))
		if recPriv.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for %s, got %d", blocked, recPriv.Code)
		}
	}

	recPage := httptest.NewRecorder()
	h.ServeHTTP(recPage, httptest.NewRequest("GET", "/specs/a.md", nil))
	body := recPage.Body.String()
	if !strings.Contains(body, `href="/specs/b.md"`) {
		t.Fatalf("expected wikilink resolved to /specs/b.md, got: %s", body)
	}
	for _, themeID := range []string{"washi", "porcelain", "sepia", "obsidian", "midnight", "plum"} {
		if !strings.Contains(body, `data-pick="`+themeID+`"`) {
			t.Fatalf("missing theme preset %s in page", themeID)
		}
	}
	if !strings.Contains(body, "下一篇") || !strings.Contains(body, "Beta") {
		t.Fatalf("expected next-page pager on a.md")
	}

	recDir := httptest.NewRecorder()
	h.ServeHTTP(recDir, httptest.NewRequest("GET", "/specs/", nil))
	dirBody := recDir.Body.String()
	if recDir.Code != http.StatusOK || !strings.Contains(dirBody, "doc-grid") {
		t.Fatalf("expected styled directory grid on /specs/, got code=%d", recDir.Code)
	}
	if strings.Contains(dirBody, "_hidden") || strings.Contains(dirBody, "_wip") || strings.Contains(dirBody, "_asset") {
		t.Fatalf("expected _-prefixed entries omitted from /specs/ listing")
	}

	recBacklink := httptest.NewRecorder()
	h.ServeHTTP(recBacklink, httptest.NewRequest("GET", "/specs/b.md", nil))
	if !strings.Contains(recBacklink.Body.String(), "引用本文的页面") || !strings.Contains(recBacklink.Body.String(), "Alpha") {
		t.Fatalf("expected backlink to Alpha on b.md")
	}
}

func TestRichMarkdownMathCalloutsFootnotesAndLayout(t *testing.T) {
	tmp := t.TempDir()
	doc := `---
title: Math & Diagrams
---

# Math & Diagrams

Complexity is **$O(1)$** and indexed term is $a_i + b_j$, while cost is $100 and code ` + "`$HOME`" + `.

$$
E = mc^2
$$

` + "```math" + `
\sum_{i=1}^n x_i
` + "```" + `

` + "```mermaid" + `
flowchart LR
    A --> B
` + "```" + `

> [!TIP] 提示标题
> 第一行内容

> [!WARNING]- 折叠警告
> 第二行内容

Ref footnote[^1].

[^1]: 脚注内容
`
	_ = os.WriteFile(filepath.Join(tmp, "rich.md"), []byte(doc), 0o644)

	cache := NewLRUCache(32)
	store, err := NewStore(tmp, nil, cache)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	h := buildHandler("RichTest", store, cache)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/rich.md", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	body := rec.Body.String()

	checks := []string{
		`class="math-inline" data-math="O(1)"`,
		`class="math-inline" data-math="a_i + b_j"`,
		`cost is $100`,
		`<code>$HOME</code>`,
		`class="math-block" data-math="E = mc^2"`,
		`class="math-block" data-math="\sum_{i=1}^n x_i"`,
		`katex.min.css`,
		`class="language-mermaid"`,
		`mermaid.esm.min.mjs`,
		`class="callout callout-tip"`,
		`提示标题`,
		`<details class="callout callout-warning">`,
		`class="footnotes"`,
		`脚注内容`,
		`id="layoutTrigger"`,
		`id="layoutPopover"`,
		`id="lightboxDialog"`,
	}
	for _, want := range checks {
		if !strings.Contains(body, want) {
			t.Fatalf("missing expected output %q", want)
		}
	}
}

func BenchmarkWarmCacheHit(b *testing.B) {
	tmp := b.TempDir()
	_ = os.MkdirAll(filepath.Join(tmp, "wiki"), 0o755)
	for i := 0; i < 1000; i++ {
		p := filepath.Join(tmp, "wiki", fmt.Sprintf("doc-%04d.md", i))
		_ = os.WriteFile(p, []byte(fmt.Sprintf("---\ntitle: Doc %d\n---\n\n# Doc %d\n\nContent paragraph.\n", i, i)), 0o644)
	}
	cache := NewLRUCache(2048)
	store, err := NewStore(tmp, nil, cache)
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	h := buildHandler("Bench", store, cache)

	// Warm up
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/wiki/doc-0042.md", nil))

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/wiki/doc-0042.md", nil))
	}
}
