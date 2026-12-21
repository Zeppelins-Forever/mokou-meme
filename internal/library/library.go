// Package library is mokou's core: it joins files on disk, metadata layers,
// the search index, vectors and pick history, and performs every edit.
package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"mokou-meme/internal/config"
	"mokou-meme/internal/db"
	"mokou-meme/internal/scan"
	"mokou-meme/internal/search"
	"mokou-meme/internal/store"
)

// Embedder turns a search query into a vector. It is optional.
type Embedder interface {
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
}

type Library struct {
	Cfg   *config.Config
	Store *store.Store
	DB    *sql.DB
	Picks *Picks

	scanner *scan.Scanner

	mu      sync.RWMutex
	memes   map[string]*Meme
	index   *search.Index
	vectors map[string][]float32
	folders *FolderNode
	orphans []string
	version int64

	embedder Embedder
	qcache   *lru
	reloadMu sync.Mutex
	editMu   sync.Mutex // serializes read-modify-write of user.json
}

// Open loads the library rooted at cfg.Root.
func Open(cfg *config.Config) (*Library, error) {
	if err := cfg.EnsureDirs(); err != nil {
		return nil, err
	}
	d, err := db.Open(cfg.CacheDir())
	if err != nil {
		return nil, err
	}
	picks, err := LoadPicks(cfg.HistoryDir())
	if err != nil {
		return nil, err
	}
	l := &Library{
		Cfg:     cfg,
		Store:   store.New(cfg.MetaDir()),
		DB:      d,
		Picks:   picks,
		scanner: &scan.Scanner{Root: cfg.LibraryDir(), DB: d},
		qcache:  newLRU(256),
	}
	if err := l.Reload(); err != nil {
		d.Close()
		return nil, err
	}
	return l, nil
}

func (l *Library) Close() error { return l.DB.Close() }

func (l *Library) SetEmbedder(e Embedder) { l.embedder = e }

// Reload rescans the library folder, re-reads all metadata and rebuilds the index.
func (l *Library) Reload() error {
	l.reloadMu.Lock()
	defer l.reloadMu.Unlock()
	files, err := l.scanner.Scan()
	if err != nil {
		return err
	}
	byMD5 := map[string]*Meme{}
	for _, f := range files {
		m := byMD5[f.MD5]
		if m == nil {
			m = &Meme{MD5: f.MD5}
			byMD5[f.MD5] = m
		}
		m.Files = append(m.Files, f)
	}
	for _, m := range byMD5 {
		// Put files outside _inbox and _trash first so the primary location is the "real" one.
		sort.SliceStable(m.Files, func(i, j int) bool {
			return !isSystem(m.Files[i].Folder()) && isSystem(m.Files[j].Folder())
		})
		if err := l.loadMeta(m); err != nil {
			log.Printf("metadata for %s: %v", m.MD5, err)
		}
	}
	all, err := l.Store.All()
	if err != nil {
		return err
	}
	var orphans []string
	for _, h := range all {
		if byMD5[h] == nil {
			orphans = append(orphans, h)
		}
	}
	vecs, err := l.loadVectors()
	if err != nil {
		return err
	}
	l.mu.Lock()
	l.memes = byMD5
	l.vectors = vecs
	l.orphans = orphans
	l.rebuildLocked()
	l.mu.Unlock()
	return nil
}

func isSystem(folder string) bool {
	return strings.HasPrefix(folder, "_")
}

func (l *Library) loadMeta(m *Meme) error {
	var errs []error
	var err error
	if m.Source, err = l.Store.ReadSource(m.MD5); err != nil {
		errs = append(errs, err)
	}
	if m.AI, err = l.Store.ReadAI(m.MD5); err != nil {
		errs = append(errs, err)
	}
	if m.User, err = l.Store.ReadUser(m.MD5); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (l *Library) loadVectors() (map[string][]float32, error) {
	out := map[string][]float32{}
	rows, err := l.DB.Query(`SELECT md5, vec FROM embeddings WHERE model = ?`, l.Cfg.AI.EmbedModel)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m string
		var b []byte
		if err := rows.Scan(&m, &b); err != nil {
			return nil, err
		}
		out[m] = db.DecodeVec(b)
	}
	return out, rows.Err()
}

