package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"mokou-meme/internal/library"
	"mokou-meme/internal/notes"
	"mokou-meme/internal/store"
)

// PromptVersion changes whenever the prompt or schema changes meaningfully;
// `mokou-meme tag --prompt-changed` re-tags memes made with an older version.
const PromptVersion = 2

// Output is the JSON the model must return.
type Output struct {
	Caption      string   `json:"caption"`
	TextOriginal string   `json:"text_original"`
	TextEnglish  string   `json:"text_english"`
	Meaning      string   `json:"meaning"`
	Reference    string   `json:"reference"`
	Emotions     []string `json:"emotions"`
	UseWhen      []string `json:"use_when"`
	Keywords     []string `json:"keywords"`
	Confidence   string   `json:"confidence"`
}

func strArr(desc string, minItems, maxItems int) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc, "minItems": minItems, "maxItems": maxItems}
}

// Schema returns the JSON schema sent with every request.
func Schema(emotions []string) map[string]any {
	emo := strArr("3 to 8 emotions or intents, chosen from the allowed list", 3, 8)
	emo["items"] = map[string]any{"type": "string", "enum": emotions}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"caption":       map[string]any{"type": "string", "description": "One literal sentence describing the picture."},
			"text_original": map[string]any{"type": "string", "description": "All text written in the image, exactly as written. Empty if none."},
			"text_english":  map[string]any{"type": "string", "description": "English translation of that text. Reuse the provided translation notes when they exist."},
			"meaning":       map[string]any{"type": "string", "description": "1-2 sentences: what reaction this meme expresses and what it references."},
			"reference":     map[string]any{"type": "string", "description": "Name of the meme, person, show or event it references, or empty."},
			"emotions":      emo,
			"use_when":      strArr("3 to 8 short phrases starting with 'when', describing chat situations to reply with this image.", 3, 8),
			"keywords":      strArr("10 to 25 lowercase search words: synonyms, slang, actions, objects, internet expressions.", 8, 25),
			"confidence":    map[string]any{"type": "string", "enum": []string{"high", "medium", "low"}},
		},
		"required":             []string{"caption", "text_original", "text_english", "meaning", "reference", "emotions", "use_when", "keywords", "confidence"},
		"additionalProperties": false,
	}
}

const systemPrompt = `You tag reaction images (memes) so a person can find the right one to post in a chat.
Images can be drawings, photos, screenshots or edits, and their captions can be in any language.
Rules:
- Translation notes and the owner's notes are facts. Prefer them over your own reading of the image.
- The owner's notes win any conflict.
- Do not invent meme backstories. If you are unsure what something references, leave "reference" empty and set confidence to "low".
- "use_when" phrases describe specific situations in a conversation where posting this image is the perfect reply. Write them for this image only; do not reuse generic phrasing.
- "emotions" are the feelings or intents the image conveys, picked from the allowed list. Give at least three.
- Keywords are what a person would type to find this image: plain English words, synonyms and common internet slang. Give at least eight.
Answer with JSON only.`

// Tagger generates the AI layer for memes.
type Tagger struct {
	Client       *Client
	Model        string
	Emotions     []string
	MaxImageSide int
	Thinking     bool
	Temperature  float64
	MaxTokens    int
	LibraryHint  string // the owner's description of the collection
}

// BuildContext writes everything known about the meme as text for the model.
func BuildContext(m *library.Meme) string {
	var b strings.Builder
	line := func(label, v string) {
		if v = strings.TrimSpace(v); v != "" {
			fmt.Fprintf(&b, "%s: %s\n", label, v)
		}
	}
	if m.User != nil {
		line("Owner's title", m.User.Title)
		line("Owner's notes (authoritative)", m.User.Notes)
		line("Owner's tags", strings.Join(m.User.Tags, ", "))
	}
	g := m.Tags()
	var folders []string
	for _, f := range g.Folder {
		folders = append(folders, f.Path)
	}
	line("Folder", strings.Join(folders, ", "))
	if m.Source != nil {
		line("Danbooru tags", strings.Join(append(append([]string{}, g.Danbooru...), g.Character...), ", "))
		for i, n := range m.Source.Notes {
			d, tn := notes.Split(n.HTML)
			if d == "" && tn == "" {
				continue
			}
			fmt.Fprintf(&b, "Translation note %d:\n", i+1)
			line("  says", d)
			line("  translator's explanation", tn)
		}
		if c := m.Source.Commentary; !c.Empty() {
			line("Artist's title", strings.TrimSpace(c.OriginalTitle+" "+c.TranslatedTitle))
			line("Artist's comment", strings.TrimSpace(c.OriginalDescription+" "+c.TranslatedDescription))
		}
	}
	if b.Len() == 0 {
		return "No extra context is known for this image."
	}
	return "Known context:\n" + b.String()
}

