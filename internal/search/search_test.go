package search

import (
	"testing"
	"time"
)

func doc(key string, f map[Field]string, folders ...string) *Doc {
	d := &Doc{Key: key, PoolPos: -1, Folders: folders, Added: time.Unix(int64(len(key)), 0)}
	for k, v := range f {
		d.Text[k] = v
	}
	d.Name = key
	return d
}

func testIndex() *Index {
	docs := []*Doc{
		doc("stop", map[Field]string{FDialogue: `I said "Stop, stop right there."`, FTN: "A viral meme about Ma Baoguo, a self-proclaimed Taichi master."}, "reactions/stop"),
		doc("smug", map[Field]string{FAIFeel: "smug overconfident", FAIKeywords: "grin superiority"}, "smug"),
		doc("cry", map[Field]string{FAIFeel: "crying sad", FDialogue: "I'm crying right now"}, "sad"),
		doc("funnyA", map[Field]string{FUserTags: "lol"}, "work/funny"),
		doc("funnyB", map[Field]string{FUserTags: "lol"}, "home/funny"),
		doc("zh", map[Field]string{FAIText: "马保国 年轻人不讲武德"}, ""),
	}
	return Build(docs, nil)
}

func keys(r Result) []string {
	var out []string
	for _, h := range r.Hits {
		out = append(out, h.Key)
	}
	return out
}

func TestExactAndPhrase(t *testing.T) {
	ix := testIndex()
	r := ix.Search("stop right there", Options{Mode: ModeAll})
	if len(r.Hits) == 0 || r.Hits[0].Key != "stop" {
		t.Fatalf("got %v", keys(r))
	}
	r = ix.Search(`"right there"`, Options{Mode: ModeExact})
	if len(r.Hits) != 1 || r.Hits[0].Key != "stop" {
		t.Fatalf("phrase got %v", keys(r))
	}
}

func TestStemming(t *testing.T) {
	r := testIndex().Search("cry", Options{Mode: ModeExact})
	if len(r.Hits) == 0 || r.Hits[0].Key != "cry" {
		t.Fatalf("got %v", keys(r))
	}
}

func TestFuzzy(t *testing.T) {
	ix := testIndex()
	if r := ix.Search("smgu", Options{Mode: ModeFuzzy}); len(r.Hits) == 0 || r.Hits[0].Key != "smug" {
		t.Fatalf("transposition: %v", keys(r))
	}
	if r := ix.Search("overconfidnet", Options{Mode: ModeFuzzy}); len(r.Hits) == 0 || r.Hits[0].Key != "smug" {
		t.Fatalf("2 edits: %v", keys(r))
	}
	if r := ix.Search("smgu", Options{Mode: ModeExact}); len(r.Hits) != 0 {
		t.Fatalf("exact mode should not fuzz: %v", keys(r))
	}
}

func TestPrefixWhileTyping(t *testing.T) {
	r := testIndex().Search("superio", Options{Mode: ModeAll})
	if len(r.Hits) == 0 || r.Hits[0].Key != "smug" {
		t.Fatalf("got %v", keys(r))
	}
}

func TestTNSearchable(t *testing.T) {
	r := testIndex().Search("baoguo", Options{})
	if len(r.Hits) == 0 || r.Hits[0].Key != "stop" {
		t.Fatalf("got %v", keys(r))
	}
}

func TestCJK(t *testing.T) {
	r := testIndex().Search("马保国", Options{})
	if len(r.Hits) == 0 || r.Hits[0].Key != "zh" {
		t.Fatalf("got %v", keys(r))
	}
}

func TestFolders(t *testing.T) {
	ix := testIndex()
	if r := ix.Search("in:funny", Options{}); r.Total != 2 {
		t.Fatalf("bare name should match both: %v", keys(r))
	}
	if r := ix.Search("in:work/funny", Options{}); r.Total != 1 || r.Hits[0].Key != "funnyA" {
		t.Fatalf("path should match one: %v", keys(r))
	}
	if r := ix.Search("in:reactions", Options{}); r.Total != 1 {
		t.Fatalf("subfolders included: %v", keys(r))
	}
	if r := ix.Search("-in:funny", Options{}); r.Total != 4 {
		t.Fatalf("negated: %v", keys(r))
	}
}

func TestExclude(t *testing.T) {
	r := testIndex().Search("crying -sad", Options{})
	for _, k := range keys(r) {
		if k == "cry" {
			t.Fatalf("excluded doc returned")
		}
	}
}

func TestSemanticFusion(t *testing.T) {
	ix := testIndex()
	vecs := map[string][]float32{"smug": {1, 0}, "cry": {0, 1}}
	r := ix.Search("feeling superior", Options{Mode: ModeSemantic, QueryVec: []float32{1, 0}, Vectors: vecs})
	if len(r.Hits) == 0 || r.Hits[0].Key != "smug" {
		t.Fatalf("got %v", keys(r))
	}
	// Boosts reorder results.
	r = ix.Search("lol", Options{Boost: func(k string) float64 {
		if k == "funnyB" {
			return 1
		}
		return 0
	}})
	if r.Hits[0].Key != "funnyB" {
		t.Fatalf("boost ignored: %v", keys(r))
	}
}

func TestBrowseSort(t *testing.T) {
	ix := testIndex()
	r := ix.Search("", Options{Sort: "name"})
	if r.Total != 6 || r.Hits[0].Key != "cry" {
		t.Fatalf("got %v", keys(r))
	}
}

func TestNaturalLess(t *testing.T) {
	if !naturalLess("img2", "img10") || naturalLess("img10", "img2") {
		t.Fatal("natural order wrong")
	}
}

func TestOSA(t *testing.T) {
	cases := []struct {
		a, b string
		d    int
	}{{"smug", "smgu", 1}, {"kitten", "sitting", 3}, {"abc", "abc", 0}}
	for _, c := range cases {
		if got := osaDistance([]rune(c.a), []rune(c.b), 5); got != c.d {
			t.Errorf("%s/%s = %d want %d", c.a, c.b, got, c.d)
		}
	}
}

func TestStopwordsIgnored(t *testing.T) {
	docs := []*Doc{
		doc("melon", map[Field]string{FTN: "Watching drama unfold as a bystander."}),
		doc("noise", map[Field]string{FAIMeaning: "A chibi girl as a reaction"}),
	}
	r := Build(docs, nil).Search("watching drama as a bystander", Options{Mode: ModeFuzzy})
	if r.Total != 1 || r.Hits[0].Key != "melon" {
		t.Fatalf("got %v", keys(r))
	}
	// A query of only filler words still works.
	if r := Build(docs, nil).Search("as a", Options{Mode: ModeExact}); r.Total == 0 {
		t.Fatal("stopword-only query found nothing")
	}
}