// rebuildLocked rebuilds the index and folder tree. Caller holds l.mu.
func (l *Library) rebuildLocked() {
	docs := make([]*search.Doc, 0, len(l.memes))
	for _, m := range l.memes {
		d := m.doc()
		d.Uses, d.LastUsed = l.Picks.Uses(m.MD5)
		docs = append(docs, d)
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].Key < docs[j].Key })
	l.index = search.Build(docs, l.Cfg.Search.Weights)
	l.folders = buildFolders(l.memes)
	l.version++
}

// Refresh re-reads one meme's metadata and rebuilds the index.
func (l *Library) Refresh(md5s ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, h := range md5s {
		if m := l.memes[h]; m != nil {
			// Swap in a fresh object; handlers may still be reading the old one.
			nm := &Meme{MD5: m.MD5, Files: m.Files}
			if err := l.loadMeta(nm); err != nil {
				log.Printf("refresh %s: %v", h, err)
			}
			l.memes[h] = nm
		}
	}
	l.rebuildLocked()
}

// ReloadVectors re-reads embeddings from the cache.
func (l *Library) ReloadVectors() error {
	v, err := l.loadVectors()
	if err != nil {
		return err
	}
	l.mu.Lock()
	l.vectors = v
	l.mu.Unlock()
	return nil
}

func (l *Library) Get(md5 string) *Meme {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.memes[md5]
}

// All returns every meme, sorted by hash.
func (l *Library) All() []*Meme {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]*Meme, 0, len(l.memes))
	for _, m := range l.memes {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].MD5 < out[j].MD5 })
	return out
}

func (l *Library) Count() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.memes)
}

func (l *Library) Version() int64 {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.version
}

func (l *Library) Orphans() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return append([]string(nil), l.orphans...)
}

func (l *Library) VectorCount() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.vectors)
}

func (l *Library) Folders() *FolderNode {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.folders
}

// HasMD5 reports whether a file with this hash exists anywhere in the library.
func (l *Library) HasMD5(md5 string) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.memes[md5] != nil
}

// SearchRequest is one search from the UI or CLI.
type SearchRequest struct {
	Q         string
	Mode      search.Mode
	Sort      string
	Offset    int
	Limit     int
	Seed      int64
	ShowTrash bool
}

type SearchResult struct {
	Memes    []*Meme
	Total    int
	Semantic bool
	SemError string
	SortedBy string
	Text     string
}

