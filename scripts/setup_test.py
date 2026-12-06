#!/usr/bin/env python3
"""First-run test: a server started WITHOUT GALLERY_ADMIN_PASS must offer to create the first account.

    GALLERY_URL=http://127.0.0.1:18183 python3 scripts/setup_test.py      (CHROME=/usr/bin/google-chrome optional)

The server must be brand new (no users). Checks the API rules, then the browser flow.
"""
import os, sys
import httpx
from playwright.sync_api import sync_playwright

BASE = os.environ.get("GALLERY_URL", "http://127.0.0.1:18183")
CHROME = os.environ.get("CHROME")
fails = []


def check(name, ok, extra=""):
    print(("  ok   " if ok else "  FAIL ") + name + (f"  [{extra}]" if extra and not ok else ""))
    if not ok:
        fails.append(name)


print("setup: API")
c = httpx.Client(base_url=BASE, timeout=30)
check("a new library reports that setup is needed", c.get("/api/setup").json() == {"needed": True})
check("there is no default account (admin/admin does not work)", c.post("/api/login", json={"username": "admin", "password": "admin"}).status_code == 401)
check("not signed in before setup", c.get("/api/me").status_code == 401)
check("library endpoints are closed before setup", c.get("/api/media").status_code == 401)
check("short password rejected", c.post("/api/setup", json={"username": "dhanesh", "password": "short"}).status_code == 400)
check("empty username rejected", c.post("/api/setup", json={"username": "  ", "password": "longenough1"}).status_code == 400)
check("still needed after failed attempts", c.get("/api/setup").json()["needed"] is True)
r = c.post("/api/setup", json={"username": "  dhanesh ", "password": "my-own-passphrase"})
check("creating the first account works", r.status_code == 200 and r.json()["user"]["username"] == "dhanesh" and r.json()["user"]["is_admin"] is True, r.text)
me = c.get("/api/me")
check("the new account is signed in straight away", me.status_code == 200 and me.json()["user"]["username"] == "dhanesh", me.text)
check("setup is closed afterwards", c.get("/api/setup").json() == {"needed": False})
r2 = httpx.Client(base_url=BASE, timeout=30).post("/api/setup", json={"username": "intruder", "password": "another-passphrase"})
check("a second setup attempt is refused", r2.status_code == 409, r2.text)
check("and does not create a user", httpx.Client(base_url=BASE).post("/api/login", json={"username": "intruder", "password": "another-passphrase"}).status_code == 401)
fresh = httpx.Client(base_url=BASE, timeout=30)
check("the chosen password signs in", fresh.post("/api/login", json={"username": "dhanesh", "password": "my-own-passphrase"}).status_code == 200)
check("the user list has exactly that admin", [u["username"] for u in fresh.get("/api/users").json()["users"]] == ["dhanesh"] if fresh.get("/api/users").status_code == 200 else False)
print()
if fails:
    print(f"{len(fails)} FAILED: {fails}"); sys.exit(1)
print("all setup API checks passed")
