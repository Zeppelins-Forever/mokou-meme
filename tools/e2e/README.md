# End-to-end test

Runs mokou against a fake Danbooru (port 9001) and a fake OpenAI-compatible
server (port 9002), then drives the UI in headless Chrome over CDP.

```sh
python3 tools/e2e/fake_services.py &          # needs Pillow and a CJK font (Noto Sans CJK)
./mokou --root /tmp/e2e init --danbooru-user-id 1
# point [danbooru] base_url at http://127.0.0.1:9001 and [ai] base_url at http://127.0.0.1:9002/v1
./mokou --root /tmp/e2e scrape && ./mokou --root /tmp/e2e tag
./mokou --root /tmp/e2e serve &
google-chrome --headless=new --remote-debugging-port=9222 about:blank &
node tools/e2e/ui_test.mjs
```

The UI test expects the 16-image fake pool and a few folders: see the commit
history or adapt the checks to your data.
