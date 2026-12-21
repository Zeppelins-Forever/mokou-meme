package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnvOverridesFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := WriteDefault(dir, 42); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MOKOU_LISTEN", "0.0.0.0:9000")
	t.Setenv("MOKOU_TLS", "true")
	t.Setenv("MOKOU_TLS_HOSTS", "192.168.1.50, memes.lan")
	t.Setenv("MOKOU_AI_BASE_URL", "http://host.docker.internal:1234/v1")
	t.Setenv("MOKOU_DANBOORU_USER_ID", "")
	t.Setenv("MOKOU_LIBRARY_DIR", "/memes")
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.Listen != "0.0.0.0:9000" || !c.Server.TLS || len(c.Server.TLSHosts) != 2 || c.Server.TLSHosts[1] != "memes.lan" {
		t.Fatalf("server = %+v", c.Server)
	}
	if c.Danbooru.UserID != 42 {
		t.Fatalf("an empty variable must not override the file: %d", c.Danbooru.UserID)
	}
	if c.LibraryDir() != "/memes" || c.AI.BaseURL != "http://host.docker.internal:1234/v1" {
		t.Fatalf("library %s, ai %s", c.LibraryDir(), c.AI.BaseURL)
	}
	if c.MetaDir() != filepath.Join(dir, "meta") {
		t.Fatalf("meta = %s", c.MetaDir())
	}
}

func TestEnvBadValues(t *testing.T) {
	t.Setenv("MOKOU_TLS", "maybe")
	t.Setenv("MOKOU_AI_CONCURRENCY", "two")
	if _, err := Load(t.TempDir()); err == nil {
		t.Fatal("bad values accepted")
	}
}

func TestSetValueKeepsComments(t *testing.T) {
	dir := t.TempDir()
	WriteDefault(dir, 0)
	if err := SetValue(dir, "ai", "chat_model", `"google/gemma-4-31b"`); err != nil {
		t.Fatal(err)
	}
	c, _ := Load(dir)
	b, _ := os.ReadFile(filepath.Join(dir, FileName))
	if c.AI.ChatModel != "google/gemma-4-31b" || len(b) < 500 {
		t.Fatal("SetValue lost content")
	}
}
