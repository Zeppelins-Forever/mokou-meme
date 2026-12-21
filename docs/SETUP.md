# Setting up mokou-meme

mokou-meme is a self-hosted reaction image finder: a web page on your home network where you type what you want to say and get the matching reaction image, ready to paste. This guide gets it running. When it is running, read [USAGE.md](USAGE.md) to learn how to fill and use it.

Every setting mentioned here is explained in full, with examples, in [CONFIGURATION.md](CONFIGURATION.md).

## Contents

1. [Pick a setup path](#1-pick-a-setup-path)
2. [Path A: Docker, using the published image](#path-a-docker-using-the-published-image) *(recommended for a home server)*
3. [Path B: Docker, building the image yourself](#path-b-docker-building-the-image-yourself)
4. [Path C: Without Docker](#path-c-without-docker)
5. [Path D: Publishing the image to Docker Hub](#path-d-publishing-the-image-to-docker-hub) *(maintainers only)*
6. [Connecting the AI](#connecting-the-ai-all-paths) *(optional, all paths)*
7. [HTTPS, so Copy works on every device](#https-so-copy-works-on-every-device) *(optional, all paths)*
8. [Troubleshooting](#troubleshooting)

---

## 1. Pick a setup path

| Path | Use it when | You need |
| --- | --- | --- |
| **A. Docker, published image** | You want it running on a home server or NAS with the least effort. | Docker with the Compose plugin |
| **B. Docker, build it yourself** | You have the source code and want to build your own image. | Docker with the Compose plugin, Git |
| **C. Without Docker** | You want it on your own desktop, or Docker is not an option. | Nothing; it is a single program |
| **D. Publish to Docker Hub** | You maintain the project and publish the image others pull in Path A. | Docker with Buildx, a Docker Hub account |

The AI part (automatic tags and "meaning" search) is optional in every path. It runs on a machine with a graphics card; see [Connecting the AI](#connecting-the-ai-all-paths).

Hardware for mokou-meme itself is modest: any 64-bit machine (x86-64 or ARM64, such as a Raspberry Pi 4/5), about 100 MB of memory, and disk space for your images.

> **About commands.** Lines in grey boxes are typed into a terminal. Parts in `<angle brackets>` are placeholders: replace them, brackets included. For example `cd <folder>` becomes `cd ~/mokou-meme`.

---

## Path A: Docker, using the published image

### A1. Install Docker

Install Docker Engine and its Compose plugin ([docs.docker.com/engine/install](https://docs.docker.com/engine/install/)). On Windows and macOS, Docker Desktop includes both. Check that it works:

```sh
docker compose version
```

You should see a version number such as `Docker Compose version v2.x`. Version 2 or newer is required.

### A2. Make a folder and get the two files

Everything mokou-meme keeps will live in this folder (unless you point it elsewhere in A3).

```sh
mkdir -p ~/mokou-meme && cd ~/mokou-meme
curl -fsSLO https://raw.githubusercontent.com/zeppelins-forever/mokou-meme/main/deploy/compose.yaml
curl -fsSL  https://raw.githubusercontent.com/zeppelins-forever/mokou-meme/main/deploy/.env.example -o .env.example
cp .env.example .env
```

No `curl`? Download `mokou-meme-docker.zip` from the project's Releases page instead, unzip it into the folder, and run `cp .env.example .env`.

You now have:

| File | What it is | Edit it? |
| --- | --- | --- |
| `compose.yaml` | Tells Docker how to run mokou-meme. | No |
| `.env` | Your settings. | **Yes** |
| `.env.example` | The untouched original, for reference. | No |

### A3. Fill in your settings

Open `.env` in any text editor (`nano .env`, Notepad, TextEdit). Each setting has a comment explaining it. Most people only change these:

| Setting | What to put | Example |
| --- | --- | --- |
| `MOKOU_DATA_DIR` | Folder for mokou-meme's own files (settings, metadata, history). | `./data` or `/srv/mokou-meme` |
| `MOKOU_LIBRARY_PATH` | Folder with your reaction images. Point it at an existing meme folder to use that. | `./data/library` or `/mnt/nas/memes` |
| `PUID`, `PGID` | Your user and group number, so files belong to you. Run `id -u` and `id -g` to see them. | `1000` and `1000` |
| `TZ` | Your time zone. | `America/Chicago` |
| `MOKOU_PORT` | Port for the web page. | `8017` |

Leave everything else for now. A typical finished `.env` starts like this:

```ini
MOKOU_DATA_DIR=./data
MOKOU_LIBRARY_PATH=/mnt/nas/memes
PUID=1000
PGID=1000
TZ=America/Chicago
MOKOU_PORT=8017
```

Rules for `.env`: one setting per line, `NAME=value`, no spaces around `=`, no quotes needed. An empty value (`NAME=`) means "use the default".

### A4. Start it

```sh
docker compose up -d
docker compose ps
```

After about 20 seconds the `STATUS` column should say `Up … (healthy)`.

On first start mokou-meme creates its folders and a settings file (`mokou.toml`) inside `MOKOU_DATA_DIR`. If you used a separate `MOKOU_LIBRARY_PATH`, you may also see an empty `library` folder inside the data folder: that is where Docker attaches your images folder. Leave it alone.

### A5. Open it

On any device on your network, open:

```
http://<server address>:<MOKOU_PORT>/
```

For example `http://192.168.1.50:8017/`. To find the server's address, run `hostname -I` on Linux (the first number) or `ipconfig` on Windows (the "IPv4 Address").

The library is empty at first: see [USAGE.md, "Adding images"](USAGE.md#3-adding-images).

### A6. Everyday commands

Run these in the folder that holds `compose.yaml`.

| To… | Run |
| --- | --- |
| See whether it is running | `docker compose ps` |
| Watch its log | `docker compose logs -f` (Ctrl+C stops watching, not the app) |
| Stop it | `docker compose down` |
| Start it again | `docker compose up -d` |
| Apply changes to `.env` | `docker compose up -d` |
| Update to the newest version | `docker compose pull && docker compose up -d` |
| Run a mokou-meme command | `docker compose exec mokou-meme mokou-meme <command>`, for example `… mokou-meme index` |

Your images and settings live in the folders from A3, not in the container, so stopping, updating or removing the container never deletes them.

Optional next steps: [Connecting the AI](#connecting-the-ai-all-paths) and [HTTPS](#https-so-copy-works-on-every-device).

---

## Path B: Docker, building the image yourself

Use this to run your own build from the source code. Everything else (settings, everyday commands) works exactly as in Path A.

### B1. Get the source

```sh
git clone https://github.com/zeppelins-forever/mokou-meme.git
cd mokou-meme
```

(Or unzip the source archive and `cd` into it.)

### B2. Create your settings

```sh
cp deploy/.env.example .env
```

Edit `.env` as described in [A3](#a3-fill-in-your-settings). Note that the `.env` goes in the **top** folder of the source, next to `compose.yaml`, not in `deploy/`.

### B3. Build and start

```sh
docker compose up -d --build
docker compose ps
```

The first build downloads Go and takes a minute or two. Then continue with [A5](#a5-open-it).

To stamp a version number into the build (shown by `mokou-meme version`), add `MOKOU_VERSION=0.3.0` to `.env` or put it in front of the command:

```sh
MOKOU_VERSION=0.3.0 docker compose up -d --build
```

### B4. Updating

```sh
git pull
docker compose up -d --build
```

The top-level `compose.yaml` builds the image and names it `zeppelinsforever/mokou-meme:<version>`, ready to publish (Path D). To run the published image instead of your build, use `deploy/compose.yaml` as in Path A.

---

## Path C: Without Docker

mokou-meme is one program file with no dependencies.

### C1. Get the program

Download the file for your system from the Releases page (or build it with `make dist`; see Path D):

| System | File |
| --- | --- |
| Linux, most PCs | `mokou-meme-linux-amd64` |
| Linux on ARM (Raspberry Pi 4/5) | `mokou-meme-linux-arm64` |
| macOS, Apple silicon (M1 and newer) | `mokou-meme-macos-arm64` |
| macOS, Intel | `mokou-meme-macos-amd64` |
| Windows | `mokou-meme-windows-amd64.exe` |

On Linux and macOS, install it as a command named `mokou-meme`:

```sh
install -m 755 mokou-meme-linux-amd64 ~/.local/bin/mokou-meme
mokou-meme version
```

If `mokou-meme version` says "command not found", `~/.local/bin` is not on your PATH. Either use the full path (`~/.local/bin/mokou-meme`) or run the file from its folder as `./mokou-meme-linux-amd64`. On macOS, the first run may be blocked; allow it in System Settings → Privacy & Security.

On Windows, rename the file to `mokou-meme.exe` and run it from a terminal (PowerShell) in its folder as `.\mokou-meme.exe`.

### C2. Create a library folder

```sh
mokou-meme --root ~/mokou-meme init --danbooru-user-id <your Danbooru user ID, or 0>
```

`--root` is the folder where mokou-meme keeps everything. To avoid typing it every time, set it once in your shell profile:

```sh
echo 'export MOKOU_ROOT=~/mokou-meme' >> ~/.bashrc    # then open a new terminal
```

The rest of this guide assumes `MOKOU_ROOT` is set. The settings file is `~/mokou-meme/mokou.toml`; see [CONFIGURATION.md](CONFIGURATION.md).

### C3. Start the web page

```sh
mokou-meme serve
```

Open [http://127.0.0.1:8017/](http://127.0.0.1:8017/). Stop it with Ctrl+C.

By default only this computer can open it. To reach it from your phone or other PCs, edit `mokou.toml`:

```toml
[server]
listen = "0.0.0.0:8017"
```

On Fedora, also open the port in the firewall:

```sh
sudo firewall-cmd --add-port=8017/tcp --permanent && sudo firewall-cmd --reload
```

(Ubuntu with ufw: `sudo ufw allow 8017/tcp`.)

### C4. Keep it running (Linux, optional)

To start mokou-meme automatically, install the included systemd user service:

```sh
mkdir -p ~/.config/systemd/user
cp contrib/mokou-meme.service ~/.config/systemd/user/
systemctl --user enable --now mokou-meme
loginctl enable-linger $USER     # keep it running while you are logged out
```

The service expects the program at `~/.local/bin/mokou-meme` and the data at `~/mokou-meme`; edit the `.service` file if yours differ. Check it with `systemctl --user status mokou-meme`.

Optional next steps: [Connecting the AI](#connecting-the-ai-all-paths) and [HTTPS](#https-so-copy-works-on-every-device).

---

## Path D: Publishing the image to Docker Hub

This is for the maintainer: it publishes `zeppelinsforever/mokou-meme`, which Path A pulls. The image is built for both `linux/amd64` (most PCs and servers) and `linux/arm64` (Raspberry Pi, ARM servers). It needs no CPU emulation, because the final image runs no build steps.

### D1. One-time setup

1. Create a repository named `mokou-meme` on [hub.docker.com](https://hub.docker.com/) (Repositories → Create).
2. Create an access token: Account settings → Personal access tokens → Generate, with Read & Write permission.
3. Log in from the terminal, pasting the token when asked for a password:

   ```sh
   docker login -u zeppelinsforever
   ```

4. Create a builder that can produce images for several CPU types:

   ```sh
   docker buildx create --name mokou-builder --driver docker-container --use --bootstrap
   ```

### D2. Build and push a release

From the source folder, pick a version number (for example `0.3.0`) and run:

```sh
make docker-push VERSION=0.3.0
```

Without `make`, the same thing is:

```sh
docker buildx build --platform linux/amd64,linux/arm64 \
  --build-arg VERSION=0.3.0 \
  -t zeppelinsforever/mokou-meme:0.3.0 \
  -t zeppelinsforever/mokou-meme:latest \
  --push .
```

This publishes two tags: `0.3.0` (fixed forever) and `latest` (what Path A pulls by default).

### D3. Check it

```sh
docker buildx imagetools inspect zeppelinsforever/mokou-meme:latest
```

The output should list both `linux/amd64` and `linux/arm64`. Then test it as a user would, in an empty folder, by following Path A.

### D4. Release files for other people

Attach these to a GitHub release so people can download them without cloning:

| Release file | Contents | Build it with |
| --- | --- | --- |
| `mokou-meme-docker.zip` | `deploy/compose.yaml`, `deploy/.env.example`, `deploy/README.md` | `cd deploy && zip ../mokou-meme-docker.zip compose.yaml .env.example README.md` |
| `mokou-meme-linux-amd64` … `mokou-meme-windows-amd64.exe` | The programs for Path C | `make dist VERSION=0.3.0` (files appear in `dist/`) |

---

## Connecting the AI (all paths)

The AI looks at each image and writes a description, emotions, "use when" situations and search keywords. It also powers search by meaning ("when someone is wrong but confident"). Without it, everything else still works: search uses file names, folder names, your own tags and any translation notes.

The AI runs in **LM Studio** (or its headless version, **llmster**) on a computer with a graphics card. That can be the same machine as mokou-meme, or another PC on your network. Any OpenAI-compatible server works (llama.cpp, Ollama, vLLM); the steps below use LM Studio.

### Step 1: Prepare the AI computer

The easiest way is to let mokou-meme do it. On the computer with the graphics card, get the mokou-meme program (Path C, step C1) and run:

```sh
mokou-meme ai setup --lan
```

It will:

1. Detect your graphics card and recommend a model. A 24 GB card (such as an RTX 3090) gets `google/gemma-4-26b-a4b`.
2. Offer to install llmster if neither llmster nor LM Studio is installed.
3. Offer to unload models that already take up graphics memory.
4. Download and load the chat model and `google/embedding-gemma-300m`.
5. Start the AI server so other machines and Docker containers can reach it (that is what `--lan` does).
6. Print the address and model name to use in Step 2.

Without `--lan`, the AI server only accepts connections from the same computer. That is right for Path C on a single PC, but not for Docker.

**Model sizes** (memory figures are approximate):

| Graphics memory | Model to use (`MOKOU_AI_CHAT_MODEL` / `chat_model`) |
| --- | --- |
| 24 GB or more | `google/gemma-4-26b-a4b` (recommended) or `google/gemma-4-31b` (best, slower) |
| 10 to 16 GB | `google/gemma-4-12b` |
| 6 to 8 GB | `google/gemma-4-e4b` |
| None (CPU only) | `google/gemma-4-e2b` (slow: about a minute per image) |

**Doing it by hand instead** (if you already run LM Studio):

```sh
lms get google/gemma-4-26b-a4b
lms get google/embedding-gemma-300m
lms server start --port 1234 --bind 0.0.0.0
lms load google/gemma-4-26b-a4b --identifier google/gemma-4-26b-a4b --context-length 16384 --gpu max
lms load google/embedding-gemma-300m --identifier google/embedding-gemma-300m
```

In the LM Studio desktop app, the same is done in the Developer tab: load both models and turn on serving to the local network.

**After a reboot**, start the server again with `lms server start --port 1234 --bind 0.0.0.0`, or rerun `mokou-meme ai setup --lan`. Models load automatically the first time mokou-meme asks for them.

**Firewall.** If the AI runs on a different computer from mokou-meme, open port 1234 on the AI computer (Fedora: `sudo firewall-cmd --add-port=1234/tcp --permanent && sudo firewall-cmd --reload`).

### Step 2: Tell mokou-meme where the AI is

| Your setup | AI address to use |
| --- | --- |
| Docker, AI on the same machine | `http://host.docker.internal:1234/v1` |
| Docker or no Docker, AI on another PC | `http://<AI PC address>:1234/v1`, for example `http://192.168.1.20:1234/v1` |
| No Docker, AI on the same PC | `http://127.0.0.1:1234/v1` (the default) |

- **Docker (Paths A and B):** set these in `.env`, then run `docker compose up -d`:

  ```ini
  MOKOU_AI_BASE_URL=http://host.docker.internal:1234/v1
  MOKOU_AI_CHAT_MODEL=google/gemma-4-26b-a4b
  MOKOU_AI_EMBED_MODEL=google/embedding-gemma-300m
  ```

- **No Docker (Path C):** `mokou-meme ai setup` (without `--lan`) already wrote these into `mokou.toml`. If the AI is on another PC, set `base_url` under `[ai]` in `mokou.toml` instead.

### Step 3: Check the connection

```sh
docker compose exec mokou-meme mokou-meme ai status    # Docker
mokou-meme ai status                                   # no Docker
```

It should list the models the AI server offers, including the two you configured. The web page's **Jobs** screen shows the same status.

### Step 4: Tag your images

Open **Jobs** in the web page, go to "AI tagging" and press **Start**. Progress appears next to Inbox at the top of every page. With a 24 GB card and the recommended model, expect a few seconds per image; 1,000 images take roughly an hour or two.

From a terminal, the same is `docker compose exec mokou-meme mokou-meme tag` (Docker) or `mokou-meme tag`.

Optionally, describe your collection in one sentence with `MOKOU_AI_LIBRARY_HINT` (Docker) or `library_hint` (`mokou.toml`). For example: `Mostly anime reaction images, many with Chinese captions.`

---

## HTTPS, so Copy works on every device

Browsers only let a web page copy images to the clipboard (and open the phone's share sheet) when the page uses HTTPS, or when it runs on the same computer (`localhost`). Over plain HTTP from another device, everything else works and the Copy button opens the image instead.

mokou-meme can serve HTTPS with its own private certificate. You turn it on once, then tell each device to trust it once.

### Step 1: Turn it on

**Docker:** in `.env`, list every address and name you type in a browser to reach the server, separated by commas:

```ini
MOKOU_TLS=true
MOKOU_TLS_HOSTS=192.168.1.50,memes.lan
```

Then run `docker compose up -d`.

**No Docker:** in `mokou.toml`:

```toml
[server]
listen = "0.0.0.0:8017"
tls = true
tls_hosts = ["192.168.1.50", "memes.lan"]   # optional; the PC's own addresses are added automatically
```

Then restart `mokou-meme serve`.

From now on the address starts with **https**: `https://192.168.1.50:8017/`.

### Step 2: Trust the certificate on each device

On each phone or computer, open `https://<server address>:8017/ca.pem`. The browser will warn that the connection is not private, because the certificate is not trusted yet; continue anyway to download the file. Then install it:

| Device | How to trust `mokou-meme-ca.crt` |
| --- | --- |
| **Android** | Settings → Security → More security settings → Encryption & credentials → Install a certificate → CA certificate → pick the file. (Menu names vary by maker; search settings for "CA certificate".) |
| **iPhone / iPad** | Open the downloaded profile: Settings → General → VPN & Device Management → install it. Then Settings → General → About → Certificate Trust Settings → turn on "mokou-meme local CA". |
| **Windows** | Double-click the file → Install Certificate → Current User → "Place all certificates in the following store" → Trusted Root Certification Authorities. |
| **macOS** | Double-click the file to add it to Keychain Access → find "mokou-meme local CA" → Trust → "When using this certificate: Always Trust". |
| **Linux (Chrome)** | Settings → Privacy and security → Security → Manage certificates → Authorities → Import. |
| **Firefox (any system)** | Settings → Privacy & Security → Certificates → View Certificates → Authorities → Import → tick "Trust this CA to identify websites". |

Reload the page: the warning is gone and Copy works.

The certificate files live in the `tls` folder inside the data folder. Keep that folder: if it is deleted, a new certificate is made and every device has to trust it again.

**Alternative:** if you already run a reverse proxy with real certificates (Caddy, Traefik, Nginx Proxy Manager, Tailscale), leave `MOKOU_TLS=false` and point the proxy at `http://<server>:8017`.

---

## Troubleshooting

| Problem | What to do |
| --- | --- |
| `docker compose ps` shows `unhealthy` or the container keeps restarting | Run `docker compose logs` and read the last lines. A common cause is a mistyped value in `.env` (for example `MOKOU_TLS=yes please`); the log names the setting. |
| Log says the data folder is not writable | `PUID`/`PGID` do not own the folders. Fix with `sudo chown -R <PUID>:<PGID> <MOKOU_DATA_DIR>` (and the same for `MOKOU_LIBRARY_PATH`). |
| The page does not open from another device | Use the server's LAN address, not `localhost`. Check the port is open in the server's firewall. For Path C, check `listen = "0.0.0.0:8017"`. |
| Copy opens the image instead of copying | The page is not on HTTPS. Follow [HTTPS](#https-so-copy-works-on-every-device), or use Download. |
| Browser says the HTTPS certificate is for a different name | The address you typed is not in `MOKOU_TLS_HOSTS` / `tls_hosts`. Add it and restart. |
| `ai status` says the AI server is not answering | On the AI computer, run `lms server start --port 1234 --bind 0.0.0.0`. Check the address in `MOKOU_AI_BASE_URL` / `base_url`, and the firewall (port 1234). |
| AI tagging stops with "could not load" | The graphics card is out of memory, usually because another model is loaded. On the AI computer: `lms ps` to see loaded models, `lms unload --all`, then `mokou-meme ai setup --lan`, or choose a smaller model. |
| AI tagging says it "asked for X but the server answered with Y" | Model X is not downloaded or loaded on the AI computer. Load it (Step 1 above) or set the chat model to Y. |
| An image keeps failing AI tagging | The full model output is saved in `cache/ai-debug/<hash>.json` inside the data folder. Earlier good tags for that image are kept. |
| New files copied into the library folder do not show up | Wait up to 2 minutes, or press **Rescan** on the Jobs page. |
| "command not found" (Path C) | Use the full path, for example `~/.local/bin/mokou-meme`, or `./mokou-meme-linux-amd64` from its folder. |
