#!/usr/bin/env python3
"""Checks the nginx X-Accel-Redirect offload against a live stack.

Run it after starting the Go server (as its own OS user, with GALLERY_ACCEL_PREFIX=/_protected) behind nginx
using deploy/nginx.conf, with nginx running as a *different* user - that is what finds permission problems.

    GALLERY_URL=http://127.0.0.1:18300 GALLERY_PASS=... python3 scripts/nginx_test.py /path/to/fixtures
"""
import os, sys, time, threading, hashlib, json
import httpx

URL = os.environ.get("GALLERY_URL", "http://127.0.0.1:18300")
FIX = sys.argv[1] if len(sys.argv) > 1 else "/tmp/media"
fails = []
def check(name, cond, extra=""):
    print(("PASS " if cond else "FAIL ") + name + (f"  [{extra}]" if extra and not cond else ""))
    if not cond: fails.append(name)

c = httpx.Client(base_url=URL, timeout=120, headers={"Origin": URL})
r = c.post("/api/login", json={"username": os.environ.get("GALLERY_USER", "admin"), "password": os.environ["GALLERY_PASS"]})
check("login through nginx (Origin check sees the right Host)", r.status_code == 200, f"{r.status_code} {r.text[:80]}")

def up(name, data=None):
    data = data if data is not None else open(os.path.join(FIX, name), "rb").read()
    r = c.post("/api/upload", params={"name": name}, content=data, headers={"Content-Type": "application/octet-stream"})
    return r.json()["files"][0]["id"], data
jid, jdata = up("IMG_2001.jpg"); vid, vdata = up("clip_h264.mp4")
for _ in range(90):
    it = {i["id"]: i for i in c.get("/api/media", params={"limit": 50}).json()["items"]}
    if it.get(jid, {}).get("status") == "ready" and it.get(vid, {}).get("web"): break
    time.sleep(1)

# --- served through X-Accel-Redirect: the response must come from nginx's file handler
r = c.get(f"/media/{jid}/original")
check("original through nginx: 200, full, byte-identical", r.status_code == 200 and hashlib.sha256(r.content).digest() == hashlib.sha256(jdata).digest(), f"{r.status_code} {len(r.content)}")
check("content-type preserved", r.headers.get("content-type") == "image/jpeg", r.headers.get("content-type", ""))
check("nginx served it (Accept-Ranges + ETag/Last-Modified)", r.headers.get("accept-ranges") == "bytes" and (r.headers.get("etag") or r.headers.get("last-modified")), str(dict(r.headers)))
check("X-Accel-Redirect header is not leaked to the client", "x-accel-redirect" not in r.headers)
r = c.get(f"/media/{vid}/web", headers={"Range": "bytes=100-199"})
check("video range request -> 206 with right slice", r.status_code == 206 and len(r.content) == 100 and r.headers.get("content-range", "").startswith("bytes 100-199/"), f"{r.status_code} {r.headers.get('content-range')}")
check("video content-type kept", r.headers.get("content-type") == "video/mp4", r.headers.get("content-type", ""))
r = c.get(f"/media/{vid}/web", headers={"Range": "bytes=-50"}); check("suffix range", r.status_code == 206 and len(r.content) == 50, str(r.status_code))
etag = c.get(f"/media/{jid}/thumb").headers.get("etag")
if etag:
    r = c.get(f"/media/{jid}/thumb", headers={"If-None-Match": etag}); check("conditional GET -> 304", r.status_code == 304, str(r.status_code))
r = c.get(f"/media/{jid}/thumb"); check("immutable cache header kept", "immutable" in r.headers.get("cache-control", "") or "max-age" in r.headers.get("cache-control", ""), r.headers.get("cache-control", ""))
r = c.get(f"/media/{jid}/original", params={"dl": 1}); check("download disposition kept", "attachment" in r.headers.get("content-disposition", "") and "IMG_2001.jpg" in r.headers.get("content-disposition", ""), r.headers.get("content-disposition", ""))
r = c.get(f"/api/media/{jid}/download"); check("/download endpoint through nginx", r.status_code == 200 and len(r.content) == len(jdata), str(r.status_code))

# --- access control
anon = httpx.Client(base_url=URL, timeout=30)
check("unauthenticated request for a file is refused", anon.get(f"/media/{jid}/original").status_code in (401, 403))
tok = c.get(f"/media/{jid}/thumb")  # sanity: authed still works
sha = c.get(f"/api/media/{jid}").json().get("sha256", "")
for path in ("/_protected/originals/", "/_protected/", "/_protected/gallery.db", "/_protected/../etc/passwd"):
    check(f"internal location not reachable from outside: {path}", anon.get(path).status_code in (400, 403, 404) and c.get(path).status_code in (400, 403, 404), str(c.get(path).status_code))
check("db file is not downloadable", c.get("/_protected/gallery.db").status_code in (403, 404))

# --- uploads stream through nginx without being buffered or capped
big = os.urandom(300 * 1024 * 1024)
t0 = time.time(); r = c.post("/api/upload", params={"name": "big_random.mkv"}, content=big, headers={"Content-Type": "application/octet-stream"}, timeout=300)
check("300 MB upload through nginx (no body-size cap)", r.status_code == 200, f"{r.status_code} {r.text[:100]}")
body_tmp = os.environ.get("NGINX_BODY_TMP")
if body_tmp: check("nginx did not spool the upload to disk (proxy_request_buffering off)", not os.listdir(body_tmp), str(os.listdir(body_tmp)))
print(f"      upload took {time.time()-t0:.1f}s")

# --- live events are not buffered by nginx
got = []
def sse():
    try:
        with c.stream("GET", "/api/events", timeout=30) as s:
            for line in s.iter_lines():
                if line.startswith("event:"): got.append((time.time(), line))
                if len(got) >= 3: return
    except Exception as e: got.append((0, str(e)))
th = threading.Thread(target=sse, daemon=True); th.start(); time.sleep(1.5)
t1 = time.time(); up("sky_blue.png"); th.join(15)
names = [g[1] for g in got]
check("SSE reaches the client promptly through nginx", any("media" in n for n in names) and (got[0][0] - t1) < 10, str(names))

# --- file permissions as seen by the *nginx* user (the Go server writes them)
data_dir = os.environ.get("GALLERY_DATA_DIR")
if data_dir:
    import subprocess
    for sub, extra in (("originals", ["-type", "f"]), ("derived", [])):
        out = subprocess.run(["runuser", "-u", "www-data", "--", "find", os.path.join(data_dir, sub), *extra, "-not", "-readable"], capture_output=True, text=True)
        n = subprocess.run(["runuser", "-u", "www-data", "--", "find", os.path.join(data_dir, sub), "-type", "f"], capture_output=True, text=True).stdout.split()
        check(f"nginx user can list and read all of {sub}/ ({len(n)} files)", out.stdout.strip() == "" and "Permission denied" not in out.stderr and len(n) > 0, (out.stdout + out.stderr)[:200])

print(f"\n{len(fails)} failures"); sys.exit(1 if fails else 0)
