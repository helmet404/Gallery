# Gallery — self-hosted photo & video library for Ubuntu

**Version 1.0.0**

**Gallery** is your own private photo and video library: fast, self-hosted, and yours alone. Upload anything, including camera RAW, HDR video and iPhone Live Photos. Browse it in a smooth timeline grid, edit it, and play it back as a slideshow, all without handing a single file to a cloud service.

A single Go binary handles the heavy lifting, and an optional on-device AI service tags your photos, finds faces and reads text in images, so you can search "dog on a beach" and get results. It installs on Ubuntu with one script, and a ready-made nginx template is included for HTTPS, large uploads and fast file serving, so it's quick to put behind your own domain.

A fast, single-binary photo/video gallery with albums, tags, editing, slideshows, batch actions and optional AI
(auto-tags, faces, OCR, semantic search).

```
 browser ──HTTP/SSE──▶  Go server (gatekeeper + workers)  ──▶  SQLite (WAL, FTS5) + files on disk
 (vanilla JS,           • streams uploads straight to disk      data/originals/aa/bb/<sha256>.<ext>
  no build step)        • libvips thumbnails, exiftool, ffmpeg  data/derived/…  (thumb, preview, web.mp4, …)
                        • job queue + worker pools                │
                        • auth, sessions, trash, SSE              ▼ localhost + token
                                                          Python FastAPI service (AI only)
                                                          CLIP tags/embeddings · faces · OCR
```

## What it does

| Area | Details |
|---|---|
| **Upload** | Drag & drop (files and folders), picker, paste. Raw streaming `PUT` straight to disk with SHA-256 de-duplication; parallel uploads; progress. JPG, PNG, TIFF, HEIC/HEIF, WebP, GIF, BMP, **camera RAW** (DNG, CR2/CR3, NEF, ARW, ORF, RW2, RAF, PEF and ~15 more), MP4, MOV, MKV, WebM, AVI and more. **Live Photos** (HEIC/JPG + MOV with the same name) are paired automatically. |
| **Library** | Justified grid grouped by month, infinite scroll, sort by date taken/added/name/size/rating, filters (photos, videos, favourites, Live, recent), full-text search (title, tags, filename, OCR text). Nested albums with manual drag-to-reorder. |
| **Viewer** | Lightbox with zoom/pan/pinch, swipe, keyboard, hold-to-play Live Photos, info panel (EXIF, map coordinates, tags, albums, faces, OCR text, similar photos). Videos play in-browser (H.264 web copy generated for HEVC/MKV/AVI/…, Range requests). **HDR videos** (PQ/HLG, BT.2020) are tone-mapped to SDR for the web copy, posters, thumbnails, filmstrip and edits; the original stays untouched. |
| **Editing** | Photos: crop (aspect lock), rotate/flip, brightness, contrast, saturation, exposure/gamma, sharpen, vignette, filters (B&W, noir, sepia, vivid, warm, cool, fade, vintage, dramatic, matte), live preview + exact server preview. Videos: trim with filmstrip, same filters, rotate/crop, mute. Save as a **copy** (original untouched) or replace. Metadata editor (title, description, rating, date, GPS). |
| **Batch** | Select with checkbox / shift-range / long-press / Ctrl-A, then: add to album, move, duplicate, delete (trash with restore), favourite, tag/untag, edit metadata (title templates `{n}`, `{nn}`, date shift), batch edit with filters, download as ZIP. |
| **Slideshow** | Of any selection or view: shuffle, repeat, per-photo duration, per-item override, videos in full or capped, transitions, captions, fullscreen. |
| **AI (optional)** | CLIP auto-tags, semantic search (“dog on a beach”), face detection + grouping into people, OCR. Separate process; the gallery works fine without it. |
| **Ops** | Multi-user (admin + users), bcrypt, session cookie, CSRF-safe origin checks, login throttling, live updates over SSE, trash auto-purge, nginx `X-Accel-Redirect` offload. |

## Quick start (development)

