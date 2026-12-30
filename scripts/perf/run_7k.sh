#!/usr/bin/env bash
# One end-to-end round on the 7000-node fixture (#193): daemon phases, then the Qt client on 代理.
# usage: run_7k.sh <label> <app dir: an extracted AppImage (squashfs-root) or a dir with usr/bin/{hx-pxyd,mihomo}> <work root>
# Results: one JSON line per part in <work root>/results.jsonl. Uses ports 19601 (daemon) and 30001-30008 (upstream).
set -euo pipefail
LABEL=$1 APP=$(realpath "$2") ROOT=$3
HERE=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$ROOT"
if ! pgrep -f "mihomo -d $ROOT/upstream" >/dev/null; then
    python3 "$HERE/upstream.py" "$ROOT/upstream"
    setsid "$APP/usr/bin/mihomo" -d "$ROOT/upstream" > "$ROOT/upstream.log" 2>&1 &
    sleep 1
fi
CLIENT="$APP/AppRun"
[ -x "$CLIENT" ] || CLIENT="$APP/usr/bin/hx-pxy-client"
python3 "$HERE/e2e_daemon.py" "$APP/usr/bin/hx-pxyd" "$ROOT/$LABEL" 19601 "$LABEL"
python3 "$HERE/e2e_qt.py" "$APP/usr/bin/hx-pxyd" "$CLIENT" "$ROOT/$LABEL" 19601 "$LABEL"
