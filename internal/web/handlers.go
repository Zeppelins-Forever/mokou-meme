package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"mokou-meme/internal/jobs"
	"mokou-meme/internal/library"
	"mokou-meme/internal/notes"
	"mokou-meme/internal/scan"
	"mokou-meme/internal/search"
	"mokou-meme/internal/store"
)

type pageData struct {
	Title       string
	Page        string
	Q           string
	Mode        string
	Sort        string
	Hide        bool
	Theme       string
	Folders     *library.FolderNode
	FlatFolders []*library.FolderNode
	Active      string // active in: folder path, for highlighting
	Count       int
	InboxCount  int
	TLS         bool
	Pill        pillData
	Results     *resultsData
	Meme        *memeData
	Inbox       *inboxData
	Jobs        *jobsData
}

type filterChip struct {
	Label     string
	RemoveURL string
	Folder    bool
}

type resultsData struct {
	Memes    []*library.Meme
	Total    int
	Offset   int
	Next     string
	Q        string
	Mode     string
	Hide     bool
	Semantic bool
	SemError string
	SortedBy string
	First    bool
	Recent   []*library.Meme
	Filters  []filterChip
	Took     string
	Vectors  int
}

type noteView struct {
	HTML     template.HTML
	Overlay  template.HTML
	Style    template.CSS
	Dialogue string
	TN       string
}

type memeData struct {
	M          *library.Meme
	Tags       library.TagGroups
	Hide       bool
	Notes      []noteView
	Commentary *store.Commentary
	Similar    []*library.Meme
	Q          string
	Full       bool
	Locations  []string
}

type inboxData struct {
	M      *library.Meme
	Hide   bool
	Count  int
	Skip   int
	Pinned []string
	Notes  []noteView
}

type jobsData struct {
	Jobs       []jobs.Job
	AIStatus   string
	AIModels   []string
	AIOK       bool
	Pool       int
	ChatModel  string
	EmbedModel string
	Vectors    int
	Total      int
	Untagged   int
	Orphans    int
}

// pillData is the header's background-task indicator.
type pillData struct {
	ID      int
	State   string // "", running, done, failed
	Label   string
	When    string
	Done    int
	Total   int
	Msg     string
	Summary string
	Err     string
	Log     []string
}

var jobLabels = map[string]string{
	"tag": "AI tagging", "embed": "Search vectors", "scrape": "Downloading", "rescan": "Rescanning",
}

func (s *Server) pill() pillData {
	js := s.jobs.Snapshot()
	if len(js) == 0 {
		return pillData{}
	}
	j := js[0]
	p := pillData{ID: j.ID, Label: jobLabels[j.Kind], Done: j.Done, Total: j.Total, Msg: j.Msg, Summary: j.Summary, Err: j.Err}
	if p.Label == "" {
		p.Label = j.Kind
	}
	if len(j.Log) > 10 {
		p.Log = j.Log[len(j.Log)-10:]
	} else {
		p.Log = j.Log
	}
	switch {
	case j.Running():
		p.State = "running"
		p.When = "running for " + time.Since(j.Started).Round(time.Second).String()
	case j.Dismissed:
		return pillData{ID: j.ID}
	case j.Err != "" && time.Since(j.Finished) < 30*time.Minute:
		p.State = "failed"
		p.When = "failed " + time.Since(j.Finished).Round(time.Second).String() + " ago"
	case j.Err == "" && time.Since(j.Finished) < 5*time.Minute:
		p.State = "done"
		p.When = "finished " + time.Since(j.Finished).Round(time.Second).String() + " ago"
	default:
		return pillData{ID: j.ID}
	}
	return p
}

func (s *Server) handlePill(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, "jobpill", s.pill())
}

func (s *Server) handleJobDismiss(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.FormValue("id"))
	s.jobs.Dismiss(id)
	trigger(w, "", "mokou:job")
	w.WriteHeader(http.StatusNoContent)
}

// ---- preferences ----

func (s *Server) hide(r *http.Request) bool {
	if c, err := r.Cookie("hide"); err == nil {
		return c.Value == "1"
	}
	return s.lib.Cfg.Server.HideSensitive
}

func theme(r *http.Request) string {
	if c, err := r.Cookie("theme"); err == nil && c.Value == "light" {
		return "light"
	}
	return "dark"
}

