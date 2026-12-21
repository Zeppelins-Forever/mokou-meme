// Package search is mokou's in-memory search engine: BM25F over weighted
// fields, typo-tolerant fuzzy and prefix matching, phrase bonuses, optional
// semantic vectors, and Reciprocal Rank Fusion of the two.
package search

import (
	"math"
	"math/rand"
	"sort"
	"strings"
	"time"
)

type Field int

const (
	FUserTags Field = iota
	FFolder
	FTitle
	FDialogue
	FAIFeel
	FAIText
	FAIKeywords
	FAIMeaning
	FUserNotes
	FFilename
	FDanbooru
	FTN
	FCommentary
	NumFields
)

var FieldNames = [NumFields]string{
	"user_tags", "folder", "title", "dialogue", "ai_feel", "ai_text", "ai_keywords",
	"ai_meaning", "user_notes", "filename", "danbooru", "tn", "commentary",
}

// phraseFields get a bonus when query words appear consecutively in them.
var phraseFields = []Field{FDialogue, FTitle, FAIText, FUserTags, FAIFeel}

// Doc is everything the engine knows about one meme.
type Doc struct {
	Key  string
	Text [NumFields]string

	Folders    []string // slash paths of every location ("" = library root)
	Tags       []string // effective tags, normalized
	Characters []string
	Rating     string
	Ext        string
	Name       string // primary file name, lowercase
	HasNotes   bool
	HasAI      bool
	HasUser    bool
	Favorite   bool
	Trashed    bool
	PostID     int
	Pools      []int
	PoolPos    int // position in its first pool, -1 if none
	Added      time.Time
	Uses       int
	LastUsed   time.Time
}

type posting struct {
	doc int32
	tf  [NumFields]uint16
}

// Index is immutable once built; build a new one when anything changes.
type Index struct {
	docs     []*Doc
	byKey    map[string]int
	weights  [NumFields]float64
	postings map[string][]posting
	fieldLen [][NumFields]int
	avgLen   [NumFields]float64
	tokens   [][NumFields][]string // index terms per doc and field, for phrases

	rawToTerms map[string]map[string]bool // raw word -> index terms
	rawByLen   map[int][]string           // raw words bucketed by rune length
	rawSorted  []string                   // raw words, sorted, for prefix search
}

const (
	k1 = 1.2
	b  = 0.6
)

// Build creates an index. weights maps FieldNames to weights; missing names get 1.
func Build(docs []*Doc, weights map[string]float64) *Index {
	ix := &Index{
		docs:       docs,
		byKey:      make(map[string]int, len(docs)),
		postings:   map[string][]posting{},
		fieldLen:   make([][NumFields]int, len(docs)),
		tokens:     make([][NumFields][]string, len(docs)),
		rawToTerms: map[string]map[string]bool{},
		rawByLen:   map[int][]string{},
	}
	for f := Field(0); f < NumFields; f++ {
		w, ok := weights[FieldNames[f]]
		if !ok {
			w = 1
		}
		ix.weights[f] = w
	}
	var total [NumFields]int
	for i, d := range docs {
		ix.byKey[d.Key] = i
		tf := map[string]*[NumFields]uint16{}
		for f := Field(0); f < NumFields; f++ {
			toks := Tokenize(d.Text[f])
			ix.fieldLen[i][f] = len(toks)
			total[f] += len(toks)
			terms := make([]string, len(toks))
			for j, t := range toks {
				terms[j] = t.Term
				c := tf[t.Term]
				if c == nil {
					c = &[NumFields]uint16{}
					tf[t.Term] = c
				}
				if c[f] < math.MaxUint16 {
					c[f]++
				}
				if !t.CJK {
					m := ix.rawToTerms[t.Raw]
					if m == nil {
						m = map[string]bool{}
						ix.rawToTerms[t.Raw] = m
					}
					m[t.Term] = true
				}
			}
			ix.tokens[i][f] = terms
		}
		for term, c := range tf {
			ix.postings[term] = append(ix.postings[term], posting{doc: int32(i), tf: *c})
		}
	}
	n := float64(len(docs))
	if n == 0 {
		n = 1
	}
	for f := range total {
		ix.avgLen[f] = math.Max(float64(total[f])/n, 1)
	}
	for raw := range ix.rawToTerms {
		l := len([]rune(raw))
		ix.rawByLen[l] = append(ix.rawByLen[l], raw)
		ix.rawSorted = append(ix.rawSorted, raw)
	}
	sort.Strings(ix.rawSorted)
	return ix
}

