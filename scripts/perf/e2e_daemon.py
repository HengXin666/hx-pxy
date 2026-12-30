"""End-to-end daemon timings for 7000 nodes (#169 lane u1).

usage: e2e_daemon.py <hx-pxyd> <workdir> <port> <label>
Needs the upstream Mihomo (upstream.py) running and gen_sub.py next to this file; Mihomo is
$E2E_MIHOMO or the mihomo next to <hx-pxyd> (an extracted AppImage's usr/bin).
Prints one JSON line of results and appends it to <workdir>/../results.jsonl.
Phases: cold start (empty data dir) -> import + activate (compile, mihomo -t, start/reload)
-> GET /groups -> refresh (PUT new content, same compile/validate/reload path minus the download)
-> switch a group -> URL test of every node -> idle CPU/RSS -> restart with the profile in place.
"""
import json, os, signal, subprocess, sys, time, urllib.request, urllib.parse

urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))

HERE = os.path.dirname(os.path.abspath(__file__))
# set by main (or by e2e_qt.py)
BIN, WORK, PORT, LABEL, BASE = "", "", 0, "", ""
MIHOMO = os.environ.get("E2E_MIHOMO") or os.path.join(os.path.dirname(os.path.abspath(sys.argv[1])) if len(sys.argv) > 1 else "", "mihomo")
R = {}


def env():
    e = dict(os.environ)
    home = os.path.join(WORK, "home")
    os.makedirs(home, exist_ok=True)
    e.update(HOME=home, XDG_CONFIG_HOME=home + "/.config", XDG_RUNTIME_DIR=WORK + "/run",
             HX_PXY_PROFILE="client", HX_PXY_DATA_DIR=WORK + "/data", HX_PXY_LISTEN=f"127.0.0.1:{PORT}",
             HX_PXY_MIHOMO=MIHOMO)
    os.makedirs(WORK + "/run", mode=0o700, exist_ok=True)
    return e


def token():
    return open(WORK + "/data/client-token").read().strip()


def call(method, path, body=None, timeout=120, raw=False):
    data = None if body is None else (body if isinstance(body, bytes) else json.dumps(body).encode())
    req = urllib.request.Request(BASE + "/api/v1/client" + path, data=data, method=method,
                                 headers={"Authorization": "Bearer " + token(), "Content-Type": "application/json"})
    t = time.perf_counter()
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        payload = resp.read()
    ms = (time.perf_counter() - t) * 1000
    return ms, (payload if raw else (json.loads(payload) if payload.strip() else None))


def start():
    log = open(WORK + "/daemon.log", "ab")
    t = time.perf_counter()
    p = subprocess.Popen([BIN], env=env(), stdout=log, stderr=log, start_new_session=True)
    while True:
        try:
            with urllib.request.urlopen(BASE + "/health/ready", timeout=2) as r:
                if r.status == 200:
                    break
        except Exception:
            pass
        if p.poll() is not None:
            raise SystemExit("daemon died, see " + WORK + "/daemon.log")
        time.sleep(0.02)
    return p, (time.perf_counter() - t) * 1000


def groups_ready(expect_members):
    """time until GET /groups answers with the full graph (first usable data for a window)"""
    t = time.perf_counter()
    while True:
        try:
            ms, raw = call("GET", "/groups", raw=True)
            g = json.loads(raw)
            if sum(len(x.get("all", [])) for x in g) >= expect_members:
                return (time.perf_counter() - t) * 1000, ms, len(raw), g
        except Exception:
            pass
        if time.perf_counter() - t > 120:
            raise SystemExit("groups never came")
        time.sleep(0.05)


def children(pid):
    out = subprocess.run(["ps", "-o", "pid=,comm=", "--ppid", str(pid)], capture_output=True, text=True).stdout
    return [int(l.split()[0]) for l in out.splitlines() if "mihomo" in l]


def mihomo_pid(daemon):
    pids = children(daemon)
    if pids:
        return pids[0]
    out = subprocess.run(["pgrep", "-f", WORK + "/data"], capture_output=True, text=True).stdout.split()
    pids = [int(x) for x in out if int(x) != daemon]
    return pids[0] if pids else None


def ticks(pid):
    f = open(f"/proc/{pid}/stat").read().rsplit(")", 1)[1].split()
    return int(f[11]) + int(f[12])


def rss(pid):
    for l in open(f"/proc/{pid}/status"):
        if l.startswith("VmRSS"):
            return int(l.split()[1]) // 1024
    return 0