```bash
sudo apt install golang-go ffmpeg libvips-tools libimage-exiftool-perl libheif-plugin-libde265 libheif-plugin-x265
make run                       # http://127.0.0.1:4829 — the first visit asks you to create your account
# or, with live-reload of the frontend files:
make dev
```

Go ≥ 1.22 is required (`GOTOOLCHAIN=local` is set by the Makefile so nothing is downloaded at build time).

### With the AI service

```bash
cd ai
python3 -m venv venv && . venv/bin/activate && pip install -r requirements.txt
python scripts/download_models.py                     # CLIP, YuNet, SFace (~250 MB, once)
export AI_TOKEN=secret AI_DATA_ROOT=$PWD/../data      # AI_DATA_ROOT must equal the Go server's GALLERY_DATA
uvicorn app.main:app --host 127.0.0.1 --port 8001
# in another shell:
GALLERY_AI_URL=http://127.0.0.1:8001 GALLERY_AI_TOKEN=secret make run
```

Use `AI_BACKEND=dummy` to exercise the plumbing without models.

## Install on Ubuntu 22.04 / 24.04

```bash
sudo ./deploy/install.sh            # Go server + AI service, systemd units, generated secrets
sudo ./deploy/install.sh --no-ai    # without the Python service
./deploy/install.sh --dry-run       # show what it would do

# Confirm successful installation
/opt/gallery/bin/gallery -version

# To add it to your path, run
echo 'export PATH="$PATH:/opt/gallery/bin"' >> ~/.bashrc
source ~/.bashrc
# Or, symlink to /usr/local/bin/
sudo ln -s /opt/gallery/bin/gallery /usr/local/bin/gallery
```

The installer also pulls `libraw-bin` (RAW decoding fallback). Then put nginx in front for HTTPS (`deploy/nginx.conf`: no upload size cap, no request buffering, SSE passthrough,
optional file offload; restart nginx after the install, see *nginx file offload* below). Files: `/opt/gallery` (code), `/var/lib/gallery` (library + database), `/etc/gallery/*.env` (settings).
Logs: `journalctl -u gallery -u gallery-ai`.

### Open the web interface

Gallery listens on **http://127.0.0.1:4829** only, so right after the install nothing outside the server can reach it.
Pick how you want to get in:

| Situation | What to do |
|---|---|
| **On the server itself** | Browse to `http://127.0.0.1:4829`. |
| **From your own computer, no setup** (recommended for the first run) | Open an SSH tunnel: `ssh -L 4829:127.0.0.1:4829 you@your-server`, leave it running, and browse to `http://localhost:4829`. Chrome and Firefox accept the secure cookie on `localhost`; Safari does not, so set `GALLERY_SECURE_COOKIES=0` for the tunnel if you use it. |
| **From anywhere, on your own domain** (recommended for real use) | Put nginx in front for HTTPS, see below, then browse to `https://your.domain`. |
| **Same home network, no nginx** | In `/etc/gallery/gallery.env` set `GALLERY_ADDR=0.0.0.0:4829` **and** `GALLERY_SECURE_COOKIES=0`, then `sudo systemctl restart gallery` and open the port (`sudo ufw allow from 192.168.0.0/16 to any port 4829 proto tcp` if you use ufw). Browse to `http://SERVER-IP:4829`. This is plain HTTP: keep it off the internet. |

**First run: create your account.** There is no default username or password. On a fresh install the site opens on a
**Create account** screen: choose a username and a password (at least 8 characters, typed twice) and you are signed in as
the administrator. Further users can be added later from the settings page. Do this **straight away, before you expose the
server**: until the first account exists, whoever opens the site first becomes the administrator. (Servers that already have
users — upgrades, restored libraries — show the normal sign-in page.)

**HTTPS on your own domain** (replace `gallery.example.com`; add both names, e.g. with and without `www.`, if you want both):