func (s *Server) handlePrefs(w http.ResponseWriter, r *http.Request) {
	set := func(name, v string) {
		http.SetCookie(w, &http.Cookie{Name: name, Value: v, Path: "/", MaxAge: 10 * 365 * 24 * 3600, SameSite: http.SameSiteLaxMode})
	}
	if r.FormValue("hide") != "" || r.FormValue("hide_present") != "" {
		if r.FormValue("hide") == "1" {
			set("hide", "1")
		} else {
			set("hide", "0")
		}
	}
	if t := r.FormValue("theme"); t == "light" || t == "dark" {
		set("theme", t)
	}
	w.Header().Set("HX-Refresh", "true")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) base(r *http.Request, page string) pageData {
	f := s.lib.Folders()
	inbox := 0
	for _, c := range f.Children {
		if c.Path == "_inbox" {
			inbox = c.Count
		}
	}
	q := r.URL.Query()
	return pageData{
		Page:        page,
		Q:           q.Get("q"),
		Mode:        q.Get("mode"),
		Sort:        q.Get("sort"),
		Hide:        s.hide(r),
		Theme:       theme(r),
		Folders:     f,
		FlatFolders: f.Flat(),
		Count:       s.lib.Count(),
		InboxCount:  inbox,
		TLS:         r.TLS != nil,
		Pill:        s.pill(),
	}
}

// ---- search ----

var filterRe = regexp.MustCompile(`(?:^|\s)(-?)(in|folder|tag|char|has|is|rating|ext|name|pool|post):("[^"]*"|\S+)`)

// withFolder replaces any in: filters in q with in:/path.
func withFolder(q, path string) string {
	q = removeFilters(q, "in", "folder")
	if path == "" {
		return q
	}
	return strings.TrimSpace(q + " in:" + quoteIfNeeded("/"+path))
}

func removeFilters(q string, keys ...string) string {
	return strings.TrimSpace(filterRe.ReplaceAllStringFunc(q, func(m string) string {
		sm := filterRe.FindStringSubmatch(m)
		for _, k := range keys {
			if sm[2] == k {
				return " "
			}
		}
		return m
	}))
}

func quoteIfNeeded(v string) string {
	if strings.ContainsAny(v, " \t") {
		return `"` + v + `"`
	}
	return v
}

func searchURL(q, mode, sort string) string {
	v := url.Values{}
	if q != "" {
		v.Set("q", q)
	}
	if mode != "" && mode != "all" {
		v.Set("mode", mode)
	}
	if sort != "" {
		v.Set("sort", sort)
	}
	if len(v) == 0 {
		return "/"
	}
	return "/?" + v.Encode()
}

func filterChips(q, mode, sort string) (chips []filterChip, active string) {
	for _, loc := range filterRe.FindAllStringSubmatchIndex(q, -1) {
		full := strings.TrimSpace(q[loc[0]:loc[1]])
		key := q[loc[4]:loc[5]]
		val := strings.Trim(q[loc[6]:loc[7]], `"`)
		rest := strings.TrimSpace(q[:loc[0]] + " " + q[loc[1]:])
		label := full
		isFolder := key == "in" || key == "folder"
		if isFolder {
			label = strings.TrimPrefix(val, "/")
			if strings.HasPrefix(full, "-") {
				label = "not " + label
			} else if active == "" {
				active = strings.TrimPrefix(val, "/")
			}
		}
		chips = append(chips, filterChip{Label: label, RemoveURL: searchURL(rest, mode, sort), Folder: isFolder})
	}
	return chips, active
}

