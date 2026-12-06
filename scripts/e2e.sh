#!/usr/bin/env bash
# End-to-end run against throw-away servers: builds the binary (frontend embedded), generates fixtures,
# starts the server on temp data dirs, runs smoke + API checks and the headless-browser UI checks.
#
#   scripts/e2e.sh                # Go server only (no AI)
#   E2E_AI=1 scripts/e2e.sh       # also start the AI service (AI_BACKEND=clip needs the models; AI_BACKEND=dummy does not)
#
# Needs: go, ffmpeg, vips, exiftool, python3 with httpx + Pillow (+ playwright and Chrome/Chromium for the UI part;
# set CHROME=/path/to/chrome, or SKIP_UI=1).
set -uo pipefail
cd "$(dirname "$0")/.."
export GOTOOLCHAIN=${GOTOOLCHAIN:-local}
PASS=e2e-pass-123
T=$(mktemp -d /tmp/gallery-e2e.XXXXXX)
PIDS=()
cleanup() { for p in "${PIDS[@]}"; do kill "$p" 2>/dev/null; done; wait 2>/dev/null; [ -n "${KEEP:-}" ] || rm -rf "$T"; }
trap cleanup EXIT

echo "== build"; CGO_ENABLED=0 go build -o "$T/gallery" ./cmd/gallery || exit 1
echo "== fixtures"; python3 scripts/make_fixtures.py "$T/media" || exit 1

start() {  # start <name> <port>  -> sets URL
  local name=$1 port=$2 data="$T/$1"; mkdir -p "$data"
  local ai_url=""
  if [ "${E2E_AI:-0}" = 1 ]; then
    local aport=$((port + 100)); ai_url="http://127.0.0.1:$aport"
    (cd ai && AI_TOKEN=e2e-token AI_DATA_ROOT="$data" AI_BACKEND="${AI_BACKEND:-clip}" exec python3 -m uvicorn app.main:app --host 127.0.0.1 --port "$aport" >"$T/$name-ai.log" 2>&1) &
    PIDS+=($!)
  fi
  GALLERY_ADDR=127.0.0.1:$port GALLERY_DATA="$data" GALLERY_ADMIN_PASS=$PASS GALLERY_AI_URL="$ai_url" GALLERY_AI_TOKEN=e2e-token \
    "$T/gallery" >"$T/$name.log" 2>&1 &
  PIDS+=($!)
  for _ in $(seq 60); do curl -fsS "http://127.0.0.1:$port/healthz" >/dev/null 2>&1 && return 0; sleep 0.5; done
  echo "server $name did not start:"; tail -20 "$T/$name.log"; exit 1
}
export GALLERY_USER=admin GALLERY_PASS=$PASS GALLERY_FIXTURES="$T/media"
RC=0

echo "== First run (no admin password configured: the site must offer to create the first account)"
GALLERY_ADMIN_PASS_SAVE=$PASS; PASS=""
start setupapi 18183; GALLERY_URL=http://127.0.0.1:18183 python3 scripts/setup_test.py 2>&1 | tee "$T/setup.out" | grep -E "FAIL|passed|Traceback|Error" ; [ "${PIPESTATUS[0]}" = 0 ] || RC=1
if [ -z "${SKIP_UI:-}" ]; then
  start setupui 18184; GALLERY_URL=http://127.0.0.1:18184 python3 scripts/setup_ui_test.py 2>&1 | tee "$T/setup_ui.out" | grep -E "FAIL|passed|Traceback|Error" ; [ "${PIPESTATUS[0]}" = 0 ] || RC=1
fi
PASS=$GALLERY_ADMIN_PASS_SAVE

echo "== API (smoke upload + behaviour checks)"
start api 18181; export GALLERY_URL=http://127.0.0.1:18181
python3 scripts/smoke_test.py "$T/media" | tail -22
python3 scripts/api_test.py 2>&1 | tee "$T/api.out" | grep -E "^FAIL|failures|Traceback|Error" ; [ "${PIPESTATUS[0]}" = 0 ] || RC=1
echo "   $(grep -c '^PASS' "$T/api.out") passed, $(grep -c '^FAIL' "$T/api.out") failed"

if [ -z "${SKIP_UI:-}" ]; then
  echo "== UI (headless browser, fresh library)"
  start ui 18182; export GALLERY_URL=http://127.0.0.1:18182
  python3 scripts/ui_test.py 2>&1 | tee "$T/ui.out" | grep -E "FAIL|checks passed|Traceback|Error" ; [ "${PIPESTATUS[0]}" = 0 ] || RC=1
  echo "   $(grep -c '^  ok' "$T/ui.out") ok, $(grep -c 'FAIL' "$T/ui.out") failed"
fi
[ $RC = 0 ] && echo "== ALL GOOD" || { echo "== FAILURES (logs kept in $T)"; KEEP=1; }
exit $RC
