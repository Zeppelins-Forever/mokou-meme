package library

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/local/mokou/internal/notes"
	"github.com/local/mokou/internal/scan"
	"github.com/local/mokou/internal/search"
	"github.com/local/mokou/internal/store"
)

// Meme is one image (by hash) with every location and metadata layer.
type Meme struct {
	MD5    string
	Files  []scan.File
	Source *store.Source
	AI     *store.AI
	User   *store.User
}

func (m *Meme) Primary() scan.File {
	if len(m.Files) == 0 {
		return scan.File{}
	}
	return m.Files[0]
}

func (m *Meme) Folder() string { return m.Primary().Folder() }
func (m *Meme) Name() string   { return path.Base(m.Primary().Path) }
func (m *Meme) Ext() string    { return strings.ToLower(path.Ext(m.Primary().Path)) }

func (m *Meme) Width() int {
	if f := m.Primary(); f.Width > 0 {
		return f.Width
	}
	if m.Source != nil {
		return m.Source.Width
	}
	return 0
}

func (m *Meme) Height() int {
	if f := m.Primary(); f.Height > 0 {
		return f.Height
	}
	if m.Source != nil {
		return m.Source.Height
	}
	return 0
}

// Rating is the Danbooru rating; images without a source count as general.
func (m *Meme) Rating() string {
	if m.Source != nil && m.Source.Rating != "" {
		return m.Source.Rating
	}
	return "g"
}

func (m *Meme) Sensitive() bool { return search.IsSensitive(m.Rating()) }

func (m *Meme) Trashed() bool {
	for _, f := range m.Files {
		if !search.FolderMatches(f.Folder(), "/_trash") {
			return false
		}
	}
	return len(m.Files) > 0
}

func (m *Meme) Favorite() bool { return m.User != nil && m.User.Favorite }

func (m *Meme) HasNotes() bool { return m.Source != nil && len(m.Source.Notes) > 0 }

func (m *Meme) HasAI() bool { return m.AI != nil && m.AI.Error == "" }

// Dialogue returns each note's dialogue, recomputed from the raw note HTML
// so a better splitter never needs a re-scrape.
func (m *Meme) Dialogue() []string {
	if m.Source == nil {
		return nil
	}
	var out []string
	for _, n := range m.Source.Notes {
		d, _ := notes.Split(n.HTML)
		if d != "" {
			out = append(out, d)
		}
	}
	return out
}

