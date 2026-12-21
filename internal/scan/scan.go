// Package scan walks the library folder and maps every image file to the MD5
// of its bytes. Hashes are cached by (path, size, mtime) so unchanged files
// are never re-read.
package scan

import (
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "golang.org/x/image/webp"
)

// Exts are the file types the library indexes.
var Exts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

func IsImage(name string) bool { return Exts[strings.ToLower(filepath.Ext(name))] }

// File is one image file on disk. Path is slash-separated, relative to the library.
type File struct {
	Path    string
	Size    int64
	ModTime time.Time
	MD5     string
	Width   int
	Height  int
	Added   time.Time
}

// Folder returns the slash-separated folder of the file ("" for the library root).
func (f File) Folder() string {
	d := filepath.ToSlash(filepath.Dir(f.Path))
	if d == "." {
		return ""
	}
	return d
}

type Scanner struct {
	Root string
	DB   *sql.DB
}

type cached struct {
	size, mtime int64
	md5         string
	w, h        int
	added       int64
}

// Scan walks the library and returns every image file. Directories whose name
// starts with "." are skipped.
func (s *Scanner) Scan() ([]File, error) {
	cache := map[string]cached{}
	rows, err := s.DB.Query(`SELECT path, size, mtime, md5, width, height, added FROM files`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p string
		var c cached
		if err := rows.Scan(&p, &c.size, &c.mtime, &c.md5, &c.w, &c.h, &c.added); err != nil {
			rows.Close()
			return nil, err
		}
		cache[p] = c
	}
	rows.Close()

	firstSeen := map[string]int64{}
	rows, err = s.DB.Query(`SELECT md5, added FROM first_seen`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m string
		var a int64
		if err := rows.Scan(&m, &a); err != nil {
			rows.Close()
			return nil, err
		}
		firstSeen[m] = a
	}
	rows.Close()

	var files []File
	seen := map[string]bool{}
	now := time.Now().Unix()
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	err = filepath.WalkDir(s.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entries are skipped, not fatal
		}
		if d.IsDir() {
			if path != s.Root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || !IsImage(d.Name()) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(s.Root, path)
		rel = filepath.ToSlash(rel)
		seen[rel] = true
		f := File{Path: rel, Size: info.Size(), ModTime: info.ModTime()}
		c, ok := cache[rel]
		if ok && c.size == f.Size && c.mtime == f.ModTime.UnixNano() {
			f.MD5, f.Width, f.Height = c.md5, c.w, c.h
		} else {
			sum, w, h, err := hashFile(path)
			if err != nil {
				return nil
			}
			f.MD5, f.Width, f.Height = sum, w, h
			if _, err := tx.Exec(`INSERT INTO files(path,size,mtime,md5,width,height,added) VALUES(?,?,?,?,?,?,?)
				ON CONFLICT(path) DO UPDATE SET size=excluded.size, mtime=excluded.mtime, md5=excluded.md5, width=excluded.width, height=excluded.height`,
				rel, f.Size, f.ModTime.UnixNano(), f.MD5, f.Width, f.Height, now); err != nil {
				return err
			}
		}
		a, ok := firstSeen[f.MD5]
		if !ok {
			a = now
			// Prefer the file's own time for the first scan of an existing library.
			if mt := f.ModTime.Unix(); mt > 0 && mt < now {
				a = mt
			}
			firstSeen[f.MD5] = a
			if _, err := tx.Exec(`INSERT OR IGNORE INTO first_seen(md5, added) VALUES(?,?)`, f.MD5, a); err != nil {
				return err
			}
		}
		f.Added = time.Unix(a, 0)
		files = append(files, f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for p := range cache {
		if !seen[p] {
			if _, err := tx.Exec(`DELETE FROM files WHERE path=?`, p); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

func hashFile(path string) (string, int, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, 0, err
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", 0, 0, err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	w, ht := 0, 0
	if _, err := f.Seek(0, io.SeekStart); err == nil {
		if cfg, _, err := image.DecodeConfig(f); err == nil {
			w, ht = cfg.Width, cfg.Height
		}
	}
	return sum, w, ht, nil
}

// HashFile returns the MD5 of a file.
func HashFile(path string) (string, error) {
	s, _, _, err := hashFile(path)
	return s, err
}

// SafeName turns an arbitrary file name into one that is safe on every OS.
func SafeName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 32, strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), " .")
	if out == "" {
		out = "image"
	}
	return out
}

// SafeFolder cleans a slash-separated folder path typed by a user, rejecting
// anything that would leave the library.
func SafeFolder(p string) (string, error) {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	p = strings.Trim(p, "/")
	if p == "" {
		return "", nil
	}
	var parts []string
	for _, seg := range strings.Split(p, "/") {
		seg = strings.TrimSpace(seg)
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." || strings.HasPrefix(seg, ".") {
			return "", fmt.Errorf("invalid folder %q", p)
		}
		parts = append(parts, SafeName(seg))
	}
	return strings.Join(parts, "/"), nil
}

// UniquePath returns dir/name, adding " (2)", " (3)"... if it already exists.
func UniquePath(dir, name string) string {
	p := filepath.Join(dir, name)
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return p
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p
		}
	}
}