func (ix *Index) Len() int { return len(ix.docs) }

func (ix *Index) Doc(key string) *Doc {
	if i, ok := ix.byKey[key]; ok {
		return ix.docs[i]
	}
	return nil
}

func (ix *Index) idf(term string) float64 {
	df := float64(len(ix.postings[term]))
	n := float64(len(ix.docs))
	return math.Log(1 + (n-df+0.5)/(df+0.5))
}

// bm25f scores one term in one posting.
func (ix *Index) bm25f(p posting) float64 {
	tfw := 0.0
	for f := Field(0); f < NumFields; f++ {
		if p.tf[f] == 0 {
			continue
		}
		norm := 1 - b + b*float64(ix.fieldLen[p.doc][f])/ix.avgLen[f]
		tfw += ix.weights[f] * float64(p.tf[f]) / norm
	}
	return tfw / (k1 + tfw)
}

// expansion is an index term standing in for a query word, with a discount.
type expansion struct {
	term   string
	weight float64
}

// expand finds index terms for one query word: exact (1.0), prefix (0.7),
// and fuzzy (0.5 per edit).
func (ix *Index) expand(raw string, allowPrefix, allowFuzzy bool) []expansion {
	best := map[string]float64{}
	add := func(term string, w float64) {
		if w > best[term] {
			best[term] = w
		}
	}
	toks := Tokenize(raw)
	if len(toks) == 0 {
		return nil
	}
	if toks[0].CJK {
		for _, t := range toks {
			add(t.Term, 1)
		}
		return toMap(best)
	}
	stem := Stem(raw)
	if _, ok := ix.postings[stem]; ok {
		add(stem, 1)
	}
	for t := range ix.rawToTerms[raw] {
		add(t, 1)
	}
	if allowPrefix && len([]rune(raw)) >= 2 {
		i := sort.SearchStrings(ix.rawSorted, raw)
		count := 0
		for ; i < len(ix.rawSorted) && strings.HasPrefix(ix.rawSorted[i], raw) && count < 40; i++ {
			if ix.rawSorted[i] == raw {
				continue
			}
			for t := range ix.rawToTerms[ix.rawSorted[i]] {
				add(t, 0.7)
			}
			count++
		}
	}
	if allowFuzzy {
		rr := []rune(raw)
		max := maxEdits(len(rr))
		if max > 0 {
			for l := len(rr) - max; l <= len(rr)+max; l++ {
				for _, cand := range ix.rawByLen[l] {
					d := osaDistance(rr, []rune(cand), max)
					if d == 0 || d > max {
						continue
					}
					for t := range ix.rawToTerms[cand] {
						add(t, math.Pow(0.5, float64(d)))
					}
				}
			}
		}
	}
	return toMap(best)
}

func toMap(m map[string]float64) []expansion {
	out := make([]expansion, 0, len(m))
	for t, w := range m {
		out = append(out, expansion{t, w})
	}
	return out
}

// Mode chooses which signals a search uses.
type Mode string

const (
	ModeAll      Mode = "all"      // exact + prefix + fuzzy + semantic
	ModeExact    Mode = "exact"    // exact words and phrases only
	ModeFuzzy    Mode = "fuzzy"    // exact + prefix + fuzzy, no semantic
	ModeSemantic Mode = "semantic" // vectors only
)

func ParseMode(s string) Mode {
	switch Mode(s) {
	case ModeExact, ModeFuzzy, ModeSemantic:
		return Mode(s)
	}
	return ModeAll
}

