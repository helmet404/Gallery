#!/usr/bin/env python3
"""API behaviour test (run smoke_test.py first so the library has media)."""
import os, sys, time, io, zipfile, subprocess, tempfile
import httpx

URL = os.environ.get("GALLERY_URL", "http://127.0.0.1:4829")
c = httpx.Client(base_url=URL, timeout=120)
fails = []
def check(name, cond, extra=""):
    print(("PASS " if cond else "FAIL ") + name + (f"  [{extra}]" if extra and not cond else ""))
    if not cond: fails.append(name)

def login():
    r = c.post("/api/login", json={"username": os.environ.get("GALLERY_USER", "admin"), "password": os.environ["GALLERY_PASS"]})
    r.raise_for_status()

def items(**params):
    params.setdefault("limit", 500)
    return c.get("/api/media", params=params).json()

def by_name(name, **kw):
    for i in items(**kw)["items"]:
        if i["name"] == name: return i

def wait(fn, timeout=120, step=1):
    end = time.time() + timeout
    while time.time() < end:
        v = fn()
        if v: return v
        time.sleep(step)
    return None

anon = httpx.Client(base_url=URL)
check("anonymous API access is rejected", anon.get("/api/media").status_code == 401)
check("anonymous media access is rejected", anon.get("/media/1/thumb").status_code == 401)
check("wrong password rejected", anon.post("/api/login", json={"username": "admin", "password": "nope"}).status_code == 401)
login()
check("login ok", c.get("/api/me").status_code == 200)

jpg, png, vid, hevc, mkv, heic = by_name("IMG_2001.jpg"), by_name("sky_blue.png"), by_name("clip_h264.mp4"), by_name("clip_hevc.mov"), by_name("clip_bars.mkv"), by_name("IMG_5000.heic")

# ---- file variants --------------------------------------------------------------
for v, ct in (("thumb", "image/webp"), ("preview", "image/webp")):
    r = c.get(f"/media/{jpg['id']}/{v}"); check(f"image {v} served", r.status_code == 200 and r.headers["content-type"] == ct, str(r.status_code))
r = c.get(f"/media/{jpg['id']}/thumb")
with tempfile.NamedTemporaryFile(suffix=".webp") as f:
    f.write(r.content); f.flush()
    dims = subprocess.run(["vipsheader", "-f", "width", f.name], capture_output=True, text=True).stdout.strip(), subprocess.run(["vipsheader", "-f", "height", f.name], capture_output=True, text=True).stdout.strip()
check("thumbnail is upright (EXIF orientation applied) and <=640px", int(dims[0]) < int(dims[1]) and max(int(dims[0]), int(dims[1])) <= 640, str(dims))
r = c.get(f"/media/{vid['id']}/web", headers={"Range": "bytes=0-99"}); check("video range request -> 206", r.status_code == 206 and len(r.content) == 100, str(r.status_code))
r = c.get(f"/media/{hevc['id']}/web"); check("HEVC mov has H.264 web copy", r.status_code == 200 and r.headers["content-type"] == "video/mp4")
r = c.get(f"/media/{mkv['id']}/web"); check("mkv has web copy", r.status_code == 200)
r = c.get(f"/media/{heic['id']}/live"); check("live photo video served", r.status_code == 200 and r.headers["content-type"].startswith("video/"), str(r.status_code))
r = c.get(f"/media/{vid['id']}/filmstrip"); check("filmstrip generated", r.status_code == 200 and r.headers["content-type"] == "image/jpeg" and len(r.content) > 1000)
r = c.get(f"/media/{jpg['id']}/original?dl=1"); check("original download has disposition", "attachment" in r.headers.get("content-disposition", ""))
check("live companion hidden from library", by_name("IMG_5000.mov") is None)

# ---- duplicate upload ----------------------------------------------------------------
FIX = os.environ.get("GALLERY_FIXTURES", "/tmp/media")
data = open(os.path.join(FIX, "sky_blue.png"), "rb").read()
r = c.post("/api/upload", params={"name": "again.png"}, content=data, headers={"Content-Type": "application/octet-stream"})
check("duplicate upload detected", r.json()["files"][0]["status"] == "duplicate" and r.json()["files"][0]["id"] == png["id"])
# multipart multi-file
files = [("file", ("m1.png", data, "image/png")), ("file", ("m2.jpg", open(os.path.join(FIX, "IMG_2001.jpg"), "rb").read(), "image/jpeg"))]
r = c.post("/api/upload", files=files); check("multipart multi-file upload", len(r.json()["files"]) == 2, r.text[:200])