```bash
# DNS: point an A/AAAA record for the name(s) at this server; ports 80 and 443 must be open
sudo apt install nginx certbot
sudo systemctl stop nginx
sudo certbot certonly --standalone -d gallery.example.com          # add -d www.gallery.example.com for a second name
sudo cp deploy/nginx.conf /etc/nginx/sites-available/gallery       # run from the unzipped project folder
sudo sed -i 's/gallery.example.com/YOUR.DOMAIN/g' /etc/nginx/sites-available/gallery
#   second name: first change the server_name line, e.g.
#   sudo sed -i 's/server_name gallery.example.com;/server_name YOUR.DOMAIN www.YOUR.DOMAIN;/' /etc/nginx/sites-available/gallery
sudo ln -s /etc/nginx/sites-available/gallery /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl start nginx
```

The certificate is requested *before* the site is enabled because nginx refuses to load a config whose certificate files
do not exist yet. Renewal is automatic (`sudo certbot renew --dry-run` tests it). The template proxies to `127.0.0.1:4829`; if
you change `GALLERY_ADDR`, change the `upstream` line in the nginx config to match.

**Forgot your password?** Reset it from the server (it works while the service runs, and signs that user out everywhere):

```bash
echo 'a-new-password' | sudo -u gallery env GALLERY_DATA=/var/lib/gallery /opt/gallery/bin/gallery -reset-password YOUR_USERNAME
```

## Upgrade

Upgrading is re-running the installer from the new release. It rebuilds the binary, refreshes the AI code, **keeps your
existing `/etc/gallery/*.env` files and the library untouched**, and restarts the services. Database changes are applied
automatically on first start (a `PRAGMA user_version` migration), and they only go forward — so take the backup first.

```bash
# 1. back up (safe while running)
sudo -u gallery sqlite3 /var/lib/gallery/gallery.db ".backup /var/lib/gallery/gallery-pre-upgrade.db"
#    originals/ is never modified by an upgrade; copy it too if you keep no other backup

# 2. get the new release and install it
unzip gallery-project.zip -d gallery-new && cd gallery-new/gallery
sudo ./deploy/install.sh            # or --no-ai if you run without the AI service

# 3. check
/opt/gallery/bin/gallery -version
systemctl status gallery gallery-ai
curl http://127.0.0.1:4829/healthz  # ok
```

- **nginx:** the installer does not touch your live nginx config. If the release notes mention a change to `deploy/nginx.conf`,
  diff it against `/etc/nginx/sites-available/gallery` and merge by hand (keep your domain and certificate paths), then
  `sudo nginx -t && sudo systemctl reload nginx`.
- **New settings:** new options appear in `deploy/gallery.env.example`; add any you want to `/etc/gallery/gallery.env` and
  `sudo systemctl restart gallery`.
- **Roll back:** stop the service, restore the pre-upgrade database copy over `/var/lib/gallery/gallery.db` (delete any
  `gallery.db-wal` / `-shm` beside it), install the previous release the same way, and start the service.
- **Port and accounts:** your existing `/etc/gallery/gallery.env` is kept, so an install made before the port change keeps
  listening on its old port (8080) and keeps its users; nothing breaks. To move to 4829, change `GALLERY_ADDR` in that file
  and the `upstream` line in your nginx config, then restart gallery and reload nginx.
- You can delete the extracted folder afterwards; nothing runs from it.

## Uninstall

This removes the program and its settings. Step 4 **permanently deletes your photos and database**, so copy
`/var/lib/gallery/originals` (and `gallery.db`) somewhere safe first if you want to keep them.

```bash
# 1. stop and remove the services
sudo systemctl disable --now gallery gallery-ai
sudo rm /etc/systemd/system/gallery.service /etc/systemd/system/gallery-ai.service
sudo systemctl daemon-reload

# 2. remove the program, the settings (passwords/tokens) and the AI models
sudo rm -rf /opt/gallery /etc/gallery /var/lib/gallery-ai

# 3. remove the nginx site and its certificate (skip if you never set nginx up)
sudo rm -f /etc/nginx/sites-enabled/gallery /etc/nginx/sites-available/gallery
sudo nginx -t && sudo systemctl reload nginx
sudo certbot delete --cert-name gallery.example.com

# 4. OPTIONAL, IRREVERSIBLE: delete the library (database, originals, thumbnails)
sudo rm -rf /var/lib/gallery

# 5. remove the service user (skip the first line if nginx is not installed)
sudo gpasswd -d www-data gallery
sudo userdel gallery
```

