#!/usr/bin/env bash
# Installs Gallery on Ubuntu 22.04 / 24.04 (needs root).
#
#   sudo ./deploy/install.sh              # Go API + AI service
#   sudo ./deploy/install.sh --no-ai      # without the Python AI service
#   sudo ./deploy/install.sh --dry-run    # print what would be done
#
# Result: /opt/gallery (binary, AI code + venv), /var/lib/gallery (library), /etc/gallery (settings), systemd units.
set -euo pipefail

AI=1; DRY=0
for a in "$@"; do
  case "$a" in
    --no-ai) AI=0 ;;
    --dry-run) DRY=1 ;;
    -h|--help) sed -n 2,9p "$0"; exit 0 ;;
    *) echo "unknown option: $a" >&2; exit 2 ;;
  esac
done

SRC="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
run() { if [ "$DRY" = 1 ]; then echo "+ $*"; else eval "$@"; fi; }
[ "$DRY" = 1 ] || [ "$(id -u)" = 0 ] || { echo "run as root (sudo)" >&2; exit 1; }

echo "==> packages"
PKGS="ffmpeg libvips-tools libimage-exiftool-perl libraw-bin libheif-plugin-libde265 libheif-plugin-aomdec libheif-plugin-x265 golang-go ca-certificates openssl"
[ "$AI" = 1 ] && PKGS="$PKGS python3 python3-venv python3-pip tesseract-ocr"
run "apt-get update -y"
# libheif plugin packages only exist on newer Ubuntu releases; fall back to what the distro offers
run "apt-get install -y $PKGS || apt-get install -y ffmpeg libvips-tools libimage-exiftool-perl libraw-bin libheif1 golang-go ca-certificates openssl $([ "$AI" = 1 ] && echo 'python3 python3-venv python3-pip tesseract-ocr')"

echo "==> user and directories"
run "id gallery >/dev/null 2>&1 || useradd --system --home /var/lib/gallery --shell /usr/sbin/nologin gallery"
run "install -d -o gallery -g gallery -m 0750 /var/lib/gallery /opt/gallery /opt/gallery/bin"
run "install -d -o root -g gallery -m 0750 /etc/gallery"

# nginx serves originals/derived files itself (X-Accel-Redirect), so its user must be able to read the library
if [ "$DRY" = 1 ] || { getent group gallery >/dev/null 2>&1 && id www-data >/dev/null 2>&1; }; then
  run "usermod -aG gallery www-data"
fi

echo "==> build the Go server (frontend is embedded in the binary)"
GO_MIN=22
GO_VER=$(go env GOVERSION 2>/dev/null | sed -E 's/^go1\.([0-9]+).*/\1/' || echo 0)
if [ "$DRY" = 0 ] && [ "${GO_VER:-0}" -lt "$GO_MIN" ]; then echo "Go 1.${GO_MIN}+ is required (found go1.${GO_VER}); install it from https://go.dev/dl/" >&2; exit 1; fi
run "cd '$SRC' && GOTOOLCHAIN=local CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /opt/gallery/bin/gallery ./cmd/gallery"

TOKEN=$(openssl rand -hex 24 2>/dev/null || echo "dry-run-token")

echo "==> settings"
if [ ! -f /etc/gallery/gallery.env ]; then
  run "install -m 0640 -o root -g gallery '$SRC/deploy/gallery.env.example' /etc/gallery/gallery.env"
  run "sed -i 's|^GALLERY_AI_TOKEN=.*|GALLERY_AI_TOKEN=$TOKEN|' /etc/gallery/gallery.env"
  [ "$AI" = 1 ] || run "sed -i 's|^GALLERY_AI_URL=.*|GALLERY_AI_URL=|' /etc/gallery/gallery.env"
else
  echo "   /etc/gallery/gallery.env exists, left unchanged"
  TOKEN=$(grep -E '^GALLERY_AI_TOKEN=' /etc/gallery/gallery.env | cut -d= -f2- || echo "$TOKEN")
fi

if [ "$AI" = 1 ]; then
  echo "==> AI service (Python venv + models)"
  run "install -d -o gallery -g gallery /opt/gallery/ai"
  run "cp -r '$SRC/ai/app' '$SRC/ai/scripts' '$SRC/ai/requirements.txt' /opt/gallery/ai/"
  run "python3 -m venv /opt/gallery/ai/venv"
  run "/opt/gallery/ai/venv/bin/pip install --no-cache-dir -r /opt/gallery/ai/requirements.txt"
  if [ ! -f /etc/gallery/gallery-ai.env ]; then
    run "install -m 0640 -o root -g gallery '$SRC/deploy/gallery-ai.env.example' /etc/gallery/gallery-ai.env"
    run "sed -i 's|^AI_TOKEN=.*|AI_TOKEN=$TOKEN|' /etc/gallery/gallery-ai.env"
  fi
  run "chown -R root:gallery /opt/gallery/ai && chmod -R g+rX /opt/gallery/ai"
  run "install -d -o gallery -g gallery /var/lib/gallery-ai/models"
  run "runuser -u gallery -- env AI_MODEL_DIR=/var/lib/gallery-ai/models /opt/gallery/ai/venv/bin/python /opt/gallery/ai/scripts/download_models.py"
  run "install -m 0644 '$SRC/deploy/gallery-ai.service' /etc/systemd/system/gallery-ai.service"
fi

echo "==> services"
run "install -m 0644 '$SRC/deploy/gallery.service' /etc/systemd/system/gallery.service"
run "systemctl daemon-reload"
# enable + restart (not just --now) so that re-running the installer to upgrade actually loads the new binary
[ "$AI" = 1 ] && run "systemctl enable gallery-ai.service && systemctl restart gallery-ai.service"
run "systemctl enable gallery.service && systemctl restart gallery.service"

cat <<MSG

Done. Gallery listens on http://127.0.0.1:4829 (only this machine).
  first run: open the site and create your account (there is no default login). Do this straight away, before exposing the
             server: whoever opens it first creates the administrator. Remote access: see README -> "Open the web interface".
  logs:    journalctl -u gallery -f        status: systemctl status gallery gallery-ai
  public:  put nginx in front for HTTPS — see deploy/nginx.conf (then keep GALLERY_SECURE_COOKIES=1)
  offload: to let nginx send the files, set GALLERY_ACCEL_PREFIX=/_protected in /etc/gallery/gallery.env, then restart gallery AND nginx
           (nginx must restart once to pick up its new membership of the 'gallery' group)
  backup:  stop the service or use 'sqlite3 /var/lib/gallery/gallery.db ".backup /backup/gallery.db"', then copy /var/lib/gallery/originals
MSG