func (s *Server) runSearch(r *http.Request) *resultsData {
	q := r.URL.Query()
	text := strings.TrimSpace(q.Get("q"))
	mode := q.Get("mode")
	if mode == "" {
		mode = s.lib.Cfg.Search.DefaultMode
	}
	sortBy := q.Get("sort")
	if sortBy == "" && strings.TrimSpace(search.Parse(text).Text()) == "" {
		sortBy = s.lib.Cfg.Server.DefaultSort
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	seed, _ := strconv.ParseInt(q.Get("seed"), 10, 64)
	if seed == 0 {
		seed = time.Now().UnixNano() % 1e9
	}
	start := time.Now()
	res := s.lib.Search(r.Context(), library.SearchRequest{
		Q: text, Mode: search.ParseMode(mode), Sort: sortBy, Offset: offset, Seed: seed,
	})
	took := time.Since(start)
	rd := &resultsData{
		Memes: res.Memes, Total: res.Total, Offset: offset, Q: text, Mode: mode,
		Hide: s.hide(r), Semantic: res.Semantic, SemError: res.SemError, SortedBy: res.SortedBy,
		First: offset == 0, Took: fmt.Sprintf("%.0f ms", float64(took.Microseconds())/1000),
		Vectors: s.lib.VectorCount(),
	}
	if next := offset + len(res.Memes); next < res.Total && len(res.Memes) > 0 {
		v := url.Values{"q": {text}, "mode": {mode}, "sort": {q.Get("sort")}, "offset": {strconv.Itoa(next)}, "seed": {strconv.FormatInt(seed, 10)}}
		rd.Next = "/results?" + v.Encode()
	}
	if rd.First {
		rd.Filters, _ = filterChips(text, q.Get("mode"), q.Get("sort"))
		if text == "" {
			rd.Recent = s.lib.Recent(12)
		}
	}
	return rd
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	d := s.base(r, "search")
	d.Results = s.runSearch(r)
	_, d.Active = filterChips(d.Q, d.Mode, d.Sort)
	d.Title = "mokou-meme"
	if d.Q != "" {
		d.Title = d.Q + " · mokou-meme"
	}
	s.render(w, "page", d)
}

func (s *Server) handleResults(w http.ResponseWriter, r *http.Request) {
	rd := s.runSearch(r)
	if rd.First && isHTMX(r) {
		w.Header().Set("HX-Replace-Url", searchURL(rd.Q, r.URL.Query().Get("mode"), r.URL.Query().Get("sort")))
	}
	if rd.First {
		s.render(w, "results", rd)
	} else {
		s.render(w, "more", rd)
	}
}

// ---- meme detail ----

func (s *Server) memeView(r *http.Request, m *library.Meme) *memeData {
	md := &memeData{M: m, Tags: m.Tags(), Hide: s.hide(r), Q: r.URL.Query().Get("q")}
	md.Notes = noteViews(m)
	if m.Source != nil && !m.Source.Commentary.Empty() {
		md.Commentary = m.Source.Commentary
	}
	md.Similar = s.lib.Similar(m.MD5, 12)
	for _, f := range m.Files {
		md.Locations = append(md.Locations, f.Path)
	}
	return md
}

func noteViews(m *library.Meme) []noteView {
	if m.Source == nil {
		return nil
	}
	W, H := m.Source.Width, m.Source.Height
	if W == 0 || H == 0 {
		W, H = m.Width(), m.Height()
	}
	var out []noteView
	for _, n := range m.Source.Notes {
		d, t := notes.Split(n.HTML)
		nv := noteView{
			HTML:     template.HTML(notes.SanitizeHTML(n.HTML)),
			Overlay:  template.HTML(notes.SanitizeHTML(n.HTML)),
			Dialogue: d,
			TN:       t,
		}
		if W > 0 && H > 0 {
			nv.Style = template.CSS(fmt.Sprintf("left:%.3f%%;top:%.3f%%;width:%.3f%%;height:%.3f%%",
				100*float64(n.X)/float64(W), 100*float64(n.Y)/float64(H),
				100*float64(n.W)/float64(W), 100*float64(n.H)/float64(H)))
		}
		out = append(out, nv)
	}
	return out
}

func (s *Server) handleMeme(w http.ResponseWriter, r *http.Request) {
	m := s.memeFromPath(w, r)
	if m == nil {
		return
	}
	s.renderMeme(w, r, m)
}

func (s *Server) renderMeme(w http.ResponseWriter, r *http.Request, m *library.Meme) {
	md := s.memeView(r, m)
	if isHTMX(r) {
		s.render(w, "meme", md)
		return
	}
	d := s.base(r, "meme")
	md.Full = true
	d.Meme = md
	d.Title = m.Caption() + " · mokou-meme"
	s.render(w, "page", d)
}

// afterEdit re-renders the detail view and tells the page the grid is stale.
func (s *Server) afterEdit(w http.ResponseWriter, r *http.Request, md5, toast string) {
	m := s.lib.Get(md5)
	trigger(w, toast, "mokou:changed")
	if m == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.renderMeme(w, r, m)
}

func (s *Server) handleAddTags(w http.ResponseWriter, r *http.Request) {
	m := s.memeFromPath(w, r)
	if m == nil {
		return
	}
	tags := library.SplitTags(r.FormValue("tags"))
	if err := s.lib.AddTags([]string{m.MD5}, tags); err != nil {
		httpError(w, r, err, 500)
		return
	}
	s.afterEdit(w, r, m.MD5, "")
}

func (s *Server) handleRemoveTag(w http.ResponseWriter, r *http.Request) {
	m := s.memeFromPath(w, r)
	if m == nil {
		return
	}
	if err := s.lib.RemoveTags([]string{m.MD5}, []string{r.FormValue("tag")}); err != nil {
		httpError(w, r, err, 500)
		return
	}
	s.afterEdit(w, r, m.MD5, "")
}

func (s *Server) handleUnreject(w http.ResponseWriter, r *http.Request) {
	m := s.memeFromPath(w, r)
	if m == nil {
		return
	}
	if err := s.lib.Unreject(m.MD5, r.FormValue("tag")); err != nil {
		httpError(w, r, err, 500)
		return
	}
	s.afterEdit(w, r, m.MD5, "")
}

func (s *Server) handleFav(w http.ResponseWriter, r *http.Request) {
	m := s.memeFromPath(w, r)
	if m == nil {
		return
	}
	if err := s.lib.SetFavorite([]string{m.MD5}, !m.Favorite()); err != nil {
		httpError(w, r, err, 500)
		return
	}
	s.afterEdit(w, r, m.MD5, "")
}

func (s *Server) handleText(w http.ResponseWriter, r *http.Request) {
	m := s.memeFromPath(w, r)
	if m == nil {
		return
	}
	if err := s.lib.SetText(m.MD5, r.FormValue("title"), r.FormValue("notes")); err != nil {
		httpError(w, r, err, 500)
		return
	}
	s.afterEdit(w, r, m.MD5, "Saved")
}

func (s *Server) handleMove(w http.ResponseWriter, r *http.Request) {
	m := s.memeFromPath(w, r)
	if m == nil {
		return
	}
	folder := trimForm(r, "folder")
	if _, err := s.lib.Move([]string{m.MD5}, folder); err != nil {
		httpError(w, r, err, 400)
		return
	}
	s.afterEdit(w, r, m.MD5, "Moved to "+displayFolder(folder))
}

func displayFolder(f string) string {
	f, _ = scan.SafeFolder(f)
	if f == "" {
		return "the library root"
	}
	return f
}

func (s *Server) handleTrash(w http.ResponseWriter, r *http.Request) {
	m := s.memeFromPath(w, r)
	if m == nil {
		return
	}
	if _, err := s.lib.Trash([]string{m.MD5}); err != nil {
		httpError(w, r, err, 500)
		return
	}
	s.afterEdit(w, r, m.MD5, "Moved to _trash (delete it from disk to remove it for good)")
}

func (s *Server) handleRetag(w http.ResponseWriter, r *http.Request) {
	m := s.memeFromPath(w, r)
	if m == nil {
		return
	}
	_, err := s.jobs.Start("tag", func(ctx context.Context, lib *library.Library, rep jobs.Reporter) error {
		return jobs.Tag(ctx, lib, jobs.TagOptions{MD5s: []string{m.MD5}}, rep)
	})
	if err != nil {
		httpError(w, r, err, 409)
		return
	}
	trigger(w, "", "mokou:job")
	s.render(w, "busy", "Tagging… progress is shown at the top of the page")
}

// ---- bulk ----

func (s *Server) handleBulk(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		httpError(w, r, err, 400)
		return
	}
	var md5s []string
	for _, h := range r.Form["md5"] {
		if store.ValidMD5(h) {
			md5s = append(md5s, h)
		}
	}
	if len(md5s) == 0 {
		httpError(w, r, errors.New("nothing selected"), 400)
		return
	}
	n := len(md5s)
	var msg string
	var err error
	switch r.URL.Query().Get("action") {
	case "addtags":
		tags := library.SplitTags(r.FormValue("bulk_tags"))
		if len(tags) == 0 {
			err = errors.New("type the tags to add first")
			break
		}
		err = s.lib.AddTags(md5s, tags)
		msg = fmt.Sprintf("Added %s to %d images", strings.Join(tags, ", "), n)
	case "removetags":
		tags := library.SplitTags(r.FormValue("bulk_tags"))
		if len(tags) == 0 {
			err = errors.New("type the tags to remove first")
			break
		}
		err = s.lib.RemoveTags(md5s, tags)
		msg = fmt.Sprintf("Removed %s from %d images", strings.Join(tags, ", "), n)
	case "move":
		folder := trimForm(r, "bulk_folder")
		_, err = s.lib.Move(md5s, folder)
		msg = fmt.Sprintf("Moved %d images to %s", n, displayFolder(folder))
	case "fav":
		err = s.lib.SetFavorite(md5s, true)
		msg = fmt.Sprintf("Favourited %d images", n)
	case "unfav":
		err = s.lib.SetFavorite(md5s, false)
		msg = fmt.Sprintf("Unfavourited %d images", n)
	case "trash":
		_, err = s.lib.Trash(md5s)
		msg = fmt.Sprintf("Moved %d images to _trash", n)
	case "retag":
		_, err = s.jobs.Start("tag", func(ctx context.Context, lib *library.Library, rep jobs.Reporter) error {
			return jobs.Tag(ctx, lib, jobs.TagOptions{MD5s: md5s}, rep)
		})
		msg = fmt.Sprintf("AI tagging %d images; progress is shown at the top", n)
	default:
		err = errors.New("unknown action")
	}
	if err != nil {
		httpError(w, r, err, 400)
		return
	}
	trigger(w, msg, "mokou:refresh", "mokou:job")
	w.WriteHeader(http.StatusNoContent)
}

