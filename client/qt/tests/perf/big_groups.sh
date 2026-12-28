#!/usr/bin/env bash
# 万级节点下代理页的 CPU 与 GUI 卡顿 (#136): mock 加一个 BIG (默认 10388) 成员的组 (也进 GLOBAL), 客户端离屏开在 代理 页,
# 每个场景 SECS 秒, 用 HX_PXY_FRAME_LOG 的 gui 行 (4 ms 定时器迟到 >20 ms) 量 GUI 线程卡顿, /proc 量 CPU。
#   idle          窗口在 代理 页, 没有更新
#   churn         16 路并发 POST /proxies/{name}/delay; mock 每次都推一份完整 groups, 和 hx-pxyd 的 ProxyDelay 一样
#   hidden-churn  同上, 窗口隐藏 (--hidden, 只在托盘; 离屏没有托盘, 由 HX_PXY_PERF_HIDE_MS 在启动后隐藏)
#   hidden-idle   窗口隐藏, 没有测速 (#145: 只有每秒的 traffic 与连接在动)
# FRAMES=0 不开帧日志 (它的 4 ms 定时器本身占一点 CPU, 量接近 0 的空闲时关掉)
# 用法: big_groups.sh <hx-pxy-client> [场景...]; 结果每行一个场景, 也写进 $OUT/results.txt
set -euo pipefail
BIN=$(realpath "$1"); shift
SCENARIOS=("$@")
[ $# -eq 0 ] && SCENARIOS=(idle churn hidden-churn hidden-idle)
HERE=$(cd "$(dirname "$0")" && pwd)
BIG=${BIG:-10388} SECS=${SECS:-20} WARM=${WARM:-10} PORT=${PORT:-19391} FRAMES=${FRAMES:-1}
OUT=${OUT:-$(mktemp -d)}
mkdir -p "$OUT"
MOCK="$OUT/mock"
[ -x "$MOCK" ] || (cd "$HERE/../.." && go build -o "$MOCK" ./mock)
: > "$OUT/results.txt"

run() {
    local sc=$1 dir="$OUT/$1"
    mkdir -p "$dir/home/.config" "$dir/run"
    chmod 700 "$dir/run"
    "$MOCK" -addr "127.0.0.1:$PORT" -token-file "$dir/token" -big-group "$BIG" -connections 50 > "$dir/mock.log" 2>&1 &
    local mp=$!
    for _ in $(seq 100); do [ -s "$dir/token" ] && break; sleep 0.1; done
    local args=(--page 1 --replace) hide=0 frames=""
    [[ $sc == hidden* ]] && args=(--hidden --replace) hide=500
    [ "$FRAMES" = 1 ] && frames="$dir/frames.log"
    : > "$dir/frames.log"
    HOME="$dir/home" XDG_CONFIG_HOME="$dir/home/.config" XDG_RUNTIME_DIR="$dir/run" \
        QT_QPA_PLATFORM=offscreen QT_QUICK_BACKEND=software \
        HX_PXY_URL="http://127.0.0.1:$PORT" HX_PXY_CLIENT_TOKEN_FILE="$dir/token" \
        HX_PXY_EXIT_IP_URL="http://127.0.0.1:$PORT/mock/geoip" HX_PXY_FRAME_LOG="$frames" HX_PXY_PERF_HIDE_MS="$hide" \
        "$BIN" "${args[@]}" > "$dir/client.log" 2>&1 &
    local cp=$!
    sleep "$WARM"
    local t0 l0 hp=""
    t0=$(awk '{print $14+$15}' "/proc/$cp/stat")
    l0=$(wc -l < "$dir/frames.log")
    if [[ $sc == *churn ]]; then
        python3 "$HERE/delay_churn.py" "$PORT" "$dir/token" "$SECS" "$BIG" > "$dir/churn.log" 2>&1 &
        hp=$!
    fi
    sleep "$SECS"
    local t1 hz
    t1=$(awk '{print $14+$15}' "/proc/$cp/stat")
    hz=$(getconf CLK_TCK)
    [ -n "$hp" ] && wait "$hp"
    tail -n +"$((l0 + 1))" "$dir/frames.log" > "$dir/window.log"
    awk -v sc="$sc" -v cpu="$(( (t1 - t0) * 100 / hz / SECS ))" -v secs="$SECS" -v req="$(tail -n1 "$dir/churn.log" 2>/dev/null | awk '{print $2}')" '
        $2 == "gui" { n++; s += $3; if ($3 > m) m = $3 }
        END { printf "%-13s cpu=%3d%%  guiStalls=%4d  stalledMs/s=%4d  worstStallMs=%5d  delayRequests=%s\n", sc, cpu, n, s / secs, m, (req == "" ? "-" : req) }
    ' "$dir/window.log" | tee -a "$OUT/results.txt"
    kill "$cp" "$mp" 2>/dev/null || true
    wait "$cp" "$mp" 2>/dev/null || true
}

for sc in "${SCENARIOS[@]}"; do run "$sc"; done
echo "logs: $OUT"