func (l *Library) Search(ctx context.Context, req SearchRequest) SearchResult {
	q := search.Parse(req.Q)
	var qv []float32
	var semErr string
	if (req.Mode == search.ModeAll || req.Mode == search.ModeSemantic) && q.HasText() && l.embedder != nil && l.VectorCount() > 0 {
		text := q.Text()
		if v, ok := l.qcache.get(text); ok {
			qv = v
		} else {
			to := time.Duration(l.Cfg.AI.SemanticTimeoutMs) * time.Millisecond
			if req.Mode == search.ModeSemantic {
				to *= 8 // the user asked for semantic only, so wait longer
			}
			c, cancel := context.WithTimeout(ctx, to)
			v, err := l.embedder.EmbedQuery(c, text)
			cancel()
			if err != nil {
				semErr = err.Error()
			} else {
				qv = v
				l.qcache.put(text, v)
			}
		}
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	limit := req.Limit
	if limit <= 0 {
		limit = l.Cfg.Search.PageSize
	}
	res := l.index.Search(req.Q, search.Options{
		Mode:      req.Mode,
		Sort:      req.Sort,
		Offset:    req.Offset,
		Limit:     limit,
		Seed:      req.Seed,
		QueryVec:  qv,
		Vectors:   l.vectors,
		Boost:     l.Picks.Boost(q.Text()),
		ShowTrash: req.ShowTrash,
	})
	out := SearchResult{Total: res.Total, Semantic: res.Semantic, SemError: semErr, SortedBy: res.SortedBy, Text: res.ParsedText}
	for _, h := range res.Hits {
		if m := l.memes[h.Key]; m != nil {
			out.Memes = append(out.Memes, m)
		}
	}
	return out
}

// Similar returns memes nearest to md5 by vector.
func (l *Library) Similar(md5 string, k int) []*Meme {
	l.mu.RLock()
	defer l.mu.RUnlock()
	var out []*Meme
	for _, key := range l.index.Similar(md5, l.vectors, k) {
		if m := l.memes[key]; m != nil {
			out = append(out, m)
		}
	}
	return out
}

// Recent returns the most recently copied memes.
func (l *Library) Recent(n int) []*Meme {
	res := l.Search(context.Background(), SearchRequest{Q: "is:used", Sort: "recent", Limit: n})
	return res.Memes
}

// ---- edits ----

func (l *Library) userLayer(md5 string) (*store.User, error) {
	u, err := l.Store.ReadUser(md5)
	if err != nil {
		return nil, err
	}
	if u == nil {
		u = &store.User{}
	}
	return u, nil
}

func (l *Library) editUser(md5s []string, fn func(m *Meme, u *store.User) bool) error {
	l.editMu.Lock()
	defer l.editMu.Unlock()
	var changed []string
	for _, h := range md5s {
		m := l.Get(h)
		if m == nil {
			continue
		}
		u, err := l.userLayer(h)
		if err != nil {
			return err
		}
		if !fn(m, u) {
			continue
		}
		if err := l.Store.WriteUser(h, u); err != nil {
			return err
		}
		changed = append(changed, h)
	}
	if len(changed) > 0 {
		l.Refresh(changed...)
	}
	return nil
}

// SplitTags turns "a, b; c" into tags.
func SplitTags(s string) []string {
	f := func(r rune) bool { return r == ',' || r == ';' || r == '\n' }
	var out []string
	for _, t := range strings.FieldsFunc(s, f) {
		if t = store.NormalizeTag(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// AddTags adds your tags, and un-rejects them if they had been rejected.
func (l *Library) AddTags(md5s []string, tags []string) error {
	return l.editUser(md5s, func(_ *Meme, u *store.User) bool {
		u.Tags = store.AddUnique(u.Tags, tags...)
		u.Rejected = store.Remove(u.Rejected, tags...)
		return true
	})
}

// RemoveTags removes your tags; AI and Danbooru tags with the same name are
// rejected so they stay gone after a re-run.
func (l *Library) RemoveTags(md5s []string, tags []string) error {
	return l.editUser(md5s, func(m *Meme, u *store.User) bool {
		u.Tags = store.Remove(u.Tags, tags...)
		g := m.Tags()
		other := map[string]bool{}
		for _, list := range [][]string{g.AIFeel, g.AIKeyword, g.Danbooru, g.Character} {
			for _, t := range list {
				other[t] = true
			}
		}
		for _, t := range tags {
			if n := store.NormalizeTag(t); other[n] {
				u.Rejected = store.AddUnique(u.Rejected, n)
			}
		}
		return true
	})
}

func (l *Library) Unreject(md5 string, tag string) error {
	return l.editUser([]string{md5}, func(_ *Meme, u *store.User) bool {
		u.Rejected = store.Remove(u.Rejected, tag)
		return true
	})
}

func (l *Library) SetFavorite(md5s []string, fav bool) error {
	return l.editUser(md5s, func(_ *Meme, u *store.User) bool {
		u.Favorite = fav
		return true
	})
}

func (l *Library) SetText(md5, title, notes string) error {
	return l.editUser([]string{md5}, func(_ *Meme, u *store.User) bool {
		u.Title = strings.TrimSpace(title)
		u.Notes = strings.TrimSpace(notes)
		return true
	})
}

// Move moves every file of each meme into folder (slash path inside the library).
func (l *Library) Move(md5s []string, folder string) (int, error) {
	folder, err := scan.SafeFolder(folder)
	if err != nil {
		return 0, err
	}
	root := l.Cfg.LibraryDir()
	dst := filepath.Join(root, filepath.FromSlash(folder))
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, err
	}
	moved := 0
	for _, h := range md5s {
		m := l.Get(h)
		if m == nil {
			continue
		}
		for i, f := range m.Files {
			if f.Folder() == folder {
				continue
			}
			src := filepath.Join(root, filepath.FromSlash(f.Path))
			if i > 0 && sameFolderHasHash(m, folder) {
				// Already present there; leave duplicates where they are.
				continue
			}
			target := scan.UniquePath(dst, filepath.Base(src))
			if err := os.Rename(src, target); err != nil {
				return moved, err
			}
			moved++
		}
	}
	return moved, l.Reload()
}

func sameFolderHasHash(m *Meme, folder string) bool {
	for _, f := range m.Files {
		if f.Folder() == folder {
			return true
		}
	}
	return false
}

func (l *Library) Trash(md5s []string) (int, error) { return l.Move(md5s, "_trash") }

// Upload stores a new image in folder (default _inbox). If an identical image
// already exists, nothing is written and the existing hash is returned.
func (l *Library) Upload(name string, r io.Reader, folder string) (md5 string, dup bool, err error) {
	if !scan.IsImage(name) {
		return "", false, fmt.Errorf("%s: not a supported image (png, jpg, gif, webp)", name)
	}
	if folder == "" {
		folder = "_inbox"
	}
	folder, err = scan.SafeFolder(folder)
	if err != nil {
		return "", false, err
	}
	dir := filepath.Join(l.Cfg.LibraryDir(), filepath.FromSlash(folder))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", false, err
	}
	tmp, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return "", false, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, io.LimitReader(r, 64<<20)); err != nil {
		tmp.Close()
		return "", false, err
	}
	tmp.Close()
	sum, err := scan.HashFile(tmpName)
	if err != nil {
		return "", false, err
	}
	if l.HasMD5(sum) {
		return sum, true, nil
	}
	target := scan.UniquePath(dir, scan.SafeName(name))
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return "", false, err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return "", false, err
	}
	return sum, false, nil
}

