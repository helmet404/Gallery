#!/usr/bin/env python3
"""End-to-end browser test of the web UI (Playwright + Chrome/Chromium).

    pip install playwright httpx pillow
    GALLERY_URL=http://127.0.0.1:8099 GALLERY_PASS=secret python3 scripts/ui_test.py
    (optional) CHROME=/usr/bin/google-chrome   — otherwise Playwright's bundled chromium is used

Needs ffmpeg on PATH to create a small test video. The server must be empty-ish (it only adds its own files).
Semantic-search checks run only when the server reports the AI service as enabled.
"""
import os, subprocess, sys, tempfile, time, random
import httpx
from PIL import Image, ImageDraw
from playwright.sync_api import sync_playwright

BASE = os.environ.get("GALLERY_URL", "http://127.0.0.1:4829")
USER, PASS = os.environ.get("GALLERY_USER", "admin"), os.environ.get("GALLERY_PASS", "")
CHROME = os.environ.get("CHROME")
tmp = tempfile.mkdtemp(prefix="gallery-ui-")
fails, errs = [], []


def check(name, ok, extra=""):
    print(("  ok   " if ok else "  FAIL ") + name + (f"  [{extra}]" if extra and not ok else ""))
    if not ok:
        fails.append(name)


def make_media():
    files = []
    for i, col in enumerate([(200, 60, 60), (60, 160, 70), (60, 90, 200), (230, 200, 40)]):
        im = Image.new("RGB", (1200, 800), col)
        d = ImageDraw.Draw(im)
        d.ellipse((200 + i * 60, 150, 800 + i * 60, 650), fill=(255, 255, 255))
        d.text((30, 30), f"ui test {i} {random.random()}", fill=(0, 0, 0))
        p = os.path.join(tmp, f"photo{i}.jpg")
        im.save(p, quality=90)
        files.append(p)
    v = os.path.join(tmp, "clip.mp4")
    subprocess.run(["ffmpeg", "-y", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25:duration=6",
                    "-f", "lavfi", "-i", "sine=frequency=440:duration=6", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", v], check=True)
    files.append(v)
    open(os.path.join(tmp, "notes.txt"), "w").write("x")
    return files


def api():
    c = httpx.Client(base_url=BASE, timeout=60)
    c.post("/api/login", json={"username": USER, "password": PASS}).raise_for_status()
    return c


def wait_cells(page, n, timeout=40):
    t = time.time()
    while time.time() - t < timeout:
        if page.locator(".cell img.t.ok").count() >= n:
            return True
        page.wait_for_timeout(300)
    return False


def main():
    files = make_media()
    with sync_playwright() as p:
        kw = {"executable_path": CHROME} if CHROME else {}
        browser = p.chromium.launch(args=["--no-sandbox", "--autoplay-policy=no-user-gesture-required"], **kw)
        ctx = browser.new_context(viewport={"width": 1360, "height": 860}, accept_downloads=True)
        page = ctx.new_page()
        page.on("pageerror", lambda e: errs.append(f"pageerror: {e}"))
        page.on("console", lambda m: errs.append(f"console: {m.text}") if m.type == "error" and "401" not in m.text else None)

        print("login")
        page.goto(BASE + "/")
        page.fill("input[autocomplete=username]", USER); page.fill("input[type=password]", "wrong-password"); page.click("button[type=submit]")
        page.wait_for_selector(".err:has-text('Wrong')")
        check("wrong password shows an error", True)
        page.fill("input[type=password]", PASS); page.click("button[type=submit]"); page.wait_for_selector(".shell")
        check("signed in", page.locator(".shell").count() == 1)

        print("upload")
        with page.expect_file_chooser() as fc:
            page.click("button:has-text('Upload')")
        fc.value.set_files(files + [os.path.join(tmp, "notes.txt")])
        page.wait_for_selector(".toast:has-text('Uploaded')", timeout=60000)
        check("unsupported file skipped with a message", page.locator(".toast:has-text('skipped')").count() == 1)
        check("5 files appear in the grid", wait_cells(page, 5, 60), str(page.locator(".cell").count()))
        check("video badge shows duration", "0:06" in page.locator(".cell .bd").all_inner_texts().__str__())

        print("lightbox")
        page.locator(".cell:not(:has(.bd))").nth(0).click(); page.wait_for_selector(".lb img.zoomable"); page.wait_for_timeout(500)
        n_all = page.locator(".cell").count()
        check("counter shows position", f"/ {n_all}" in page.locator(".lb .bot").inner_text())
        page.mouse.move(600, 400); page.mouse.wheel(0, -500); page.wait_for_timeout(200)
        check("wheel zooms the photo", "scale(" in (page.locator(".lb img.zoomable").first.evaluate("e=>e.style.transform") or ""))
        page.keyboard.press("0")
        pos0 = page.locator(".lb .bot").inner_text()
        page.keyboard.press("ArrowRight"); page.wait_for_timeout(300)
        check("arrow key moves to next", page.locator(".lb .bot").inner_text() != pos0)
        page.keyboard.press("i"); page.wait_for_selector(".lb .info:not(.hidden) dl", timeout=5000)
        check("info panel lists dimensions", "Dimensions" in page.locator(".lb .info").inner_text())
        page.fill(".lb .info input[placeholder='Add a tag…']", "holiday"); page.keyboard.press("Enter"); page.wait_for_timeout(700)
        check("tag added from info panel", "holiday" in page.locator(".lb .info").inner_text())
        page.keyboard.press("f"); page.wait_for_timeout(400)
        check("favorite toggled", page.locator(".lb .fav.on").count() == 1)
        page.keyboard.press("Escape"); page.wait_for_timeout(300)
        check("Esc closes the lightbox", page.locator(".lb").count() == 0)

        print("selection, albums, tags, details")
        page.locator(".cell").nth(0).hover(); page.locator(".cell .ck").nth(0).click()
        page.locator(".cell").nth(2).click(modifiers=["Shift"])
        check("shift-click selects a range", page.locator(".cell.selected").count() == 3)
        page.click(".selbar button[title='Add to album']"); page.wait_for_selector(".dlg")
        page.click(".dlg button:has-text('New album')"); page.fill(".scrim:last-of-type input[type=text]", "UI Test Album"); page.click(".scrim:last-of-type button:has-text('Create')")
        page.wait_for_timeout(500); page.click(".dlg button:has-text('Add')"); page.wait_for_timeout(800)
        check("album created with 3 items", any("UI Test Album" in t and "3" in t for t in page.locator(".side .nav").all_inner_texts()))
        page.click(".selbar button[title='Tags']"); page.wait_for_selector(".dlg")
        page.fill(".dlg input[placeholder^='tags to add']", "alpha, beta"); page.keyboard.press("Enter"); page.click(".dlg button:has-text('Apply')"); page.wait_for_timeout(800)
        check("batch tags applied", any("alpha" in t for t in page.locator(".side .nav").all_inner_texts()))
        page.click(".selbar button[title='Edit details']"); page.wait_for_selector(".dlg")
        page.fill(".dlg input[placeholder^='leave blank']", "Shot {n}"); page.click(".dlg button:has-text('Save')"); page.wait_for_timeout(800)
        page.click(".side a:has-text('UI Test Album')"); page.wait_for_selector(".bar h2:has-text('UI Test Album')"); page.wait_for_timeout(900)
        check("album page shows its 3 items", page.locator(".cell").count() == 3)
        page.select_option(".bar select", "manual"); page.wait_for_timeout(900)
        before = page.locator(".cell").evaluate_all("e=>e.map(x=>x.dataset.id)")
        page.locator(".cell").nth(0).drag_to(page.locator(".cell").nth(2)); page.wait_for_timeout(800)
        after = page.locator(".cell").evaluate_all("e=>e.map(x=>x.dataset.id)")
        page.reload(); wait_cells(page, 3); page.wait_for_timeout(500)
        persisted = page.locator(".cell").evaluate_all("e=>e.map(x=>x.dataset.id)")
        check("drag-to-reorder changes and persists the order", before != after and after == persisted, f"{before} {after} {persisted}")

        print("search")
        page.goto(BASE + "/#/"); wait_cells(page, 5)
        page.fill(".search input", "holiday"); page.wait_for_selector(".bar h2:has-text('Results')"); page.wait_for_timeout(1200)
        check("text search finds the tagged photo", page.locator(".cell").count() == 1)
        me = api().get("/api/me").json()
        if me.get("ai"):
            page.select_option(".search select", "semantic"); page.fill(".search input", "a white circle on a coloured background"); page.wait_for_timeout(2000)
            check("semantic search returns results (AI enabled)", page.locator(".cell").count() >= 1)

        print("editor")
        page.goto(BASE + "/#/photos"); wait_cells(page, 4)
        page.locator(".cell").nth(0).click(); page.wait_for_selector(".lb .stage"); page.keyboard.press("e"); page.wait_for_selector(".ed .frame")
        page.evaluate("()=>{const r=document.querySelector('.ed .pbody input[type=range]'); r.value=35; r.dispatchEvent(new Event('input',{bubbles:true}));}")
        page.wait_for_timeout(1800)
        check("exact (server) preview replaces the live one", page.locator(".ed img.acc:not(.hidden)").count() == 1)
        page.click(".ed .tabs button:has-text('Crop')"); page.click(".ed button:has-text('Right')"); page.click(".ed .chip:has-text('1:1')")
        page.click(".ed footer .btn.pri"); page.wait_for_selector(".toast:has-text('done')", timeout=40000); page.wait_for_timeout(1500)
        items = api().get("/api/media", params={"sort": "added", "dir": "desc", "limit": 3}).json()["items"]
        e = items[0]
        check("edited copy created, rotated + square-cropped", e["name"].endswith("-edited.jpg") and abs(e["w"] - e["h"]) <= 2, str(e))

        page.goto(BASE + "/#/videos"); wait_cells(page, 1)
        page.locator(".cell").nth(0).click(); page.wait_for_selector(".lb video"); page.wait_for_timeout(800)
        check("video plays in the lightbox", page.locator(".lb video").evaluate("v=>v.readyState>=2 && v.duration>5"))
        page.keyboard.press("e"); page.wait_for_selector(".ed .frame"); page.click(".ed .tabs button:has-text('Trim')"); page.wait_for_selector(".ed .trim")
        ins = page.locator(".ed .pbody input[type=number]")
        ins.nth(0).fill("1"); ins.nth(0).dispatch_event("change"); ins.nth(1).fill("4"); ins.nth(1).dispatch_event("change")
        page.locator(".ed .pbody input[type=checkbox]").first.check()
        page.click(".ed footer .btn.pri"); page.wait_for_selector(".toast:has-text('done')", timeout=90000); page.wait_for_timeout(1500)
        v = api().get("/api/media", params={"view": "videos", "sort": "added", "dir": "desc", "limit": 3}).json()["items"][0]
        check("trimmed video is ~3s", v["name"].endswith("-edited.mp4") and 2.7 <= v["duration"] <= 3.4, str(v))
        d = api().get(f"/api/media/{v['id']}").json()
        check("trimmed video has no audio (mute)", not d.get("acodec"), str(d.get("acodec")))

        print("slideshow")
        page.goto(BASE + "/#/"); wait_cells(page, 5)
        page.click("button[title='Slideshow of everything shown']"); page.wait_for_selector(".dlg")
        page.locator(".dlg input[type=number]").first.fill("1"); page.locator(".dlg label.chk:has-text('Shuffle') input").check(); page.click(".dlg button:has-text('Start')")
        page.wait_for_selector(".ss"); seen = set()
        # shuffle may land on whole videos (played in full), so sample for up to 30 s instead of a fixed number of ticks
        for _ in range(75):
            page.wait_for_timeout(400)
            seen.add(page.evaluate("()=>{const m=document.querySelector('.ss .ly.on img,.ss .ly.on video');return m?(m.currentSrc||m.src):null}"))
            if len(seen) >= 3: break
        check("slideshow advances through several items", len(seen) >= 3, str(seen))
        page.keyboard.press("Escape"); page.wait_for_timeout(300)
        check("Esc exits slideshow", page.locator(".ss").count() == 0)

        print("trash")
        n0 = page.locator(".cell").count()
        page.locator(".cell").nth(0).hover(); page.locator(".cell .ck").nth(0).click(); page.keyboard.press("Delete"); page.wait_for_selector(".toast:has-text('trash')")
        page.wait_for_timeout(500)
        check("delete removes the item from view", page.locator(".cell").count() == n0 - 1)
        page.click(".toast button:has-text('Undo')"); page.wait_for_timeout(1500)
        check("undo restores it", page.locator(".cell").count() == n0)
        page.locator(".cell .ck").nth(0).click(force=True); page.keyboard.press("Delete"); page.wait_for_timeout(700)
        page.goto(BASE + "/#/trash"); page.wait_for_selector(".cell"); page.wait_for_timeout(500)
        page.locator(".cell").nth(0).hover(); page.locator(".cell .ck").nth(0).click(); page.click(".selbar button[title='Delete forever']"); page.wait_for_selector(".dlg")
        page.click(".dlg button:has-text('Delete forever')"); page.wait_for_timeout(1200)
        check("delete forever empties the trash", page.locator(".cell").count() == 0)

        print("batch edit + download")
        page.goto(BASE + "/#/photos"); wait_cells(page, 3); n1 = page.locator(".cell").count()
        page.locator(".cell").nth(0).hover(); page.locator(".cell .ck").nth(0).click(); page.locator(".cell .ck").nth(1).click()
        page.click(".selbar button[title='Batch edit']"); page.wait_for_selector(".dlg"); page.select_option(".dlg select >> nth=0", "bw")
        page.click(".dlg button:has-text('Apply')"); page.wait_for_selector(".toast:has-text('Queued')"); page.wait_for_timeout(5000)
        check("batch edit creates 2 new copies", page.locator(".cell").count() == n1 + 2, f"{n1} -> {page.locator('.cell').count()}")
        page.keyboard.press("Escape"); page.locator(".cell .ck").nth(0).click(force=True); page.click(".selbar button[title='Download']"); page.wait_for_selector(".dlg")
        with page.expect_download() as dl:
            page.click(".dlg button:has-text('Download')")
        check("download works", dl.value.suggested_filename.endswith((".jpg", ".png")), dl.value.suggested_filename)

        print("drag and drop (real OS-style drags via the Chrome DevTools protocol)")
        dnd = os.path.join(tmp, "dnd"); os.makedirs(os.path.join(dnd, "loose")); os.makedirs(os.path.join(dnd, "trip", "day2"))
        def uniq(path, col):
            im = Image.new("RGB", (900, 600), col); ImageDraw.Draw(im).text((20, 20), f"{path} {random.random()}", fill=(0, 0, 0)); im.save(path, quality=85)
        loose = [os.path.join(dnd, "loose", f"loose{i}.jpg") for i in range(3)]
        for i, f in enumerate(loose): uniq(f, (200 - i * 40, 90 + i * 50, 80))
        for i in range(2): uniq(os.path.join(dnd, "trip", f"top{i}.jpg"), (50 + i * 80, 130, 210))
        for i in range(2): uniq(os.path.join(dnd, "trip", "day2", f"nested{i}.jpg"), (220, 200 - i * 70, 60))
        open(os.path.join(dnd, "trip", "readme.txt"), "w").write("not media")
        cdp = ctx.new_cdp_session(page)
        def drop(paths):
            data = {"items": [], "files": paths, "dragOperationsMask": 1}
            for t in ("dragEnter", "dragOver"):
                cdp.send("Input.dispatchDragEvent", {"type": t, "x": 640, "y": 420, "data": data}); page.wait_for_timeout(120)
            if paths is loose:
                check("drop overlay shows while dragging files over the page", page.locator(".drop").count() == 1)
            cdp.send("Input.dispatchDragEvent", {"type": "drop", "x": 640, "y": 420, "data": data})
        def total(): return api().get("/api/media", params={"limit": 1}).json()["total"]
        def settle(want, secs=60):
            t = time.time()
            while time.time() - t < secs:
                its = api().get("/api/media", params={"limit": 500}).json()
                if its["total"] >= want and not any(i["status"] == "processing" for i in its["items"]): return True
                time.sleep(1)
            return False
        n0 = total(); drop(loose); ok = settle(n0 + 3)
        check("dropping 3 files uploads all 3 (not just the first)", ok and total() == n0 + 3, f"{n0} -> {total()}")
        check("drop overlay is removed after the drop", page.locator(".drop").count() == 0)
        n0 = total(); drop([os.path.join(dnd, "trip")]); ok = settle(n0 + 4)
        check("dropping a folder uploads its images incl. sub-folders and skips other files", ok and total() == n0 + 4, f"{n0} -> {total()}")
        fx = os.environ.get("GALLERY_FIXTURES", "")
        raws = [os.path.join(fx, n) for n in ("ISS_rot6.NEF", "stub_no_image_data.cr2")]
        if all(os.path.exists(r) for r in raws):
            extra = os.path.join(dnd, "mixed.jpg"); uniq(extra, (10, 200, 200))
            os.makedirs(os.path.join(dnd, "more")); [uniq(os.path.join(dnd, "more", f"more{i}.jpg"), (120, 40 + i * 90, 180)) for i in range(2)]
            n0 = total(); drop([os.path.join(dnd, "more"), extra] + raws); ok = settle(n0 + 5)
            check("mixed drop (folder + files + camera RAW) uploads everything", ok and total() == n0 + 5, f"{n0} -> {total()}")
            page.goto(BASE + "/#/"); wait_cells(page, 3); page.wait_for_timeout(800)
            check("RAW photo shows a RAW badge in the grid", page.locator(".cell .bd:has-text('RAW')").count() >= 1)
            check("RAW photo that cannot be decoded shows as failed, not as 'Processing…'", page.locator(".cell.err .ps:has-text('Failed to process')").count() >= 1 and page.locator(".cell.proc").count() == 0)
            page.locator(".cell.err").first.click(); page.wait_for_selector(".toast.err:has-text('RAW')", timeout=5000)
            check("clicking a failed item explains why", True)
        page.goto(BASE + "/#/")
        page.evaluate("window.dispatchEvent(new DragEvent('dragenter', {dataTransfer: (() => { const d = new DataTransfer(); d.setData('text/plain', 'hello'); return d; })(), bubbles: true}))")
        check("dragging plain text over the page does not trigger the upload overlay", page.locator(".drop").count() == 0)

        print("pages")
        for h, sel in [("#/albums", ".cards .card"), ("#/tags", ".chip"), ("#/settings", ".page section"), ("#/favorites", ".cell")]:
            page.goto(BASE + "/" + h); page.wait_for_selector(sel, timeout=8000)
            check(f"{h} renders", True)

        print("mobile")
        m = browser.new_context(viewport={"width": 390, "height": 844}, has_touch=True, is_mobile=True)
        mp = m.new_page(); mp.on("pageerror", lambda e: errs.append(f"mobile pageerror: {e}"))
        mp.goto(BASE + "/"); mp.wait_for_selector(".shell") if mp.locator(".shell").count() else None
        if mp.locator(".login").count():
            mp.fill("input[autocomplete=username]", USER); mp.fill("input[type=password]", PASS); mp.click("button[type=submit]"); mp.wait_for_selector(".shell")
        wait_cells(mp, 3)
        check("mobile: no horizontal overflow", mp.evaluate("document.documentElement.scrollWidth <= window.innerWidth + 1"))
        mp.click(".menu-btn"); mp.wait_for_timeout(300)
        check("mobile: sidebar opens", mp.evaluate("document.querySelector('.side').getBoundingClientRect().left >= -1"))
        # touch: real touch events through the DevTools protocol
        mp.reload(); wait_cells(mp, 3); mp.wait_for_timeout(500)
        mcdp = m.new_cdp_session(mp)
        def mtouch(i, hold=0.0, move=0):
            # centre the cell in the viewport so no sticky/fixed bar can sit over the tap point, and prove it
            mp.locator(".cell").nth(i).evaluate("c => c.scrollIntoView({block: 'center'})"); mp.wait_for_timeout(150)
            bb = mp.locator(".cell").nth(i).bounding_box(); x, y = bb["x"] + bb["width"] / 2, bb["y"] + bb["height"] / 2
            assert mp.locator(".cell").nth(i).evaluate("(c, p) => c.contains(document.elementFromPoint(p[0], p[1]))", [x, y]), f"tap point for cell {i} is covered by another element"
            mcdp.send("Input.dispatchTouchEvent", {"type": "touchStart", "touchPoints": [{"x": x, "y": y}]})
            for k in range(1, 6) if move else []:
                mcdp.send("Input.dispatchTouchEvent", {"type": "touchMove", "touchPoints": [{"x": x, "y": y + move * k / 5}]}); mp.wait_for_timeout(20)
            mp.wait_for_timeout(int(hold * 1000))
            mcdp.send("Input.dispatchTouchEvent", {"type": "touchEnd", "touchPoints": []}); mp.wait_for_timeout(250)
        msel = lambda: mp.locator(".cell.selected").count()
        mp.keyboard.press("Escape"); mp.wait_for_timeout(200)
        mtouch(0, hold=0.8)
        check("touch: long-press selects the item and shows the selection bar", msel() == 1 and mp.locator(".selbar:not(.hidden)").count() == 1 and mp.locator(".lb").count() == 0)
        mtouch(1); check("touch: tapping another item while selecting adds it", msel() == 2)
        mtouch(1); check("touch: tapping a selected item removes it", msel() == 1)
        mtouch(0); check("touch: deselecting the last item leaves selection mode", msel() == 0 and mp.locator(".selbar:not(.hidden)").count() == 0)
        mtouch(2); check("touch: a plain tap opens the viewer", mp.locator(".lb").count() == 1)
        mp.keyboard.press("Escape"); mp.wait_for_timeout(300)
        mtouch(3, hold=0.1, move=-140); check("touch: starting a scroll on an item neither selects nor opens it", msel() == 0 and mp.locator(".lb").count() == 0)
        # Android Chrome sends no click after a long-press; simulate that and make sure the next tap still works
        mp.locator(".cell").nth(0).scroll_into_view_if_needed(); mp.locator(".cell").nth(1).scroll_into_view_if_needed(); mp.wait_for_timeout(150)
        mp.evaluate("""async () => {
          const c = document.querySelectorAll('.cell')[0], r = c.getBoundingClientRect();
          const o = {bubbles: true, cancelable: true, pointerType: 'touch', pointerId: 7, isPrimary: true, clientX: r.x + r.width / 2, clientY: r.y + r.height / 2};
          c.dispatchEvent(new PointerEvent('pointerdown', o)); await new Promise((r) => setTimeout(r, 650));
          c.dispatchEvent(new MouseEvent('contextmenu', {bubbles: true, cancelable: true})); c.dispatchEvent(new PointerEvent('pointerup', o));
        }"""); mp.wait_for_timeout(200)
        check("touch: long-press without a trailing click still selects", msel() == 1)
        def diag():  # what is under the tap point, and which cells are selected (shown when the check fails)
            bb = mp.locator(".cell").nth(1).bounding_box(); x, y = bb["x"] + bb["width"] / 2, bb["y"] + bb["height"] / 2
            hit = mp.evaluate("([x,y])=>{const e=document.elementFromPoint(x,y);return e?(e.className||e.tagName)+' in '+(e.closest('.cell')?'cell':(e.closest('[class]')||{}).className):null}", [x, y])
            sels = mp.evaluate("[...document.querySelectorAll('.cell')].map((c,i)=>c.classList.contains('selected')?i:-1).filter(i=>i>=0)")
            return f"selected cells {sels}, tap ({x:.0f},{y:.0f}) hits {hit}, lightbox={mp.locator('.lb').count()}, toasts={mp.locator('.toast').all_inner_texts()}"
        mtouch(1); check("touch: the tap after such a long-press is not swallowed", msel() == 2, diag())
        browser.close()

    check("no JavaScript errors during the run", not errs, "; ".join(errs[:5]))
    print()
    if fails:
        print(f"{len(fails)} FAILED: {fails}")
        sys.exit(1)
    print("all UI checks passed")


if __name__ == "__main__":
    if not PASS:
        sys.exit("set GALLERY_PASS")
    main()
