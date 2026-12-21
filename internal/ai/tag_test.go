package ai

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/local/mokou/internal/library"
)

// The server replays what LM Studio did with Gemma 4: first all tokens go
// to thinking (empty answer), then the JSON is cut off, then it works.
func TestTagRecoversFromThinkingAndTruncation(t *testing.T) {
	calls := 0
	var sawNoThinking, sawBigger bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		calls++
		if req["reasoning_effort"] == "none" {
			sawNoThinking = true
		}
		if mt, _ := req["max_tokens"].(float64); mt > 4096 {
			sawBigger = true
		}
		var content, finish string
		switch calls {
		case 1:
			content, finish = "", "length"
		case 2:
			content, finish = `{"caption": "a girl saying stop", "emotions": ["deadp`, "length"
		default:
			content, finish = `{"caption":"a girl saying stop","text_original":"","text_english":"Stop","meaning":"m","reference":"","emotions":["deadpan","refusal","smug"],"use_when":["a","b","c"],"keywords":["stop","halt"],"confidence":"high"}`, "stop"
		}
		json.NewEncoder(w).Encode(map[string]any{
			"model":   "google/gemma-4-26b-a4b",
			"choices": []any{map[string]any{"message": map[string]any{"content": content, "reasoning_content": "Thinking Process: ..."}, "finish_reason": finish}},
			"usage":   map[string]any{"completion_tokens": 10, "completion_tokens_details": map[string]any{"reasoning_tokens": 4096}},
		})
	}))
	defer srv.Close()
	img := filepath.Join(t.TempDir(), "x.png")
	f, _ := os.Create(img)
	m := image.NewRGBA(image.Rect(0, 0, 4, 4))
	m.Set(0, 0, color.Black)
	png.Encode(f, m)
	f.Close()

	tg := &Tagger{Client: NewClient(srv.URL, "", 0), Model: "google/gemma-4-26b-a4b", Emotions: []string{"deadpan", "refusal", "smug"}, MaxTokens: 4096}
	layer, err := tg.Tag(context.Background(), &library.Meme{MD5: "x"}, img)
	if err != nil {
		t.Fatal(err)
	}
	if layer.Caption != "a girl saying stop" || len(layer.Emotions) != 3 {
		t.Fatalf("layer = %+v", layer)
	}
	if !sawNoThinking || !sawBigger || calls != 3 {
		t.Fatalf("noThinking=%v bigger=%v calls=%d", sawNoThinking, sawBigger, calls)
	}
}

func TestTagExplainsFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"content": ""}, "finish_reason": "length"}},
			"usage":   map[string]any{"completion_tokens_details": map[string]any{"reasoning_tokens": 4000}},
		})
	}))
	defer srv.Close()
	img := filepath.Join(t.TempDir(), "x.png")
	f, _ := os.Create(img)
	png.Encode(f, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	f.Close()
	tg := &Tagger{Client: NewClient(srv.URL, "", 0), Model: "m", MaxTokens: 4096}
	_, err := tg.Tag(context.Background(), &library.Meme{MD5: "x"}, img)
	var te *TagError
	if err == nil || !strings.Contains(err.Error(), "used all 4096 tokens (4000 on thinking)") || !errorsAs(err, &te) || len(te.Attempts) != 3 {
		t.Fatalf("err = %v", err)
	}
}

func TestModelLoadFailureIsFatal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		w.Write([]byte(`{"error":{"message":"Failed to load model \"google/gemma-4-31b\". Error: Failed to load model.","type":"invalid_request_error"}}`))
	}))
	defer srv.Close()
	img := filepath.Join(t.TempDir(), "x.png")
	f, _ := os.Create(img)
	png.Encode(f, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	f.Close()
	tg := &Tagger{Client: NewClient(srv.URL, "", 0), Model: "google/gemma-4-31b"}
	_, err := tg.Tag(context.Background(), &library.Meme{MD5: "x"}, img)
	var te *TagError
	if !errorsAs(err, &te) || !te.Fatal {
		t.Fatalf("want fatal, got %v", err)
	}
}