// ---- inbox ----

func (s *Server) pinned() []string {
	if p := s.lib.Cfg.Inbox.Pinned; len(p) > 0 {
		if len(p) > 9 {
			p = p[:9]
		}
		return p
	}
	flat := s.lib.Folders().Flat()
	sort.SliceStable(flat, func(i, j int) bool { return flat[i].Count > flat[j].Count })
	var out []string
	for _, f := range flat {
		if strings.HasPrefix(f.Path, "_") {
			continue
		}
		out = append(out, f.Path)
		if len(out) == 9 {
			break
		}
	}
	return out
}

func (s *Server) inboxView(r *http.Request, skip int) *inboxData {
	res := s.lib.Search(r.Context(), library.SearchRequest{Q: "in:/_inbox", Mode: search.ModeExact, Sort: "oldest", Offset: skip, Limit: 1})
	if skip > 0 && len(res.Memes) == 0 && res.Total > 0 {
		skip = 0
		res = s.lib.Search(r.Context(), library.SearchRequest{Q: "in:/_inbox", Mode: search.ModeExact, Sort: "oldest", Limit: 1})
	}
	d := &inboxData{Count: res.Total, Skip: skip, Pinned: s.pinned(), Hide: s.hide(r)}
	if len(res.Memes) > 0 {
		d.M = res.Memes[0]
		d.Notes = noteViews(d.M)
	}
	return d
}