def main():
    global BIN, WORK, PORT, LABEL, BASE
    BIN, WORK, PORT, LABEL = sys.argv[1], sys.argv[2], int(sys.argv[3]), sys.argv[4]
    BASE = f"http://127.0.0.1:{PORT}"
    R["label"] = LABEL
    subprocess.run(["rm", "-rf", WORK + "/data", WORK + "/home", WORK + "/daemon.log"])
    os.makedirs(WORK, exist_ok=True)
    sub1, sub2 = WORK + "/sub1.yaml", WORK + "/sub2.yaml"
    subprocess.run([sys.executable, HERE + "/gen_sub.py", sub1, "1"], check=True, capture_output=True)
    subprocess.run([sys.executable, HERE + "/gen_sub.py", sub2, "2"], check=True, capture_output=True)
    daemon, R["cold_ready_empty_ms"] = start()
    ms, prof = call("POST", "/profiles", {"name": "e2e-7k", "type": "local", "content": open(sub1).read()})
    R["import_ms"] = round(ms)
    pid = prof["id"]
    ms, _ = call("PUT", "/profiles/active", {"id": pid})
    R["activate_ms"] = round(ms)
    wait, ms, size, g = groups_ready(7000 * 6)
    R["groups_after_activate_wait_ms"] = round(wait)
    R["groups_get_ms"] = round(ms)
    R["groups_bytes"] = size
    R["groups"] = len(g)
    R["group_members"] = sum(len(x.get("all", [])) for x in g)
    ms, _ = call("GET", "/groups", raw=True)
    R["groups_get2_ms"] = round(ms)
    ms, _ = call("PUT", "/profiles/" + pid, {"content": open(sub2).read()})
    R["refresh_ms"] = round(ms)
    ms, _ = call("PUT", "/profiles/" + pid, {"content": open(sub1).read()})
    R["refresh2_ms"] = round(ms)
    names = [n["name"] for x in g if x["name"] == "♻️ 自动选择" for n in x["all"]]
    target = next(x for x in g if x["name"] == "🚀 节点选择")["all"][20]["name"]
    ms, _ = call("PUT", "/groups/" + urllib.parse.quote("🚀 节点选择", safe=""), {"now": target})
    R["select_ms"] = round(ms)
    # URL test of every node, one batch (the GUI's 整组测速 on the 7000-member group)
    t = time.perf_counter()
    ms, raw = call("POST", "/proxies/delay", {"names": names, "url": "https://www.gstatic.com/generate_204", "timeoutMs": 5000},
                   timeout=900, raw=True)
    lines = [json.loads(l) for l in raw.splitlines() if l.strip()]
    R["delay_all_ms"] = round(ms)
    R["delay_results"] = sum(1 for l in lines if "name" in l)
    R["delay_alive"] = sum(1 for l in lines if l.get("delay", 0) > 0)
    R["delay_done"] = bool(lines and lines[-1].get("done"))
    mp = mihomo_pid(daemon.pid)
    time.sleep(5)
    hz = os.sysconf("SC_CLK_TCK")
    d0, m0 = ticks(daemon.pid), ticks(mp) if mp else 0
    time.sleep(30)
    d1, m1 = ticks(daemon.pid), ticks(mp) if mp else 0
    R["idle_cpu_daemon_pct"] = round((d1 - d0) * 100 / hz / 30, 2)
    R["idle_cpu_mihomo_pct"] = round((m1 - m0) * 100 / hz / 30, 2) if mp else None
    R["rss_daemon_mb"] = rss(daemon.pid)
    R["rss_mihomo_mb"] = rss(mp) if mp else None
    # restart with the profile in place: stop daemon and data plane, start cold
    os.killpg(daemon.pid, signal.SIGTERM)
    daemon.wait(30)
    if mp:
        try:
            os.kill(mp, signal.SIGTERM)
        except ProcessLookupError:
            pass
    time.sleep(1)
    t = time.perf_counter()
    daemon, R["cold_ready_7k_ms"] = start()
    wait, ms, size, g = groups_ready(7000 * 6)
    R["cold_groups_ready_ms"] = round((time.perf_counter() - t) * 1000)
    mp = mihomo_pid(daemon.pid)
    os.killpg(daemon.pid, signal.SIGTERM)
    daemon.wait(30)
    if mp:
        try:
            os.kill(mp, signal.SIGTERM)
        except ProcessLookupError:
            pass
    for k in ("cold_ready_empty_ms", "cold_ready_7k_ms"):
        R[k] = round(R[k])
    line = json.dumps(R, ensure_ascii=False)
    print(line)
    with open(os.path.join(os.path.dirname(WORK), "results.jsonl"), "a") as f:
        f.write(line + "\n")


if __name__ == "__main__":
    main()
