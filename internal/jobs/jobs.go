// Package jobs runs the long tasks (scrape, tag, embed, reindex) for both the
// command line and the web UI's Jobs page.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mokou-meme/internal/ai"
	"mokou-meme/internal/danbooru"
	"mokou-meme/internal/library"
	"mokou-meme/internal/search"
	"mokou-meme/internal/store"
)

// Reporter receives progress from a running task.
type Reporter interface {
	Progress(done, total int, msg string)
	Logf(format string, args ...any)
	// Summary is the one-line outcome shown when the task ends.
	Summary(s string)
}

// Prog is how the user runs mokou-meme (e.g. "./mokou-meme-linux-amd64"), for advice in messages.
var Prog = "mokou-meme"

// ---- scrape ----

type ScrapeOptions struct {
	Pool   int
	Tags   string
	Full   bool
	DryRun bool
}

func Scrape(ctx context.Context, lib *library.Library, o ScrapeOptions, r Reporter) error {
	cfg := lib.Cfg
	c := danbooru.NewClient(cfg.Danbooru.BaseURL, cfg.Danbooru.UserID, cfg.Danbooru.Login, cfg.Danbooru.APIKey, cfg.Danbooru.RatePerSec)
	c.Log = r.Logf
	if cfg.Danbooru.UserID == 0 {
		r.Logf("Note: set your Danbooru user ID (danbooru.user_id in mokou.toml, or MOKOU_DANBOORU_USER_ID); Danbooru asks API clients to include it in the User-Agent.")
	}
	r.Logf("User-Agent: %s, %.1f request/s", c.UserAgent(), cfg.Danbooru.RatePerSec)
	dest := filepath.Join(cfg.LibraryDir(), filepath.FromSlash(cfg.Danbooru.Dest))
	stats, err := c.Scrape(ctx, danbooru.Options{
		Pool: o.Pool, Tags: o.Tags, Full: o.Full, DryRun: o.DryRun,
		DestDir: dest, Store: lib.Store, Library: lib, SkipVideo: cfg.Danbooru.SkipVideo,
		Progress: r.Progress,
	})
	r.Logf("%s", stats)
	r.Summary(stats.String())
	if rerr := lib.Reload(); rerr != nil && err == nil {
		err = rerr
	}
	return err
}

// ---- tag ----

type TagOptions struct {
	Where         string // a search query that selects memes, e.g. "in:_inbox"
	Force         bool
	PromptChanged bool
	Limit         int
	NoEmbed       bool
	MD5s          []string // explicit list (from the UI)
}

func selectForTagging(lib *library.Library, o TagOptions) []*library.Meme {
	var pool []*library.Meme
	if len(o.MD5s) > 0 {
		for _, h := range o.MD5s {
			if m := lib.Get(h); m != nil {
				pool = append(pool, m)
			}
		}
	} else if o.Where != "" {
		res := lib.Search(context.Background(), library.SearchRequest{Q: o.Where, Mode: search.ModeExact, Sort: "name", Limit: 1 << 30})
		pool = res.Memes
	} else {
		pool = lib.All()
	}
	var out []*library.Meme
	for _, m := range pool {
		switch {
		case o.Force || len(o.MD5s) > 0:
		case m.AI == nil || m.AI.Error != "":
		case o.PromptChanged && m.AI.PromptVersion < ai.PromptVersion:
		default:
			continue
		}
		if m.Trashed() && len(o.MD5s) == 0 {
			continue
		}
		out = append(out, m)
		if o.Limit > 0 && len(out) >= o.Limit {
			break
		}
	}
	return out
}

func newAIClient(lib *library.Library) *ai.Client {
	cfg := lib.Cfg
	return ai.NewClient(cfg.AI.BaseURL, cfg.AI.APIKey, time.Duration(cfg.AI.TimeoutSeconds)*time.Second)
}

// CheckServer returns the models the AI server offers, or an error explaining
// how to start it.
func CheckServer(ctx context.Context, lib *library.Library) ([]string, error) {
	c := newAIClient(lib)
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ids, err := c.Models(cctx)
	if err != nil {
		return nil, fmt.Errorf("the AI server at %s is not answering (%v). Run '%s ai setup' to install or start llmster", lib.Cfg.AI.BaseURL, err, Prog)
	}
	return ids, nil
}