# ---- metadata, tags, search ---------------------------------------------------------------
r = c.patch(f"/api/media/{jpg['id']}", json={"title": "Sunset over the Thames", "description": "evening walk", "rating": 4, "favorite": True})
check("patch metadata", r.status_code == 200 and r.json()["title"] == "Sunset over the Thames" and r.json()["fav"] is True)
r = c.post(f"/api/media/{jpg['id']}/tags", json={"add": ["London", "holiday 2023"]})
check("add tags", [t["name"] for t in r.json()["tags"] if t["source"] == "user"] == ["holiday 2023", "london"], str(r.json()))
tags = {t["name"]: t["id"] for t in c.get("/api/tags").json()["tags"]}
check("tag list with counts", tags.get("london") and True)
check("filter by tag", [i["name"] for i in items(tag=tags["london"])["items"]] == ["IMG_2001.jpg"])
check("fulltext search by title word", [i["name"] for i in c.get("/api/search", params={"q": "thames", "mode": "text"}).json()["items"]] == ["IMG_2001.jpg"])
check("fulltext prefix search by tag", len(c.get("/api/search", params={"q": "holi", "mode": "text"}).json()["items"]) == 1)
check("favorites view", [i["name"] for i in items(view="favorites")["items"]] == ["IMG_2001.jpg"])
check("videos view", all(i["kind"] == "video" for i in items(view="videos")["items"]) and items(view="videos")["total"] >= 6)
check("sort by name asc", [i["name"] for i in items(sort="name", dir="asc")["items"]][0].lower().startswith("a"))

# ---- albums ---------------------------------------------------------------------------------
a1 = c.post("/api/albums", json={"name": "Trip"}).json()["id"]
a2 = c.post("/api/albums", json={"name": "Day 1", "parent_id": a1}).json()["id"]
ids = [jpg["id"], png["id"], vid["id"]]
c.post("/api/batch", json={"action": "add_to_album", "ids": ids, "album_id": a1})
lst = items(album=a1, sort="manual")["items"]
check("album membership + manual order", [i["id"] for i in lst] == ids)
c.put(f"/api/albums/{a1}/order", json={"ids": [vid["id"], jpg["id"], png["id"]]})
check("manual reorder persisted", [i["id"] for i in items(album=a1, sort="manual")["items"]] == [vid["id"], jpg["id"], png["id"]])
c.post("/api/batch", json={"action": "move", "ids": [png["id"]], "from_album": a1, "to_album": a2})
check("move between albums", [i["id"] for i in items(album=a2)["items"]] == [png["id"]] and png["id"] not in [i["id"] for i in items(album=a1)["items"]])
albums = {a["id"]: a for a in c.get("/api/albums").json()["albums"]}
check("nested album + counts", albums[a2]["parent_id"] == a1 and albums[a1]["count"] == 2 and albums[a2]["count"] == 1)
r = c.patch(f"/api/albums/{a1}", json={"parent_id": a2}); check("album cycle rejected", r.status_code == 400)

# ---- batch: favorite / duplicate / delete / restore / purge -----------------------------------
r = c.post("/api/batch", json={"action": "duplicate", "ids": [jpg["id"]]}); dup = r.json()["ids"][0]
d = c.get(f"/api/media/{dup}").json()
check("duplicate copies row, tags and shares files", d["title"].endswith("(copy)") and [t["name"] for t in d["tags"] if t["source"] == "user"] == ["holiday 2023", "london"] and c.get(f"/media/{dup}/thumb").status_code == 200)
c.post("/api/batch", json={"action": "delete", "ids": [dup]})
check("deleted item leaves library", dup not in [i["id"] for i in items()["items"]] and dup in [i["id"] for i in items(view="trash")["items"]])
check("original file survives while duplicate shares it", c.get(f"/media/{jpg['id']}/original").status_code == 200)
c.post("/api/batch", json={"action": "restore", "ids": [dup]})
check("restore from trash", dup in [i["id"] for i in items()["items"]])
c.post("/api/batch", json={"action": "delete", "ids": [dup]}); c.post("/api/batch", json={"action": "purge", "ids": [dup]})
check("purge removes row only (file still referenced)", c.get(f"/api/media/{dup}").status_code == 404 and c.get(f"/media/{jpg['id']}/thumb").status_code == 200)