// RecordPick remembers that md5 was copied for query.
func (l *Library) RecordPick(md5, query string) error {
	if l.Get(md5) == nil {
		return fmt.Errorf("unknown image")
	}
	if err := l.Picks.Record(md5, query); err != nil {
		return err
	}
	l.mu.Lock()
	l.rebuildLocked()
	l.mu.Unlock()
	return nil
}

// RelinkOrphans re-attaches metadata whose image changed hash. A Danbooru
// post is matched by a file named danbooru-<post id>.* that has no metadata.
func (l *Library) RelinkOrphans(dryRun bool) ([][2]string, error) {
	var pairs [][2]string
	byName := map[string]string{}
	for _, m := range l.All() {
		if m.Source != nil || m.AI != nil || m.User != nil {
			continue
		}
		for _, f := range m.Files {
			base := strings.TrimSuffix(filepath.Base(f.Path), filepath.Ext(f.Path))
			byName[strings.ToLower(base)] = m.MD5
		}
	}
	for _, o := range l.Orphans() {
		src, _ := l.Store.ReadSource(o)
		if src == nil || src.PostID == 0 {
			continue
		}
		if nm, ok := byName[fmt.Sprintf("danbooru-%d", src.PostID)]; ok {
			pairs = append(pairs, [2]string{o, nm})
			if !dryRun {
				if err := l.Store.Relink(o, nm); err != nil {
					return pairs, err
				}
			}
		}
	}
	if !dryRun && len(pairs) > 0 {
		return pairs, l.Reload()
	}
	return pairs, nil
}

// StoreVector caches an embedding for md5.
func (l *Library) StoreVector(md5, model, textHash string, v []float32) error {
	_, err := l.DB.Exec(`INSERT INTO embeddings(md5, model, text_hash, dims, vec) VALUES(?,?,?,?,?)
		ON CONFLICT(md5, model) DO UPDATE SET text_hash=excluded.text_hash, dims=excluded.dims, vec=excluded.vec`,
		md5, model, textHash, len(v), db.EncodeVec(v))
	return err
}

// VectorHash returns the text hash stored with md5's vector, or "".
func (l *Library) VectorHash(md5, model string) string {
	var h string
	_ = l.DB.QueryRow(`SELECT text_hash FROM embeddings WHERE md5=? AND model=?`, md5, model).Scan(&h)
	return h
}

// ---- small LRU for query vectors ----

type lru struct {
	mu    sync.Mutex
	max   int
	order []string
	m     map[string][]float32
}

func newLRU(n int) *lru { return &lru{max: n, m: map[string][]float32{}} }

func (c *lru) get(k string) ([]float32, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[k]
	return v, ok
}

func (c *lru) put(k string, v []float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.m[k]; !ok {
		c.order = append(c.order, k)
	}
	c.m[k] = v
	for len(c.order) > c.max {
		delete(c.m, c.order[0])
		c.order = c.order[1:]
	}
}