func Tag(ctx context.Context, lib *library.Library, o TagOptions, r Reporter) error {
	if _, err := CheckServer(ctx, lib); err != nil {
		return err
	}
	cfg := lib.Cfg
	t := &ai.Tagger{
		Client: newAIClient(lib), Model: cfg.AI.ChatModel, Emotions: cfg.AI.Emotions,
		MaxImageSide: cfg.AI.MaxImageSide, Thinking: cfg.AI.Thinking, Temperature: cfg.AI.Temperature,
		MaxTokens: cfg.AI.MaxTokens, LibraryHint: cfg.AI.LibraryHint,
	}
	todo := selectForTagging(lib, o)
	if len(todo) == 0 {
		r.Progress(0, 0, "Nothing to tag")
		r.Summary("Nothing to tag: every image already has AI tags")
		return nil
	}
	// Make sure the model loads before starting, so a load failure is one
	// clear message instead of one per image.
	r.Progress(0, len(todo), "Loading "+cfg.AI.ChatModel+" (the first load can take a minute)")
	if err := t.Ping(ctx); err != nil {
		return ModelError(cfg.AI.ChatModel, err)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r.Logf("Tagging %d images with %s", len(todo), cfg.AI.ChatModel)
	type result struct {
		m   *library.Meme
		err error
		dur time.Duration
	}
	work := make(chan *library.Meme)
	results := make(chan result)
	var wg sync.WaitGroup
	debugDir := filepath.Join(cfg.CacheDir(), "ai-debug")
	for i := 0; i < cfg.AI.Concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for m := range work {
				start := time.Now()
				path := filepath.Join(cfg.LibraryDir(), filepath.FromSlash(m.Primary().Path))
				layer, err := t.Tag(ctx, m, path)
				switch {
				case err == nil:
					err = lib.Store.WriteAI(m.MD5, layer)
				case ctx.Err() == nil:
					var te *ai.TagError
					if errors.As(err, &te) {
						dump := map[string]any{"image": m.Primary().Path, "model": cfg.AI.ChatModel, "error": te.Msg, "attempts": te.Attempts}
						p := filepath.Join(debugDir, m.MD5+".json")
						if store.WriteJSONAtomic(p, dump) == nil {
							err = fmt.Errorf("%w (details: %s)", err, p)
						}
					}
					// Keep an earlier good result; record the failure only when there is none.
					if m.AI == nil || m.AI.Error != "" {
						_ = lib.Store.WriteAI(m.MD5, &store.AI{Model: cfg.AI.ChatModel, PromptVersion: ai.PromptVersion, GeneratedAt: time.Now().UTC(), Error: err.Error()})
					}
				}
				select {
				case results <- result{m, err, time.Since(start)}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		defer close(work)
		for _, m := range todo {
			select {
			case work <- m:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() { wg.Wait(); close(results) }()

	done, failed := 0, 0
	var consecutive int
	var stopErr error
	var tagged []string
	for res := range results {
		done++
		if res.err != nil {
			failed++
			consecutive++
			r.Logf("  %s: %v", res.m.Name(), res.err)
			var te *ai.TagError
			switch {
			case errors.As(res.err, &te) && te.Fatal:
				stopErr = ModelError(cfg.AI.ChatModel, res.err)
			case consecutive >= 5:
				stopErr = fmt.Errorf("stopping after 5 failures in a row; last: %w", res.err)
			}
		} else {
			consecutive = 0
			tagged = append(tagged, res.m.MD5)
		}
		r.Progress(done, len(todo), fmt.Sprintf("%s (%.1fs) · %d tagged, %d failed", res.m.Name(), res.dur.Seconds(), done-failed, failed))
		if stopErr != nil {
			cancel()
			go func() {
				for range results { // let workers finish
				}
			}()
			break
		}
		// Refresh in small batches so the UI sees progress without rebuilding constantly.
		if len(tagged) >= 10 {
			lib.Refresh(tagged...)
			tagged = nil
		}
	}
	if len(tagged) > 0 {
		lib.Refresh(tagged...)
	}
	summary := fmt.Sprintf("Tagged %d of %d", done-failed, len(todo))
	if failed > 0 {
		summary += fmt.Sprintf(", %d failed", failed)
	}
	r.Logf("%s", summary)
	r.Summary(summary)
	if stopErr != nil {
		return stopErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !o.NoEmbed {
		if err := Embed(ctx, lib, false, r); err != nil {
			return fmt.Errorf("tags saved, but search vectors failed: %w", err)
		}
		r.Summary(summary)
	}
	return nil
}

// ModelError explains a model that cannot be used.
func ModelError(model string, err error) error {
	var mm *ai.ModelMismatch
	if errors.As(err, &mm) {
		return fmt.Errorf("%v. Run '%s ai setup' to download and load %s, or set chat_model = %q in mokou.toml to use the loaded one", err, Prog, mm.Asked, mm.Got)
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	if strings.Contains(low, "failed to load") || strings.Contains(low, "out of memory") {
		return fmt.Errorf("LM Studio could not load %s (%s). This usually means the GPU is out of memory because another model is still loaded. "+
			"Check with 'lms ps', free memory with 'lms unload --all', then run '%s ai setup' again, or pick a smaller model", model, msg, Prog)
	}
	return fmt.Errorf("the model %s cannot be used: %s. Run '%s ai setup' to download and load it", model, msg, Prog)
}

// ---- embed ----

func Embed(ctx context.Context, lib *library.Library, force bool, r Reporter) error {
	if _, err := CheckServer(ctx, lib); err != nil {
		return err
	}
	cfg := lib.Cfg
	c := newAIClient(lib)
	type item struct {
		md5, text, hash string
	}
	var todo []item
	for _, m := range lib.All() {
		text := m.EmbedText()
		if text == "" {
			continue
		}
		h := ai.TextHash(cfg.AI.EmbedModel+fmt.Sprint(cfg.AI.EmbedDims), text)
		if !force && lib.VectorHash(m.MD5, cfg.AI.EmbedModel) == h {
			continue
		}
		todo = append(todo, item{m.MD5, text, h})
	}
	r.Logf("Embedding %d images with %s", len(todo), cfg.AI.EmbedModel)
	const batch = 16
	for i := 0; i < len(todo); i += batch {
		if err := ctx.Err(); err != nil {
			return err
		}
		chunk := todo[i:min(i+batch, len(todo))]
		inputs := make([]string, len(chunk))
		for j, it := range chunk {
			inputs[j] = cfg.AI.EmbedDocPrefix + it.text
		}
		vecs, err := c.Embed(ctx, cfg.AI.EmbedModel, inputs, cfg.AI.EmbedDims)
		if err != nil {
			return fmt.Errorf("embedding: %w (is %s loaded?)", err, cfg.AI.EmbedModel)
		}
		for j, it := range chunk {
			if err := lib.StoreVector(it.md5, cfg.AI.EmbedModel, it.hash, vecs[j]); err != nil {
				return err
			}
		}
		r.Progress(min(i+batch, len(todo)), len(todo), "Computing search vectors")
	}
	r.Summary(fmt.Sprintf("Search vectors updated for %d images", len(todo)))
	return lib.ReloadVectors()
}

// ---- manager for the web UI ----

type Job struct {
	ID        int
	Kind      string
	Started   time.Time
	Finished  time.Time
	Done      int
	Total     int
	Msg       string
	Summary   string
	Log       []string
	Err       string
	Dismissed bool
	cancel    context.CancelFunc
}

func (j *Job) Running() bool { return j.Finished.IsZero() }

func (j *Job) Percent() int {
	if j.Total <= 0 {
		return 0
	}
	return j.Done * 100 / j.Total
}

type Manager struct {
	mu   sync.Mutex
	jobs []*Job
	next int
	lib  *library.Library
}

func NewManager(lib *library.Library) *Manager { return &Manager{lib: lib} }

var ErrBusy = errors.New("another job is running; wait for it or cancel it")

// Start launches a job in the background. Only one runs at a time.
func (m *Manager) Start(kind string, run func(ctx context.Context, lib *library.Library, r Reporter) error) (*Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.Running() {
			return nil, ErrBusy
		}
	}
	m.next++
	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{ID: m.next, Kind: kind, Started: time.Now(), cancel: cancel}
	m.jobs = append(m.jobs, j)
	if len(m.jobs) > 20 {
		m.jobs = m.jobs[len(m.jobs)-20:]
	}
	go func() {
		err := run(ctx, m.lib, &jobReporter{m: m, j: j})
		m.mu.Lock()
		defer m.mu.Unlock()
		j.Finished = time.Now()
		if err != nil {
			if errors.Is(err, context.Canceled) {
				j.Err = "cancelled"
			} else {
				j.Err = err.Error()
			}
		}
		cancel()
	}()
	return j, nil
}

func (m *Manager) Cancel(id int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.ID == id && j.cancel != nil {
			j.cancel()
		}
	}
}

// Dismiss hides a finished job from the header indicator.
func (m *Manager) Dismiss(id int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.ID == id && !j.Running() {
			j.Dismissed = true
		}
	}
}

// Snapshot returns copies of recent jobs, newest first.
func (m *Manager) Snapshot() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Job, 0, len(m.jobs))
	for i := len(m.jobs) - 1; i >= 0; i-- {
		j := *m.jobs[i]
		j.Log = append([]string(nil), j.Log...)
		out = append(out, j)
	}
	return out
}

type jobReporter struct {
	m *Manager
	j *Job
}

func (r *jobReporter) Progress(done, total int, msg string) {
	r.m.mu.Lock()
	r.j.Done, r.j.Total, r.j.Msg = done, total, msg
	r.m.mu.Unlock()
}

func (r *jobReporter) Summary(s string) {
	r.m.mu.Lock()
	r.j.Summary = s
	r.m.mu.Unlock()
}

func (r *jobReporter) Logf(format string, args ...any) {
	r.m.mu.Lock()
	r.j.Log = append(r.j.Log, time.Now().Format("15:04:05 ")+fmt.Sprintf(format, args...))
	if len(r.j.Log) > 300 {
		r.j.Log = r.j.Log[len(r.j.Log)-300:]
	}
	r.m.mu.Unlock()
}