# ---- metadata batch ------------------------------------------------------------------------------
c.post("/api/batch", json={"action": "metadata", "ids": [png["id"], vid["id"]], "title_template": "Shot {nn}", "meta": {"shift_seconds": 3600}})
check("batch title template", c.get(f"/api/media/{png['id']}").json()["title"] == "Shot 01" and c.get(f"/api/media/{vid['id']}").json()["title"] == "Shot 02")
c.post("/api/batch", json={"action": "tag", "ids": [png["id"], vid["id"]], "add": ["Batch Tag"], "remove": []})
check("batch tag", len(items(tag=c.get("/api/tags").json()["tags"][0]["id"])["items"]) >= 1)

# ---- editing ---------------------------------------------------------------------------------------
r = c.post(f"/api/media/{png['id']}/edit/preview", json={"ops": {"brightness": 30, "filter": "sepia", "rotate": 90}})
check("accurate edit preview (jpeg)", r.status_code == 200 and r.headers["content-type"] == "image/jpeg" and r.content[:2] == b"\xff\xd8", str(r.status_code))
r = c.post(f"/api/media/{png['id']}/edit", json={"ops": {"rotate": 90, "crop": {"x": 0.1, "y": 0.1, "w": 0.5, "h": 0.5}, "brightness": 20, "contrast": 10, "saturation": -20, "filter": "vintage", "sharpen": 30, "vignette": 20}, "save_as": "copy"})
check("queue image edit", r.status_code == 202, r.text)
v = wait(lambda: c.get(f"/api/media/{png['id']}").json()["versions"])
check("image edit produced a new item", bool(v), str(v))
if v:
    e = wait(lambda: (lambda x: x if x["status"] == "ready" else None)(c.get(f"/api/media/{v[0]['id']}").json()))
    check("edited image dims = rotate+crop (450x800)", e and (e["w"], e["h"]) == (450, 800), str(e and (e["w"], e["h"])))
    check("edited item inherits title/tags", e and e["title"] == "Shot 01" and "batch tag" in [t["name"] for t in e["tags"]])
r = c.post(f"/api/media/{vid['id']}/edit", json={"ops": {"trim": {"start": 1, "end": 3.5}, "filter": "bw", "mute": True, "rotate": 90}, "save_as": "copy"})
check("queue video edit", r.status_code == 202)
v = wait(lambda: c.get(f"/api/media/{vid['id']}").json()["versions"], 180)
if v:
    e = wait(lambda: (lambda x: x if x["status"] == "ready" else None)(c.get(f"/api/media/{v[0]['id']}").json()), 120)
    check("trimmed+rotated video (2.5s, 720x1280, no audio)", e and abs(e["duration"] - 2.5) < 0.3 and (e["w"], e["h"]) == (720, 1280) and e["acodec"] == "", str(e and (e["duration"], e["w"], e["h"], e["acodec"])))
r = c.post(f"/api/media/{png['id']}/edit", json={"ops": {}}); check("empty edit rejected", r.status_code == 400)
r = c.post(f"/api/media/{by_name('anim.gif')['id']}/edit", json={"ops": {"rotate": 90}}); check("animated gif edit rejected", r.status_code == 400)
r = c.post("/api/batch", json={"action": "edit", "ids": [by_name("sky_blue.png")["id"], by_name("green.tiff")["id"]], "edit": {"ops": {"filter": "noir", "contrast": 15}, "save_as": "copy", "format": "webp"}})
check("batch edit queues jobs", r.status_code == 200 and len(r.json()["jobs"]) == 2, r.text)
n = wait(lambda: by_name("green-edited.webp"), 90); check("batch edit output (tiff -> webp)", bool(n))