- Also delete the DNS records for your domain, and the `PATH` line in `~/.bashrc` / the `/usr/local/bin/gallery` symlink if you added them.
- The installer's packages (ffmpeg, libvips-tools, exiftool, libraw-bin, the HEIC plugins and, with AI, tesseract and Python) are
  left in place because other software may use them. Remove them with `apt remove` + `apt autoremove` only if you are sure.

## Configuration (environment variables)

| Variable | Default | Meaning |
|---|---|---|
| `GALLERY_ADDR` | `127.0.0.1:4829` | Listen address (4829 rather than the very common 8080, so it is unlikely to clash with other apps) |
| `GALLERY_DATA` | `./data` | Library directory (database, originals, derived files) |
| `GALLERY_ADMIN_USER` / `_PASS` | *(empty)* | **Optional.** Leave empty and the first visit to the site asks you to create your account. Set both only for unattended installs: they create that first admin at the first start (ignored once any user exists) |
| `GALLERY_SECURE_COOKIES` | `false` | Set `1` behind HTTPS |
| `GALLERY_MAX_UPLOAD_GB` | `20` | Per-file upload limit |
| `GALLERY_WORKERS` / `_VIDEO_WORKERS` / `_AI_WORKERS` | CPUs (2–8) / 1 / 1 | Worker pools for thumbnails & ingest / transcodes & edits / AI calls |
| `GALLERY_THUMB_SIZE` / `_PREVIEW_SIZE` | `640` / `2048` | Longest edge of derived images |
| `GALLERY_VIDEO_CRF` / `_VIDEO_PRESET` / `_MAX_WEB_HEIGHT` | `23` / `veryfast` / `1080` | Web-copy transcode quality |
| `GALLERY_TRASH_DAYS` | `30` | Days before trashed items are purged |
| `GALLERY_AI_URL` / `_AI_TOKEN` | *(empty = AI off)* | Address and shared secret of the AI service |
| `GALLERY_FACE_THRESHOLD` | `0.42` | Cosine similarity to join a face to an existing person |
| `GALLERY_SEMANTIC_MIN` | `0.24` | Minimum CLIP similarity for semantic-search hits (tune to taste) |
| `GALLERY_ACCEL_PREFIX` | *(empty)* | e.g. `/_protected` to let nginx send files via `X-Accel-Redirect` (see *nginx file offload*) |
| `GALLERY_WEB_DIR` | *(embedded)* | Serve the frontend from a directory instead of the embedded copy (development) |
| `GALLERY_FFMPEG`, `_FFPROBE`, `_VIPS`, `_VIPSHEADER`, `_EXIFTOOL`, `_DCRAW_EMU` | on `PATH` | Tool locations (`dcraw_emu` comes from `libraw-bin`; optional, see RAW below) |

AI service: `AI_TOKEN`, `AI_DATA_ROOT`, `AI_MODEL_DIR`, `AI_BACKEND` (`clip`/`dummy`), `AI_FACES`, `AI_OCR`, `AI_OCR_LANGS`,
`AI_CONCURRENCY`, `AI_TAG_TOP_K`, `AI_TAG_MIN_PROB`, `AI_TAG_MIN_COS`, `AI_FACE_MIN_SCORE`, `AI_FACE_MIN_PX`, `AI_VOCAB`.

## Camera RAW, HDR video and nginx file offload

**Camera RAW.** Originals are stored untouched; what you see is derived:

1. The largest JPEG embedded in the RAW (exiftool) is used when it is big enough for the lightbox (at least ~90 % of
   `min(GALLERY_PREVIEW_SIZE, half the sensor's long edge)`). It is the camera's own rendering and takes milliseconds.