func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request) {
	skip, _ := strconv.Atoi(r.URL.Query().Get("skip"))
	if isHTMX(r) {
		s.render(w, "inbox", s.inboxView(r, skip))
		return
	}
	d := s.base(r, "inbox")
	d.Title = "Inbox · mokou-meme"
	d.Inbox = s.inboxView(r, skip)
	s.render(w, "page", d)
}

func (s *Server) handleInboxSort(w http.ResponseWriter, r *http.Request) {
	h := r.FormValue("md5")
	skip, _ := strconv.Atoi(r.FormValue("skip"))
	if !store.ValidMD5(h) || s.lib.Get(h) == nil {
		httpError(w, r, errors.New("unknown image"), 404)
		return
	}
	if tags := library.SplitTags(r.FormValue("tags")); len(tags) > 0 {
		if err := s.lib.AddTags([]string{h}, tags); err != nil {
			httpError(w, r, err, 500)
			return
		}
	}
	folder := trimForm(r, "folder")
	if folder == "" {
		folder = trimForm(r, "other_folder")
	}
	if folder == "" {
		httpError(w, r, errors.New("pick a folder"), 400)
		return
	}
	if _, err := s.lib.Move([]string{h}, folder); err != nil {
		httpError(w, r, err, 400)
		return
	}
	trigger(w, "Moved to "+displayFolder(folder))
	s.render(w, "inbox", s.inboxView(r, skip))
}

