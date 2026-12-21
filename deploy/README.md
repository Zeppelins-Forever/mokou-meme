# mokou-meme with Docker

These files run the published image `zeppelinsforever/mokou-meme:latest`.

1. Put `compose.yaml` and `.env.example` in an empty folder, for example `~/mokou-meme`.
2. Create your settings file and edit it; every setting is explained inside:

   ```sh
   cp .env.example .env
   ```

   At least check `MOKOU_DATA_DIR`, `MOKOU_LIBRARY_PATH`, `PUID`, `PGID` and `TZ`.
3. Start it:

   ```sh
   docker compose up -d
   ```

4. Open `http://<this machine's address>:8017/`.

| To… | Run |
| --- | --- |
| Check it is running | `docker compose ps` (look for "healthy") |
| See the log | `docker compose logs -f` |
| Apply changes to `.env` | `docker compose up -d` |
| Update | `docker compose pull && docker compose up -d` |
| Stop | `docker compose down` |

Full guides: [docs/SETUP.md](../docs/SETUP.md) (setup, AI, HTTPS, troubleshooting) and [docs/USAGE.md](../docs/USAGE.md) (using it). Online: https://github.com/zeppelinsforever/mokou-meme/tree/main/docs
