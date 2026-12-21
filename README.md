# Mokou Meme

### A self-hosted reaction image finder. Type what you want to say ("stop right there", "smug", "I give up") and get the matching reaction image, ready to copy or download.

It started as a local replacement for [Emoting Mokou](https://www.emotingmokou.moe/) built on Danbooru's [Emoting Mokou pool](https://danbooru.donmai.us/pools/11667). It works for any folder of reaction images, though.

- **One Go binary**: no Python, no Node, no JS build step. Templates, CSS, the JavaScript and htmx 4 are compiled in.
- **Your folders are the source of truth.** Sort by moving files in your file manager; folder names become tags.
- **Metadata follows the image, not the path.** Each image is identified by the MD5 of its bytes, so moving or renaming never loses tags or notes.
- **Search combines three signals:** exact words and phrases, typo-tolerant fuzzy matching, and (optionally) meaning-based search with EmbeddingGemma vectors.
- **Translation notes are kept verbatim** and shown both as a panel and as Danbooru-style boxes on the image.
- **Local AI tagging** with Gemma 4 through llmster (LM Studio) or any OpenAI-compatible server.

## Quick start (Fedora, Arch, Debian, macOS, Windows)

```sh
# 1. Build (Go 1.24+), or take a prebuilt binary and install it as "mokou":
#    install -m 755 mokou-linux-amd64 ~/.local/bin/mokou
go build -o mokou ./cmd/mokou

# 2. Create a library folder
./mokou --root ~/mokou init --danbooru-user-id 1131835

# 3. Download the pool: about 20-40 minutes at 1 request/s
./mokou --root ~/mokou scrape

# 4. Run the UI
./mokou --root ~/mokou serve           # http://127.0.0.1:8017/
```

Set `MOKOU_ROOT=~/mokou` to drop the `--root` flag.

### AI tags and meaning search (optional)

```sh
./mokou --root ~/mokou ai setup    # detects your GPU, recommends a model, installs/starts llmster
./mokou --root ~/mokou tag         # tags every image without AI tags, then computes vectors
```

`ai setup` will:

- read your GPU memory (`nvidia-smi`, `rocm-smi`, or unified memory on Apple silicon);
- recommend a Gemma 4 size; a 24 GB RTX 3090 gets **Gemma 4 26B A4B**, the mixture-of-experts model that is nearly as good as the 31B but much faster;
- let you pick any model and save it to `mokou.toml`;
- offer to install **llmster** with LM Studio's official installer if neither llmster nor LM Studio is installed;
- download and load the chat model plus `google/embedding-gemma-300m`, and start the server on port 1234.

About thinking: Gemma 4 in LM Studio thinks before answering by default, and the thinking counts against the answer's token limit. Long thinking used to leave no room for the JSON (errors like "no JSON object in model output" or "unexpected end of JSON input"). mokou now asks the server to skip thinking (`reasoning_effort: "none"`), gives each image a 4,096-token budget, doubles it on a retry, and as a last resort tries once without the JSON schema. If an image still fails, the full model output for every try is saved to `cache/ai-debug/<hash>.json`, and an earlier good result for that image is kept. Set `thinking = true` under `[ai]` if you want the model to think (slower; also raise `max_tokens`).

Before tagging, mokou checks that the configured model actually loads and answers. If LM Studio cannot load it (usually because another model is using the GPU memory), or answers with a different model than the one configured, it stops with one clear message instead of failing every image. `ai setup` lists models that are already loaded and offers to unload them first; if the chosen model still does not fit, it offers to load part of it on the CPU.

The tagger sends each image plus everything known about it (translation notes, translator's explanations, artist commentary, folder, your tags and notes) and asks for JSON that fits a fixed schema. Your notes are treated as authoritative. AI output goes into its own layer (`ai.json`) and never overwrites anything you wrote.

To use another server (llama.cpp, Ollama, vLLM), set `[ai] base_url`, `chat_model` and `embed_model` in `mokou.toml`.

## Using it from other devices on your LAN

```toml
[server]
listen = "0.0.0.0:8017"
tls = true
```

Browsers only allow copying images to the clipboard (and the phone share sheet) over HTTPS or on `localhost`. With `tls = true`, mokou creates a private certificate authority in `cache/tls/` and a certificate covering this machine's hostname and LAN addresses.

On each phone or PC, open `https://<your-pc-ip>:8017/ca.pem` once and install it as a trusted certificate:

- **Android:** Settings → Security → Encryption & credentials → Install a certificate → CA certificate.
- **iOS:** install the profile, then Settings → General → About → Certificate Trust Settings → enable it.
- **Firefox:** add it under Settings → Certificates.

On Fedora, open the port with:

```sh
sudo firewall-cmd --add-port=8017/tcp --permanent && sudo firewall-cmd --reload
```

Without TLS, other devices can still browse, search and download; Copy opens the image instead.

## Folder layout

```
mokou/
  mokou.toml
  library/              your images; sort them by moving files
    _inbox/             new downloads and uploads land here
    _trash/             soft delete (delete from disk to remove for good)
    reactions/angry/…
  meta/ab/abcd…/        one folder per image hash
    source.json         written only by `scrape`
    ai.json             written only by `tag`
    user.json           written only by you, through the UI
  cache/                safe to delete; rebuilt by `mokou index`
  history/picks.jsonl   what you copied for which search (used for ranking)
```

- Folders starting with `_` are system folders and give no tags.
- The same file in two folders counts as one image with two locations.
- If you edit an image (its hash changes), `mokou index --relink` re-attaches Danbooru metadata to files named `danbooru-<post id>.*`.
- `meta/` and `history/` are plain text, so git or any file sync backs them up.

## Searching

| Query | Meaning |
| --- | --- |
| `stop right there` | words anywhere; consecutive words in the dialogue rank higher |
| `"stop right there"` | exact phrase, required |
| `smgu` | typos are fine (1 edit for 4–7 letters, 2 for 8+) |
| `-sad` | exclude a word |
| `in:funny` | any folder named funny, at any depth |
| `in:/work/funny` | that exact folder and its subfolders |
| `tag:smug`, `char:kaguya` | a tag from any source; a Danbooru character |
| `has:notes`, `has:ai`, `is:untagged`, `is:fav`, `is:used`, `is:sensitive` | state filters |
| `rating:s`, `ext:gif`, `name:4211`, `pool:11667`, `post:4211218` | metadata filters |

Every filter can be negated with `-`. The search-type menu chooses All signals (default), Exact words, Typo-tolerant, or Meaning only. The sort menu offers best match, newest/oldest added, file name, most/recently used, pool order and shuffle. With an empty search box you browse everything.

Each image has two small buttons in its top-right corner: copy (clipboard icon) and download. While a background task runs (AI tagging, downloading, rescanning), an indicator next to Inbox shows its progress; click it for the latest log lines and a Cancel button. When the task finishes, the page refreshes what it shows.

Hover over (or tap) a translation box on an image to read the whole note in a panel below the image; ‹ › step through the notes and × closes the panel.

Copying an image teaches mokou: the next time you type the same or a similar query, that image ranks first.

**Keys:** `/` search · arrows move · `Enter` copy (also from the search box: copies the top result) · `o` open · `x` select · `Esc` close · Inbox: `1`–`9` move to a pinned folder, `s` skip, `t` trash.

## Commands

```
mokou init [--danbooru-user-id N]
mokou scrape [--pool 11667] [--tags "..."] [--full] [--dry-run]
mokou ai setup | ai status
mokou tag [--where "in:_inbox"] [--force] [--prompt-changed] [--limit N] [--no-embed]
mokou embed [--force]
mokou serve [--listen 0.0.0.0:8017] [--tls]
mokou index [--orphans] [--relink] [--rebuild]
mokou search [--mode all|exact|fuzzy|semantic] [--sort ...] <query>
```

## Being polite to Danbooru

The scraper uses Danbooru's documented JSON API:

- **Rate:** one request per second by default, the pace Danbooru asks of long sessions; hard-capped at 5/s.
- **Identification:** a `User-Agent` with your user ID, as Danbooru requests.
- **Errors:** it honours `Retry-After` and backs off on 429/5xx. If it ever gets an HTML challenge page instead of JSON, it stops and says so; it never tries to get around a block.
- **Batching:** notes and commentary are fetched 100 posts per request, so the whole pool's metadata takes about 25 requests.
- **Re-runs:** only new posts and posts whose notes changed are fetched again.

Login and API key are optional (`DANBOORU_LOGIN`, `DANBOORU_API_KEY`).

The images are jokanhiyou's work; every detail page credits the artist and links the source post. Keep your instance private rather than running a public mirror.

## Running as a service (Linux)

See `contrib/mokou.service` for a systemd user unit:

```sh
mkdir -p ~/.config/systemd/user
cp contrib/mokou.service ~/.config/systemd/user/
systemctl --user enable --now mokou
```

## Development

```sh
go test -race ./...
go vet ./...
```

The code is laid out by job:

- `internal/search`: tokenizer, BM25F, fuzzy matching, fusion.
- `internal/library`: files, metadata and edits.
- `internal/danbooru`: API client and scraper.
- `internal/ai`: OpenAI-compatible client, tagger, hardware detection and setup.
- `internal/web`: handlers, templates and static files.
- `internal/jobs`: long tasks shared by the CLI and the UI.
# mokou-meme