// ---- upload ----

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		httpError(w, r, err, 400)
		return
	}
	folder := trimForm(r, "folder")
	added, dups := 0, 0
	var errs []string
	for _, fh := range r.MultipartForm.File["files"] {
		f, err := fh.Open()
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		_, dup, err := s.lib.Upload(fh.Filename, f, folder)
		f.Close()
		switch {
		case err != nil:
			errs = append(errs, err.Error())
		case dup:
			dups++
		default:
			added++
		}
	}
	if err := s.lib.Reload(); err != nil {
		errs = append(errs, err.Error())
	}
	msg := fmt.Sprintf("Added %d image(s) to %s", added, displayFolder(orDefault(folder, "_inbox")))
	if dups > 0 {
		msg += fmt.Sprintf("; %d already in the library", dups)
	}
	if len(errs) > 0 {
		msg += "; errors: " + strings.Join(errs, "; ")
	}
	trigger(w, msg, "mokou:refresh")
	if isHTMX(r) || r.Header.Get("X-Requested-With") != "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/inbox", http.StatusSeeOther)
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// ---- picks ----

func (s *Server) handlePick(w http.ResponseWriter, r *http.Request) {
	h := r.FormValue("md5")
	if !store.ValidMD5(h) {
		http.Error(w, "bad hash", 400)
		return
	}
	if err := s.lib.RecordPick(h, r.FormValue("q")); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- jobs ----

func (s *Server) jobsView(r *http.Request) *jobsData {
	cfg := s.lib.Cfg
	d := &jobsData{Jobs: s.jobs.Snapshot(), Pool: cfg.Danbooru.DefaultPool, ChatModel: cfg.AI.ChatModel, EmbedModel: cfg.AI.EmbedModel, Vectors: s.lib.VectorCount()}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	ids, err := s.aiCli.Models(ctx)
	if err != nil {
		d.AIStatus = fmt.Sprintf("Not reachable at %s. Start the AI server (LM Studio or llmster) and check ai.base_url / MOKOU_AI_BASE_URL. Without Docker, '%s ai setup' does this for you.", cfg.AI.BaseURL, jobs.Prog)
	} else {
		d.AIOK = true
		d.AIModels = ids
		d.AIStatus = fmt.Sprintf("Connected to %s", cfg.AI.BaseURL)
	}
	all := s.lib.All()
	d.Total = len(all)
	for _, m := range all {
		if !m.HasAI() && !m.Trashed() {
			d.Untagged++
		}
	}
	d.Orphans = len(s.lib.Orphans())
	return d
}

func (s *Server) handleJobs(w http.ResponseWriter, r *http.Request) {
	d := s.base(r, "jobs")
	d.Title = "Jobs · mokou-meme"
	d.Jobs = s.jobsView(r)
	s.render(w, "page", d)
}

func (s *Server) handleJobsStatus(w http.ResponseWriter, r *http.Request) {
	s.render(w, "jobstatus", s.jobs.Snapshot())
}

func (s *Server) handleJobStart(w http.ResponseWriter, r *http.Request) {
	kind := r.FormValue("kind")
	var run func(ctx context.Context, lib *library.Library, rep jobs.Reporter) error
	switch kind {
	case "scrape":
		pool, _ := strconv.Atoi(r.FormValue("pool"))
		o := jobs.ScrapeOptions{Pool: pool, Tags: trimForm(r, "tags"), Full: r.FormValue("full") != ""}
		run = func(ctx context.Context, lib *library.Library, rep jobs.Reporter) error {
			return jobs.Scrape(ctx, lib, o, rep)
		}
	case "tag":
		o := jobs.TagOptions{Where: trimForm(r, "where"), Force: r.FormValue("force") != "", PromptChanged: r.FormValue("prompt_changed") != ""}
		run = func(ctx context.Context, lib *library.Library, rep jobs.Reporter) error {
			return jobs.Tag(ctx, lib, o, rep)
		}
	case "embed":
		force := r.FormValue("force") != ""
		run = func(ctx context.Context, lib *library.Library, rep jobs.Reporter) error {
			return jobs.Embed(ctx, lib, force, rep)
		}
	case "rescan":
		run = func(ctx context.Context, lib *library.Library, rep jobs.Reporter) error {
			rep.Progress(0, 1, "Rescanning")
			if err := lib.Reload(); err != nil {
				return err
			}
			pairs, err := lib.RelinkOrphans(false)
			rep.Logf("Rescanned %d images; re-linked %d orphaned metadata folders", lib.Count(), len(pairs))
			rep.Progress(1, 1, "Done")
			return err
		}
	default:
		httpError(w, r, errors.New("unknown job"), 400)
		return
	}
	if _, err := s.jobs.Start(kind, run); err != nil {
		httpError(w, r, err, 409)
		return
	}
	trigger(w, "Started "+jobLabels[kind], "mokou:job")
	s.render(w, "jobstatus", s.jobs.Snapshot())
}

func (s *Server) handleJobCancel(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.FormValue("id"))
	s.jobs.Cancel(id)
	trigger(w, "Cancelling…", "mokou:job")
	s.render(w, "jobstatus", s.jobs.Snapshot())
}

