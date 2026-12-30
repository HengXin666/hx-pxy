"""Qt client on the 7000-node profile (#193): cold start to a usable 代理 page, then the page scenario.

usage: e2e_qt.py <hx-pxyd> <client launcher> <workdir> <port> <label>
<workdir> is the one e2e_daemon.py left (data dir with the 7k profile active); the daemon is started here
again. <client launcher> is hx-pxy-client or an extracted AppImage's AppRun.

Run 1 (scenario): the client opens on 代理 with HX_PXY_PERF_TOUR=3 (frame_log.cpp) and quits by itself.
Run 2 (idle): the client sits on 代理 for IDLE_SECS; CPU of the client, hx-pxyd and Mihomo, and RSS.
Prints one JSON line and appends it to <workdir>/../results.jsonl.
"""
import json, os, signal, subprocess, sys, time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import e2e_daemon as d  # noqa: E402
from proxies_steps import steps_of  # noqa: E402

DAEMON, CLIENT, WORK, PORT, LABEL = sys.argv[1], sys.argv[2], sys.argv[3], int(sys.argv[4]), sys.argv[5]
IDLE_SECS = int(os.environ.get("IDLE_SECS", "30"))
d.WORK, d.BASE, d.BIN = WORK, f"http://127.0.0.1:{PORT}", DAEMON
d.PORT = PORT


def client_env(frames, tour):
    e = d.env()
    e.update(QT_QPA_PLATFORM="offscreen", QT_QUICK_BACKEND="software",
             HX_PXY_URL=f"http://127.0.0.1:{PORT}", HX_PXY_CLIENT_TOKEN_FILE=WORK + "/data/client-token",
             HX_PXY_EXIT_IP_URL=f"http://127.0.0.1:{PORT}/none", HX_PXY_FRAME_LOG=frames, HX_PXY_PERF_TOUR=str(tour))
    return e


def sample(pids, secs):
    """CPU % of one core per pid over secs, and the peak RSS (MiB) seen"""
    hz = os.sysconf("SC_CLK_TCK")
    t0 = {p: d.ticks(p) for p in pids}
    peak = {p: 0 for p in pids}
    end = time.time() + secs
    while time.time() < end:
        for p in pids:
            peak[p] = max(peak[p], d.rss(p))
        time.sleep(0.2)
    return {p: round((d.ticks(p) - t0[p]) * 100 / hz / secs, 1) for p in pids}, peak


def main():
    R = {"label": LABEL, "kind": "qt"}
    daemon, _ = d.start()
    d.groups_ready(7000 * 6)
    mp = d.mihomo_pid(daemon.pid)
    # run 1: scenario
    frames = WORK + "/frames-scenario.log"
    launch = time.time() * 1000
    c = subprocess.Popen([CLIENT, "--page", "1", "--replace"], env=client_env(frames, 3),
                         stdout=open(WORK + "/client.log", "ab"), stderr=subprocess.STDOUT, start_new_session=True)
    peak = 0
    while c.poll() is None and time.time() * 1000 - launch < 120000:
        peak = max(peak, d.rss(c.pid) if os.path.exists(f"/proc/{c.pid}") else 0)
        time.sleep(0.2)
    if c.poll() is None:
        os.killpg(c.pid, signal.SIGKILL)
        R["error"] = "scenario did not finish"
    R.update(steps_of(open(frames).read(), launch))
    R["client_rss_peak_mb"] = peak
    # run 2: idle on 代理
    c = subprocess.Popen([CLIENT, "--page", "1", "--replace"], env=client_env(WORK + "/frames-idle.log", 0),
                         stdout=open(WORK + "/client.log", "ab"), stderr=subprocess.STDOUT, start_new_session=True)
    time.sleep(15)
    pids = [c.pid, daemon.pid] + ([mp] if mp else [])
    cpu, rss_peak = sample(pids, IDLE_SECS)
    R["idle_cpu_client_pct"], R["idle_cpu_daemon_with_client_pct"] = cpu[c.pid], cpu[daemon.pid]
    R["idle_cpu_mihomo_with_client_pct"] = cpu.get(mp)
    R["idle_rss_client_mb"], R["idle_rss_daemon_mb"] = rss_peak[c.pid], rss_peak[daemon.pid]
    R["idle_rss_mihomo_mb"] = rss_peak.get(mp)
    os.killpg(c.pid, signal.SIGTERM)
    c.wait(20)
    os.killpg(daemon.pid, signal.SIGTERM)
    daemon.wait(30)
    if mp:
        try:
            os.kill(mp, signal.SIGTERM)
        except ProcessLookupError:
            pass
    line = json.dumps(R, ensure_ascii=False)
    print(line)
    with open(os.path.join(os.path.dirname(WORK), "results.jsonl"), "a") as f:
        f.write(line + "\n")


if __name__ == "__main__":
    main()
