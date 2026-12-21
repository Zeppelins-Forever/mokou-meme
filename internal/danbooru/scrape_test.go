package danbooru

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/local/mokou/internal/store"
)

type fakeLib map[string]bool

func (f fakeLib) HasMD5(m string) bool { return f[m] }

func TestScrape(t *testing.T) {
	img := []byte("\x89PNG fake image bytes")
	sum := md5.Sum(img)
	hash := hex.EncodeToString(sum[:])
	var notesCalls, postsCalls atomic.Int32
	var throttled atomic.Bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); ua != "mokou/0.1 (user #1131835)" {
			t.Errorf("user agent = %q", ua)
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Path {
		case "/pools/11667.json":
			json.NewEncoder(w).Encode(Pool{ID: 11667, Name: "Emoting Mokou", PostIDs: []int{20, 10}})
		case "/posts.json":
			postsCalls.Add(1)
			if !throttled.Swap(true) {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			if r.URL.Query().Get("tags") != "pool:11667" {
				t.Errorf("tags = %q", r.URL.Query().Get("tags"))
			}
			noted := "2021-01-01T00:00:00Z"
			json.NewEncoder(w).Encode([]Post{
				{ID: 10, MD5: hash, FileExt: "png", FileURL: srv.URL + "/data/a.png", Rating: "g", TagStringGeneral: "crying fist", TagStringCharacter: "fujiwara_no_mokou", LastNotedAt: &noted},
				{ID: 20, MD5: "", FileExt: "png"},
			})
		case "/notes.json":
			notesCalls.Add(1)
			if got := r.URL.Query().Get("search[post_id]"); got != "10" {
				t.Errorf("notes post ids = %q", got)
			}
			json.NewEncoder(w).Encode([]Note{{ID: 1, PostID: 10, X: 5, Y: 6, Width: 50, Height: 20, IsActive: true,
				Body: `I said "Stop, stop right there."<tn>A viral meme.</tn>`}})
		case "/artist_commentaries.json":
			json.NewEncoder(w).Encode([]ArtistCommentary{{PostID: 10, OriginalTitle: "停"}})
		case "/data/a.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(img)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	st := store.New(filepath.Join(dir, "meta"))
	c := NewClient(srv.URL, 1131835, "", "", 50)
	c.backoffBase = time.Millisecond
	opts := Options{Pool: 11667, DestDir: filepath.Join(dir, "lib"), Store: st, Library: fakeLib{}}
	stats, err := c.Scrape(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if stats.NewImages != 1 || stats.Skipped != 1 || stats.NoteCount != 1 {
		t.Fatalf("stats: %s", stats)
	}
	if postsCalls.Load() != 2 {
		t.Fatalf("429 not retried: %d calls", postsCalls.Load())
	}
	if _, err := os.Stat(filepath.Join(dir, "lib", "danbooru-10.png")); err != nil {
		t.Fatal(err)
	}
	src, err := st.ReadSource(hash)
	if err != nil || src == nil {
		t.Fatalf("source: %v", err)
	}
	if src.Pools[0].Position != 1 || len(src.Notes) != 1 || src.Notes[0].TN != "A viral meme." || !strings.HasPrefix(src.Notes[0].Dialogue, "I said") {
		t.Fatalf("source = %+v", src)
	}
	if src.Commentary == nil || src.Commentary.OriginalTitle != "停" {
		t.Fatalf("commentary missing")
	}

	// A second run with the image present re-fetches no notes and downloads nothing.
	stats, err = c.Scrape(context.Background(), Options{Pool: 11667, DestDir: opts.DestDir, Store: st, Library: fakeLib{hash: true}})
	if err != nil {
		t.Fatal(err)
	}
	if stats.NewImages != 0 || stats.HadImage != 1 || notesCalls.Load() != 1 {
		t.Fatalf("incremental run: %s, notes calls %d", stats, notesCalls.Load())
	}
	src, _ = st.ReadSource(hash)
	if len(src.Notes) != 1 {
		t.Fatalf("notes lost on incremental run")
	}
}

func TestBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, "<html>challenge</html>")
	}))
	defer srv.Close()
	c := NewClient(srv.URL, 1, "", "", 50)
	var p Pool
	err := c.GetJSON(context.Background(), "/pools/1.json", nil, &p)
	if err == nil || !strings.Contains(err.Error(), "non-JSON") {
		t.Fatalf("want blocked error, got %v", err)
	}
}
