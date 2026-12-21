# mokou-meme settings reference

Every setting, what it does, its default, and an example. Settings can be given in three places. When the same setting appears in more than one, the higher one in this list wins:

1. **Environment variables**: the `.env` file with Docker, or your shell (`export MOKOU_LISTEN=0.0.0.0:8017`). An empty value counts as "not set".
2. **`mokou.toml`**: the settings file in the data folder. It is created on first start and every line is commented.
3. **Built-in defaults.**

With Docker, set things in `.env` and run `docker compose up -d` to apply them. Without Docker, edit `mokou.toml` and restart `mokou-meme serve`.

`mokou.toml` uses [TOML](https://toml.io/): text values in double quotes (`listen = "0.0.0.0:8017"`), numbers and `true`/`false` without quotes, lists in square brackets (`tls_hosts = ["192.168.1.50", "memes.lan"]`). Lines starting with `#` are comments.

---

## Docker-only settings (`.env`)

These control the container itself, so they exist only in `.env`.

| Variable | What it is | Default | Examples |
| --- | --- | --- | --- |
| `MOKOU_DATA_DIR` | Folder on the host for mokou-meme's own files: `mokou.toml`, `meta/`, `cache/`, `history/`, `tls/`. Relative paths are relative to the folder with `compose.yaml`. | `./data` | `./data`, `/srv/mokou-meme`, `/mnt/nas/apps/mokou-meme` |
| `MOKOU_LIBRARY_PATH` | Folder on the host with your images. Sub-folders become categories. | `./data/library` | `/home/alex/Pictures/reactions`, `/mnt/nas/memes` |
| `PUID` | User number that owns the files mokou-meme creates. Run `id -u` on the host. | `1000` | `1000`, `1026` (Synology) |
| `PGID` | Group number for those files. Run `id -g` on the host. | `1000` | `1000`, `100` |
| `TZ` | Time zone for timestamps ([list of names](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones)). | `UTC` | `America/Chicago`, `Europe/Berlin` |
| `MOKOU_PORT` | Port on the host for the web page. | `8017` | `8017`, `80`, `9090` |
| `MOKOU_VERSION` | Only for building the image yourself (Path B): version stamped into the build and image tag. | `dev` / `latest` | `0.3.0` |

Inside the container, mokou-meme always uses `/data` for its data and listens on port 8017. Change `MOKOU_DATA_DIR` and `MOKOU_PORT` instead of those.

---

## `[paths]`: where things are kept

Relative paths are relative to the data folder (the folder that holds `mokou.toml`).

| Setting (`mokou.toml`) | Environment variable | Default | What it is |
| --- | --- | --- | --- |
| `library` | `MOKOU_LIBRARY_DIR` | `"library"` | Your images. Example: `"library"` or `"/home/alex/Pictures/reactions"`. With Docker, use `MOKOU_LIBRARY_PATH` instead. |
| `meta` | | `"meta"` | Tags, notes, AI results and translations, one small folder per image. **Back this up.** |
| `cache` | | `"cache"` | Thumbnails, search vectors and the file index. Safe to delete; rebuilt automatically. |
| `history` | | `"history"` | What you copied for which search, used for ranking. **Back this up.** |

---

## `[server]`: the web page

| Setting | Environment variable | Default | Examples and notes |
| --- | --- | --- | --- |
| `listen` | `MOKOU_LISTEN` | `"127.0.0.1:8017"` | Address and port to listen on. `"127.0.0.1:8017"` means this computer only; `"0.0.0.0:8017"` means the whole network. Docker sets this for you. |
| `tls` | `MOKOU_TLS` | `false` | `true` serves HTTPS with a private certificate, needed for Copy on other devices. See [SETUP.md, HTTPS](SETUP.md#https-so-copy-works-on-every-device). |
| `tls_hosts` | `MOKOU_TLS_HOSTS` | `[]` | Extra names and addresses for the certificate: every one you type in a browser. TOML: `["192.168.1.50", "memes.lan"]`. Environment: `192.168.1.50,memes.lan`. Without Docker the computer's own name and addresses are added automatically; **with Docker you must list them**, because the container cannot see the host's addresses. |
| `hide_sensitive` | `MOKOU_HIDE_SENSITIVE` | `true` | Blur images rated above "general" until clicked. Each browser can still change this with the "Blur sensitive" box. |
| `default_sort` | `MOKOU_DEFAULT_SORT` | `"newest"` | Grid order when the search box is empty: `newest`, `oldest`, `name`, `name_desc`, `used`, `recent`, `pool`, `random`. |
| `rescan_minutes` | `MOKOU_RESCAN_MINUTES` | `2` | Minutes between full library rescans. Changes are normally picked up within a second; this catches ones the system does not report (network shares). Example: `2`, `10`. |
| `basic_auth_user` | `MOKOU_BASIC_AUTH_USER` | empty | With a password, the browser asks for this user name and password. Empty means no password. Example: `"alex"`. |
| `basic_auth_pass` | `MOKOU_BASIC_AUTH_PASS` | empty | The password. Example: `"correct-horse-battery"`. |

---

## `[ai]`: automatic tagging and meaning search

| Setting | Environment variable | Default | Examples and notes |
| --- | --- | --- | --- |
| `base_url` | `MOKOU_AI_BASE_URL` | `"http://127.0.0.1:1234/v1"` | Address of the AI server; must end in `/v1`. Docker, AI on the same machine: `http://host.docker.internal:1234/v1`. AI on another PC: `http://192.168.1.20:1234/v1`. |
| `chat_model` | `MOKOU_AI_CHAT_MODEL` | `"google/gemma-4-26b-a4b"` | The vision model that tags images, named as the AI server names it. `google/gemma-4-26b-a4b` (24 GB GPU), `google/gemma-4-12b` (10 to 16 GB), `google/gemma-4-e4b` (6 to 8 GB), `google/gemma-4-e2b` (CPU only). |
| `embed_model` | `MOKOU_AI_EMBED_MODEL` | `"google/embedding-gemma-300m"` | Small model for meaning search. Changing it means search vectors are recomputed (Jobs → Search vectors). |
| `api_key` | `MOKOU_AI_API_KEY` | empty | Only if your AI server requires one. Example: `"sk-local-1234"`. |
| `library_hint` | `MOKOU_AI_LIBRARY_HINT` | empty | One or two sentences about your collection, sent with every image. Example: `"Mostly anime reaction images, many with Chinese captions."` |
| `concurrency` | `MOKOU_AI_CONCURRENCY` | `1` | Images tagged at the same time. Raise to `2` only if your AI server handles parallel requests well. |
| `max_tokens` | `MOKOU_AI_MAX_TOKENS` | `4096` | Answer length budget per image; doubled automatically on a retry. Raise to `8192` only if you turn on `thinking`. |
| `thinking` | `MOKOU_AI_THINKING` | `false` | Let the model "think" before answering. Slower, rarely better for tagging. |
| `timeout_seconds` | `MOKOU_AI_TIMEOUT_SECONDS` | `180` | How long to wait for one image before giving up. Raise for CPU-only setups (`900`). |
| `context_length` | | `16384` | Context size used when `ai setup` loads the model. |
| `max_image_side` | | `1024` | Images are shrunk to at most this many pixels on the long side before the AI sees them. |
| `embed_dims` | | `256` | Length of search vectors. Changing it means vectors are recomputed. |
| `semantic_timeout_ms` | | `250` | How long a search waits for the AI to embed the query before showing word-only results. |
| `temperature` | | `0.2` | Randomness of the AI's answers. Low is better for tagging. |
| `emotions` | | built-in list | The fixed list the AI picks emotions from. Example: `emotions = ["happy", "smug", "angry", "sad", "refusal", "approval"]`. |

---

## `[danbooru]`: downloading from Danbooru

| Setting | Environment variable | Default | Examples and notes |
| --- | --- | --- | --- |
| `user_id` | `MOKOU_DANBOORU_USER_ID` | `0` | Your Danbooru user number (shown on your profile page). Danbooru asks programs to include it in their requests. Example: `1131835`. |
| `login` | `DANBOORU_LOGIN` | empty | Optional Danbooru login name. Example: `"alex"`. |
| `api_key` | `DANBOORU_API_KEY` | empty | Optional API key (Danbooru → Profile → API Key). Prefer the environment variable over writing it in the file. |
| `default_pool` | `MOKOU_DANBOORU_DEFAULT_POOL` | `0` | Pool downloaded when none is given. `0` means none. Example: `11667`. |
| `rate_per_sec` | `MOKOU_DANBOORU_RATE` | `1.0` | Requests per second. Danbooru asks long sessions to stay near 1; values above 5 are lowered to 5. |
| `dest` | | `"_inbox"` | Library folder that new downloads go into. Example: `"_inbox"`, `"downloads/danbooru"`. |
| `skip_video` | | `true` | Skip video and animation posts (mp4, webm, zip), which mokou-meme cannot show. |
| `base_url` | | `"https://danbooru.donmai.us"` | Danbooru's address. |

---

## `[search]`: search behaviour

| Setting | Environment variable | Default | Examples and notes |
| --- | --- | --- | --- |
| `default_mode` | `MOKOU_SEARCH_DEFAULT_MODE` | `"all"` | Search type selected when the page opens: `all`, `exact`, `fuzzy` (typo-tolerant), `semantic` (meaning only). |
| `page_size` | | `60` | Images loaded per scroll step. |

### `[search.weights]`: how much each kind of text counts

Higher numbers make matches in that kind of text rank higher. The defaults work well; change them only if results consistently favour the wrong thing.

| Weight | Default | Text |
| --- | --- | --- |
| `user_tags` | `5.0` | Your tags |
| `folder` | `4.0` | Folder names |
| `title` | `3.0` | Your title |
| `dialogue` | `3.0` | What the image's translation notes say |
| `ai_feel` | `3.0` | AI emotions and "use when" situations |
| `ai_text` | `2.5` | Text the AI read in the image (when there are no notes) |
| `ai_keywords` | `2.0` | AI keywords |
| `ai_meaning` | `1.5` | AI description and meaning |
| `user_notes` | `1.5` | Your notes |
| `filename` | `1.0` | File name |
| `danbooru` | `1.0` | Danbooru tags |
| `tn` | `0.7` | Translators' explanations |
| `commentary` | `0.5` | Artist comments |

---

## `[inbox]`

| Setting | Default | Examples and notes |
| --- | --- | --- |
| `pinned` | `[]` | Up to 9 folders for the Inbox number keys, in order. Empty means your 9 biggest folders. Example: `["no", "yes", "smug", "angry", "sad/crying"]`. |

---

## Environment variables for the program itself

| Variable | What it does | Example |
| --- | --- | --- |
| `MOKOU_ROOT` | Data folder when `--root` is not given (Path C). The Docker image sets it to `/data`. | `/home/alex/mokou-meme` |
| `MOKOU_AUTOINIT` | `1` creates `mokou.toml` automatically on first start. Set by the Docker image. | `1` |
| `MOKOU_IN_DOCKER` | Set by the Docker image. Makes mokou-meme switch to `PUID`/`PGID` and adjusts its messages. | `1` |