// Options for one search.
type Options struct {
	Mode     Mode
	Sort     string // relevance | newest | oldest | name | name_desc | used | recent | pool | random
	Offset   int
	Limit    int
	Seed     int64
	QueryVec []float32            // embedded query, if semantic search is available
	Vectors  map[string][]float32 // doc key -> unit vector
	Boost    func(key string) float64
	// ShowTrash includes items in _trash even without an in:_trash filter.
	ShowTrash bool
}

type Hit struct {
	Key   string
	Score float64
}

type Result struct {
	Hits       []Hit
	Total      int
	Semantic   bool // semantic results were used
	Lexical    int  // number of lexical matches
	SortedBy   string
	ParsedText string
}

const rrfK = 60.0

// semanticBand is how far below the best cosine similarity a semantic hit
// may be and still count.
const semanticBand = 0.15

var stopwords = map[string]bool{
	"a": true, "an": true, "the": true, "as": true, "is": true, "are": true, "was": true, "be": true,
	"to": true, "of": true, "and": true, "or": true, "in": true, "on": true, "at": true, "for": true,
	"with": true, "by": true, "it": true, "its": true, "this": true, "that": true, "from": true,
}

// Search runs a query.
func (ix *Index) Search(raw string, opt Options) Result {
	q := Parse(raw)
	if opt.Limit <= 0 {
		opt.Limit = 60
	}
	allowed := ix.filter(q, opt)
	res := Result{ParsedText: q.Text()}

	sortBy := opt.Sort
	if !q.HasText() {
		if sortBy == "" || sortBy == "relevance" {
			sortBy = "newest"
		}
		keys := make([]int, 0, len(allowed))
		for i := range ix.docs {
			if allowed[i] {
				keys = append(keys, i)
			}
		}
		ix.sortDocs(keys, sortBy, opt.Seed)
		res.SortedBy = sortBy
		res.Total = len(keys)
		res.Hits = page(keys, opt, func(i int) Hit { return Hit{Key: ix.docs[i].Key} })
		return res
	}

	var lexical []int
	var lexScores map[int]float64
	if opt.Mode != ModeSemantic {
		lexScores = ix.lexical(q, opt.Mode, allowed)
		for d := range lexScores {
			lexical = append(lexical, d)
		}
		sort.Slice(lexical, func(a, b int) bool {
			sa, sb := lexScores[lexical[a]], lexScores[lexical[b]]
			if sa != sb {
				return sa > sb
			}
			return ix.docs[lexical[a]].Key < ix.docs[lexical[b]].Key
		})
	}
	res.Lexical = len(lexical)

	var semantic []int
	if (opt.Mode == ModeAll || opt.Mode == ModeSemantic) && len(opt.QueryVec) > 0 && len(opt.Vectors) > 0 {
		semantic = ix.semantic(opt.QueryVec, opt.Vectors, allowed, 40)
		res.Semantic = len(semantic) > 0
	}

	fused := map[int]float64{}
	for r, d := range lexical {
		fused[d] += 1 / (rrfK + float64(r))
	}
	// Semantic results count a little less than lexical ones, so a meme that
	// literally says your words stays above one that is merely similar.
	for r, d := range semantic {
		fused[d] += 0.8 / (rrfK + float64(r))
	}
	if opt.Boost != nil {
		for d := range fused {
			fused[d] += opt.Boost(ix.docs[d].Key)
		}
	}
	keys := make([]int, 0, len(fused))
	for d := range fused {
		keys = append(keys, d)
	}
	if sortBy == "" || sortBy == "relevance" {
		sortBy = "relevance"
		sort.Slice(keys, func(a, b int) bool {
			sa, sb := fused[keys[a]], fused[keys[b]]
			if sa != sb {
				return sa > sb
			}
			return ix.docs[keys[a]].Key < ix.docs[keys[b]].Key
		})
	} else {
		ix.sortDocs(keys, sortBy, opt.Seed)
	}
	res.SortedBy = sortBy
	res.Total = len(keys)
	res.Hits = page(keys, opt, func(i int) Hit { return Hit{Key: ix.docs[i].Key, Score: fused[i]} })
	return res
}

