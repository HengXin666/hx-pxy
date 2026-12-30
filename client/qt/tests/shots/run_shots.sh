#!/usr/bin/env bash
# 界面检查截图: 起 mock (默认 7000 成员的大组, 也进 GLOBAL; -fleet 长成机主的 17 个组), 用 xvfb-run 把客户端每页每个弹窗深浅各截一张,
# SHOTS_EXTRA 再截额外的页 (逗号分隔, 前缀 x-)。CI 每个 PR 都跑, 产物 client-qt-shots。
# 用法: run_shots.sh <hx-pxy-client> [输出目录]; BIG=0 不加大组, PORT 换端口
set -euo pipefail
BIN=$(realpath "$1")
OUT=$(realpath -m "${2:-shots}")
HERE=$(cd "$(dirname "$0")" && pwd)
BIG=${BIG:-7000} PORT=${PORT:-19392} SHOTS_EXTRA=${SHOTS_EXTRA:-}
WORK=$(mktemp -d)
mkdir -p "$OUT" "$WORK/home/.config" "$WORK/run"
chmod 700 "$WORK/run"
MOCK="$WORK/mock"
(cd "$HERE/../.." && go build -o "$MOCK" ./mock)

big=()
[ "$BIG" -gt 0 ] && big=(-big-group "$BIG")
"$MOCK" -addr "127.0.0.1:$PORT" -token-file "$WORK/token" -fleet "${big[@]}" > "$OUT/mock.log" 2>&1 &
mp=$!
trap 'kill $mp 2>/dev/null || true; rm -rf "$WORK"' EXIT
for _ in $(seq 100); do [ -s "$WORK/token" ] && break; sleep 0.1; done

shoot() {
    HOME="$WORK/home" XDG_CONFIG_HOME="$WORK/home/.config" XDG_RUNTIME_DIR="$WORK/run" QT_QPA_PLATFORM=xcb \
        HX_PXY_URL="http://127.0.0.1:$PORT" HX_PXY_CLIENT_TOKEN_FILE="$WORK/token" \
        HX_PXY_EXIT_IP_URL="http://127.0.0.1:$PORT/mock/geoip" \
        xvfb-run -a -s "-screen 0 1600x1000x24" "$BIN" --replace --screenshot-dir "$OUT" "$@"
}
shoot --screenshot-all > "$OUT/client.log" 2>&1
[ -n "$SHOTS_EXTRA" ] && shoot --screenshot-pages "$SHOTS_EXTRA" --screenshot-prefix x- >> "$OUT/client.log" 2>&1
ls "$OUT"/*.png | wc -l | xargs echo "shots:"