// ---- template helpers ----

func (s *Server) funcs() template.FuncMap {
	return template.FuncMap{
		"folderURL":  func(q, path string) string { return searchURL(withFolder(q, path), "", "") },
		"folderOnly": func(path string) string { return searchURL(withFolder("", path), "", "") },
		"tagURL": func(t string) string {
			return searchURL("tag:"+quoteIfNeeded(t), "", "")
		},
		"searchURL": searchURL,
		"blur":      func(m *library.Meme, hide bool) bool { return hide && m.Sensitive() },
		"size": func(n int64) string {
			switch {
			case n >= 1<<20:
				return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
			case n >= 1<<10:
				return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
			}
			return fmt.Sprintf("%d B", n)
		},
		"date": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return t.Local().Format("2006-01-02 15:04")
		},
		"ratingName": func(r string) string {
			switch r {
			case "g":
				return "general"
			case "s":
				return "sensitive"
			case "q":
				return "questionable"
			case "e":
				return "explicit"
			}
			return r
		},
		"add":      func(a, b int) int { return a + b },
		"inc":      func(a int) int { return a + 1 },
		"isInbox":  func(p string) bool { return p == "_inbox" },
		"isSystem": func(p string) bool { return strings.HasPrefix(p, "_") },
		"folderDepthClass": func(p string) string {
			return "d" + strconv.Itoa(min(strings.Count(p, "/"), 6))
		},
		"isActive": func(active, path string) bool { return strings.EqualFold(active, path) },
		"isAncestor": func(active, path string) bool {
			return active != "" && path != "" && strings.HasPrefix(strings.ToLower(active)+"/", strings.ToLower(path)+"/")
		},
		"join": strings.Join,
		"jsonStr": func(v string) string {
			b, _ := json.Marshal(v)
			return string(b)
		},
		"dict": func(kv ...any) (map[string]any, error) {
			if len(kv)%2 != 0 {
				return nil, errors.New("dict needs key/value pairs")
			}
			m := make(map[string]any, len(kv)/2)
			for i := 0; i < len(kv); i += 2 {
				k, ok := kv[i].(string)
				if !ok {
					return nil, errors.New("dict keys must be strings")
				}
				m[k] = kv[i+1]
			}
			return m, nil
		},
		"jobsRunning": func(js []jobs.Job) bool {
			for _, j := range js {
				if j.Running() {
					return true
				}
			}
			return false
		},
		"since": func(t time.Time) string {
			d := time.Since(t).Round(time.Second)
			return d.String()
		},
		"duration": func(a, b time.Time) string { return b.Sub(a).Round(time.Second).String() },
		"lastLines": func(l []string, n int) []string {
			if len(l) > n {
				return l[len(l)-n:]
			}
			return l
		},
		"shortPath": func(p string) string {
			if p == "" {
				return "/"
			}
			return p
		},
	}
}
