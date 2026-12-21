// Package config loads mokou.toml and fills in defaults.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// FileName is the config file kept at the root of a mokou folder.
const FileName = "mokou.toml"

type Config struct {
	Root string `toml:"-"`

	Paths    Paths    `toml:"paths"`
	Server   Server   `toml:"server"`
	Danbooru Danbooru `toml:"danbooru"`
	AI       AI       `toml:"ai"`
	Search   Search   `toml:"search"`
	Inbox    Inbox    `toml:"inbox"`
}

type Paths struct {
	Library string `toml:"library"`
	Meta    string `toml:"meta"`
	Cache   string `toml:"cache"`
	History string `toml:"history"`
}

type Server struct {
	Listen        string   `toml:"listen"`
	TLS           bool     `toml:"tls"`
	TLSHosts      []string `toml:"tls_hosts"`
	BasicAuthUser string   `toml:"basic_auth_user"`
	BasicAuthPass string   `toml:"basic_auth_pass"`
	HideSensitive bool     `toml:"hide_sensitive"`
	DefaultSort   string   `toml:"default_sort"`
	RescanMinutes int      `toml:"rescan_minutes"`
}

type Danbooru struct {
	BaseURL     string  `toml:"base_url"`
	UserID      int     `toml:"user_id"`
	Login       string  `toml:"login"`
	APIKey      string  `toml:"api_key"`
	RatePerSec  float64 `toml:"rate_per_sec"`
	Dest        string  `toml:"dest"`
	SkipVideo   bool    `toml:"skip_video"`
	DefaultPool int     `toml:"default_pool"`
}

type AI struct {
	BaseURL           string   `toml:"base_url"`
	APIKey            string   `toml:"api_key"`
	ChatModel         string   `toml:"chat_model"`
	EmbedModel        string   `toml:"embed_model"`
	EmbedDims         int      `toml:"embed_dims"`
	EmbedQueryPrefix  string   `toml:"embed_query_prefix"`
	EmbedDocPrefix    string   `toml:"embed_doc_prefix"`
	Concurrency       int      `toml:"concurrency"`
	MaxImageSide      int      `toml:"max_image_side"`
	Thinking          bool     `toml:"thinking"`
	TimeoutSeconds    int      `toml:"timeout_seconds"`
	SemanticTimeoutMs int      `toml:"semantic_timeout_ms"`
	Temperature       float64  `toml:"temperature"`
	LibraryHint       string   `toml:"library_hint"`
	MaxTokens         int      `toml:"max_tokens"`
	ContextLength     int      `toml:"context_length"`
	Emotions          []string `toml:"emotions"`
}

type Search struct {
	PageSize    int                `toml:"page_size"`
	DefaultMode string             `toml:"default_mode"`
	Weights     map[string]float64 `toml:"weights"`
}

type Inbox struct {
	Pinned []string `toml:"pinned"`
}

// DefaultEmotions is the controlled vocabulary the tagger picks from.
var DefaultEmotions = []string{
	"happy", "laughing", "smug", "proud", "excited", "love", "cute",
	"angry", "rage", "annoyed", "disgusted", "contempt",
	"sad", "crying", "disappointed", "lonely", "tired", "bored",
	"shocked", "surprised", "confused", "scared", "panic", "nervous", "embarrassed",
	"thinking", "suspicious", "sarcasm", "deadpan",
	"approval", "refusal", "apology", "thanks", "greeting", "goodbye",
	"celebration", "encouragement", "threat", "begging", "giving up",
}

// DefaultWeights are the starting search weights per field.
var DefaultWeights = map[string]float64{
	"user_tags":   5.0,
	"folder":      4.0,
	"title":       3.0,
	"dialogue":    3.0,
	"ai_feel":     3.0,
	"ai_text":     2.5,
	"ai_keywords": 2.0,
	"ai_meaning":  1.5,
	"user_notes":  1.5,
	"filename":    1.0,
	"danbooru":    1.0,
	"tn":          0.7,
	"commentary":  0.5,
}

