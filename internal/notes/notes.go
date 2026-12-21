// Package notes splits Danbooru translation notes into what the meme says
// (dialogue) and the translator's explanation (TN), and sanitizes note HTML
// for display.
package notes

import (
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/net/html"
)

var policy = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("b", "i", "u", "s", "em", "strong", "small", "big", "br", "p", "div", "span",
		"ruby", "rt", "rp", "rb", "sub", "sup", "code", "ul", "ol", "li", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6")
	p.AllowAttrs("href").OnElements("a")
	p.AllowElements("a")
	p.RequireNoFollowOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	p.AllowURLSchemes("http", "https")
	// Danbooru's <tn> is rendered as a styled span.
	return p
}()

var tnOpen = regexp.MustCompile(`(?i)\s*<tn(\s[^>]*)?>\s*`)
var tnClose = regexp.MustCompile(`(?i)\s*</tn\s*>\s*`)

// SanitizeHTML returns display-safe HTML. <tn> becomes <span class="tn">.
func SanitizeHTML(s string) string {
	s = tnOpen.ReplaceAllString(s, "\x00TNOPEN\x00")
	s = tnClose.ReplaceAllString(s, "\x00TNCLOSE\x00")
	s = strings.TrimSpace(policy.Sanitize(s))
	s = strings.ReplaceAll(s, "\x00TNOPEN\x00", `<span class="tn">`)
	s = strings.ReplaceAll(s, "\x00TNCLOSE\x00", `</span>`)
	return s
}

// SanitizeText returns display-safe HTML for user-facing text that is not a note
// (artist commentary uses DText, which we show as plain text with line breaks).
func PlainToHTML(s string) string {
	s = html.EscapeString(strings.TrimSpace(s))
	return strings.ReplaceAll(s, "\n", "<br>")
}

var tnPrefix = regexp.MustCompile(`(?i)^\s*(tl\s*note|t/n|tl/n|tn|translator'?s?\s*note|note)\s*[:：-]\s*`)

// Split separates a note body into dialogue and translator-note text.
// Text inside <tn> or <small> is TN. Lines starting with "TL note:", "T/N:"
// and similar are TN too.
func Split(body string) (dialogue, tn string) {
	doc, err := html.Parse(strings.NewReader("<div>" + body + "</div>"))
	if err != nil {
		return strings.TrimSpace(stripTags(body)), ""
	}
	var d, t strings.Builder
	var walk func(n *html.Node, inTN bool)
	walk = func(n *html.Node, inTN bool) {
		if n.Type == html.ElementNode {
			switch strings.ToLower(n.Data) {
			case "tn", "small":
				// Translators also put explanations in <small> outside <tn>.
				inTN = true
			case "br", "p", "div", "li":
				if inTN {
					t.WriteString("\n")
				} else {
					d.WriteString("\n")
				}
			case "rt", "rp":
				// Ruby annotations: keep as separate words.
				if inTN {
					t.WriteString(" ")
				} else {
					d.WriteString(" ")
				}
			}
		}
		if n.Type == html.TextNode {
			if inTN {
				t.WriteString(n.Data)
			} else {
				d.WriteString(n.Data)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, inTN)
		}
		if n.Type == html.ElementNode && (strings.ToLower(n.Data) == "tn" || strings.ToLower(n.Data) == "small") {
			t.WriteString("\n")
		}
	}
	walk(doc, false)

	// Move prefixed TN paragraphs out of the dialogue.
	var keep []string
	var moved []string
	for _, line := range strings.Split(d.String(), "\n") {
		if tnPrefix.MatchString(line) {
			moved = append(moved, tnPrefix.ReplaceAllString(line, ""))
			continue
		}
		keep = append(keep, line)
	}
	dialogue = tidy(strings.Join(keep, "\n"))
	tn = tidy(strings.Join(append([]string{t.String()}, moved...), "\n"))
	return dialogue, tn
}

func tidy(s string) string {
	var out []string
	blank := false
	for _, l := range strings.Split(s, "\n") {
		l = strings.Join(strings.Fields(l), " ")
		if l == "" {
			if !blank && len(out) > 0 {
				out = append(out, "")
			}
			blank = true
			continue
		}
		blank = false
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func stripTags(s string) string {
	return regexp.MustCompile(`<[^>]*>`).ReplaceAllString(s, " ")
}
