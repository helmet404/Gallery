#!/usr/bin/env bash
# Live test of the nginx X-Accel-Redirect offload. Needs root (it creates a throw-away OS user so that the
# Go server and nginx run as DIFFERENT users, exactly like a real install) and nginx installed.
#
#   sudo scripts/nginx_e2e.sh [fixtures-dir]       # fixtures: python3 scripts/make_fixtures.py /tmp/media
#
# It takes deploy/nginx.conf, turns the TLS server block into plain HTTP on a test port and points the
# internal alias at a temp data dir, so what is tested is the shipped config.
set -uo pipefail
cd "$(dirname "$0")/.."
[ "$(id -u)" = 0 ] || { echo "run as root (sudo)"; exit 1; }
command -v nginx >/dev/null || { echo "nginx is not installed"; exit 1; }
export GOTOOLCHAIN=${GOTOOLCHAIN:-local}
FIX=${1:-/tmp/media}; [ -d "$FIX" ] || { python3 scripts/make_fixtures.py "$FIX" || exit 1; }
T=$(mktemp -d /tmp/gallery-nginx.XXXXXX); chmod 755 "$T"
DATA=$T/data; BODY=$T/body; mkdir -p "$DATA" "$BODY" "$T/proxy"
U=galtest; id $U >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin $U
chown $U:$U "$DATA"; chmod 0750 "$DATA"          # same mode install.sh uses for /var/lib/gallery
usermod -aG $U www-data                           # install.sh: nginx joins the service group (before nginx starts)
cleanup() { pkill -f "$T/gallery" 2>/dev/null; gpasswd -d www-data $U >/dev/null 2>&1; [ -f "$T/nginx.pid" ] && kill "$(cat "$T/nginx.pid")" 2>/dev/null; kill "$GO" 2>/dev/null; wait 2>/dev/null; rm -rf "$T"; }
trap cleanup EXIT

CGO_ENABLED=0 go build -o "$T/gallery" ./cmd/gallery || exit 1; chmod 755 "$T/gallery"
python3 - "$T" "$DATA" <<'PY'
import re, sys
t, data = sys.argv[1:3]
s = open("deploy/nginx.conf").read()
up = re.search(r"upstream gallery \{[^}]*\}", s).group(0).replace("127.0.0.1:4829", "127.0.0.1:18301")
body = "server {" + s.split("server {")[2]
body = body.replace("listen 443 ssl http2;", "listen 127.0.0.1:18300;")
body = re.sub(r"\s*ssl_certificate(_key)?\s+[^;]+;", "", body).replace("alias /var/lib/gallery/;", f"alias {data}/;")
open(f"{t}/site.conf", "w").write(up + "\n" + body)
open(f"{t}/main.conf", "w").write(f"user www-data;\npid {t}/nginx.pid;\nerror_log {t}/err.log info;\nevents{{}}\nhttp{{ access_log {t}/acc.log; client_body_temp_path {t}/body; proxy_temp_path {t}/proxy; include {t}/site.conf; }}\n")
PY
nginx -t -c "$T/main.conf" 2>&1 | tail -1
(cd "$T" && runuser -u $U -- sh -c 'umask 027; exec env "$@"' sh GALLERY_ADDR=127.0.0.1:18301 GALLERY_DATA="$DATA" GALLERY_ADMIN_PASS=live-pass-1 GALLERY_ACCEL_PREFIX=/_protected "$T/gallery" >"$T/go.log" 2>&1) &
GO=$!
nginx -c "$T/main.conf"
for _ in $(seq 40); do curl -fsS http://127.0.0.1:18300/healthz >/dev/null 2>&1 && break; sleep 0.5; done
GALLERY_URL=http://127.0.0.1:18300 GALLERY_PASS=live-pass-1 NGINX_BODY_TMP="$BODY" GALLERY_DATA_DIR="$DATA" python3 scripts/nginx_test.py "$FIX"
RC=$?
[ $RC = 0 ] || { echo "--- nginx error log"; tail -15 "$T/err.log"; echo "--- go log"; tail -10 "$T/go.log"; }
exit $RC
