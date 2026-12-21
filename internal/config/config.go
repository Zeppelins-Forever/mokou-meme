// Package config loads mokou.toml and fills in defaults.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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
		},
		Danbooru: Danbooru{
			BaseURL:     "https://danbooru.donmai.us",
			RatePerSec:  1,
			Dest:        "_inbox",
			SkipVideo:   true,
			DefaultPool: 11667,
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
	if c.AI.Concurrency <= 0 {
		c.AI.Concurrency = 1
	}
	// Secrets from the environment win over the file.
	if v := os.Getenv("DANBOORU_LOGIN"); v != "" {
		c.Danbooru.Login = v
	}
	if v := os.Getenv("DANBOORU_API_KEY"); v != "" {
		c.Danbooru.APIKey = v
	}
	if v := os.Getenv("MOKOU_AI_API_KEY"); v != "" {
		c.AI.APIKey = v
	}
	if v := os.Getenv("MOKOU_BASIC_AUTH_PASS"); v != "" {
		c.Server.BasicAuthPass = v
	}
	return c, nil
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

const defaultFile = `# mokou configuration. Paths are relative to this file's folder.

[paths]
library = "library"   # your images; sort them by moving files between folders
meta = "meta"         # one folder of JSON per image hash
cache = "cache"       # safe to delete; rebuilt by 'mokou index'
history = "history"   # what you copied for which search (not rebuildable)

[server]
# 127.0.0.1 = this PC only. Use "0.0.0.0:8017" to reach it from your LAN.
listen = "127.0.0.1:8017"
# Copying images to the clipboard only works over HTTPS (or on localhost).
# tls = true makes a private certificate authority in cache/tls; install
# https://<this-pc>:8017/ca.pem on your other devices once to trust it.
tls = false
tls_hosts = []        # extra hostnames for the certificate, e.g. ["mokou.lan"]
hide_sensitive = true # blur non-general ratings until clicked (toggle in the UI)
default_sort = "newest"  # newest | oldest | name | name_desc | used | pool | random
# basic_auth_user = "me"
# basic_auth_pass = ""   # or set MOKOU_BASIC_AUTH_PASS

[danbooru]
base_url = "https://danbooru.donmai.us"
user_id = 0           # your Danbooru user ID; goes in the User-Agent as Danbooru asks
# login and api_key are optional for reading; prefer DANBOORU_LOGIN / DANBOORU_API_KEY env vars
rate_per_sec = 1.0    # Danbooru asks long sessions to stay near 1 request/s
dest = "_inbox"       # library subfolder for new downloads
skip_video = true     # skip mp4/webm/zip posts
default_pool = 11667

[ai]
# Any OpenAI-compatible server: llmster / LM Studio (default), llama.cpp, Ollama, vLLM.
base_url = "http://127.0.0.1:1234/v1"
chat_model = "google/gemma-4-26b-a4b"   # run 'mokou ai setup' to pick one for your hardware
embed_model = "google/embedding-gemma-300m"
embed_dims = 256
concurrency = 1
max_image_side = 1024
thinking = false       # Gemma 4 thinks by default in LM Studio; mokou turns that off unless this is true
max_tokens = 4096      # answer budget per image (doubled automatically on a retry)
context_length = 16384 # used when 'mokou ai setup' loads the model
timeout_seconds = 180
semantic_timeout_ms = 250
temperature = 0.2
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
