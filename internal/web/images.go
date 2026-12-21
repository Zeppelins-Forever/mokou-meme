package web

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/local/mokou/internal/library"
	"github.com/local/mokou/internal/store"
)

const thumbSize = 360

var thumbSem = make(chan struct{}, 3)
var thumbLocks sync.Map

func (s *Server) filePath(m *library.Meme) string {
	return filepath.Join(s.lib.Cfg.LibraryDir(), filepath.FromSlash(m.Primary().Path))
}

func (s *Server) memeFromPath(w http.ResponseWriter, r *http.Request) *library.Meme {
	h := strings.TrimSuffix(r.PathValue("md5"), filepath.Ext(r.PathValue("md5")))
	if !store.ValidMD5(h) {
		http.NotFound(w, r)
		return nil
	}
	m := s.lib.Get(h)
	if m == nil {
		http.NotFound(w, r)
		return nil
	}
	return m
}

// handleFile serves the original image.
func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	m := s.memeFromPath(w, r)
	if m == nil {
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	if r.URL.Query().Has("download") {
		w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(m.Name(), `"`, "")+`"`)
	}
	http.ServeFile(w, r, s.filePath(m))
}

// handlePNG serves the image as PNG, the one format every browser can put
// on the clipboard. Animated GIFs become their first frame.
func (s *Server) handlePNG(w http.ResponseWriter, r *http.Request) {
	m := s.memeFromPath(w, r)
	if m == nil {
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Type", "image/png")
	p := s.filePath(m)
	if m.Ext() == ".png" {
		http.ServeFile(w, r, p)
		return
	}
	img, err := decodeFile(p)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Write(buf.Bytes())
}

func decodeFile(p string) (image.Image, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

// handleThumb serves (and caches) a small JPEG.
func (s *Server) handleThumb(w http.ResponseWriter, r *http.Request) {
	m := s.memeFromPath(w, r)
	if m == nil {
		return
	}
	cache := filepath.Join(s.lib.Cfg.CacheDir(), "thumbs", m.MD5[:2], m.MD5+".jpg")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	if _, err := os.Stat(cache); err == nil {
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeFile(w, r, cache)
		return
	}
	lk, _ := thumbLocks.LoadOrStore(m.MD5, &sync.Mutex{})
	mu := lk.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	if _, err := os.Stat(cache); err != nil {
		thumbSem <- struct{}{}
		err := makeThumb(s.filePath(m), cache)
		<-thumbSem
		if err != nil {
			// Fall back to the original rather than a broken image.
			http.ServeFile(w, r, s.filePath(m))
			return
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeFile(w, r, cache)
}

func makeThumb(src, dst string) error {
	img, err := decodeFile(src)
	if err != nil {
		return err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > thumbSize || h > thumbSize {
		if w >= h {
			h = max(1, h*thumbSize/w)
			w = thumbSize
		} else {
			w = max(1, w*thumbSize/h)
			h = thumbSize
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(out, out.Bounds(), img, b, draw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 85}); err != nil {
		return err
	}
	return store.WriteFileAtomic(dst, buf.Bytes())
}
