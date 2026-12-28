#!/usr/bin/env python3
# Signature card entry.svg: the unified-entry proxy username taken apart segment by segment, from showcase.json "signature"
# Usage: python3 docs/assets/signature.py docs/assets/showcase.json --skill <hx-readme-showcase dir>
import argparse
import json
import sys
from pathlib import Path

W, H = 1200, 330


def render(spec, kit):
    sig, pal = spec["signature"], kit.palette(spec)
    colors = kit.accents(pal) + [pal["fg"], pal["a1"]]
    segs = sig["segments"]
    line = sig["prefix"] + "".join(s["text"] for s in segs) + sig["suffix"]
    size = kit.fit_size(line, 28, W - 120, mono=True)
    x = (W - kit.text_width(line, size, mono=True)) / 2
    y = 92
    out = [f'<text class="mono mute" x="40" y="42" font-size="14" letter-spacing="2">{kit.esc(sig["kicker"])}</text>']
    cursor = x + kit.text_width(sig["prefix"], size, mono=True)
    out.append(f'<text class="mono mute" x="{x:.0f}" y="{y}" font-size="{size}">{kit.esc(sig["prefix"])}</text>')
    box_w = (W - 80 - 16 * (len(segs) - 1)) / len(segs)
    period = 1.4 * len(segs)
    for n, s in enumerate(segs):
        w = kit.text_width(s["text"], size, mono=True)
        color = colors[n % len(colors)]
        mid = cursor + w / 2
        bx = 40 + n * (box_w + 16)
        d = f"animation-delay:{n * 1.4:.1f}s;animation-duration:{period:.1f}s"
        out.append(
            f'<rect class="hl" x="{cursor - 3:.0f}" y="{y - size}" width="{w + 6:.0f}" height="{size + 12}" rx="6" fill="{color}" style="{d}"/>'
            f'<text class="mono rise" x="{cursor:.1f}" y="{y}" font-size="{size}" font-weight="700" style="fill:{color};{kit.delay(n)}">{kit.esc(s["text"])}</text>'
            f'<rect x="{cursor + 2:.0f}" y="{y + 10}" width="{max(w - 4, 6):.0f}" height="3" rx="1.5" fill="{color}" fill-opacity=".7"/>'
            f'<path class="march" d="M{mid:.0f} {y + 14}C{mid:.0f} {y + 52} {bx + box_w / 2:.0f} {y + 40} {bx + box_w / 2:.0f} 170" '
            f'stroke="{color}" stroke-opacity=".7" stroke-width="2" fill="none"/>'
            f'<g class="rise" style="{kit.delay(n + 2)}"><rect x="{bx:.0f}" y="170" width="{box_w:.0f}" height="128" rx="14" fill="{pal["card"]}" stroke="{color}" stroke-opacity=".55"/>'
            f'<rect class="hl" x="{bx:.0f}" y="170" width="{box_w:.0f}" height="128" rx="14" fill="{color}" style="{d}"/>'
            f'<text class="mono" x="{bx + 16:.0f}" y="200" font-size="{kit.fit_size(s["key"], 15, box_w - 32, True)}" style="fill:{color}">{kit.esc(s["key"])}</text>'
            f'<text x="{bx + 16:.0f}" y="230" font-size="{kit.fit_size(s["note"], 17, box_w - 32)}" font-weight="700">{kit.esc(s["note"])}</text>'
            + "".join(
                f'<text class="mute" x="{bx + 16:.0f}" y="{256 + k * 22}" font-size="{kit.fit_size(t, 13, box_w - 32)}">{kit.esc(t)}</text>'
                for k, t in enumerate(s.get("lines", [])[:2])
            )
            + "</g>"
        )
        cursor += w
    out.append(f'<text class="mono mute" x="{cursor:.1f}" y="{y}" font-size="{size}">{kit.esc(sig["suffix"])}</text>')
    css = ".hl{opacity:0;animation:hl 7s ease-in-out infinite}@keyframes hl{0%{opacity:0}6%{opacity:.16}16%{opacity:.16}24%,100%{opacity:0}}"
    return kit.shell(W, H, sig["label"], "".join(out), pal, css)


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("spec")
    ap.add_argument("--skill", required=True, help="hx-readme-showcase skill dir (its scripts/cards/kit.py is reused)")
    args = ap.parse_args()
    sys.path.insert(0, str(Path(args.skill) / "scripts"))
    from cards import kit

    spec = json.loads(Path(args.spec).read_text(encoding="utf-8"))
    target = Path(args.spec).parent / spec["signature"]["file"]
    target.write_text(render(spec, kit), encoding="utf-8")
    print(f"{target}  {target.stat().st_size / 1024:.0f} KiB")


if __name__ == "__main__":
    main()
