"""Fake Danbooru (port 9001) and fake OpenAI-compatible server (port 9002)
for an end-to-end test of mokou. Images are generated with Pillow."""
import hashlib, io, json, math, random, sys, threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse, parse_qs
from PIL import Image, ImageDraw, ImageFont

FONT = "/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc"
random.seed(7)

MEMES = [
    ("停，停停", "I said \"Stop, stop right there.\"", "This is a viral meme about the so-called Taichi master Ma Baoguo.", "g", ["stop", "hand up"], "calm"),
    ("年轻人不讲武德", "Young man, you don't respect martial ethics.", "Another famous Ma Baoguo line.", "g", ["pointing"], "angry"),
    ("我裂开了", "I'm cracking apart", "Internet slang for being devastated.", "g", ["crying", "broken"], "sad"),
    ("就这？", "That's it?", "Mocking someone's underwhelming effort.", "g", ["smug", "smirk"], "smug"),
    ("真香", "So fragrant!", "From a reality show: a man swears he won't eat, then does.", "g", ["eating", "rice bowl"], "happy"),
    ("我太难了", "Life is so hard for me", "Popular 2019 phrase.", "g", ["tired", "slumped"], "sad"),
    ("好家伙", "Good grief!", "", "g", ["shocked"], "shocked"),
    ("爷青回", "My youth is back!", "Used when something nostalgic returns.", "g", ["excited"], "happy"),
    ("吃瓜", "Eating melon", "Watching drama unfold as a bystander.", "g", ["watermelon", "eating"], "calm"),
    ("你在教我做事？", "Are you teaching me how to do things?", "", "s", ["glare"], "angry"),
    ("打工人", "Working person", "Self-deprecating term for office workers.", "g", ["tired"], "sad"),
    ("芜湖起飞", "Woohoo, take off!", "", "g", ["flying", "jumping"], "happy"),
    ("躺平", "Lying flat", "Rejecting the rat race.", "g", ["lying down"], "calm"),
    ("绝绝子", "Absolutely amazing", "", "g", ["thumbs up"], "happy"),
    ("裂开", "Shattered", "", "g", ["crying"], "sad"),
    ("emo了", "Feeling emo", "", "q", ["sad", "rain"], "sad"),
]
COLORS = {"calm": (120, 170, 220), "angry": (230, 80, 60), "sad": (110, 130, 190), "smug": (240, 170, 60), "happy": (250, 200, 80), "shocked": (200, 120, 220)}


def make_image(i, caption, mood):
    W, H = 420, 420
    im = Image.new("RGB", (W, H), "white")
    d = ImageDraw.Draw(im)
    c = COLORS[mood]
    # Chibi-ish figure: hair, face, eyes, mouth by mood.
    d.ellipse((110, 60, 310, 260), fill=(245, 245, 250), outline=(40, 40, 40), width=4)
    d.pieslice((95, 40, 325, 250), 180, 360, fill=(235, 235, 240), outline=(40, 40, 40), width=4)
    d.rectangle((150, 120, 175, 132), fill=c)
    d.rectangle((245, 120, 270, 132), fill=c)
    ey = 165
    if mood == "sad":
        d.arc((150, ey, 180, ey + 25), 200, 340, fill=(40, 40, 40), width=4); d.arc((240, ey, 270, ey + 25), 200, 340, fill=(40, 40, 40), width=4)
        d.line((165, ey + 20, 160, ey + 55), fill=(90, 160, 255), width=5)
    elif mood == "angry":
        d.line((145, ey - 10, 185, ey + 5), fill=(40, 40, 40), width=5); d.line((235, ey + 5, 275, ey - 10), fill=(40, 40, 40), width=5)
        d.ellipse((155, ey + 5, 175, ey + 25), fill=(40, 40, 40)); d.ellipse((245, ey + 5, 265, ey + 25), fill=(40, 40, 40))
    else:
        d.ellipse((152, ey, 178, ey + 30), fill=(150, 30, 40)); d.ellipse((242, ey, 268, ey + 30), fill=(150, 30, 40))
    if mood in ("happy", "smug"):
        d.arc((185, 200, 235, 235), 10, 170, fill=(40, 40, 40), width=4)
    elif mood == "shocked":
        d.ellipse((198, 205, 222, 235), outline=(40, 40, 40), width=4)
    else:
        d.line((190, 220, 230, 220), fill=(40, 40, 40), width=4)
    d.ellipse((150, 250, 270, 340), fill=c, outline=(40, 40, 40), width=3)
    f = ImageFont.truetype(FONT, 40, index=0)
    tw = d.textlength(caption, font=f)
    d.text(((W - tw) / 2, 352), caption, font=f, fill=(20, 20, 20))
    buf = io.BytesIO()
    im.save(buf, "PNG")
    return buf.getvalue()


POSTS = []
for i, (zh, en, tn, rating, tags, mood) in enumerate(MEMES):
    pid = 4211200 + i * 3
    data = make_image(i, zh, mood)
    md5 = hashlib.md5(data).hexdigest()
    POSTS.append(dict(id=pid, data=data, md5=md5, zh=zh, en=en, tn=tn, rating=rating, tags=tags, mood=mood))
# One post that is deleted/restricted (no file url) to test skipping.
POOL_IDS = [p["id"] for p in POSTS] + [4299999]

PORT_D, PORT_AI = 9001, 9002