2. Otherwise a real decode through LibRaw (`dcraw_emu`, package `libraw-bin`): half-size for previews, full-size for edit exports.
3. Otherwise the small embedded preview; if there is nothing at all, the item is marked **failed** with a readable reason.

Orientation is worked out from the RAW's tag and the preview's shape (cameras disagree on whether the preview is already rotated).
Edits of RAW files are always saved as a **copy** (JPEG/PNG/WebP), never over the RAW. Downloading a RAW with “strip all metadata”
is refused (a RAW cannot be rewritten without damaging it); the other download modes work.

**HDR video.** PQ (SMPTE 2084) and HLG (ARIB STD-B67) sources are detected with ffprobe and tone-mapped (zscale → Hable, BT.2020 → BT.709)
*before* any other filter, so web copies, posters, thumbnails, the filmstrip, editor frames and re-encoded edits all look right instead of
grey and washed out. This needs an ffmpeg built with `libzimg` (Ubuntu's is); without it the server logs `hdr-tonemap=no` and falls back to
a plain conversion. Not handled: Dolby Vision profile 5 (not backwards compatible), HDR *photos* (HEIC/AVIF gain maps, HDR PQ stills).

**nginx file offload.** With `GALLERY_ACCEL_PREFIX=/_protected`, Go still authenticates every request but answers with an
`X-Accel-Redirect` header and nginx streams the file (sendfile, Range, caching) from an `internal` location (`deploy/nginx.conf`).
Requirements, all handled by `deploy/install.sh`:

- nginx must be able to *read* the library: the service runs with `UMask=0027` (files `0640`, dirs `0750`) and `www-data` is added to the
  `gallery` group. **Restart nginx after the install** so it picks up the group.
- `proxy_set_header Host $http_host;` (keeps a non-default port; the app compares `Origin` with `Host` on every write).
- The `alias` in the `internal` location must be the data directory; the prefix in the env file must match the `location`.
- `X-Real-IP` is only trusted from loopback/private peers (login throttling would otherwise be spoofable).

## How the pieces fit

- **Go server** (`cmd/gallery`, `internal/`): `server` (HTTP API, ingest, jobs, SSE), `store` (SQLite schema/queries),
  `media` (probing, EXIF, derivatives, edit recipes → ffmpeg/vips commands), `ai` (client for the Python service), `config`.
  Uploads are hashed while they stream to a temp file and then moved into content-addressed storage; thumbnails/previews
  are made by libvips (metadata stripped from every derived file); videos get a poster, filmstrip and an H.264 web copy.
  Originals are never modified; edits produce new items linked to their source.
- **AI service** (`ai/`): FastAPI, internal only. One call, `POST /v1/analyze`, returns tags, a CLIP embedding, faces
  (with embeddings) and OCR text for a preview image; `POST /v1/embed/text` embeds search queries. It reads previews
  read-only from the shared data directory and never writes to the library. Go keeps the vectors and does the
  similarity search (brute-force cosine — fine to ~100k items).
- **Frontend** (`web/static`): plain ES modules, no build step, embedded into the binary with `go:embed`.

API overview: `GET /api/media`, `GET/PATCH /api/media/{id}`, `PUT /api/upload`, `POST /api/batch`, `POST /api/media/{id}/edit`,
`GET /api/search?q=&mode=text|semantic`, `/api/albums`, `/api/tags`, `/api/people`, `GET /api/events` (SSE),
`GET /media/{id}/{thumb|preview|original|web|poster|live|filmstrip}`. Everything requires a session except `/healthz` and login.

## Security notes

- Uploads are checked by extension *and* content sniffing (scripts, HTML, executables, archives, PDFs are refused);
  stored names are content hashes, never user-supplied paths.
- ffmpeg/ffprobe run with `-protocol_whitelist file`; libvips with untrusted-loader blocking; external tools are run
  via argument lists (no shell) under cancellable contexts. Edit recipes are validated against allow-lists — user input never reaches a filter string.
- Metadata stripping on download/export **fails closed**: the result is re-read and refused (HTTP 422) if GPS data is still present, and the ZIP export leaves such files out and lists them in `NOT-EXPORTED.txt` rather than shipping an unstripped original.
- State-changing requests are same-origin checked; cookies are `HttpOnly`/`SameSite`; strict CSP; login throttling.
- The AI service listens on localhost only and requires `X-Internal-Token`.
- There is no default account: the first account is created in the browser on first run (or from `GALLERY_ADMIN_PASS` for unattended installs), and that screen disappears for good once a user exists. Create it before exposing the server.
- The library is **shared by all users** (no per-user privacy between accounts). Run behind HTTPS if exposed.

## Backups

The library is the `GALLERY_DATA` directory: `sqlite3 gallery.db ".backup /backup/gallery.db"` (safe while running) plus a copy of
`originals/`. `derived/` (thumbnails, previews, web copies) is a cache, but there is no one-click rebuild yet, so include it in backups. SQLite is deliberate (one file, no service to run); the store
layer is isolated in `internal/store` if you ever need to move to PostgreSQL.

## Tests

```bash
make check      # gofmt, go vet, Go unit tests (12), AI service tests
make e2e        # throw-away servers: 14 + 9 first-run (create-account) checks, then ~25 fixtures, 82 API checks, 54 headless-browser UI checks
sudo make nginx-e2e   # real nginx + Go as different OS users: 23 checks of the X-Accel-Redirect offload
```

`scripts/make_fixtures.py` generates the media (HDR PQ/HLG clips with ffmpeg, a Live Photo pair, odd containers, …). The camera RAW
fixtures are downloaded (one real full-size Nikon D3S NEF, plus tiny ExifTool test files: a Panasonic RW2 with a small embedded JPEG and a
Canon CR2 with no image data), so that step needs network access; offline, the RAW section of the API test reports itself as skipped. The UI tests drive real Chrome through the DevTools protocol: file drops use
`Input.dispatchDragEvent` with real paths (files, folders, mixed with RAW), and touch uses `Input.dispatchTouchEvent`.

## Honest limitations

- Verified in a Linux sandbox with the tests above, **not** on a fresh Ubuntu machine with systemd: `install.sh` was syntax-checked and
  dry-run only, the unit files were checked with `systemd-analyze verify`, and `nginx.conf` with `nginx -t`.
- Now tested for real: camera RAW (one real Nikon NEF, plus rotated, no-preview and GPS variants of it that exercise orientation, the LibRaw fallback and metadata stripping; tiny RW2/CR2 test files that must either use their small preview or fail with a clear message),
  nginx `X-Accel-Redirect` against a live nginx, HDR PQ/HLG tone-mapping, drag-and-drop (files, folders, mixed) and touch long-press selection.
- Still **not** exercised: RAW files from any other camera (only that one Nikon NEF is a real full-size file; support for the rest of the list rests on
  exiftool/LibRaw, not on my tests), real iPhone / Dolby Vision HDR footage (the HDR clips are synthesised with ffmpeg), real touch hardware
  (the tests inject touch events into desktop Chrome with a phone viewport), Safari/Firefox, very large libraries (>100k items).
- HEIC/HEIF decoding depends on the libheif plugins your distro ships; HEVC-in-HEIC needs `libheif-plugin-libde265`.
- AI tags come from a fixed vocabulary (`ai/app/vocab.txt`, editable); the semantic-search floor (`GALLERY_SEMANTIC_MIN`) is a heuristic.
- No Docker image is provided (it would be untested here).

## License

MIT — see [LICENSE](LICENSE). The gallery calls ffmpeg, libvips, exiftool and LibRaw (`dcraw_emu`) as separate programs installed
from your distro; they keep their own licenses. Go dependencies (e.g. `modernc.org/sqlite`) and the AI service's Python packages and
models are under their own licenses too — check them before redistributing a bundle.
