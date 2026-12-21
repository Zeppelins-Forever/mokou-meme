# End-to-end tests

Scripts used to test mokou-meme against fake and real services.

| File | What it does |
| --- | --- |
| `fake_services.py` | Fake Danbooru (port 9001) and fake OpenAI-compatible AI server (port 9002), with generated images. Needs Pillow and a CJK font (Noto Sans CJK). |
| `ui_test.mjs` | Drives the UI in headless Chrome over the DevTools protocol against the fake-service library. |
| `ui_test_real.mjs` | UI checks against a library downloaded from Danbooru with a real LM Studio server (AI job progress, note reader, phone layout). |
| `probe_lms.py` | Shows how an LM Studio server answers: thinking tokens, token limits, structured output. |

```sh
python3 tools/e2e/fake_services.py &
mokou-meme --root /tmp/e2e init --danbooru-user-id 1
# in /tmp/e2e/mokou.toml: [danbooru] base_url = "http://127.0.0.1:9001", [ai] base_url = "http://127.0.0.1:9002/v1"
mokou-meme --root /tmp/e2e scrape --pool 11667
mokou-meme --root /tmp/e2e tag
mokou-meme --root /tmp/e2e serve &
google-chrome --headless=new --remote-debugging-port=9222 about:blank &
node tools/e2e/ui_test.mjs
```