class Danbooru(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def send_json(self, obj, code=200):
        b = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        u = urlparse(self.path)
        q = parse_qs(u.query)
        ua = self.headers.get("User-Agent", "")
        sys.stderr.write(f"[danbooru] {u.path} UA={ua}\n")
        if u.path == "/pools/11667.json":
            return self.send_json({"id": 11667, "name": "Touhou_-_Emoting_Mokou_(jokanhiyou)", "post_ids": POOL_IDS, "post_count": len(POOL_IDS)})
        if u.path == "/posts.json":
            page = int(q.get("page", ["1"])[0])
            if page > 1:
                return self.send_json([])
            out = []
            for p in POSTS:
                out.append({
                    "id": p["id"], "md5": p["md5"], "file_ext": "png",
                    "file_url": f"http://127.0.0.1:{PORT_D}/data/{p['md5']}.png",
                    "image_width": 420, "image_height": 420, "rating": p["rating"],
                    "tag_string_general": " ".join(["1girl", "chibi", "chinese_text", "meme"] + [t.replace(" ", "_") for t in p["tags"]]),
                    "tag_string_character": "fujiwara_no_mokou", "tag_string_copyright": "touhou",
                    "tag_string_artist": "jokanhiyou", "tag_string_meta": "translated",
                    "parent_id": None, "has_children": False, "source": "https://weibo.com/x",
                    "created_at": "2020-12-01T00:00:00.000-05:00",
                    "last_noted_at": "2021-01-01T00:00:00.000-05:00",
                })
            out.append({"id": 4299999, "md5": "", "file_ext": "png", "rating": "g", "last_noted_at": None})
            return self.send_json(out)
        if u.path == "/notes.json":
            ids = [int(x) for x in q.get("search[post_id]", [""])[0].split(",") if x]
            out = []
            nid = 1
            for p in POSTS:
                if p["id"] in ids:
                    body = p["en"] + (f"<tn>{p['tn']}</tn>" if p["tn"] else "")
                    out.append({"id": p["id"] * 10, "post_id": p["id"], "x": 60, "y": 345, "width": 300, "height": 60,
                                "body": body, "is_active": True, "updated_at": "2021-01-01"})
            return self.send_json(out)
        if u.path == "/artist_commentaries.json":
            return self.send_json([{"post_id": POSTS[0]["id"], "original_title": "停停停", "original_description": "马老师系列", "translated_title": "Stop stop stop", "translated_description": "Teacher Ma series"}])
        if u.path.startswith("/data/"):
            md5 = u.path.split("/")[-1].split(".")[0]
            for p in POSTS:
                if p["md5"] == md5:
                    self.send_response(200)
                    self.send_header("Content-Type", "image/png")
                    self.send_header("Content-Length", str(len(p["data"])))
                    self.end_headers()
                    self.wfile.write(p["data"])
                    return
        self.send_json({"error": "not found"}, 404)


VOCAB = ["stop", "angry", "sad", "smug", "happy", "shock", "calm", "eat", "tired", "cry", "fly", "lazy", "excite", "glare", "work", "melon"]


def embed(text):
    # Deterministic bag-of-concepts vector so similar texts land close.
    t = text.lower()
    v = [float(t.count(w)) for w in VOCAB]
    h = hashlib.sha256(t.encode()).digest()
    v += [b / 2550.0 for b in h[:16]]
    n = math.sqrt(sum(x * x for x in v)) or 1
    return [x / n for x in v]


class OpenAI(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def send_json(self, obj, code=200):
        b = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    def do_GET(self):
        if self.path == "/v1/models":
            return self.send_json({"data": [{"id": "google/gemma-4-26b-a4b"}, {"id": "google/embedding-gemma-300m"}]})
        self.send_json({}, 404)

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if self.path == "/v1/embeddings":
            return self.send_json({"data": [{"index": i, "embedding": embed(t)} for i, t in enumerate(body["input"])]})
        if self.path == "/v1/chat/completions":
            ctx = body["messages"][1]["content"][0]["text"]
            has_img = body["messages"][1]["content"][1]["image_url"]["url"].startswith("data:image/jpeg;base64,")
            assert body["response_format"]["type"] == "json_schema"
            says = ""
            for line in ctx.splitlines():
                if line.strip().startswith("says:"):
                    says = line.split(":", 1)[1].strip()
            mood = "calm"
            for p in POSTS:
                if p["en"] == says:
                    mood = p["mood"]
            emo = {"calm": ["deadpan", "thinking"], "angry": ["angry", "annoyed", "threat"], "sad": ["sad", "crying", "tired"],
                   "smug": ["smug", "sarcasm", "contempt"], "happy": ["happy", "excited", "celebration"], "shocked": ["shocked", "surprised"]}[mood]
            out = {
                "caption": f"A chibi girl with white hair looking {mood}, with a caption below.",
                "text_original": "", "text_english": says,
                "meaning": f"Expresses a {mood} reaction." + (" References Ma Baoguo." if "Baoguo" in ctx else ""),
                "reference": "Ma Baoguo" if "Baoguo" in ctx else "",
                "emotions": emo,
                "use_when": [f"when you feel {mood}", "when someone posts something unexpected"],
                "keywords": [mood, "mokou", "reaction", "chibi"] + (["bystander", "gossip"] if "melon" in says.lower() else []),
                "confidence": "high" if has_img else "low",
            }
            return self.send_json({"choices": [{"message": {"content": json.dumps(out)}, "finish_reason": "stop"}]})
        self.send_json({}, 404)


if __name__ == "__main__":
    for port, h in ((PORT_D, Danbooru), (PORT_AI, OpenAI)):
        s = ThreadingHTTPServer(("127.0.0.1", port), h)
        threading.Thread(target=s.serve_forever, daemon=True).start()
    print("fake services up", flush=True)
    threading.Event().wait()
