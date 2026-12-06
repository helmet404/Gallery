#!/usr/bin/env python3
"""Browser side of the first-run flow. Needs a BRAND-NEW server (no users), separate from setup_test.py's.

    GALLERY_URL=http://127.0.0.1:18184 python3 scripts/setup_ui_test.py
"""
import os, sys
from playwright.sync_api import sync_playwright

BASE = os.environ.get("GALLERY_URL", "http://127.0.0.1:18184")
CHROME = os.environ.get("CHROME")
fails, errs = [], []


def check(name, ok, extra=""):
    print(("  ok   " if ok else "  FAIL ") + name + (f"  [{extra}]" if extra and not ok else ""))
    if not ok:
        fails.append(name)


print("setup: browser")
with sync_playwright() as p:
    b = p.chromium.launch(executable_path=CHROME, args=["--no-sandbox"]) if CHROME else p.chromium.launch(args=["--no-sandbox"])
    page = b.new_context(viewport={"width": 1100, "height": 800}).new_page()
    page.on("pageerror", lambda e: errs.append(str(e)))
    page.goto(BASE + "/"); page.wait_for_selector(".login form")
    check("a fresh install shows the create-account screen, not a sign-in", page.locator(".login button[type=submit]").inner_text() == "Create account" and page.locator(".login input[type=password]").count() == 2)
    page.fill("input[autocomplete=username]", "dhanesh")
    pw = page.locator(".login input[type=password]")
    pw.nth(0).fill("short"); pw.nth(1).fill("short"); page.click("button[type=submit]")
    check("a short password is explained", "at least 8" in page.locator(".login .err").inner_text() and page.locator(".shell").count() == 0)
    pw.nth(0).fill("my-own-passphrase"); pw.nth(1).fill("something-else-entirely"); page.click("button[type=submit]")
    check("mismatched passwords are caught before anything is created", "do not match" in page.locator(".login .err").inner_text() and page.locator(".shell").count() == 0)
    pw.nth(1).fill("my-own-passphrase"); page.click("button[type=submit]"); page.wait_for_selector(".shell", timeout=15000)
    check("creating the account lands in the gallery, signed in", page.locator(".shell").count() == 1)
    page.reload(); page.wait_for_selector(".shell")
    check("the session survives a reload", page.locator(".login").count() == 0)
    page.evaluate("fetch('/api/logout',{method:'POST'})"); page.wait_for_timeout(300); page.reload(); page.wait_for_selector(".login form")
    check("after signing out the screen is a normal sign-in", page.locator(".login button[type=submit]").inner_text() == "Sign in" and page.locator(".login input[type=password]").count() == 1)
    page.fill("input[autocomplete=username]", "dhanesh"); page.fill("input[type=password]", "wrong-password"); page.click("button[type=submit]")
    page.wait_for_selector(".login .err:not(:empty)")
    check("a wrong password is refused", "Wrong username or password" in page.locator(".login .err").inner_text())
    page.fill("input[type=password]", "my-own-passphrase"); page.click("button[type=submit]"); page.wait_for_selector(".shell", timeout=15000)
    check("signing in with the chosen password works", page.locator(".shell").count() == 1)
    b.close()
check("no JavaScript errors", not errs, "; ".join(errs[:3]))
print()
if fails:
    print(f"{len(fails)} FAILED: {fails}"); sys.exit(1)
print("all setup UI checks passed")