func (m *Meme) TNs() []string {
	if m.Source == nil {
		return nil
	}
	var out []string
	for _, n := range m.Source.Notes {
		_, t := notes.Split(n.HTML)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// Caption is the one line shown under a thumbnail.
func (m *Meme) Caption() string {
	if m.User != nil && m.User.Title != "" {
		return m.User.Title
	}
	if d := m.Dialogue(); len(d) > 0 {
		return firstLine(d[0])
	}
	if m.AI != nil && m.AI.TextEnglish != "" {
		return firstLine(m.AI.TextEnglish)
	}
	if m.AI != nil && m.AI.Caption != "" {
		return firstLine(m.AI.Caption)
	}
	return strings.TrimSuffix(m.Name(), path.Ext(m.Name()))
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(s); len(r) > 90 {
		return string(r[:88]) + "…"
	}
	return s
}

func (m *Meme) rejected() map[string]bool {
	out := map[string]bool{}
	if m.User != nil {
		for _, t := range m.User.Rejected {
			out[store.NormalizeTag(t)] = true
		}
	}
	return out
}

// FolderTag is a folder segment shown as a tag. Path is the folder it came from.
type FolderTag struct {
	Name string
	Path string
}

// FolderTags returns one tag per folder level, excluding system folders
// whose names start with "_".
func (m *Meme) FolderTags() []FolderTag {
	var out []FolderTag
	seen := map[string]bool{}
	for _, f := range m.Files {
		folder := f.Folder()
		if folder == "" {
			continue
		}
		segs := strings.Split(folder, "/")
		for i, s := range segs {
			if strings.HasPrefix(s, "_") {
				continue
			}
			p := strings.Join(segs[:i+1], "/")
			if seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, FolderTag{Name: store.NormalizeTag(s), Path: p})
		}
	}
	return out
}

// TagGroups splits tags by where they came from.
type TagGroups struct {
	Folder    []FolderTag
	User      []string
	AIFeel    []string
	AIKeyword []string
	Danbooru  []string
	Character []string
	Rejected  []string
}

func clean(list []string, rej map[string]bool) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range list {
		n := store.NormalizeTag(t)
		if n == "" || rej[n] || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	return out
}

// skipDanbooru hides Danbooru tags that say nothing about a reaction.
var skipDanbooru = map[string]bool{
	"1girl": true, "solo": true, "white background": true, "simple background": true,
	"chinese text": true, "english text": true, "commentary request": true, "translated": true,
	"highres": true, "absurdres": true, "chibi": true, "meme": true, "engrish text": true,
	"commentary": true, "translation request": true, "check translation": true,
}

func (m *Meme) Tags() TagGroups {
	rej := m.rejected()
	g := TagGroups{Folder: m.FolderTags()}
	if m.User != nil {
		g.User = clean(m.User.Tags, nil)
		g.Rejected = clean(m.User.Rejected, nil)
	}
	if m.AI != nil {
		g.AIFeel = clean(m.AI.Emotions, rej)
		g.AIKeyword = clean(m.AI.Keywords, rej)
	}
	if m.Source != nil {
		var gen []string
		for _, t := range m.Source.Tags.General {
			if !skipDanbooru[store.NormalizeTag(t)] {
				gen = append(gen, t)
			}
		}
		g.Danbooru = clean(gen, rej)
		g.Character = clean(m.Source.Tags.Character, rej)
	}
	return g
}

// Untagged is true when neither you nor the AI tagged the meme.
func (m *Meme) Untagged() bool {
	return (m.User == nil || len(m.User.Tags) == 0) && !m.HasAI()
}

// EmbedText is the short text whose vector represents the meme in semantic
// search. Long translator notes are left out on purpose: they dilute it.
func (m *Meme) EmbedText() string {
	var b strings.Builder
	add := func(label string, parts ...string) {
		var keep []string
		for _, p := range parts {
			if p = strings.TrimSpace(p); p != "" {
				keep = append(keep, p)
			}
		}
		if len(keep) > 0 {
			fmt.Fprintf(&b, "%s: %s\n", label, strings.Join(keep, "; "))
		}
	}
	says := m.Dialogue()
	if len(says) == 0 && m.AI != nil {
		says = []string{m.AI.TextEnglish}
	}
	add("Says", says...)
	if m.User != nil {
		add("Title", m.User.Title)
	}
	g := m.Tags()
	if m.AI != nil {
		add("Means", m.AI.Meaning)
		add("Use when", m.AI.UseWhen...)
		add("Shows", m.AI.Caption)
	}
	add("Feels", g.AIFeel...)
	var tags []string
	tags = append(tags, g.User...)
	for _, f := range g.Folder {
		tags = append(tags, f.Name)
	}
	add("Tags", tags...)
	if m.User != nil {
		add("Notes", m.User.Notes)
	}
	return strings.TrimSpace(b.String())
}

// doc builds the search document for the meme.
func (m *Meme) doc() *search.Doc {
	d := &search.Doc{Key: m.MD5, PoolPos: -1}
	g := m.Tags()
	rej := m.rejected()
	join := func(list []string) string { return strings.Join(list, " ; ") }

	d.Text[search.FUserTags] = join(g.User)
	var fsegs []string
	for _, f := range g.Folder {
		fsegs = append(fsegs, f.Name)
	}
	d.Text[search.FFolder] = join(fsegs)
	dialogue := m.Dialogue()
	d.Text[search.FDialogue] = join(dialogue)
	d.Text[search.FTN] = join(m.TNs())
	name := m.Name()
	d.Text[search.FFilename] = strings.NewReplacer("_", " ", "-", " ", ".", " ").Replace(strings.TrimSuffix(name, path.Ext(name)))
	if m.User != nil {
		d.Text[search.FTitle] = m.User.Title
		d.Text[search.FUserNotes] = m.User.Notes
	}
	if m.AI != nil {
		feel := append(append([]string{}, g.AIFeel...), clean(m.AI.UseWhen, rej)...)
		d.Text[search.FAIFeel] = join(feel)
		if len(dialogue) == 0 {
			d.Text[search.FAIText] = m.AI.TextEnglish + " ; " + m.AI.TextOriginal
		} else {
			d.Text[search.FAIText] = m.AI.TextOriginal
		}
		d.Text[search.FAIKeywords] = join(append(append([]string{}, g.AIKeyword...), m.AI.Reference))
		d.Text[search.FAIMeaning] = m.AI.Caption + " ; " + m.AI.Meaning
	}
	if m.Source != nil {
		d.Text[search.FDanbooru] = join(append(append([]string{}, g.Danbooru...), g.Character...))
		if c := m.Source.Commentary; c != nil {
			d.Text[search.FCommentary] = join([]string{c.OriginalTitle, c.OriginalDescription, c.TranslatedTitle, c.TranslatedDescription})
		}
		d.PostID = m.Source.PostID
		for i, p := range m.Source.Pools {
			d.Pools = append(d.Pools, p.ID)
			if i == 0 {
				d.PoolPos = p.Position
			}
		}
		d.Characters = g.Character
	}
	for _, f := range m.Files {
		d.Folders = append(d.Folders, f.Folder())
	}
	tagset := map[string]bool{}
	for _, t := range fsegs {
		tagset[t] = true
	}
	for _, list := range [][]string{g.User, g.AIFeel, g.AIKeyword, g.Danbooru, g.Character} {
		for _, t := range list {
			tagset[t] = true
		}
	}
	for t := range tagset {
		d.Tags = append(d.Tags, t)
	}
	sort.Strings(d.Tags)
	d.Rating = m.Rating()
	d.Ext = m.Ext()
	d.Name = strings.ToLower(name)
	d.HasNotes = m.HasNotes()
	d.HasAI = m.HasAI()
	d.HasUser = m.User != nil && len(m.User.Tags) > 0
	d.Favorite = m.Favorite()
	d.Trashed = m.Trashed()
	d.Added = m.Primary().Added
	return d
}
