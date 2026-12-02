package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
	_ "modernc.org/sqlite"
)

type DocMeta struct {
	RelPath     string
	Title       string
	Type        string
	Description string
	Tags        []string
	OutRawLinks []string
	ModTime     int64
	Size        int64
}

type TreeNode struct {
	Name     string
	RelPath  string
	IsDir    bool
	Title    string
	Count    int
	Children []*TreeNode
}

type SearchHit struct {
	RelPath     string `json:"relPath"`
	Title       string `json:"title"`
	Type        string `json:"type,omitempty"`
	Description string `json:"description,omitempty"`
	Snippet     string `json:"snippet,omitempty"`
}

type Store struct {
	root     string
	excludes map[string]bool
	cache    *LRUCache

	mu        sync.RWMutex
	docs      map[string]*DocMeta
	bySlug    map[string][]string
	backlinks map[string][]*DocMeta
	tree      *TreeNode

	dbMu sync.Mutex
	db   *sql.DB
}

func NewStore(root string, excludes []string, cache *LRUCache) (*Store, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err == nil {
		absRoot = realRoot
	}

	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE VIRTUAL TABLE docs_fts USING fts5(rel_path UNINDEXED, title, summary, tags, body, tokenize='trigram')`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create fts5 table: %w", err)
	}

	excMap := make(map[string]bool, len(excludes))
	for _, e := range excludes {
		e = strings.Trim(strings.ToLower(strings.TrimSpace(e)), "/\\")
		if e != "" {
			excMap[e] = true
		}
	}

	s := &Store{
		root:     absRoot,
		excludes: excMap,
		cache:    cache,
		docs:     make(map[string]*DocMeta),
		bySlug:   make(map[string][]string),
		db:       db,
	}
	if _, _, err := s.Refresh(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) Root() string {
	return s.root
}

func (s *Store) IsExcludedRel(relPosix string) bool {
	parts := strings.Split(relPosix, "/")
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") || s.excludes[strings.ToLower(part)] {
			return true
		}
	}
	return false
}

func (s *Store) ConfinePath(relPosix string) (string, string, bool) {
	clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(relPosix, "\\", "/")), "/")
	if clean == "" || clean == "." {
		return s.root, "", true
	}
	if s.IsExcludedRel(clean) {
		return "", "", false
	}
	joined := filepath.Join(s.root, filepath.FromSlash(clean))
	rel, err := filepath.Rel(s.root, joined)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", false
	}
	if realTarget, err := filepath.EvalSymlinks(joined); err == nil {
		realRel, relErr := filepath.Rel(s.root, realTarget)
		if relErr != nil || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) {
			return "", "", false
		}
	}
	return joined, clean, true
}

func (s *Store) Refresh() (addedOrUpdated int, removed int, err error) {
	seen := make(map[string]fs.FileInfo)
	err = filepath.WalkDir(s.root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if p == s.root {
			return nil
		}
		rel, err := filepath.Rel(s.root, p)
		if err != nil {
			return nil
		}
		relPosix := filepath.ToSlash(rel)
		if s.IsExcludedRel(relPosix) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".md") {
			info, err := d.Info()
			if err == nil {
				seen[relPosix] = info
			}
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}

	s.mu.RLock()
	var toUpdate []string
	for rel, info := range seen {
		old, ok := s.docs[rel]
		if !ok || old.ModTime != info.ModTime().UnixNano() || old.Size != info.Size() {
			toUpdate = append(toUpdate, rel)
		}
	}
	var toDelete []string
	for rel := range s.docs {
		if _, ok := seen[rel]; !ok {
			toDelete = append(toDelete, rel)
		}
	}
	s.mu.RUnlock()

	if len(toUpdate) == 0 && len(toDelete) == 0 {
		return 0, 0, nil
	}

	type parsedDoc struct {
		meta *DocMeta
		body string
	}
	parsed := make([]parsedDoc, 0, len(toUpdate))
	for _, rel := range toUpdate {
		raw, err := os.ReadFile(filepath.Join(s.root, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		info := seen[rel]
		fm, body := parseFrontmatter(raw)
		title := strings.TrimSpace(fm.Title)
		if title == "" {
			title = strings.TrimSuffix(path.Base(rel), path.Ext(rel))
		}
		desc := strings.TrimSpace(fm.Description)
		if desc == "" {
			desc = strings.TrimSpace(fm.Summary)
		}
		parsed = append(parsed, parsedDoc{
			meta: &DocMeta{
				RelPath:     rel,
				Title:       title,
				Type:        strings.TrimSpace(fm.Type),
				Description: desc,
				Tags:        fm.Tags,
				OutRawLinks: extractRawTargets(body),
				ModTime:     info.ModTime().UnixNano(),
				Size:        info.Size(),
			},
			body: string(body),
		})
	}

	s.dbMu.Lock()
	tx, err := s.db.Begin()
	if err == nil {
		delStmt, _ := tx.Prepare(`DELETE FROM docs_fts WHERE rel_path = ?`)
		insStmt, _ := tx.Prepare(`INSERT INTO docs_fts (rel_path, title, summary, tags, body) VALUES (?, ?, ?, ?, ?)`)
		for _, rel := range toDelete {
			_, _ = delStmt.Exec(rel)
		}
		for _, pd := range parsed {
			_, _ = delStmt.Exec(pd.meta.RelPath)
			_, _ = insStmt.Exec(pd.meta.RelPath, pd.meta.Title, pd.meta.Description, strings.Join(pd.meta.Tags, " "), pd.body)
		}
		_ = delStmt.Close()
		_ = insStmt.Close()
		_ = tx.Commit()
	}
	s.dbMu.Unlock()

	s.mu.Lock()
	for _, rel := range toDelete {
		delete(s.docs, rel)
		s.cache.Invalidate(rel)
	}
	for _, pd := range parsed {
		s.docs[pd.meta.RelPath] = pd.meta
		s.cache.Invalidate(pd.meta.RelPath)
	}
	s.rebuildLookupsLocked()
	s.mu.Unlock()

	return len(parsed), len(toDelete), nil
}

func (s *Store) rebuildLookupsLocked() {
	bySlug := make(map[string][]string, len(s.docs))
	rootNode := &TreeNode{Name: filepath.Base(s.root), IsDir: true}
	dirMap := map[string]*TreeNode{"": rootNode}

	ensureDir := func(dirPosix string) *TreeNode {
		if dirPosix == "." || dirPosix == "" {
			return rootNode
		}
		if n, ok := dirMap[dirPosix]; ok {
			return n
		}
		parts := strings.Split(dirPosix, "/")
		curPath := ""
		parent := rootNode
		for _, part := range parts {
			if curPath == "" {
				curPath = part
			} else {
				curPath = curPath + "/" + part
			}
			n, ok := dirMap[curPath]
			if !ok {
				n = &TreeNode{Name: part, RelPath: curPath, IsDir: true}
				dirMap[curPath] = n
				parent.Children = append(parent.Children, n)
			}
			parent = n
		}
		return parent
	}

	rels := make([]string, 0, len(s.docs))
	for rel := range s.docs {
		rels = append(rels, rel)
	}
	sort.Strings(rels)

	for _, rel := range rels {
		doc := s.docs[rel]
		stem := strings.ToLower(strings.TrimSuffix(path.Base(rel), path.Ext(rel)))
		bySlug[stem] = append(bySlug[stem], rel)

		dir := path.Dir(rel)
		if dir == "." {
			dir = ""
		}
		parent := ensureDir(dir)
		parent.Children = append(parent.Children, &TreeNode{
			Name:    path.Base(rel),
			RelPath: rel,
			IsDir:   false,
			Title:   doc.Title,
		})
	}

	var sortTree func(*TreeNode) int
	sortTree = func(n *TreeNode) int {
		sort.Slice(n.Children, func(i, j int) bool {
			a, b := n.Children[i], n.Children[j]
			// Always put index.md / README.md at the top of every folder (above subdirs)
			aIdx := !a.IsDir && (strings.EqualFold(a.Name, "index.md") || strings.EqualFold(a.Name, "readme.md"))
			bIdx := !b.IsDir && (strings.EqualFold(b.Name, "index.md") || strings.EqualFold(b.Name, "readme.md"))
			if aIdx != bIdx {
				return aIdx
			}
			if a.IsDir != b.IsDir {
				return a.IsDir
			}
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		})
		total := 0
		for _, ch := range n.Children {
			if ch.IsDir {
				total += sortTree(ch)
			} else {
				total++
			}
		}
		n.Count = total
		return total
	}
	sortTree(rootNode)

	s.bySlug = bySlug
	s.tree = rootNode

	// Compute incoming backlinks across docs
	bl := make(map[string][]*DocMeta)
	seenEdge := make(map[string]map[string]bool)
	for _, rel := range rels {
		src := s.docs[rel]
		curDir := path.Dir(rel)
		if curDir == "." {
			curDir = ""
		}
		for _, rawTgt := range src.OutRawLinks {
			href, ok := s.resolveWikilinkLocked(curDir, rawTgt)
			if !ok || strings.HasPrefix(href, "#") {
				continue
			}
			tgtRel := strings.TrimPrefix(strings.SplitN(href, "#", 2)[0], "/")
			if tgtRel == rel {
				continue
			}
			if _, exists := s.docs[tgtRel]; !exists {
				continue
			}
			if seenEdge[tgtRel] == nil {
				seenEdge[tgtRel] = make(map[string]bool)
			}
			if !seenEdge[tgtRel][rel] {
				seenEdge[tgtRel][rel] = true
				bl[tgtRel] = append(bl[tgtRel], src)
			}
		}
	}
	s.backlinks = bl
}

func (s *Store) Backlinks(relPosix string) []*DocMeta {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.backlinks[relPosix]
}

func (s *Store) DocCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.docs)
}

func (s *Store) GetDoc(relPosix string) (*DocMeta, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.docs[relPosix]
	return d, ok
}

func (s *Store) Tree() *TreeNode {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tree
}

func (s *Store) DirNode(relPosix string) *TreeNode {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.tree == nil {
		return nil
	}
	clean := strings.Trim(strings.TrimPrefix(relPosix, "/"), "/")
	if clean == "" || clean == "." {
		return s.tree
	}
	cur := s.tree
	for _, part := range strings.Split(clean, "/") {
		var found *TreeNode
		for _, ch := range cur.Children {
			if ch.IsDir && ch.Name == part {
				found = ch
				break
			}
		}
		if found == nil {
			return nil
		}
		cur = found
	}
	return cur
}

func (s *Store) Neighbors(relPosix string) (prev, next *DocMeta) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.tree == nil {
		return nil, nil
	}
	var ordered []string
	var walk func(*TreeNode)
	walk = func(n *TreeNode) {
		for _, ch := range n.Children {
			if ch.IsDir {
				walk(ch)
			} else {
				ordered = append(ordered, ch.RelPath)
			}
		}
	}
	walk(s.tree)
	for i, r := range ordered {
		if r == relPosix {
			if i > 0 {
				prev = s.docs[ordered[i-1]]
			}
			if i+1 < len(ordered) {
				next = s.docs[ordered[i+1]]
			}
			break
		}
	}
	return prev, next
}

func (s *Store) ResolveWikilink(currentDir, rawTarget string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.resolveWikilinkLocked(currentDir, rawTarget)
}

func (s *Store) resolveWikilinkLocked(currentDir, rawTarget string) (string, bool) {
	target := strings.TrimSpace(rawTarget)
	if target == "" {
		return "", false
	}
	base := target
	anchor := ""
	if idx := strings.Index(target, "#"); idx >= 0 {
		base = strings.TrimSpace(target[:idx])
		anchor = "#" + strings.TrimSpace(target[idx+1:])
	}
	if base == "" {
		return anchor, true
	}

	candidates := []string{base}
	if !strings.HasSuffix(strings.ToLower(base), ".md") {
		candidates = append(candidates, base+".md")
	}
	// 1. Relative to current directory
	if currentDir != "" && currentDir != "." {
		for _, c := range candidates {
			rel := strings.TrimPrefix(path.Clean("/"+currentDir+"/"+c), "/")
			if _, ok := s.docs[rel]; ok {
				return "/" + rel + anchor, true
			}
		}
	}
	// 2. Root-relative path
	for _, c := range candidates {
		rel := strings.TrimPrefix(path.Clean("/"+c), "/")
		if _, ok := s.docs[rel]; ok {
			return "/" + rel + anchor, true
		}
	}
	// 3. Basename slug lookup
	stem := strings.ToLower(strings.TrimSuffix(path.Base(base), path.Ext(base)))
	if matches := s.bySlug[stem]; len(matches) > 0 {
		if len(matches) > 1 && currentDir != "" {
			for _, m := range matches {
				if strings.HasPrefix(m, currentDir+"/") {
					return "/" + m + anchor, true
				}
			}
		}
		return "/" + matches[0] + anchor, true
	}
	return "", false
}

func (s *Store) Search(query string, limit int) ([]SearchHit, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}

	s.dbMu.Lock()
	defer s.dbMu.Unlock()

	var rows *sql.Rows
	var err error

	// FTS5 trigram requires >= 3 runes per token; use LIKE fallback for short terms
	useFTS := len([]rune(q)) >= 3
	if useFTS {
		// Quote each whitespace token as a trigram phrase to avoid FTS5 syntax errors on -, /, .
		tokens := strings.Fields(q)
		quoted := make([]string, 0, len(tokens))
		for _, t := range tokens {
			if len([]rune(t)) >= 3 {
				quoted = append(quoted, `"`+strings.ReplaceAll(t, `"`, `""`)+`"`)
			}
		}
		if len(quoted) > 0 {
			matchExpr := strings.Join(quoted, " AND ")
			rows, err = s.db.Query(
				`SELECT rel_path, title, summary, snippet(docs_fts, 4, '<mark>', '</mark>', '...', 24)
				 FROM docs_fts WHERE docs_fts MATCH ? ORDER BY bm25(docs_fts, 8.0, 4.0, 2.0, 1.0) LIMIT ?`,
				matchExpr, limit,
			)
		} else {
			useFTS = false
		}
	}
	if !useFTS || err != nil {
		if rows != nil {
			_ = rows.Close()
		}
		pat := "%" + q + "%"
		rows, err = s.db.Query(
			`SELECT rel_path, title, summary, substr(body, 1, 180)
			 FROM docs_fts WHERE title LIKE ? OR summary LIKE ? OR tags LIKE ? OR body LIKE ? LIMIT ?`,
			pat, pat, pat, pat, limit,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var hits []SearchHit
	s.mu.RLock()
	for rows.Next() {
		var h SearchHit
		if scanErr := rows.Scan(&h.RelPath, &h.Title, &h.Description, &h.Snippet); scanErr != nil {
			continue
		}
		if d, ok := s.docs[h.RelPath]; ok {
			h.Type = d.Type
		}
		hits = append(hits, h)
	}
	s.mu.RUnlock()
	return hits, nil
}

type frontmatterData struct {
	Type        string   `yaml:"type"`
	Title       string   `yaml:"title"`
	Description string   `yaml:"description"`
	Summary     string   `yaml:"summary"`
	Tags        []string `yaml:"tags"`
}

func parseFrontmatter(raw []byte) (frontmatterData, []byte) {
	var fm frontmatterData
	norm := bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	if !bytes.HasPrefix(norm, []byte("---\n")) {
		return fm, raw
	}
	rest := norm[4:]
	end := bytes.Index(rest, []byte("\n---\n"))
	bodyOffset := 5
	if end < 0 {
		if bytes.HasSuffix(rest, []byte("\n---")) {
			end = len(rest) - 4
			bodyOffset = 4
		} else {
			return fm, raw
		}
	}
	yamlBlock := rest[:end]
	_ = yaml.Unmarshal(yamlBlock, &fm)
	return fm, rest[end+bodyOffset:]
}

func extractRawTargets(body []byte) []string {
	var targets []string
	for _, m := range wikiLinkRe.FindAllSubmatch(body, -1) {
		inner := string(m[1])
		if bar := strings.IndexByte(inner, '|'); bar >= 0 {
			inner = inner[:bar]
		}
		if t := strings.TrimSpace(inner); t != "" {
			targets = append(targets, t)
		}
	}
	for _, m := range mdLinkRe.FindAllSubmatch(body, -1) {
		prefix, href := string(m[1]), string(m[2])
		if strings.HasPrefix(prefix, "!") || strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") ||
			strings.HasPrefix(href, "mailto:") || strings.HasPrefix(href, "#") || strings.HasPrefix(href, "/") {
			continue
		}
		if strings.HasSuffix(strings.ToLower(strings.SplitN(href, "#", 2)[0]), ".md") {
			targets = append(targets, href)
		}
	}
	return targets
}