func page(keys []int, opt Options, mk func(int) Hit) []Hit {
	if opt.Offset >= len(keys) {
		return nil
	}
	end := opt.Offset + opt.Limit
	if end > len(keys) {
		end = len(keys)
	}
	out := make([]Hit, 0, end-opt.Offset)
	for _, i := range keys[opt.Offset:end] {
		out = append(out, mk(i))
	}
	return out
}

// lexical returns BM25F scores for docs matching the free text of q.
func (ix *Index) lexical(q Query, mode Mode, allowed []bool) map[int]float64 {
	fuzzy := mode != ModeExact
	scores := map[int]float64{}
	matched := map[int]int{}
	groups := 0

	scoreWord := func(raw string, allowPrefix bool) map[int]float64 {
		exps := ix.expand(raw, allowPrefix && fuzzy, fuzzy)
		per := map[int]float64{}
		for _, e := range exps {
			idf := ix.idf(e.term)
			for _, p := range ix.postings[e.term] {
				d := int(p.doc)
				if !allowed[d] {
					continue
				}
				s := e.weight * idf * ix.bm25f(p)
				if s > per[d] {
					per[d] = s
				}
			}
		}
		return per
	}

	// Filler words only count when the query has nothing else.
	words := q.Words
	content := 0
	for _, w := range words {
		if !stopwords[w] {
			content++
		}
	}
	for i, w := range words {
		last := i == len(words)-1 && len(q.Phrases) == 0
		if content > 0 && stopwords[w] && !last {
			continue
		}
		groups++
		for d, s := range scoreWord(w, last) {
			scores[d] += s
			matched[d]++
		}
	}

	// Quoted phrases are required, and score as their words plus a bonus.
	var phraseOK map[int]bool
	for _, ph := range q.Phrases {
		groups++
		terms := make([]string, len(ph))
		for i, w := range ph {
			terms[i] = Stem(w)
		}
		cand := map[int]float64{}
		for i, w := range ph {
			ws := scoreWord(w, false)
			if i == 0 {
				cand = ws
				continue
			}
			for d := range cand {
				if s, ok := ws[d]; ok {
					cand[d] += s
				} else {
					delete(cand, d)
				}
			}
		}
		next := map[int]bool{}
		for d, s := range cand {
			if ix.hasPhrase(d, terms, nil) {
				if phraseOK == nil || phraseOK[d] {
					next[d] = true
					scores[d] += s * 1.5
					matched[d]++
				}
			}
		}
		phraseOK = next
	}
	if phraseOK != nil {
		for d := range scores {
			if !phraseOK[d] {
				delete(scores, d)
			}
		}
	}

	// Exclusions.
	for _, ex := range q.Excludes {
		for _, t := range ix.expand(ex, false, false) {
			for _, p := range ix.postings[t.term] {
				delete(scores, int(p.doc))
			}
		}
	}

	// Reward docs that match every word, and consecutive words in key fields.
	if groups > 1 {
		var terms []string
		for _, w := range q.Words {
			terms = append(terms, Stem(w))
		}
		for d, s := range scores {
			coord := float64(matched[d]) / float64(groups)
			s *= coord * coord
			if len(terms) > 1 && ix.hasPhrase(d, terms, phraseFields) {
				s *= 1.4
			}
			scores[d] = s
		}
	}
	return scores
}

// hasPhrase reports whether terms occur consecutively in any of fields (all if nil).
func (ix *Index) hasPhrase(d int, terms []string, fields []Field) bool {
	check := func(f Field) bool {
		toks := ix.tokens[d][f]
		for i := 0; i+len(terms) <= len(toks); i++ {
			ok := true
			for j, t := range terms {
				if toks[i+j] != t {
					ok = false
					break
				}
			}
			if ok {
				return true
			}
		}
		return false
	}
	if fields == nil {
		for f := Field(0); f < NumFields; f++ {
			if check(f) {
				return true
			}
		}
		return false
	}
	for _, f := range fields {
		if check(f) {
			return true
		}
	}
	return false
}

