package danbooru

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"mokou-meme/internal/notes"
	"mokou-meme/internal/scan"
	"mokou-meme/internal/store"
)

type Pool struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	PostIDs   []int  `json:"post_ids"`
	PostCount int    `json:"post_count"`
}

type Post struct {
	ID                 int     `json:"id"`
	MD5                string  `json:"md5"`
	FileExt            string  `json:"file_ext"`
	FileURL            string  `json:"file_url"`
	ImageWidth         int     `json:"image_width"`
	ImageHeight        int     `json:"image_height"`
	Rating             string  `json:"rating"`
	TagStringGeneral   string  `json:"tag_string_general"`
	TagStringCharacter string  `json:"tag_string_character"`
	TagStringCopyright string  `json:"tag_string_copyright"`
	TagStringArtist    string  `json:"tag_string_artist"`
	TagStringMeta      string  `json:"tag_string_meta"`
	ParentID           *int    `json:"parent_id"`
	HasChildren        bool    `json:"has_children"`
	Source             string  `json:"source"`
	CreatedAt          string  `json:"created_at"`
	LastNotedAt        *string `json:"last_noted_at"`
	IsDeleted          bool    `json:"is_deleted"`
	IsBanned           bool    `json:"is_banned"`
}

type Note struct {
	ID        int    `json:"id"`
	PostID    int    `json:"post_id"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Body      string `json:"body"`
	IsActive  bool   `json:"is_active"`
	UpdatedAt string `json:"updated_at"`
}

type ArtistCommentary struct {
	PostID                int    `json:"post_id"`
	OriginalTitle         string `json:"original_title"`
	OriginalDescription   string `json:"original_description"`
	TranslatedTitle       string `json:"translated_title"`
	TranslatedDescription string `json:"translated_description"`
}

// Library is what the scraper needs from mokou's library.
type Library interface {
	HasMD5(md5 string) bool
}

type Options struct {
	Pool      int
	Tags      string // any Danbooru search; used when Pool is 0
	Full      bool   // re-fetch notes for every post, not only changed ones
	DryRun    bool
	DestDir   string // absolute folder for new images
	Store     *store.Store
	Library   Library
	SkipVideo bool
	Progress  func(done, total int, msg string)
}

type Stats struct {
	Posts      int
	NewImages  int
	HadImage   int
	Skipped    int
	NotesPosts int
	NoteCount  int
	Commentary int
	Errors     int
}

func (s Stats) String() string {
	return fmt.Sprintf("%d posts: %d new images, %d already had, %d skipped; notes on %d posts (%d notes), %d commentaries, %d errors",
		s.Posts, s.NewImages, s.HadImage, s.Skipped, s.NotesPosts, s.NoteCount, s.Commentary, s.Errors)
}

var videoExt = map[string]bool{"mp4": true, "webm": true, "zip": true, "swf": true}

// Scrape mirrors a pool or tag search into the library.
func (c *Client) Scrape(ctx context.Context, o Options) (Stats, error) {
	var st Stats
	progress := o.Progress
	if progress == nil {
		progress = func(int, int, string) {}
	}
	query := strings.TrimSpace(o.Tags)
	positions := map[int]int{}
	if o.Pool > 0 {
		var pool Pool
		progress(0, 0, fmt.Sprintf("Reading pool %d", o.Pool))
		if err := c.GetJSON(ctx, fmt.Sprintf("/pools/%d.json", o.Pool), nil, &pool); err != nil {
			return st, fmt.Errorf("pool %d: %w", o.Pool, err)
		}
		for i, id := range pool.PostIDs {
			positions[id] = i
		}
		query = strings.TrimSpace(fmt.Sprintf("pool:%d %s", o.Pool, o.Tags))
		progress(0, len(pool.PostIDs), fmt.Sprintf("Pool %q has %d posts", pool.Name, len(pool.PostIDs)))
	}
	if query == "" {
		return st, errors.New("nothing to download: give a pool ID (for example --pool 11667) or a Danbooru tag search (for example --tags \"smug translated\"), or set danbooru.default_pool")
	}

	// 1. Post metadata, 200 per page.
	var posts []Post
	for page := 1; ; page++ {
		var batch []Post
		q := url.Values{"tags": {query}, "limit": {"200"}, "page": {strconv.Itoa(page)}}
		if err := c.GetJSON(ctx, "/posts.json", q, &batch); err != nil {
			return st, fmt.Errorf("posts page %d: %w", page, err)
		}
		posts = append(posts, batch...)
		progress(len(posts), max(len(positions), len(posts)), fmt.Sprintf("Read %d posts", len(posts)))
		if len(batch) < 200 {
			break
		}
		if page >= 1000 {
			break
		}
	}
	st.Posts = len(posts)

	// Which posts need notes fetched?
	existing := map[int]*store.Source{}
	var needNotes []int
	var allIDs []int
	for _, p := range posts {
		allIDs = append(allIDs, p.ID)
		if p.MD5 == "" {
			continue
		}
		old, _ := o.Store.ReadSource(p.MD5)
		existing[p.ID] = old
		noted := ""
		if p.LastNotedAt != nil {
			noted = *p.LastNotedAt
		}
		if noted == "" {
			continue
		}
		if o.Full || old == nil || old.LastNotedAt != noted {
			needNotes = append(needNotes, p.ID)
		}
	}

	// 2. Notes, in batches of 100 post IDs.
	notesBy := map[int][]Note{}
	fetchedNotes := map[int]bool{}
	for i := 0; i < len(needNotes); i += 100 {
		chunk := needNotes[i:min(i+100, len(needNotes))]
		ns, err := c.fetchNotes(ctx, chunk)
		if err != nil {
			return st, err
		}
		for _, id := range chunk {
			fetchedNotes[id] = true
		}
		for _, n := range ns {
			if n.IsActive {
				notesBy[n.PostID] = append(notesBy[n.PostID], n)
			}
		}
		progress(min(i+100, len(needNotes)), len(needNotes), fmt.Sprintf("Read notes for %d of %d posts", min(i+100, len(needNotes)), len(needNotes)))
	}

	// 3. Artist commentary, in batches of 100.
	comm := map[int]ArtistCommentary{}
	for i := 0; i < len(allIDs); i += 100 {
		chunk := allIDs[i:min(i+100, len(allIDs))]
		var batch []ArtistCommentary
		q := url.Values{"search[post_id]": {joinIDs(chunk)}, "limit": {"1000"}}
		if err := c.GetJSON(ctx, "/artist_commentaries.json", q, &batch); err != nil {
			c.Log("  artist commentary unavailable (%v); continuing", err)
			break
		}
		for _, a := range batch {
			comm[a.PostID] = a
		}
	}

	// 4. Images and source.json.
	for i, p := range posts {
		if err := ctx.Err(); err != nil {
			return st, err
		}
		progress(i+1, len(posts), fmt.Sprintf("Post %d", p.ID))
		if p.MD5 == "" || p.FileURL == "" {
			st.Skipped++
			c.Log("  post %d: no file URL (deleted, banned or restricted); skipped", p.ID)
			continue
		}
		if o.SkipVideo && videoExt[p.FileExt] {
			st.Skipped++
			continue
		}
		src := buildSource(c.BaseURL, p, existing[p.ID])
		if pos, ok := positions[p.ID]; ok {
			src.Pools = mergePool(src.Pools, store.PoolRef{ID: o.Pool, Position: pos})
		}
		if fetchedNotes[p.ID] {
			src.Notes = convertNotes(notesBy[p.ID])
		}
		if p.LastNotedAt == nil {
			src.Notes = nil
		}
		if len(src.Notes) > 0 {
			st.NotesPosts++
			st.NoteCount += len(src.Notes)
		}
		if a, ok := comm[p.ID]; ok {
			src.Commentary = &store.Commentary{
				OriginalTitle: a.OriginalTitle, OriginalDescription: a.OriginalDescription,
				TranslatedTitle: a.TranslatedTitle, TranslatedDescription: a.TranslatedDescription,
			}
			st.Commentary++
		}
		if o.DryRun {
			continue
		}
		if o.Library != nil && o.Library.HasMD5(p.MD5) {
			st.HadImage++
		} else {
			name := fmt.Sprintf("danbooru-%d.%s", p.ID, p.FileExt)
			if err := c.downloadVerified(ctx, p.FileURL, p.MD5, o.DestDir, name); err != nil {
				if errors.Is(err, ErrBlocked) || ctx.Err() != nil {
					return st, err
				}
				st.Errors++
				c.Log("  post %d: %v", p.ID, err)
				continue
			}
			st.NewImages++
		}
		if err := o.Store.WriteSource(p.MD5, src); err != nil {
			return st, err
		}
	}
	return st, nil
}

// fetchNotes gets notes for several posts in one request, falling back to
// one request per post if the list form is refused.
func (c *Client) fetchNotes(ctx context.Context, ids []int) ([]Note, error) {
	var out []Note
	q := url.Values{"search[post_id]": {joinIDs(ids)}, "search[is_active]": {"true"}, "limit": {"1000"}}
	err := c.GetJSON(ctx, "/notes.json", q, &out)
	if err == nil {
		if len(out) < 1000 {
			return out, nil
		}
		// A full page might be truncated: fall back to per-post requests.
		out = nil
	} else {
		var he *HTTPError
		if !errors.As(err, &he) {
			return nil, err
		}
		c.Log("  batched notes refused (%v); fetching per post", err)
	}
	for _, id := range ids {
		var ns []Note
		q := url.Values{"search[post_id]": {strconv.Itoa(id)}, "search[is_active]": {"true"}, "limit": {"1000"}}
		if err := c.GetJSON(ctx, "/notes.json", q, &ns); err != nil {
			return nil, fmt.Errorf("notes for post %d: %w", id, err)
		}
		out = append(out, ns...)
	}
	return out, nil
}

func joinIDs(ids []int) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = strconv.Itoa(id)
	}
	return strings.Join(s, ",")
}

func mergePool(list []store.PoolRef, p store.PoolRef) []store.PoolRef {
	for i := range list {
		if list[i].ID == p.ID {
			list[i] = p
			return list
		}
	}
	return append(list, p)
}

func fields(s string) []string { return strings.Fields(s) }

func buildSource(base string, p Post, old *store.Source) *store.Source {
	src := &store.Source{}
	if old != nil {
		*src = *old
	}
	src.Site = "danbooru"
	src.PostID = p.ID
	src.PostURL = fmt.Sprintf("%s/posts/%d", base, p.ID)
	src.MD5 = p.MD5
	src.Ext = p.FileExt
	src.Width = p.ImageWidth
	src.Height = p.ImageHeight
	src.Rating = p.Rating
	src.Tags = store.SourceTags{
		General:   fields(p.TagStringGeneral),
		Character: fields(p.TagStringCharacter),
		Copyright: fields(p.TagStringCopyright),
		Artist:    fields(p.TagStringArtist),
		Meta:      fields(p.TagStringMeta),
	}
	src.ParentID = 0
	if p.ParentID != nil {
		src.ParentID = *p.ParentID
	}
	src.HasChildren = p.HasChildren
	src.SourceURL = p.Source
	src.CreatedAt = p.CreatedAt
	src.LastNotedAt = ""
	if p.LastNotedAt != nil {
		src.LastNotedAt = *p.LastNotedAt
	}
	src.DeletedUpstream = p.IsDeleted
	src.FetchedAt = time.Now().UTC()
	return src
}

func convertNotes(ns []Note) []store.Note {
	out := make([]store.Note, 0, len(ns))
	for _, n := range ns {
		d, t := notes.Split(n.Body)
		out = append(out, store.Note{
			ID: n.ID, X: n.X, Y: n.Y, W: n.Width, H: n.Height,
			HTML: n.Body, Dialogue: d, TN: t, UpdatedAt: n.UpdatedAt,
		})
	}
	// Reading order: top to bottom, then left to right.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && (out[j].Y < out[j-1].Y-10 || (abs(out[j].Y-out[j-1].Y) <= 10 && out[j].X < out[j-1].X)); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// downloadVerified saves a file and checks its MD5, retrying a couple of times.
func (c *Client) downloadVerified(ctx context.Context, fileURL, wantMD5, dir, name string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		tmp, err := os.CreateTemp(dir, ".download-*")
		if err != nil {
			return err
		}
		h := md5.New()
		err = c.Download(ctx, fileURL, io.MultiWriter(tmp, h))
		tmp.Close()
		if err != nil {
			os.Remove(tmp.Name())
			lastErr = err
			if errors.Is(err, ErrBlocked) || ctx.Err() != nil {
				return err
			}
			continue
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != wantMD5 {
			os.Remove(tmp.Name())
			lastErr = fmt.Errorf("checksum mismatch (got %s, want %s)", got, wantMD5)
			continue
		}
		if err := os.Chmod(tmp.Name(), 0o644); err != nil {
			return err
		}
		return os.Rename(tmp.Name(), scan.UniquePath(dir, name))
	}
	return lastErr
}
