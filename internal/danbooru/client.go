// Package danbooru is a small, polite client for Danbooru's JSON API and a
// scraper that mirrors a pool (or any tag search) into the library.
package danbooru

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Version goes into the User-Agent.
const Version = "0.3"

// ErrBlocked means Danbooru answered with something other than JSON (for
// example a challenge page). The scraper stops instead of retrying.
var ErrBlocked = errors.New("danbooru returned a non-JSON page (possibly a bot challenge); stopping. Try again later, or check that your user ID and API key are right")

type Client struct {
	BaseURL string
	UserID  int
	Login   string
	APIKey  string
	HTTP    *http.Client
	// MinInterval is the gap enforced between any two requests (API or CDN).
	MinInterval time.Duration
	MaxRetries  int
	Log         func(format string, args ...any)

	backoffBase time.Duration

	mu   sync.Mutex
	last time.Time
}

func NewClient(base string, userID int, login, apiKey string, ratePerSec float64) *Client {
	if ratePerSec <= 0 {
		ratePerSec = 1
	}
	return &Client{
		BaseURL:     strings.TrimRight(base, "/"),
		UserID:      userID,
		Login:       login,
		APIKey:      apiKey,
		HTTP:        &http.Client{Timeout: 60 * time.Second},
		MinInterval: time.Duration(float64(time.Second) / ratePerSec),
		MaxRetries:  5,
		Log:         func(string, ...any) {},
		backoffBase: 2 * time.Second,
	}
}

// UserAgent follows Danbooru's request: a unique name with the user ID.
func (c *Client) UserAgent() string {
	if c.UserID > 0 {
		return fmt.Sprintf("mokou-meme/%s (user #%d)", Version, c.UserID)
	}
	return fmt.Sprintf("mokou-meme/%s (personal meme indexer)", Version)
}

func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	next := c.last.Add(c.MinInterval)
	now := time.Now()
	if next.Before(now) {
		next = now
	}
	c.last = next
	c.mu.Unlock()
	t := time.NewTimer(time.Until(next))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *Client) newRequest(ctx context.Context, u string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent())
	if c.Login != "" && c.APIKey != "" && strings.HasPrefix(u, c.BaseURL) {
		req.SetBasicAuth(c.Login, c.APIKey)
	}
	return req, nil
}

// do performs a GET with rate limiting and retries on 429, 5xx and network errors.
func (c *Client) do(ctx context.Context, u string, accept func(*http.Response) error) error {
	var lastErr error
	for attempt := 0; attempt <= c.MaxRetries; attempt++ {
		if err := c.wait(ctx); err != nil {
			return err
		}
		req, err := c.newRequest(ctx, u)
		if err != nil {
			return err
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return ctx.Err()
			}
			c.backoff(ctx, attempt, 0)
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			ra := retryAfter(resp.Header.Get("Retry-After"))
			io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
			resp.Body.Close()
			lastErr = fmt.Errorf("%s: HTTP %d", redact(u), resp.StatusCode)
			c.Log("  %v, backing off", lastErr)
			c.backoff(ctx, attempt, ra)
			continue
		}
		err = accept(resp)
		resp.Body.Close()
		return err
	}
	return fmt.Errorf("giving up after %d attempts: %w", c.MaxRetries+1, lastErr)
}

func (c *Client) backoff(ctx context.Context, attempt int, ra time.Duration) {
	d := ra
	if d == 0 {
		d = time.Duration(1<<attempt) * c.backoffBase
		d += time.Duration(rand.Int63n(int64(c.backoffBase/2) + 1))
	}
	if d > 2*time.Minute {
		d = 2 * time.Minute
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func retryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return time.Until(t)
	}
	return 0
}

func redact(u string) string {
	pu, err := url.Parse(u)
	if err != nil {
		return u
	}
	q := pu.Query()
	if q.Has("api_key") {
		q.Set("api_key", "REDACTED")
		pu.RawQuery = q.Encode()
	}
	return pu.String()
}

// GetJSON fetches path (with query) from the API into out.
func (c *Client) GetJSON(ctx context.Context, path string, q url.Values, out any) error {
	u := c.BaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return c.do(ctx, u, func(resp *http.Response) error {
		ct := resp.Header.Get("Content-Type")
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			if !strings.Contains(ct, "json") {
				return fmt.Errorf("%w (HTTP %d)", ErrBlocked, resp.StatusCode)
			}
			return &HTTPError{Status: resp.StatusCode, Body: strings.TrimSpace(string(body))}
		}
		if !strings.Contains(ct, "json") {
			return ErrBlocked
		}
		return json.NewDecoder(resp.Body).Decode(out)
	})
}

type HTTPError struct {
	Status int
	Body   string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Status, e.Body) }

// Download streams a file URL into w.
func (c *Client) Download(ctx context.Context, fileURL string, w io.Writer) error {
	return c.do(ctx, fileURL, func(resp *http.Response) error {
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("download %s: HTTP %d", fileURL, resp.StatusCode)
		}
		if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
			return ErrBlocked
		}
		_, err := io.Copy(w, resp.Body)
		return err
	})
}