# ---- camera RAW ---------------------------------------------------------------------------------------
if by_name("ISS_normal.NEF"):
    nm, r6, r8, npv, gp, rw2, stub = (by_name(n) for n in ("ISS_normal.NEF", "ISS_rot6.NEF", "ISS_rot8.NEF", "ISS_nopreview.NEF", "ISS_gps.NEF", "Panasonic.rw2", "stub_no_image_data.cr2"))
    check("RAW (NEF) ingested with upright dimensions", nm and nm["status"] == "ready" and nm["w"] > nm["h"] and r6["w"] < r6["h"] and r8["w"] < r8["h"], str([(x["name"], x["w"], x["h"]) for x in (nm, r6, r8)]))
    check("RAW items expose their extension (RAW badge)", nm and nm.get("ext") == "nef")
    def head(i, v):
        with tempfile.NamedTemporaryFile(suffix=".webp") as f:
            f.write(c.get(f"/media/{i['id']}/{v}").content); f.flush()
            return [int(subprocess.run(["vipsheader", "-f", k, f.name], capture_output=True, text=True).stdout.strip()) for k in ("width", "height")]
    pw, ph = head(r6, "preview"); check("RAW preview follows EXIF orientation 6 (portrait, <=2048)", pw < ph and ph <= 2048, str((pw, ph)))
    pw, ph = head(r8, "thumb"); check("RAW thumb follows EXIF orientation 8 (portrait)", pw < ph, str((pw, ph)))
    d = c.get(f"/api/media/{npv['id']}").json()
    if d["status"] == "failed" and "libraw" in d.get("error", "").lower():
        print("SKIP RAW decode fallback (dcraw_emu not installed)")
    else:
        pw, ph = head(npv, "preview"); check("RAW without embedded preview decodes via LibRaw, upright", d["status"] == "ready" and pw < ph, f'{d["status"]} {(pw, ph)} {d.get("error","")}')
    check("RAW original is served byte-identical", c.get(f"/media/{nm['id']}/original").content == open(os.path.join(FIX, "ISS_normal.NEF"), "rb").read())
    check("RAW camera metadata read", "NIKON" in (c.get(f"/api/media/{nm['id']}").json().get("camera") or ""))
    check("small embedded JPEG preview used (RW2)", rw2 and rw2["status"] == "ready", str(rw2))
    sd = c.get(f"/api/media/{stub['id']}").json() if stub else {}
    check("RAW with no image data fails cleanly with a reason", stub and stub["status"] == "failed" and "RAW" in sd.get("error", ""), str(sd.get("error")))
    r = c.get(f"/api/media/{gp['id']}/download", params={"strip": "gps"})
    open("/tmp/_strip.NEF", "wb").write(r.content)
    left = subprocess.run(["exiftool", "-s3", "-GPSLatitude", "-Make", "/tmp/_strip.NEF"], capture_output=True, text=True).stdout.split()
    check("RAW download with location removed", r.status_code == 200 and "NIKON" in " ".join(left) and not any("deg" in x for x in left), str(left))
    r = c.get(f"/api/media/{nm['id']}/download", params={"strip": "all"}); check("strip-all on RAW is refused (not silently ignored)", r.status_code == 400, str(r.status_code))
    r = c.post(f"/api/media/{r6['id']}/edit", json={"ops": {"brightness": 10, "filter": "vivid"}, "save_as": "replace"}); check("RAW edit queued", r.status_code == 202, r.text)
    v = wait(lambda: c.get(f"/api/media/{r6['id']}").json()["versions"], 90)
    e = v and wait(lambda: (lambda x: x if x["status"] == "ready" else None)(c.get(f"/api/media/{v[0]['id']}").json()), 90)
    check("RAW edit makes an upright JPEG copy and keeps the RAW", e and e["name"].endswith("-edited.jpg") and e["h"] > e["w"] and not c.get(f"/api/media/{r6['id']}").json().get("trashed"), str(e and (e["name"], e["w"], e["h"])))
else:
    print("SKIP RAW tests (no RAW fixtures; generate them with scripts/make_fixtures.py while online)")

# ---- HDR video (PQ + HLG, BT.2020 10-bit) ---------------------------------------------------------------
def frame_stats(png_bytes):
    """mean luma 0-255 and mean HSV saturation 0-1 of an image"""
    import colorsys
    from PIL import Image
    im = Image.open(io.BytesIO(png_bytes)).convert("RGB").resize((160, 90))
    px = list(im.getdata()); n = len(px)
    return (sum(0.2126 * r + 0.7152 * g + 0.0722 * b for r, g, b in px) / n, sum(colorsys.rgb_to_hsv(r / 255, g / 255, b / 255)[1] for r, g, b in px) / n)
def ffmpeg_frame(path, at=1.0):
    return subprocess.run(["ffmpeg", "-v", "error", "-ss", str(at), "-i", path, "-frames:v", "1", "-vf", "format=rgb24", "-f", "image2pipe", "-c:v", "png", "-"], capture_output=True).stdout
def jpeg_or_webp_stats(b):
    return frame_stats(b)
