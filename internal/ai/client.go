// Package ai talks to any OpenAI-compatible server (llmster / LM Studio by
// default) to caption and tag memes and to embed text for semantic search.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

func NewClient(base, key string, timeout time.Duration) *Client {
	return &Client{BaseURL: strings.TrimRight(base, "/"), APIKey: key, HTTP: &http.Client{Timeout: timeout}}
}

func (c *Client) post(ctx context.Context, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return &APIError{Path: path, Status: resp.StatusCode, Message: apiMessage(data)}
	}
	return json.Unmarshal(data, out)
}

// APIError is an error answer from the server.
type APIError struct {
	Path    string
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: HTTP %d: %s", e.Path, e.Status, e.Message)
}

// ModelProblem reports whether the error means the model itself cannot be
// used (not loaded, failed to load, unknown), so retrying other images is pointless.
func (e *APIError) ModelProblem() bool {
	m := strings.ToLower(e.Message)
	return e.Status == http.StatusNotFound || strings.Contains(m, "failed to load model") ||
		strings.Contains(m, "model not found") || strings.Contains(m, "no models loaded") ||
		strings.Contains(m, "not loaded") || strings.Contains(m, "out of memory")
}

// apiMessage pulls the human-readable message out of an error body.
func apiMessage(body []byte) string {
	var e struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error != nil {
		switch v := e.Error.(type) {
		case string:
			return v
		case map[string]any:
			if m, ok := v["message"].(string); ok {
				return m
			}
		}
	}
	return truncate(strings.TrimSpace(string(body)), 400)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// Models lists the model IDs the server offers. It doubles as a health check.
func (c *Client) Models(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("/models: HTTP %d", resp.StatusCode)
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	ids := make([]string, len(out.Data))
	for i, d := range out.Data {
		ids[i] = d.ID
	}
	return ids, nil
}

// ContentPart is one piece of a multimodal message.
type ContentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *ImageURL `json:"image_url,omitempty"`
}

type ImageURL struct {
	URL string `json:"url"`
}

type Message struct {
	Role    string `json:"role"`
	Content any    `json:"content"` // string or []ContentPart
}

type chatRequest struct {
	Model           string          `json:"model"`
	Messages        []Message       `json:"messages"`
	Temperature     float64         `json:"temperature"`
	MaxTokens       int             `json:"max_tokens,omitempty"`
	ReasoningEffort string          `json:"reasoning_effort,omitempty"`
	ResponseFormat  *responseFormat `json:"response_format,omitempty"`
	Stream          bool            `json:"stream"`
}

type responseFormat struct {
	Type       string      `json:"type"`
	JSONSchema *jsonSchema `json:"json_schema,omitempty"`
}

type jsonSchema struct {
	Name   string `json:"name"`
	Strict bool   `json:"strict"`
	Schema any    `json:"schema"`
}

type chatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		CompletionTokens        int `json:"completion_tokens"`
		CompletionTokensDetails struct {
			ReasoningTokens int `json:"reasoning_tokens"`
		} `json:"completion_tokens_details"`
	} `json:"usage"`
}

// ChatOptions controls one chat request.
type ChatOptions struct {
	Schema      any // JSON schema the answer must follow; nil for none
	Temperature float64
	MaxTokens   int
	// NoThinking asks the server to skip the model's thinking phase
	// (reasoning_effort "none"). Gemma 4 in LM Studio thinks by default,
	// and thinking tokens count against MaxTokens.
	NoThinking bool
}

// ChatResult is the answer plus what is needed to explain a failure.
type ChatResult struct {
	Model            string // the model that actually answered
	Content          string
	Reasoning        string
	FinishReason     string
	CompletionTokens int
	ReasoningTokens  int
}

// Chat sends one request and returns the raw answer.
func (c *Client) Chat(ctx context.Context, model string, msgs []Message, o ChatOptions) (*ChatResult, error) {
	req := chatRequest{Model: model, Messages: msgs, Temperature: o.Temperature, MaxTokens: o.MaxTokens}
	if o.NoThinking {
		req.ReasoningEffort = "none"
	}
	if o.Schema != nil {
		req.ResponseFormat = &responseFormat{Type: "json_schema", JSONSchema: &jsonSchema{Name: "meme_tags", Strict: true, Schema: o.Schema}}
	}
	var resp chatResponse
	if err := c.post(ctx, "/chat/completions", req, &resp); err != nil {
		return nil, err
	}
	if len(resp.Choices) == 0 {
		return nil, fmt.Errorf("the server returned no answer")
	}
	ch := resp.Choices[0]
	r := &ChatResult{
		Model:            resp.Model,
		Content:          ch.Message.Content,
		Reasoning:        ch.Message.ReasoningContent,
		FinishReason:     ch.FinishReason,
		CompletionTokens: resp.Usage.CompletionTokens,
		ReasoningTokens:  resp.Usage.CompletionTokensDetails.ReasoningTokens,
	}
	if r.Reasoning == "" {
		r.Reasoning = ch.Message.Reasoning
	}
	return r, nil
}

type embedRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embedResponse struct {
	Data []struct {
		Index     int       `json:"index"`
		Embedding []float64 `json:"embedding"`
	} `json:"data"`
}

// Embed returns one unit vector per input, cut to dims (Matryoshka
// truncation) when dims > 0.
func (c *Client) Embed(ctx context.Context, model string, inputs []string, dims int) ([][]float32, error) {
	var resp embedResponse
	if err := c.post(ctx, "/embeddings", embedRequest{Model: model, Input: inputs}, &resp); err != nil {
		return nil, err
	}
	if len(resp.Data) != len(inputs) {
		return nil, fmt.Errorf("embeddings: got %d vectors for %d inputs", len(resp.Data), len(inputs))
	}
	out := make([][]float32, len(inputs))
	for _, d := range resp.Data {
		if d.Index < 0 || d.Index >= len(out) {
			return nil, fmt.Errorf("embeddings: bad index %d", d.Index)
		}
		out[d.Index] = Normalize(d.Embedding, dims)
	}
	return out, nil
}

// Normalize truncates v to dims and scales it to unit length.
func Normalize(v []float64, dims int) []float32 {
	if dims > 0 && dims < len(v) {
		v = v[:dims]
	}
	var n float64
	for _, x := range v {
		n += x * x
	}
	n = math.Sqrt(n)
	out := make([]float32, len(v))
	if n == 0 {
		return out
	}
	for i, x := range v {
		out[i] = float32(x / n)
	}
	return out
}

// QueryEmbedder adapts a client to library.Embedder.
type QueryEmbedder struct {
	Client *Client
	Model  string
	Prefix string
	Dims   int
}

func (q *QueryEmbedder) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	v, err := q.Client.Embed(ctx, q.Model, []string{q.Prefix + text}, q.Dims)
	if err != nil {
		return nil, err
	}
	return v[0], nil
}
