# mokou-meme

A self-hosted reaction image finder for your home network. Type what you want to say ("no", "smug", "I give up", a line from the meme), press Enter, and the matching reaction image is on your clipboard, ready to paste.

It started as a local take on [Emoting Mokou](https://www.emotingmokou.moe/) for Danbooru's [Emoting Mokou pool](https://danbooru.donmai.us/pools/11667), and works for any collection of reaction images.

- **Your folders are the categories.** Sort images by moving files in any file manager; folder names become tags.
- **Nothing is lost when you move or rename files.** Images are recognized by their content.
- **Search understands you.** It combines exact words and phrases, typo tolerance and (optionally) meaning, and learns which image you pick for which search.
- **Translations are kept.** Images downloaded from Danbooru come with their translation notes, shown on the image and in full.
- **Optional local AI** (Gemma 4 through LM Studio, or any OpenAI-compatible server) describes and tags every image.
- **Light to run:** one small program or a 25 MB Docker image, no database server, no cloud.

## Documentation

| Guide | Read it to… |
| --- | --- |
| **[docs/SETUP.md](docs/SETUP.md)** | Install and run it: Docker from Docker Hub, Docker built yourself, or without Docker. Also covers connecting the AI, HTTPS, and publishing the image. |
| **[docs/USAGE.md](docs/USAGE.md)** | Use it: adding images, the Inbox, folders, tags, AI tagging, search syntax, copying, and good practice. |
| **[docs/CONFIGURATION.md](docs/CONFIGURATION.md)** | Look up any setting, with its default and examples. |

## Quick start with Docker

```sh
mkdir -p ~/mokou-meme && cd ~/mokou-meme
curl -fsSLO https://raw.githubusercontent.com/zeppelins-forever/mokou-meme/main/deploy/compose.yaml
curl -fsSL  https://raw.githubusercontent.com/zeppelins-forever/mokou-meme/main/deploy/.env.example -o .env.example
cp .env.example .env        # edit .env: folders, PUID/PGID, time zone
docker compose up -d
```

Then open `http://<server address>:8017/`. Details are in [docs/SETUP.md](docs/SETUP.md).

## Repository layout

```
compose.yaml          Docker Compose: build from this source (setup Path B)
Dockerfile            the container image
deploy/               what Docker Hub users need (setup Path A)
  compose.yaml          runs zeppelinsforever/mokou-meme:latest
  .env.example          every setting, explained
  README.md
docs/                 SETUP.md, USAGE.md, CONFIGURATION.md
cmd/mokou-meme/       the program's entry point
internal/             search engine, library, Danbooru client, AI tagger, web UI
contrib/              systemd service for running without Docker
tools/e2e/            end-to-end test scripts
Makefile              build, test, cross-compile, Docker build and push
```

## Building from source

Requires Go 1.26 or newer.

```sh
make build            # ./mokou-meme for this machine
make test             # go vet + tests with the race detector
make dist             # binaries for Linux, macOS and Windows in dist/
make docker           # local Docker image
make docker-push      # multi-arch image to Docker Hub (see docs/SETUP.md, Path D)
```

## Etiquette

Many reaction images are someone's artwork. mokou-meme credits the artist and links the source post when it knows them. Keep your instance private rather than running a public mirror.

The Danbooru downloader uses Danbooru's documented API at one request per second, identifies itself with your user ID, and stops instead of retrying if Danbooru starts blocking it.