if by_name("hdr_pq.mp4"):
    for nm in ("hdr_pq.mp4", "hdr_hlg.mov"):
        h = by_name(nm)
        ok = wait(lambda: (lambda x: x if x and x["web"] and x["status"] == "ready" else None)(by_name(nm)), 120)
        check(f"{nm}: ingested and web copy built", bool(ok), str(h))
        if not ok: continue
        # a washed-out (not tone-mapped) frame has saturation ~0.45-0.65; the SDR source is ~0.95
        ps = jpeg_or_webp_stats(c.get(f"/media/{h['id']}/preview").content);   check(f"{nm}: poster is tone-mapped (saturation {ps[1]:.2f}, luma {ps[0]:.0f})", ps[1] > 0.85, str(ps))
        ts = jpeg_or_webp_stats(c.get(f"/media/{h['id']}/thumb").content);    check(f"{nm}: thumbnail is tone-mapped", ts[1] > 0.85, str(ts))
        fs = jpeg_or_webp_stats(c.get(f"/media/{h['id']}/filmstrip").content); check(f"{nm}: filmstrip is tone-mapped (90px JPEG strips lose a little chroma)", fs[1] > 0.8, str(fs))
        with tempfile.NamedTemporaryFile(suffix=".mp4") as f:
            f.write(c.get(f"/media/{h['id']}/web").content); f.flush()
            pf = subprocess.run(["ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_name,pix_fmt,color_transfer", "-of", "csv=p=0", f.name], capture_output=True, text=True).stdout.strip()
            ws = frame_stats(ffmpeg_frame(f.name))
        check(f"{nm}: web copy is 8-bit SDR H.264 ({pf})", pf.startswith("h264,yuv420p") and "smpte2084" not in pf and "arib-std-b67" not in pf, pf)
        check(f"{nm}: web copy is tone-mapped (saturation {ws[1]:.2f}) and matches the poster brightness", ws[1] > 0.85 and abs(ws[0] - ps[0]) < 0.2 * max(ws[0], ps[0]), str((ws, ps)))
        r = c.post(f"/api/media/{h['id']}/edit/preview", json={"ops": {"contrast": 5}, "at": 1.0})
        es = frame_stats(r.content) if r.status_code == 200 else (0, 0); check(f"{nm}: editor preview frame is tone-mapped", r.status_code == 200 and es[1] > 0.85, f"{r.status_code} {es}")
    h = by_name("hdr_pq.mp4")
    r = c.post(f"/api/media/{h['id']}/edit", json={"ops": {"brightness": 5, "trim": {"start": 0.5, "end": 2.0}}, "save_as": "copy"}); check("HDR edit queued", r.status_code == 202, r.text)
    v = wait(lambda: c.get(f"/api/media/{h['id']}").json()["versions"], 180)
    e = v and wait(lambda: (lambda x: x if x["status"] == "ready" else None)(c.get(f"/api/media/{v[0]['id']}").json()), 180)
    if e:
        with tempfile.NamedTemporaryFile(suffix=".mp4") as f:
            f.write(c.get(f"/media/{e['id']}/original").content); f.flush()
            pf = subprocess.run(["ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_name,pix_fmt,color_transfer", "-of", "csv=p=0", f.name], capture_output=True, text=True).stdout.strip()
            es = frame_stats(ffmpeg_frame(f.name, 0.5))
        check(f"HDR edit exports tone-mapped SDR ({pf}, saturation {es[1]:.2f})", pf.startswith("h264,yuv420p") and es[1] > 0.85 and abs(e["duration"] - 1.5) < 0.3, str((pf, es, e["duration"])))
    else:
        check("HDR edit finished", False)
else:
    print("SKIP HDR tests (no HDR fixtures)")

# ---- exports ------------------------------------------------------------------------------------------
r = c.get("/api/download", params={"ids": f"{jpg['id']},{png['id']}"}); z = zipfile.ZipFile(io.BytesIO(r.content))
check("zip download", sorted(z.namelist()) == ["IMG_2001.jpg", "sky_blue.png"], str(z.namelist()))
r = c.get(f"/api/media/{jpg['id']}/download", params={"strip": "gps"}); 
with tempfile.NamedTemporaryFile(suffix=".jpg") as f:
    f.write(r.content); f.flush()
    out = subprocess.run(["exiftool", "-s", "-GPSLatitude", f.name], capture_output=True, text=True).stdout.strip()
check("strip=gps removes location", out == "", out)
r = c.get(f"/api/media/{jpg['id']}/download")
with tempfile.NamedTemporaryFile(suffix=".jpg") as f:
    f.write(r.content); f.flush()
    out = subprocess.run(["exiftool", "-s", "-GPSLatitude", f.name], capture_output=True, text=True).stdout.strip()
check("plain download keeps original untouched", "51" in out, out)
check("stats endpoint", c.get("/api/stats").json()["stats"]["Photos"] >= 6)
with c.stream("GET", "/api/events", timeout=5) as s:
    first = next(s.iter_lines())
check("SSE stream opens", s.status_code == 200)

print("\n%d failures" % len(fails)); sys.exit(1 if fails else 0)