func (ix *Index) semantic(qv []float32, vecs map[string][]float32, allowed []bool, k int) []int {
	type sc struct {
		d int
		s float64
	}
	var all []sc
	for i, doc := range ix.docs {
		if !allowed[i] {
			continue
		}
		v, ok := vecs[doc.Key]
		if !ok || len(v) != len(qv) {
			continue
		}
		var dot float64
		for j := range v {
			dot += float64(v[j]) * float64(qv[j])
		}
		all = append(all, sc{i, dot})
	}
	sort.Slice(all, func(a, b int) bool { return all[a].s > all[b].s })
	if len(all) > k {
		all = all[:k]
	}
	// Keep only neighbours reasonably close to the best one, so a vague
	// query does not pull in the whole library.
	if len(all) > 0 {
		cut := all[0].s - semanticBand
		n := 0
		for n < len(all) && all[n].s >= cut {
			n++
		}
		all = all[:n]
	}
	out := make([]int, len(all))
	for i, x := range all {
		out[i] = x.d
	}
	return out
}

// Similar returns the k docs nearest to key by vector.
func (ix *Index) Similar(key string, vecs map[string][]float32, k int) []string {
	v, ok := vecs[key]
	if !ok {
		return nil
	}
	allowed := make([]bool, len(ix.docs))
	for i, d := range ix.docs {
		allowed[i] = d.Key != key && !d.Trashed
	}
	var out []string
	for _, d := range ix.semantic(v, vecs, allowed, k) {
		out = append(out, ix.docs[d].Key)
	}
	return out
}

func (ix *Index) sortDocs(keys []int, by string, seed int64) {
	d := ix.docs
	less := func(a, b *Doc) bool { return a.Key < b.Key }
	switch by {
	case "oldest":
		less = func(a, b *Doc) bool {
			if !a.Added.Equal(b.Added) {
				return a.Added.Before(b.Added)
			}
			return a.Name < b.Name
		}
	case "name":
		less = func(a, b *Doc) bool {
			if a.Name != b.Name {
				return naturalLess(a.Name, b.Name)
			}
			return a.Key < b.Key
		}
	case "name_desc":
		less = func(a, b *Doc) bool {
			if a.Name != b.Name {
				return naturalLess(b.Name, a.Name)
			}
			return a.Key < b.Key
		}
	case "used":
		less = func(a, b *Doc) bool {
			if a.Uses != b.Uses {
				return a.Uses > b.Uses
			}
			return a.LastUsed.After(b.LastUsed)
		}
	case "recent":
		less = func(a, b *Doc) bool {
			if !a.LastUsed.Equal(b.LastUsed) {
				return a.LastUsed.After(b.LastUsed)
			}
			return a.Added.After(b.Added)
		}
	case "pool":
		less = func(a, b *Doc) bool {
			pa, pb := poolKey(a), poolKey(b)
			if pa != pb {
				return pa < pb
			}
			return a.Name < b.Name
		}
	case "random":
		r := rand.New(rand.NewSource(seed))
		r.Shuffle(len(keys), func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
		return
	default: // newest
		less = func(a, b *Doc) bool {
			if !a.Added.Equal(b.Added) {
				return a.Added.After(b.Added)
			}
			return a.Name > b.Name
		}
	}
	sort.SliceStable(keys, func(i, j int) bool { return less(d[keys[i]], d[keys[j]]) })
}

func poolKey(d *Doc) int64 {
	if len(d.Pools) == 0 || d.PoolPos < 0 {
		return math.MaxInt64
	}
	return int64(d.Pools[0])<<32 | int64(d.PoolPos)
}

// naturalLess compares strings so that "img2" < "img10".
func naturalLess(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	i, j := 0, 0
	for i < len(ra) && j < len(rb) {
		ca, cb := ra[i], rb[j]
		if isDigit(ca) && isDigit(cb) {
			si := i
			for i < len(ra) && isDigit(ra[i]) {
				i++
			}
			sj := j
			for j < len(rb) && isDigit(rb[j]) {
				j++
			}
			na := strings.TrimLeft(string(ra[si:i]), "0")
			nb := strings.TrimLeft(string(rb[sj:j]), "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			continue
		}
		if ca != cb {
			return ca < cb
		}
		i++
		j++
	}
	return len(ra)-i < len(rb)-j
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }
