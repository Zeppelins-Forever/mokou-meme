"""Probe LM Studio's chat API: response shape, thinking, token limits."""
import json, sys, time, urllib.request

URL = "http://127.0.0.1:1234/v1/chat/completions"
MODEL = "google/gemma-4-e2b"
SCHEMA = {"type": "object", "properties": {
    "caption": {"type": "string"}, "keywords": {"type": "array", "items": {"type": "string"}, "maxItems": 5}},
    "required": ["caption", "keywords"], "additionalProperties": False}


def call(name, body):
    body = {"model": MODEL, "temperature": 0.2, "stream": False, **body}
    req = urllib.request.Request(URL, json.dumps(body).encode(), {"Content-Type": "application/json"})
    t = time.time()
    try:
        with urllib.request.urlopen(req, timeout=600) as r:
            d = json.load(r)
    except urllib.error.HTTPError as e:
        print(f"== {name}: HTTP {e.code}: {e.read()[:300]!r}")
        return
    ch = d["choices"][0]
    m = ch["message"]
    print(f"== {name} ({time.time()-t:.0f}s) finish={ch.get('finish_reason')} usage={d.get('usage')}")
    print("   keys:", sorted(m.keys()))
    print("   content:", repr(m.get("content"))[:400])
    rc = m.get("reasoning_content") or m.get("reasoning")
    if rc:
        print("   reasoning:", repr(rc)[:300])


msgs = [{"role": "user", "content": "Describe a smug cat meme. Reply with JSON."}]
which = sys.argv[1:] or ["schema", "kwargs", "think", "think_schema", "short"]
if "schema" in which:
    call("schema", {"messages": msgs, "max_tokens": 300,
                    "response_format": {"type": "json_schema", "json_schema": {"name": "t", "strict": True, "schema": SCHEMA}}})
if "kwargs" in which:
    call("chat_template_kwargs", {"messages": msgs, "max_tokens": 300, "chat_template_kwargs": {"enable_thinking": False},
                                  "response_format": {"type": "json_schema", "json_schema": {"name": "t", "strict": True, "schema": SCHEMA}}})
think = [{"role": "system", "content": "<|think|>\nYou are helpful."}] + msgs
if "think" in which:
    call("thinking on, no schema", {"messages": think, "max_tokens": 600})
if "think_schema" in which:
    call("thinking on + schema", {"messages": think, "max_tokens": 600,
                                  "response_format": {"type": "json_schema", "json_schema": {"name": "t", "strict": True, "schema": SCHEMA}}})
if "short" in which:
    call("token limit hit", {"messages": msgs, "max_tokens": 25,
                             "response_format": {"type": "json_schema", "json_schema": {"name": "t", "strict": True, "schema": SCHEMA}}})
