package library

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"mokou-meme/internal/config"
	"mokou-meme/internal/search"
	"mokou-meme/internal/store"
)

func pngBytes(t *testing.T, c color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for x := 0; x < 8; x++ {
		for y := 0; y < 8; y++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func setup(t *testing.T) (*Library, map[string]string) {
	t.Helper()
	root := t.TempDir()
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	files := map[string]color.Color{
		"angry/a.png":       color.RGBA{255, 0, 0, 255},
		"work/funny/b.png":  color.RGBA{0, 255, 0, 255},
		"home/funny/c.png":  color.RGBA{0, 0, 255, 255},
		"_inbox/d.png":      color.RGBA{9, 9, 9, 255},
		"_inbox/d-copy.png": color.RGBA{9, 9, 9, 255}, // duplicate of d
	}
	for p, c := range files {
		full := filepath.Join(cfg.LibraryDir(), filepath.FromSlash(p))
		os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, pngBytes(t, c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lib, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lib.Close() })
	byName := map[string]string{}
	for _, m := range lib.All() {
		for _, f := range m.Files {
			byName[filepath.Base(f.Path)] = m.MD5
		}
	}
	return lib, byName
}

func find(lib *Library, q string) []string {
	res := lib.Search(context.Background(), SearchRequest{Q: q, Mode: search.ModeFuzzy, Sort: "name"})
	var out []string
	for _, m := range res.Memes {
		out = append(out, m.Name())
	}
	return out
}

func TestOpenAndFolders(t *testing.T) {
	lib, names := setup(t)
	if lib.Count() != 4 {
		t.Fatalf("want 4 memes (one duplicate), got %d", lib.Count())
	}
	if names["d.png"] != names["d-copy.png"] {
		t.Fatal("duplicates should share a hash")
	}
	if got := find(lib, "in:funny"); len(got) != 2 {
		t.Fatalf("in:funny = %v", got)
	}
	if got := find(lib, "funny"); len(got) != 2 {
		t.Fatalf("folder names are searchable: %v", got)
	}
	var dup int
	for _, f := range lib.Folders().Flat() {
		if f.Name == "funny" && f.Dup {
			dup++
		}
	}
	if dup != 2 {
		t.Fatalf("same-named folders should be flagged, got %d", dup)
	}
}

func TestTagsAndReject(t *testing.T) {
	lib, names := setup(t)
	a := names["a.png"]
	// Fake an AI layer with a tag we will reject.
	if err := lib.Store.WriteAI(a, &store.AI{Emotions: []string{"angry", "smug"}, Keywords: []string{"rage"}}); err != nil {
		t.Fatal(err)
	}
	lib.Refresh(a)
	if err := lib.AddTags([]string{a}, SplitTags("Furious, kungfu_panda")); err != nil {
		t.Fatal(err)
	}
	if got := find(lib, "tag:\"kungfu panda\""); len(got) != 1 {
		t.Fatalf("underscore tag normalized: %v", got)
	}
	if err := lib.RemoveTags([]string{a}, []string{"smug"}); err != nil {
		t.Fatal(err)
	}
	m := lib.Get(a)
	for _, e := range m.Tags().AIFeel {
		if e == "smug" {
			t.Fatal("rejected AI tag still shown")
		}
	}
	if got := find(lib, "smug"); len(got) != 0 {
		t.Fatalf("rejected tag still searchable: %v", got)
	}
	// A re-run of the AI keeps the rejection.
	lib.Store.WriteAI(a, &store.AI{Emotions: []string{"angry", "smug"}})
	lib.Refresh(a)
	if got := find(lib, "smug"); len(got) != 0 {
		t.Fatalf("rejection lost after AI re-run: %v", got)
	}
	if err := lib.Unreject(a, "smug"); err != nil {
		t.Fatal(err)
	}
	if got := find(lib, "smug"); len(got) != 1 {
		t.Fatalf("unreject failed: %v", got)
	}
}

func TestMoveKeepsMetadata(t *testing.T) {
	lib, names := setup(t)
	b := names["b.png"]
	lib.AddTags([]string{b}, []string{"keepme"})
	if _, err := lib.Move([]string{b}, "reactions/new place"); err != nil {
		t.Fatal(err)
	}
	m := lib.Get(b)
	if m.Folder() != "reactions/new place" {
		t.Fatalf("folder = %q", m.Folder())
	}
	if got := find(lib, "keepme"); len(got) != 1 {
		t.Fatal("tags lost after move")
	}
	if _, err := lib.Move([]string{b}, "../escape"); err == nil {
		t.Fatal("path traversal accepted")
	}
}

func TestUploadDedupe(t *testing.T) {
	lib, names := setup(t)
	_, dup, err := lib.Upload("again.png", bytes.NewReader(pngBytes(t, color.RGBA{255, 0, 0, 255})), "")
	if err != nil || !dup {
		t.Fatalf("dup=%v err=%v", dup, err)
	}
	h, dup, err := lib.Upload("new.png", bytes.NewReader(pngBytes(t, color.RGBA{1, 2, 3, 255})), "")
	if err != nil || dup {
		t.Fatalf("dup=%v err=%v", dup, err)
	}
	lib.Reload()
	if lib.Get(h) == nil || lib.Get(h).Folder() != "_inbox" {
		t.Fatal("upload not in _inbox")
	}
	if _, _, err := lib.Upload("evil.exe", bytes.NewReader([]byte("x")), ""); err == nil {
		t.Fatal("non-image accepted")
	}
	_ = names
}

func TestPicksBoost(t *testing.T) {
	lib, names := setup(t)
	b, c := names["b.png"], names["c.png"]
	lib.AddTags([]string{b, c}, []string{"lol"})
	first := lib.Search(context.Background(), SearchRequest{Q: "lol", Mode: search.ModeFuzzy}).Memes[0].MD5
	other := b
	if first == b {
		other = c
	}
	lib.RecordPick(other, "lol")
	if got := lib.Search(context.Background(), SearchRequest{Q: "lol", Mode: search.ModeFuzzy}).Memes[0].MD5; got != other {
		t.Fatal("picked meme should rank first for the same query")
	}
	// Picks persist.
	p, err := LoadPicks(lib.Cfg.HistoryDir())
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := p.Uses(other); n != 1 {
		t.Fatalf("uses = %d", n)
	}
}

func TestOrphanRelink(t *testing.T) {
	lib, _ := setup(t)
	// Metadata for an image that was re-saved (new hash) under its Danbooru name.
	old := "0123456789abcdef0123456789abcdef"
	lib.Store.WriteSource(old, &store.Source{PostID: 42, Rating: "s"})
	full := filepath.Join(lib.Cfg.LibraryDir(), "danbooru-42.png")
	os.WriteFile(full, pngBytes(t, color.RGBA{4, 2, 4, 255}), 0o644)
	lib.Reload()
	if len(lib.Orphans()) != 1 {
		t.Fatalf("orphans = %v", lib.Orphans())
	}
	pairs, err := lib.RelinkOrphans(false)
	if err != nil || len(pairs) != 1 {
		t.Fatalf("relink: %v %v", pairs, err)
	}
	if len(lib.Orphans()) != 0 {
		t.Fatal("still orphaned")
	}
	if got := find(lib, "rating:s"); len(got) != 1 {
		t.Fatalf("metadata not attached: %v", got)
	}
}

func TestTrashHidden(t *testing.T) {
	lib, names := setup(t)
	lib.Trash([]string{names["a.png"]})
	if got := find(lib, ""); len(got) != 3 {
		t.Fatalf("trashed images should be hidden: %v", got)
	}
	if got := find(lib, "in:/_trash"); len(got) != 1 {
		t.Fatalf("trash view: %v", got)
	}
}

func TestConcurrentEditsKeepAll(t *testing.T) {
	lib, names := setup(t)
	a := names["a.png"]
	done := make(chan struct{})
	for i := 0; i < 40; i++ {
		go func(i int) {
			lib.AddTags([]string{a}, []string{"t" + string(rune('a'+i%26)) + string(rune('a'+i/26))})
			done <- struct{}{}
		}(i)
	}
	for i := 0; i < 40; i++ {
		<-done
	}
	if n := len(lib.Get(a).User.Tags); n != 40 {
		t.Fatalf("kept %d of 40 tags", n)
	}
}

func TestFilesAreNotPrivate(t *testing.T) {
	lib, names := setup(t)
	lib.AddTags([]string{names["a.png"]}, []string{"x"})
	h, _, err := lib.Upload("perm.png", bytes.NewReader(pngBytes(t, color.RGBA{7, 7, 7, 255})), "")
	if err != nil {
		t.Fatal(err)
	}
	lib.Reload()
	for _, p := range []string{
		filepath.Join(lib.Store.PathFor(names["a.png"]), "user.json"),
		filepath.Join(lib.Cfg.LibraryDir(), filepath.FromSlash(lib.Get(h).Primary().Path)),
	} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm()&0o044 == 0 {
			t.Fatalf("%s is private: %v", p, fi.Mode())
		}
	}
}