// Attempt describes one model call, for diagnostics.
type Attempt struct {
	MaxTokens        int     `json:"max_tokens"`
	Schema           bool    `json:"schema"`
	NoThinking       bool    `json:"no_thinking"`
	Temperature      float64 `json:"temperature"`
	FinishReason     string  `json:"finish_reason,omitempty"`
	CompletionTokens int     `json:"completion_tokens,omitempty"`
	ReasoningTokens  int     `json:"reasoning_tokens,omitempty"`
	Content          string  `json:"content,omitempty"`
	Reasoning        string  `json:"reasoning,omitempty"`
	Error            string  `json:"error,omitempty"`
	Seconds          float64 `json:"seconds"`
}

// TagError is a failed tagging with every attempt kept for diagnosis.
type TagError struct {
	Msg      string
	Attempts []Attempt
	Fatal    bool // the model itself is unusable; stop the whole run
}

func (e *TagError) Error() string { return e.Msg }

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// explain turns a failed attempt into a sentence a person can act on.
func explain(a Attempt) string {
	switch {
	case a.Error != "":
		return a.Error
	case a.FinishReason == "length" && strings.TrimSpace(a.Content) == "":
		return fmt.Sprintf("the model used all %d tokens (%d on thinking) before answering", a.MaxTokens, a.ReasoningTokens)
	case a.FinishReason == "length":
		return fmt.Sprintf("the answer was cut off at the %d-token limit (%d spent thinking)", a.MaxTokens, a.ReasoningTokens)
	case strings.TrimSpace(a.Content) == "":
		return "the model returned an empty answer"
	}
	return "the answer was not valid JSON: " + clip(strings.TrimSpace(a.Content), 120)
}

// Tag runs the model on one meme and returns the AI layer. It tries up to
// three times: as configured, then with twice the token budget, then
// without the JSON schema in case the server's constrained decoding is the
// problem.
func (t *Tagger) Tag(ctx context.Context, m *library.Meme, imgPath string) (*store.AI, error) {
	dataURL, err := EncodeImage(imgPath, t.MaxImageSide)
	if err != nil {
		return nil, err
	}
	maxTok := t.MaxTokens
	if maxTok <= 0 {
		maxTok = 4096
	}
	sys := systemPrompt
	if h := strings.TrimSpace(t.LibraryHint); h != "" {
		sys += "\nAbout this collection, from its owner: " + h
	}
	if t.Thinking {
		sys = "<|think|>\n" + sys // Gemma 4 turns on thinking with this token
	}
	user := []ContentPart{
		{Type: "text", Text: BuildContext(m)},
		{Type: "image_url", ImageURL: &ImageURL{URL: dataURL}},
		{Type: "text", Text: "Tag this image."},
	}
	plan := []ChatOptions{
		{Schema: Schema(t.Emotions), Temperature: t.Temperature, MaxTokens: maxTok, NoThinking: !t.Thinking},
		{Schema: Schema(t.Emotions), Temperature: t.Temperature + 0.3, MaxTokens: maxTok * 2, NoThinking: !t.Thinking},
		{Schema: nil, Temperature: t.Temperature, MaxTokens: maxTok * 2, NoThinking: !t.Thinking},
	}
	var attempts []Attempt
	var out Output
	var good *ChatResult
	for i := 0; i < len(plan); i++ {
		o := plan[i]
		msgs := []Message{{Role: "system", Content: sys}, {Role: "user", Content: user}}
		if o.Schema == nil {
			msgs[0].Content = sys + "\nReply with one JSON object with exactly these keys: caption, text_original, text_english, meaning, reference, emotions, use_when, keywords, confidence."
		}
		a := Attempt{MaxTokens: o.MaxTokens, Schema: o.Schema != nil, NoThinking: o.NoThinking, Temperature: o.Temperature}
		start := time.Now()
		res, err := t.Client.Chat(ctx, t.Model, msgs, o)
		a.Seconds = time.Since(start).Seconds()
		if err != nil {
			a.Error = err.Error()
			attempts = append(attempts, a)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			var ae *APIError
			if errors.As(err, &ae) {
				msg := strings.ToLower(ae.Message)
				switch {
				case ae.ModelProblem():
					return nil, &TagError{Msg: err.Error(), Attempts: attempts, Fatal: true}
				case strings.Contains(msg, "reasoning_effort") && o.NoThinking:
					// This server does not know reasoning_effort: retry without it.
					for j := range plan {
						plan[j].NoThinking = false
					}
					i--
					continue
				case strings.Contains(msg, "response_format") || strings.Contains(msg, "json_schema"):
					plan = append(plan[:i+1], plan[2])
					continue
				}
			}
			// Network errors and timeouts: try the next plan step.
			continue
		}
		a.FinishReason, a.CompletionTokens, a.ReasoningTokens = res.FinishReason, res.CompletionTokens, res.ReasoningTokens
		a.Content, a.Reasoning = res.Content, clip(res.Reasoning, 4000)
		attempts = append(attempts, a)
		text := res.Content
		if strings.TrimSpace(text) == "" {
			text = res.Reasoning // some servers put the answer there
		}
		if ParseOutput(text, &out) == nil {
			good = res
			break
		}
	}
	if good == nil {
		var why []string
		for i, a := range attempts {
			why = append(why, fmt.Sprintf("try %d: %s", i+1, explain(a)))
		}
		return nil, &TagError{Msg: strings.Join(why, "; "), Attempts: attempts}
	}
	allowed := map[string]bool{}
	for _, e := range t.Emotions {
		allowed[e] = true
	}
	var emo []string
	for _, e := range out.Emotions {
		if e = store.NormalizeTag(e); allowed[e] {
			emo = store.AddUnique(emo, e)
		}
	}
	model := t.Model
	if good.Model != "" {
		model = good.Model
	}
	return &store.AI{
		Model:         model,
		PromptVersion: PromptVersion,
		GeneratedAt:   time.Now().UTC(),
		Caption:       strings.TrimSpace(out.Caption),
		TextOriginal:  strings.TrimSpace(out.TextOriginal),
		TextEnglish:   strings.TrimSpace(out.TextEnglish),
		Meaning:       strings.TrimSpace(out.Meaning),
		Reference:     strings.TrimSpace(out.Reference),
		Emotions:      emo,
		UseWhen:       tidyList(out.UseWhen, 10),
		Keywords:      store.AddUnique(nil, limit(out.Keywords, 30)...),
		Confidence:    out.Confidence,
		Raw:           good.Content,
	}, nil
}

