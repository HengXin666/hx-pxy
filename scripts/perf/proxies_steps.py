"""Turn a HX_PXY_PERF_TOUR=3 frame log (frame_log.cpp) into numbers per step (#193).

A line is `<ms since the log started> <kind> ...`; kinds used here: epoch <wall ms at log ms 0>,
groups <n>, step <name>, gui <stall ms>, frame <gap ms>, summary.
first_usable_ms: launch to the first groups shown on 代理 and the GUI stalls that finish building them.
Per step: GUI stall time summed, the worst stall, render frames over 20 ms, and how long until the GUI
had no stall for 500 ms (busy_ms).
usage: proxies_steps.py <frames.log> [launch wall ms]
"""
import json
import sys


def steps_of(text, launch_wall_ms=None):
    epoch, groups_at, steps, events = None, None, [], []
    for line in text.splitlines():
        parts = line.split()
        if len(parts) < 2:
            continue
        t, kind = int(parts[0]), parts[1]
        if kind == "epoch":
            epoch = int(parts[2])
        elif kind == "groups" and groups_at is None and int(parts[2]) > 0:
            groups_at = t
        elif kind == "step":
            steps.append((t, parts[2]))
        elif kind in ("gui", "frame"):
            events.append((t, kind, int(parts[2])))
    out = {}
    if groups_at is not None:
        # the model reset builds the group cards in the same event, so that stall ends about when the groups
        # line is written; stalls ending within 3 s after it are the page finishing its first layout
        build = [(t, ms) for t, k, ms in events if k == "gui" and groups_at - 50 <= t <= groups_at + 3000]
        ready = max((t for t, _ in build), default=groups_at)
        shift = epoch - launch_wall_ms if epoch and launch_wall_ms else 0
        out["groups_shown_ms"] = round(groups_at + shift)
        out["first_usable_ms"] = round(max(ready, groups_at) + shift)
        out["first_build_stall_ms"] = sum(ms for _, ms in build)
    bounds = steps + [(10 ** 12, "end")]
    for (start, name), (stop, _) in zip(bounds, bounds[1:]):
        window = [(t, k, ms) for t, k, ms in events if start < t <= stop]
        gui = [ms for t, k, ms in window if k == "gui"]
        frames = [ms for t, k, ms in window if k == "frame"]
        last = start
        for t, k, ms in window:
            if k == "gui" and t - ms - last < 500:
                last = t
        out[name] = {"stall_ms": sum(gui), "worst_ms": max(gui, default=0), "slow_frames": len(frames),
                     "worst_frame_ms": max(frames, default=0), "busy_ms": last - start}
    return out


if __name__ == "__main__":
    launch = float(sys.argv[2]) if len(sys.argv) > 2 else None
    print(json.dumps(steps_of(open(sys.argv[1]).read(), launch), ensure_ascii=False, indent=1))