func Default() *Config {
	return &Config{
		Paths: Paths{Library: "library", Meta: "meta", Cache: "cache", History: "history"},
		Server: Server{
			Listen:        "127.0.0.1:8017",
			HideSensitive: true,
			DefaultSort:   "newest",
			RescanMinutes: 2,
		},
		Danbooru: Danbooru{
			BaseURL:     "https://danbooru.donmai.us",
			RatePerSec:  1,
			Dest:        "_inbox",
			SkipVideo:   true,
			DefaultPool: 0,
		},
		AI: AI{
			BaseURL:           "http://127.0.0.1:1234/v1",
			ChatModel:         "google/gemma-4-26b-a4b",
			EmbedModel:        "google/embedding-gemma-300m",
			EmbedDims:         256,
			EmbedQueryPrefix:  "task: search result | query: ",
			EmbedDocPrefix:    "title: none | text: ",
			Concurrency:       1,
			MaxImageSide:      1024,
			TimeoutSeconds:    180,
			SemanticTimeoutMs: 250,
			Temperature:       0.2,
			MaxTokens:         4096,
			ContextLength:     16384,
			Emotions:          DefaultEmotions,
		},
		Search: Search{PageSize: 60, DefaultMode: "all", Weights: DefaultWeights},
	}
}

// Load reads <root>/mokou.toml over the defaults. A missing file is not an error.
func Load(root string) (*Config, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	c := Default()
	c.Root = abs
	path := filepath.Join(abs, FileName)
	if _, err := os.Stat(path); err == nil {
		if _, err := toml.DecodeFile(path, c); err != nil {
			return nil, fmt.Errorf("reading %s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := applyEnv(c); err != nil {
		return nil, err
	}
	// Fill weights missing from a partial [search.weights] table.
	for k, v := range DefaultWeights {
		if _, ok := c.Search.Weights[k]; !ok {
			c.Search.Weights[k] = v
		}
	}
	if len(c.AI.Emotions) == 0 {
		c.AI.Emotions = DefaultEmotions
	}
	if c.Search.PageSize <= 0 {
		c.Search.PageSize = 60
	}
	if c.Danbooru.RatePerSec <= 0 {
		c.Danbooru.RatePerSec = 1
	}
	if c.Danbooru.RatePerSec > 5 {
		c.Danbooru.RatePerSec = 5 // stay well under Danbooru's 10/s global limit
	}
	if c.AI.MaxTokens <= 0 {
		c.AI.MaxTokens = 4096
	}
	if c.AI.ContextLength <= 0 {
		c.AI.ContextLength = 16384
	}
	if c.Server.RescanMinutes <= 0 {
		c.Server.RescanMinutes = 2
	}
	if c.AI.Concurrency <= 0 {
		c.AI.Concurrency = 1
	}
	return c, nil
}

// EnvVars lists every environment variable mokou-meme reads, with the
// setting it overrides. Environment variables win over mokou.toml.
var EnvVars = []struct{ Name, Setting string }{
	{"MOKOU_LIBRARY_DIR", "paths.library"},
	{"MOKOU_LISTEN", "server.listen"},
	{"MOKOU_TLS", "server.tls"},
	{"MOKOU_TLS_HOSTS", "server.tls_hosts"},
	{"MOKOU_HIDE_SENSITIVE", "server.hide_sensitive"},
	{"MOKOU_DEFAULT_SORT", "server.default_sort"},
	{"MOKOU_RESCAN_MINUTES", "server.rescan_minutes"},
	{"MOKOU_BASIC_AUTH_USER", "server.basic_auth_user"},
	{"MOKOU_BASIC_AUTH_PASS", "server.basic_auth_pass"},
	{"MOKOU_DANBOORU_USER_ID", "danbooru.user_id"},
	{"DANBOORU_LOGIN", "danbooru.login"},
	{"DANBOORU_API_KEY", "danbooru.api_key"},
	{"MOKOU_DANBOORU_RATE", "danbooru.rate_per_sec"},
	{"MOKOU_DANBOORU_DEFAULT_POOL", "danbooru.default_pool"},
	{"MOKOU_AI_BASE_URL", "ai.base_url"},
	{"MOKOU_AI_API_KEY", "ai.api_key"},
	{"MOKOU_AI_CHAT_MODEL", "ai.chat_model"},
	{"MOKOU_AI_EMBED_MODEL", "ai.embed_model"},
	{"MOKOU_AI_CONCURRENCY", "ai.concurrency"},
	{"MOKOU_AI_MAX_TOKENS", "ai.max_tokens"},
	{"MOKOU_AI_TIMEOUT_SECONDS", "ai.timeout_seconds"},
	{"MOKOU_AI_THINKING", "ai.thinking"},
	{"MOKOU_AI_LIBRARY_HINT", "ai.library_hint"},
	{"MOKOU_SEARCH_DEFAULT_MODE", "search.default_mode"},
}

// applyEnv copies environment variables over the loaded settings.
func applyEnv(c *Config) error {
	var errs []error
	str := func(name string, dst *string) {
		if v, ok := os.LookupEnv(name); ok && strings.TrimSpace(v) != "" {
			*dst = strings.TrimSpace(v)
		}
	}
	num := func(name string, dst *int) {
		if v, ok := os.LookupEnv(name); ok && strings.TrimSpace(v) != "" {
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil {
				errs = append(errs, fmt.Errorf("%s=%q is not a whole number", name, v))
				return
			}
			*dst = n
		}
	}
	flt := func(name string, dst *float64) {
		if v, ok := os.LookupEnv(name); ok && strings.TrimSpace(v) != "" {
			f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s=%q is not a number", name, v))
				return
			}
			*dst = f
		}
	}
	boolean := func(name string, dst *bool) {
		if v, ok := os.LookupEnv(name); ok && strings.TrimSpace(v) != "" {
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "1", "true", "yes", "on":
				*dst = true
			case "0", "false", "no", "off":
				*dst = false
			default:
				errs = append(errs, fmt.Errorf("%s=%q must be true or false", name, v))
			}
		}
	}
	list := func(name string, dst *[]string) {
		if v, ok := os.LookupEnv(name); ok && strings.TrimSpace(v) != "" {
			var out []string
			for _, p := range strings.Split(v, ",") {
				if p = strings.TrimSpace(p); p != "" {
					out = append(out, p)
				}
			}
			*dst = out
		}
	}
	str("MOKOU_LIBRARY_DIR", &c.Paths.Library)
	str("MOKOU_LISTEN", &c.Server.Listen)
	boolean("MOKOU_TLS", &c.Server.TLS)
	list("MOKOU_TLS_HOSTS", &c.Server.TLSHosts)
	boolean("MOKOU_HIDE_SENSITIVE", &c.Server.HideSensitive)
	str("MOKOU_DEFAULT_SORT", &c.Server.DefaultSort)
	num("MOKOU_RESCAN_MINUTES", &c.Server.RescanMinutes)
	str("MOKOU_BASIC_AUTH_USER", &c.Server.BasicAuthUser)
	str("MOKOU_BASIC_AUTH_PASS", &c.Server.BasicAuthPass)
	num("MOKOU_DANBOORU_USER_ID", &c.Danbooru.UserID)
	str("DANBOORU_LOGIN", &c.Danbooru.Login)
	str("DANBOORU_API_KEY", &c.Danbooru.APIKey)
	flt("MOKOU_DANBOORU_RATE", &c.Danbooru.RatePerSec)
	num("MOKOU_DANBOORU_DEFAULT_POOL", &c.Danbooru.DefaultPool)
	str("MOKOU_AI_BASE_URL", &c.AI.BaseURL)
	str("MOKOU_AI_API_KEY", &c.AI.APIKey)
	str("MOKOU_AI_CHAT_MODEL", &c.AI.ChatModel)
	str("MOKOU_AI_EMBED_MODEL", &c.AI.EmbedModel)
	num("MOKOU_AI_CONCURRENCY", &c.AI.Concurrency)
	num("MOKOU_AI_MAX_TOKENS", &c.AI.MaxTokens)
	num("MOKOU_AI_TIMEOUT_SECONDS", &c.AI.TimeoutSeconds)
	boolean("MOKOU_AI_THINKING", &c.AI.Thinking)
	str("MOKOU_AI_LIBRARY_HINT", &c.AI.LibraryHint)
	str("MOKOU_SEARCH_DEFAULT_MODE", &c.Search.DefaultMode)
	return errors.Join(errs...)
}

