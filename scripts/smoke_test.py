#!/usr/bin/env python3
"""End-to-end smoke test against a running gallery server.

    GALLERY_URL=http://127.0.0.1:8099 GALLERY_USER=admin GALLERY_PASS=... python3 scripts/smoke_test.py /path/to/media

Uploads every file in the directory (raw streaming upload), waits for processing,
and prints what the server learned. Needs: pip install httpx
"""
import os, sys, time, json, pathlib, uuid
import httpx

URL = os.environ.get("GALLERY_URL", "http://127.0.0.1:4829")
USER = os.environ.get("GALLERY_USER", "admin")
PASS = os.environ.get("GALLERY_PASS", "")

def main(folder):
    c = httpx.Client(base_url=URL, timeout=120)
    r = c.post("/api/login", json={"username": USER, "password": PASS}); r.raise_for_status()
    batch = uuid.uuid4().hex
    files = sorted(p for p in pathlib.Path(folder).iterdir() if p.is_file())
    ids = {}
    for p in files:
        with open(p, "rb") as fh:
            r = c.post("/api/upload", params={"name": p.name, "batch": batch, "mtime": int(p.stat().st_mtime)},
                       content=fh.read(), headers={"Content-Type": "application/octet-stream"})
        res = r.json()["files"][0] if r.status_code == 200 else {"status": f"HTTP {r.status_code}", "error": r.text[:100]}
        print(f"upload {p.name:22} -> {res.get('status'):10} id={res.get('id', '-')} {res.get('error', '')}")
        if res.get("id"):
            ids[res["id"]] = p.name
    deadline = time.time() + 180
    while time.time() < deadline:
        items = c.get("/api/media", params={"limit": 500}).json()["items"]
        busy = [i for i in items if i["status"] == "processing"]
        # videos that need a web copy are 'ready' but web=false until transcoded
        pending_web = [i for i in items if i["kind"] == "video" and not i["web"] and i["status"] != "failed"]
        if not busy and not pending_web:
            break
        time.sleep(1)
    items = c.get("/api/media", params={"limit": 500}).json()
    print(f"\n{items['total']} visible items")
    for i in items["items"]:
        d = c.get(f"/api/media/{i['id']}").json()
        print(f"#{i['id']:<3} {i['name']:20} {i['kind']:5} {i['w']}x{i['h']} dur={i.get('duration', 0):.1f} status={i['status']:8} "
              f"web={i['web']} live={i.get('live', False)} anim={i.get('animated', False)} taken={i['taken']} "
              f"cam={d.get('camera','')!r} gps={d.get('lat')},{d.get('lon')} {d.get('error','')}")
    return 0

if __name__ == "__main__":
    sys.exit(main(sys.argv[1] if len(sys.argv) > 1 else "."))
