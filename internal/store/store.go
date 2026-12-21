// Package store reads and writes the per-image metadata layers.
//
// Each image is identified by the MD5 of its bytes. Its metadata lives in
// meta/<first two hex chars>/<md5>/ as up to three JSON files, one per writer:
// source.json (scraper), ai.json (tagger) and user.json (the UI). Every write
// is atomic, so the three writers never clobber each other.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const Schema = 1

type Store struct{ Dir string }

func New(dir string) *Store { return &Store{Dir: dir} }

var md5re = regexp.MustCompile(`^[0-9a-f]{32}$`)

func ValidMD5(s string) bool { return md5re.MatchString(s) }

func (s *Store) PathFor(md5 string) string {
	return filepath.Join(s.Dir, md5[:2], md5)
}

type PoolRef struct {
	ID       int `json:"id"`
	Position int `json:"position"`
}

type SourceTags struct {
	General   []string `json:"general,omitempty"`
	Character []string `json:"character,omitempty"`
	Copyright []string `json:"copyright,omitempty"`
	Artist    []string `json:"artist,omitempty"`
	Meta      []string `json:"meta,omitempty"`
}

type Note struct {
	ID        int    `json:"id"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	W         int    `json:"w"`
	H         int    `json:"h"`
	HTML      string `json:"html"`
	Dialogue  string `json:"dialogue"`
	TN        string `json:"tn"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

type Commentary struct {
	OriginalTitle         string `json:"original_title,omitempty"`
	OriginalDescription   string `json:"original_description,omitempty"`
	TranslatedTitle       string `json:"translated_title,omitempty"`
	TranslatedDescription string `json:"translated_description,omitempty"`
}

func (c *Commentary) Empty() bool {
	return c == nil || (c.OriginalTitle == "" && c.OriginalDescription == "" && c.TranslatedTitle == "" && c.TranslatedDescription == "")
}

// Source is written only by the scraper.
type Source struct {
	Schema          int         `json:"schema"`
	Site            string      `json:"site"`
	PostID          int         `json:"post_id"`
	PostURL         string      `json:"post_url"`
	Pools           []PoolRef   `json:"pools,omitempty"`
	MD5             string      `json:"md5"`
	Ext             string      `json:"ext"`
	Width           int         `json:"width"`
	Height          int         `json:"height"`
	Rating          string      `json:"rating"`
	Tags            SourceTags  `json:"tags"`
	ParentID        int         `json:"parent_id,omitempty"`
	HasChildren     bool        `json:"has_children,omitempty"`
	SourceURL       string      `json:"source_url,omitempty"`
	CreatedAt       string      `json:"created_at,omitempty"`
	LastNotedAt     string      `json:"last_noted_at,omitempty"`
	Notes           []Note      `json:"notes"`
	Commentary      *Commentary `json:"commentary,omitempty"`
	DeletedUpstream bool        `json:"deleted_upstream,omitempty"`
	FetchedAt       time.Time   `json:"fetched_at"`
}

// AI is written only by the tagger.
type AI struct {
	Schema        int       `json:"schema"`
	Model         string    `json:"model"`
	PromptVersion int       `json:"prompt_version"`
	GeneratedAt   time.Time `json:"generated_at"`
	Caption       string    `json:"caption"`
	TextOriginal  string    `json:"text_original"`
	TextEnglish   string    `json:"text_english"`
	Meaning       string    `json:"meaning"`
	Reference     string    `json:"reference"`
	Emotions      []string  `json:"emotions"`
	UseWhen       []string  `json:"use_when"`
	Keywords      []string  `json:"keywords"`
	Confidence    string    `json:"confidence"`
	Raw           string    `json:"raw,omitempty"`
	Error         string    `json:"error,omitempty"`
}

// User is written only by the UI.
type User struct {
	Schema    int       `json:"schema"`
	Title     string    `json:"title,omitempty"`
	Tags      []string  `json:"tags,omitempty"`
	Rejected  []string  `json:"rejected,omitempty"`
	Notes     string    `json:"notes,omitempty"`
	Favorite  bool      `json:"favorite,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Store) read(md5, name string, v any) (bool, error) {
	b, err := os.ReadFile(filepath.Join(s.PathFor(md5), name))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return false, fmt.Errorf("%s/%s: %w", md5, name, err)
	}
	return true, nil
}

func (s *Store) ReadSource(md5 string) (*Source, error) {
	var v Source
	ok, err := s.read(md5, "source.json", &v)
	if !ok || err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Store) ReadAI(md5 string) (*AI, error) {
	var v AI
	ok, err := s.read(md5, "ai.json", &v)
	if !ok || err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Store) ReadUser(md5 string) (*User, error) {
	var v User
	ok, err := s.read(md5, "user.json", &v)
	if !ok || err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Store) WriteSource(md5 string, v *Source) error {
	v.Schema = Schema
	return WriteJSONAtomic(filepath.Join(s.PathFor(md5), "source.json"), v)
}

func (s *Store) WriteAI(md5 string, v *AI) error {
	v.Schema = Schema
	return WriteJSONAtomic(filepath.Join(s.PathFor(md5), "ai.json"), v)
}

func (s *Store) WriteUser(md5 string, v *User) error {
	v.Schema = Schema
	v.UpdatedAt = time.Now().UTC()
	return WriteJSONAtomic(filepath.Join(s.PathFor(md5), "user.json"), v)
}

// All lists every hash that has a metadata folder.
func (s *Store) All() ([]string, error) {
	var out []string
	shards, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for _, sh := range shards {
		if !sh.IsDir() || len(sh.Name()) != 2 {
			continue
		}
		ents, err := os.ReadDir(filepath.Join(s.Dir, sh.Name()))
		if err != nil {
			return nil, err
		}
		for _, e := range ents {
			if e.IsDir() && ValidMD5(e.Name()) {
				out = append(out, e.Name())
			}
		}
	}
	return out, nil
}

// Relink moves the metadata of oldMD5 to newMD5. Layers that already exist
// under newMD5 are kept and the old copies are left in place.
func (s *Store) Relink(oldMD5, newMD5 string) error {
	from, to := s.PathFor(oldMD5), s.PathFor(newMD5)
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	ents, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range ents {
		dst := filepath.Join(to, e.Name())
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if err := os.Rename(filepath.Join(from, e.Name()), dst); err != nil {
			return err
		}
	}
	// Remove the old folder if it is now empty.
	_ = os.Remove(from)
	return nil
}

// WriteJSONAtomic writes v as indented JSON via a temp file and rename.
func WriteJSONAtomic(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, append(b, '\n'))
}

func WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	// CreateTemp makes files private (0600); use normal permissions.
	if err := os.Chmod(tmp, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// NormalizeTag lowercases and tidies a user-entered tag. Danbooru-style
// underscores become spaces so "middle_finger" and "middle finger" match.
func NormalizeTag(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	t = strings.ReplaceAll(t, "_", " ")
	t = strings.Join(strings.Fields(t), " ")
	return t
}

// AddUnique appends tags not already present (after normalizing).
func AddUnique(list []string, tags ...string) []string {
	seen := map[string]bool{}
	for _, t := range list {
		seen[t] = true
	}
	for _, t := range tags {
		t = NormalizeTag(t)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		list = append(list, t)
	}
	return list
}

func Remove(list []string, tags ...string) []string {
	drop := map[string]bool{}
	for _, t := range tags {
		drop[NormalizeTag(t)] = true
	}
	out := list[:0:0]
	for _, t := range list {
		if !drop[t] {
			out = append(out, t)
		}
	}
	return out
}