func (c *Config) abs(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(c.Root, p)
}

func (c *Config) LibraryDir() string { return c.abs(c.Paths.Library) }
func (c *Config) MetaDir() string    { return c.abs(c.Paths.Meta) }
func (c *Config) CacheDir() string   { return c.abs(c.Paths.Cache) }
func (c *Config) HistoryDir() string { return c.abs(c.Paths.History) }

// EnsureDirs creates the folder layout.
func (c *Config) EnsureDirs() error {
	for _, d := range []string{
		c.LibraryDir(), filepath.Join(c.LibraryDir(), "_inbox"), filepath.Join(c.LibraryDir(), "_trash"),
		c.MetaDir(), c.CacheDir(), filepath.Join(c.CacheDir(), "thumbs"), c.HistoryDir(),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// WriteDefault writes a commented mokou.toml if none exists.
func WriteDefault(root string, userID int) (bool, error) {
	path := filepath.Join(root, FileName)
	if _, err := os.Stat(path); err == nil {
		return false, nil
	}
	body := strings.Replace(defaultFile, "user_id = 0", fmt.Sprintf("user_id = %d", userID), 1)
	return true, os.WriteFile(path, []byte(body), 0o644)
}

var keyLine = regexp.MustCompile(`^\s*([A-Za-z0-9_]+)\s*=`)

// SetValue rewrites `key = ...` inside [section] of mokou.toml, keeping comments.
// value must already be TOML-encoded (e.g. a quoted string).
func SetValue(root, section, key, value string) error {
	path := filepath.Join(root, FileName)
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(b), "\n")
	cur := ""
	secEnd := -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			if cur == section {
				secEnd = i
			}
			cur = strings.Trim(t, "[]")
			continue
		}
		if cur == section {
			if m := keyLine.FindStringSubmatch(l); m != nil && m[1] == key {
				lines[i] = key + " = " + value
				return os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644)
			}
		}
	}
	newLine := key + " = " + value
	switch {
	case cur == section: // section is last in file
		lines = append(lines, newLine)
	case secEnd >= 0:
		lines = append(lines[:secEnd], append([]string{newLine}, lines[secEnd:]...)...)
	default:
		lines = append(lines, "", "["+section+"]", newLine)
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644)
}

