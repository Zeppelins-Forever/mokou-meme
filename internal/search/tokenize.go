package search

import (
	"strings"
	"unicode"

	"github.com/kljensen/snowball/english"
	"golang.org/x/text/unicode/norm"
)

// Token is one indexed unit. Raw is the lowercased word as written; Term is
// what goes in the index (an English stem, or a CJK character pair).
type Token struct {
	Raw  string
	Term string
	CJK  bool
}

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

// Stem returns the index term for a lowercase word.
func Stem(w string) string {
	if len(w) <= 2 {
		return w
	}
	for _, r := range w {
		if r > unicode.MaxASCII || !unicode.IsLetter(r) {
			return w
		}
	}
	return english.Stem(w, false)
}

// Tokenize splits text into tokens. Latin words are lowercased and stemmed.
// Runs of CJK characters become overlapping character pairs, so Chinese and
// Japanese text can be searched without a dictionary.
func Tokenize(s string) []Token {
	s = norm.NFKC.String(s)
	var out []Token
	var word []rune
	var cjk []rune
	flushWord := func() {
		if len(word) == 0 {
			return
		}
		w := strings.ToLower(string(word))
		out = append(out, Token{Raw: w, Term: Stem(w)})
		word = word[:0]
	}
	flushCJK := func() {
		switch {
		case len(cjk) == 1:
			out = append(out, Token{Raw: string(cjk), Term: string(cjk), CJK: true})
		case len(cjk) > 1:
			for i := 0; i+1 < len(cjk); i++ {
				bg := string(cjk[i : i+2])
				out = append(out, Token{Raw: bg, Term: bg, CJK: true})
			}
		}
		cjk = cjk[:0]
	}
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case isCJK(r):
			flushWord()
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			word = append(word, unicode.ToLower(r))
		case (r == '\'' || r == '’') && len(word) > 0 && i+1 < len(rs) && unicode.IsLetter(rs[i+1]):
			// "don't" -> "dont"
		default:
			flushWord()
			flushCJK()
		}
	}
	flushWord()
	flushCJK()
	return out
}

// Terms returns just the index terms of s.
func Terms(s string) []string {
	toks := Tokenize(s)
	out := make([]string, len(toks))
	for i, t := range toks {
		out[i] = t.Term
	}
	return out
}

// NormalizeQuery gives a stable key for a query, used to remember picks.
func NormalizeQuery(q string) string {
	return strings.Join(Terms(q), " ")
}
