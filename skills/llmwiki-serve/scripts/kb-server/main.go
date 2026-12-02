package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type strList []string

func (s *strList) String() string { return strings.Join(*s, ",") }
func (s *strList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func buildHandler(siteTitle string, store *Store, cache *LRUCache) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		entries, hits, misses := cache.Stats()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":       "ok",
			"docs":         store.DocCount(),
			"cacheEntries": entries,
			"cacheHits":    hits,
			"cacheMisses":  misses,
		})
	})

	mux.HandleFunc("/api/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		hits, err := store.Search(q, 30)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"query": q, "count": len(hits), "hits": hits})
	})

	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		hits, err := store.Search(q, 50)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(renderSearchPage(siteTitle, q, hits, store.Tree(), store.DocCount()))
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqPath := strings.TrimPrefix(r.URL.Path, "/")
		abs, rel, ok := store.ConfinePath(reqPath)
		if !ok {
			http.NotFound(w, r)
			return
		}
		info, err := os.Stat(abs)
		if err != nil {
			http.NotFound(w, r)
			return
		}

		// Directory -> try index.md or README.md
		if info.IsDir() {
			for _, candidate := range []string{"index.md", "README.md"} {
				candRel := candidate
				if rel != "" {
					candRel = rel + "/" + candidate
				}
				candAbs := filepath.Join(abs, candidate)
				if cinfo, cerr := os.Stat(candAbs); cerr == nil && !cinfo.IsDir() {
					abs, rel, info = candAbs, candRel, cinfo
					break
				}
			}
		}

		if info.IsDir() {
			entries, _ := os.ReadDir(abs)
			var list strings.Builder
			list.WriteString(fmt.Sprintf("<h1>/%s</h1><ul>", rel))
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".") || store.IsExcludedRel(strings.TrimPrefix(rel+"/"+e.Name(), "/")) {
					continue
				}
				suffix := ""
				if e.IsDir() {
					suffix = "/"
				}
				href := "/" + strings.TrimPrefix(rel+"/"+e.Name()+suffix, "/")
				list.WriteString(fmt.Sprintf(`<li><a href="%s">%s%s</a></li>`, href, e.Name(), suffix))
			}
			list.WriteString("</ul>")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(renderShell(siteTitle, nil, false, list.String(), store.Tree(), nil, store.DocCount(), false))
			return
		}

		if !strings.EqualFold(filepath.Ext(abs), ".md") {
			http.ServeFile(w, r, abs)
			return
		}

		mod := info.ModTime().UnixNano()
		sz := info.Size()
		if cached, hit := cache.Get(rel, mod, sz); hit {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("X-Cache", "HIT")
			w.Header().Set("X-Render-Us", strconv.FormatInt(time.Since(start).Microseconds(), 10))
			_, _ = w.Write(cached)
			return
		}

		raw, err := os.ReadFile(abs)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		doc, ok := store.GetDoc(rel)
		if !ok {
			_, _, _ = store.Refresh()
			doc, _ = store.GetDoc(rel)
			if doc == nil {
				doc = &DocMeta{RelPath: rel, Title: filepath.Base(rel), ModTime: mod, Size: sz}
			}
		}
		pageHTML, err := RenderMarkdownPage(siteTitle, doc, raw, store)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		cache.Set(rel, CacheEntry{HTML: pageHTML, ModTime: mod, Size: sz})
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Cache", "MISS")
		w.Header().Set("X-Render-Us", strconv.FormatInt(time.Since(start).Microseconds(), 10))
		_, _ = w.Write(pageHTML)
	})

	return mux
}

func main() {
	root := flag.String("root", ".", "Knowledge base root directory")
	addr := flag.String("addr", "127.0.0.1:8787", "Listen address")
	cacheSize := flag.Int("cache-size", 2048, "Max rendered pages in LRU memory cache")
	scanInterval := flag.Duration("scan-interval", 5*time.Second, "Background incremental refresh interval (0 to disable)")
	title := flag.String("title", "", "Site title override")
	var excludes strList
	flag.Var(&excludes, "exclude", "Directory/prefix to exclude (repeatable)")
	flag.Parse()

	if len(excludes) == 0 {
		excludes = []string{"private", "diary", ".obsidian", ".git", ".llmwiki", "node_modules"}
	}

	t0 := time.Now()
	cache := NewLRUCache(*cacheSize)
	store, err := NewStore(*root, excludes, cache)
	if err != nil {
		log.Fatalf("init failed: %v", err)
	}
	defer store.Close()

	siteTitle := *title
	if siteTitle == "" {
		siteTitle = filepath.Base(store.Root())
	}
	log.Printf("indexed %d markdown docs under %s in %v", store.DocCount(), store.Root(), time.Since(t0).Round(time.Millisecond))

	if *scanInterval > 0 {
		go func() {
			ticker := time.NewTicker(*scanInterval)
			defer ticker.Stop()
			for range ticker.C {
				upd, del, err := store.Refresh()
				if err == nil && (upd > 0 || del > 0) {
					log.Printf("incremental refresh: %d updated, %d removed", upd, del)
				}
			}
		}()
	}

	log.Printf("listening on http://%s", *addr)
	if err := http.ListenAndServe(*addr, buildHandler(siteTitle, store, cache)); err != nil {
		log.Fatal(err)
	}
}