const defaultFile = `# mokou-meme configuration. Paths are relative to this file's folder.

[paths]
library = "library"   # your images; sort them by moving files between folders
meta = "meta"         # one folder of JSON per image hash
cache = "cache"       # safe to delete; rebuilt by 'mokou-meme index'
history = "history"   # what you copied for which search (not rebuildable)

[server]
# 127.0.0.1 = this PC only. Use "0.0.0.0:8017" to reach it from your LAN.
listen = "127.0.0.1:8017"
# Copying images to the clipboard only works over HTTPS (or on localhost).
# tls = true makes a private certificate authority in tls/; install
# https://<this-pc>:8017/ca.pem on your other devices once to trust it.
tls = false
tls_hosts = []        # extra hostnames for the certificate, e.g. ["memes.lan", "192.168.1.50"]
hide_sensitive = true # blur non-general ratings until clicked (toggle in the UI)
default_sort = "newest"  # newest | oldest | name | name_desc | used | recent | pool | random
rescan_minutes = 2       # full library rescan interval, on top of instant file-change detection
# basic_auth_user = "me"
# basic_auth_pass = ""   # or set MOKOU_BASIC_AUTH_PASS

[danbooru]
base_url = "https://danbooru.donmai.us"
user_id = 0           # your Danbooru user ID; goes in the User-Agent as Danbooru asks
# login and api_key are optional for reading; prefer DANBOORU_LOGIN / DANBOORU_API_KEY env vars
rate_per_sec = 1.0    # Danbooru asks long sessions to stay near 1 request/s
dest = "_inbox"       # library subfolder for new downloads
skip_video = true     # skip mp4/webm/zip posts
default_pool = 0      # pool used when 'scrape' gets no --pool, e.g. 11667 (Emoting Mokou); 0 = none

[ai]
# Any OpenAI-compatible server: llmster / LM Studio (default), llama.cpp, Ollama, vLLM.
base_url = "http://127.0.0.1:1234/v1"   # in Docker: "http://host.docker.internal:1234/v1"
chat_model = "google/gemma-4-26b-a4b"   # run 'mokou-meme ai setup' to pick one for your hardware
embed_model = "google/embedding-gemma-300m"
embed_dims = 256
concurrency = 1
max_image_side = 1024
thinking = false       # Gemma 4 thinks by default in LM Studio; mokou-meme turns that off unless this is true
max_tokens = 4096      # answer budget per image (doubled automatically on a retry)
context_length = 16384 # used when 'mokou-meme ai setup' loads the model
timeout_seconds = 180
semantic_timeout_ms = 250
temperature = 0.2
# One or two sentences about your collection, given to the AI with every image, e.g.
# "Mostly anime reaction images with Chinese captions." Leave empty if it is mixed.
library_hint = ""
# emotions = [ ... ]  # controlled vocabulary for the 'emotions' field; defaults built in

[search]
page_size = 60
default_mode = "all"  # all | exact | fuzzy | semantic

[search.weights]
user_tags = 5.0
folder = 4.0
title = 3.0
dialogue = 3.0
ai_feel = 3.0
ai_text = 2.5
ai_keywords = 2.0
ai_meaning = 1.5
user_notes = 1.5
filename = 1.0
danbooru = 1.0
tn = 0.7
commentary = 0.5

[inbox]
# Up to 9 folders for number-key sorting in the Inbox, e.g. ["smug", "angry/rage"]
pinned = []
`
