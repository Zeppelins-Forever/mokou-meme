package library

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/local/mokou/internal/search"
)

// Picks remembers which meme you copied for which query, in an append-only
// history/picks.jsonl. It is the one piece of state that cannot be rebuilt.
type Picks struct {
	path    string
	mu      sync.RWMutex
	byQuery map[string]map[string]int
	uses    map[string]int
	last    map[string]time.Time
}

type pickLine struct {
	T   time.Time `json:"t"`
	MD5 string    `json:"md5"`
	Q   string    `json:"q,omitempty"`
}

func LoadPicks(dir string) (*Picks, error) {
	p := &Picks{
		path:    filepath.Join(dir, "picks.jsonl"),
		byQuery: map[string]map[string]int{},
		uses:    map[string]int{},
		last:    map[string]time.Time{},
	}
	f, err := os.Open(p.path)
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var l pickLine
		if json.Unmarshal(sc.Bytes(), &l) == nil && l.MD5 != "" {
			p.add(l)
		}
	}
	return p, sc.Err()
}

func (p *Picks) add(l pickLine) {
	p.uses[l.MD5]++
	if l.T.After(p.last[l.MD5]) {
		p.last[l.MD5] = l.T
	}
	if q := search.NormalizeQuery(l.Q); q != "" {
		m := p.byQuery[q]
		if m == nil {
			m = map[string]int{}
			p.byQuery[q] = m
		}
		m[l.MD5]++
	}
}

func (p *Picks) Record(md5, query string) error {
	l := pickLine{T: time.Now().UTC(), MD5: md5, Q: strings.TrimSpace(query)}
	p.mu.Lock()
	p.add(l)
	p.mu.Unlock()
	b, _ := json.Marshal(l)
	f, err := os.OpenFile(p.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

func (p *Picks) Uses(md5 string) (int, time.Time) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.uses[md5], p.last[md5]
}

// Boost returns a ranking bonus per meme for a query. A meme picked for this
// exact query gets a large bonus (enough to rank first); one picked for a
// similar query a smaller one; frequently used memes a tiny one.
func (p *Picks) Boost(query string) func(string) float64 {
	q := search.NormalizeQuery(query)
	p.mu.RLock()
	defer p.mu.RUnlock()
	bonus := map[string]float64{}
	if q != "" {
		qset := setOf(strings.Fields(q))
		for other, m := range p.byQuery {
			sim := 1.0
			if other != q {
				sim = jaccard(qset, setOf(strings.Fields(other)))
				if sim < 0.5 {
					continue
				}
				sim *= 0.4
			}
			for md5, n := range m {
				bonus[md5] += sim * 0.05 * (1 + math.Log(float64(n)))
			}
		}
	}
	for md5, n := range p.uses {
		bonus[md5] += 0.002 * math.Log1p(float64(n))
	}
	return func(k string) float64 { return bonus[k] }
}

func setOf(ws []string) map[string]bool {
	m := map[string]bool{}
	for _, w := range ws {
		m[w] = true
	}
	return m
}

func jaccard(a, b map[string]bool) float64 {
	inter := 0
	for w := range a {
		if b[w] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}