// Ping sends a tiny request so a model that fails to load is reported once,
// clearly, instead of once per image. It also catches servers that quietly
// answer with a different model than the one asked for.
func (t *Tagger) Ping(ctx context.Context) error {
	msgs := []Message{{Role: "user", Content: "Reply with OK."}}
	res, err := t.Client.Chat(ctx, t.Model, msgs, ChatOptions{MaxTokens: 8, NoThinking: !t.Thinking})
	var ae *APIError
	if errors.As(err, &ae) && strings.Contains(strings.ToLower(ae.Message), "reasoning_effort") {
		res, err = t.Client.Chat(ctx, t.Model, msgs, ChatOptions{MaxTokens: 8})
	}
	if err != nil {
		return err
	}
	if res.Model != "" && !sameModel(res.Model, t.Model) {
		return &ModelMismatch{Asked: t.Model, Got: res.Model}
	}
	return nil
}

// ModelMismatch means the server answered with another model.
type ModelMismatch struct{ Asked, Got string }

func (e *ModelMismatch) Error() string {
	return fmt.Sprintf("asked for %s but the server answered with %s (%s is probably not downloaded or not loaded)", e.Asked, e.Got, e.Asked)
}

func sameModel(a, b string) bool {
	norm := func(s string) string {
		s = strings.ToLower(s)
		if i := strings.LastIndex(s, "/"); i >= 0 {
			s = s[i+1:]
		}
		s, _, _ = strings.Cut(s, "@")
		return s
	}
	return norm(a) == norm(b)
}

func limit(l []string, n int) []string {
	if len(l) > n {
		return l[:n]
	}
	return l
}

func tidyList(l []string, n int) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range l {
		s = strings.TrimSpace(s)
		k := strings.ToLower(s)
		if s == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, s)
	}
	return limit(out, n)
}

// ParseOutput extracts the JSON object from a model answer, tolerating code
// fences or stray text around it.
func ParseOutput(raw string, out *Output) error {
	s := strings.TrimSpace(raw)
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j <= i {
		return fmt.Errorf("no JSON object in model output")
	}
	if err := json.Unmarshal([]byte(s[i:j+1]), out); err != nil {
		return fmt.Errorf("model output is not valid JSON: %w", err)
	}
	if out.Caption == "" && len(out.Keywords) == 0 && len(out.Emotions) == 0 {
		return fmt.Errorf("model output is empty")
	}
	return nil
}

// EncodeImage loads an image, scales it to fit maxSide, flattens it on
// white and returns a JPEG data URL.
func EncodeImage(path string, maxSide int) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return "", fmt.Errorf("decode %s: %w", path, err)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if maxSide > 0 && (w > maxSide || h > maxSide) {
		if w >= h {
			h = h * maxSide / w
			w = maxSide
		} else {
			w = w * maxSide / h
			h = maxSide
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(w, 1), max(h, 1)))
	draw.Draw(dst, dst.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 90}); err != nil {
		return "", err
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// TextHash identifies the text a vector was made from.
func TextHash(model, text string) string {
	h := sha256.Sum256([]byte(model + "\x00" + text))
	return hex.EncodeToString(h[:8])
}
