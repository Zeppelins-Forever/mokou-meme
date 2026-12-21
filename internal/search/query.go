package search

import (
	"strings"
	"unicode"
)

// Filter is one key:value condition, such as in:angry or -tag:smug.
type Filter struct {
	Key    string
	Value  string
	Negate bool
}

// Query is a parsed search string.
type Query struct {
	Words    []string   // free words, in order
	Phrases  [][]string // "quoted phrases", as raw words
	Excludes []string   // -word
	Filters  []Filter
}

var filterKeys = map[string]bool{
	"in": true, "folder": true, "tag": true, "char": true, "has": true, "is": true,
	"rating": true, "ext": true, "name": true, "pool": true, "post": true,
}

// Parse splits a query into words, quoted phrases, exclusions and filters.
func Parse(s string) Query {
	var q Query
	for _, part := range splitQuoted(s) {
		neg := false
		text := part.text
		if !part.quoted && strings.HasPrefix(text, "-") && len(text) > 1 {
			neg = true
			text = text[1:]
		}
		if !part.quoted {
			if k, v, ok := strings.Cut(text, ":"); ok && filterKeys[strings.ToLower(k)] {
				key := strings.ToLower(k)
				if key == "folder" {
					key = "in"
				}
				v = strings.Trim(v, `"`)
				if v != "" {
					q.Filters = append(q.Filters, Filter{Key: key, Value: v, Negate: neg})
				}
				continue
			}
		}
		if part.quoted {
			var ws []string
			for _, t := range Tokenize(text) {
				ws = append(ws, t.Raw)
			}
			if len(ws) == 1 {
				q.Words = append(q.Words, ws[0])
			} else if len(ws) > 1 {
				if neg {
					q.Excludes = append(q.Excludes, ws...)
				} else {
					q.Phrases = append(q.Phrases, ws)
				}
			}
			continue
		}
		for _, t := range Tokenize(text) {
			if neg {
				q.Excludes = append(q.Excludes, t.Raw)
			} else {
				q.Words = append(q.Words, t.Raw)
			}
		}
	}
	return q
}

// Text returns the free text of the query (words and phrases), used for
// semantic search and for remembering picks.
func (q Query) Text() string {
	parts := append([]string{}, q.Words...)
	for _, p := range q.Phrases {
		parts = append(parts, p...)
	}
	return strings.Join(parts, " ")
}

func (q Query) HasText() bool { return len(q.Words) > 0 || len(q.Phrases) > 0 }

type quotedPart struct {
	text   string
	quoted bool
}

// splitQuoted splits on whitespace, keeping "quoted strings" together.
// A filter value may be quoted: tag:"middle finger".
func splitQuoted(s string) []quotedPart {
	var out []quotedPart
	var cur strings.Builder
	inQ := false
	quotedWhole := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, quotedPart{text: cur.String(), quoted: quotedWhole})
		}
		cur.Reset()
		quotedWhole = false
	}
	for _, r := range s {
		switch {
		case r == '"' || r == '“' || r == '”':
			if inQ {
				inQ = false
				if quotedWhole {
					flush()
				} else {
					cur.WriteRune('"')
				}
			} else {
				inQ = true
				if cur.Len() == 0 {
					quotedWhole = true
				} else {
					cur.WriteRune('"')
				}
			}
		case unicode.IsSpace(r) && !inQ:
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}
