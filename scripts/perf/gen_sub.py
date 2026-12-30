"""7000-node Clash subscription for the u1 e2e perf lane (#169 lane u1).

Shape of a big airport subscription: emoji region names, 42 groups (global
select / url-test / fallback / load-balance, a select and a url-test per
region, app groups over the region groups), 2000 rules. NODES_ALIVE nodes are
ss to the local upstream Mihomo (upstream.yaml, 8 ss listeners) so URL tests
really go out to gstatic; the rest point at TEST-NET 192.0.2.0/24 and time out.

usage: gen_sub.py <out.yaml> [seed]   (seed changes passwords, so a refresh
really changes the document)
"""
import hashlib
import sys

NODES = 7000
NODES_ALIVE = 6000
# fixture key of the local upstream listeners (upstream.py), derived so no literal sits in the tree
PASSWORD = hashlib.sha256(b"hx-pxy e2e 7k fixture").hexdigest()[:16]
REGIONS = [("🇭🇰", "香港"), ("🇹🇼", "台湾"), ("🇯🇵", "日本"), ("🇸🇬", "新加坡"), ("🇺🇸", "美国"),
           ("🇰🇷", "韩国"), ("🇬🇧", "英国"), ("🇩🇪", "德国"), ("🇫🇷", "法国"), ("🇨🇦", "加拿大"),
           ("🇦🇺", "澳大利亚"), ("🇷🇺", "俄罗斯"), ("🇮🇳", "印度"), ("🇹🇷", "土耳其"), ("🇧🇷", "巴西")]
LINES = ["IEPL", "IPLC", "BGP", "CN2", "直连"]
APPS = ["🎬 流媒体", "🤖 AI 服务", "📲 Telegram", "🍎 Apple", "Ⓜ️ Microsoft", "🎮 游戏平台", "🎯 全球直连", "🐟 漏网之鱼"]


def q(s):
    return "'" + s.replace("'", "''") + "'"


def main():
    out = sys.argv[1]
    seed = sys.argv[2] if len(sys.argv) > 2 else "0"
    names, by_region = [], [[] for _ in REGIONS]
    w = []
    w.append("mixed-port: 7890\nallow-lan: false\nmode: rule\nlog-level: info\n")
    w.append("proxies:\n")
    for i in range(NODES):
        r = i % len(REGIONS)
        flag, region = REGIONS[r]
        name = f"{flag} {region} {LINES[i % len(LINES)]} {i:04d} | x{1 + (i % 3) * 0.5}"
        names.append(name)
        by_region[r].append(name)
        if i < NODES_ALIVE:
            server, port = "127.0.0.1", 30001 + i % 8
        else:
            server, port = f"192.0.2.{1 + i % 250}", 443
        w.append(f"  - {{name: {q(name)}, type: ss, server: {server}, port: {port}, cipher: aes-128-gcm, password: {PASSWORD}, udp: true}}\n")
    region_select = [f"{flag} {region}节点" for flag, region in REGIONS]
    region_auto = [f"{flag} {region}自动" for flag, region in REGIONS]
    groups = []
    groups.append(("🚀 节点选择", "select", ["♻️ 自动选择", "🔯 故障转移", "⚖️ 负载均衡"] + region_select + ["DIRECT"] + names, ""))
    test = "\n    url: https://www.gstatic.com/generate_204\n    interval: 300\n    lazy: true"
    groups.append(("♻️ 自动选择", "url-test", names, test + "\n    tolerance: 50"))
    groups.append(("🔯 故障转移", "fallback", names, test))
    groups.append(("⚖️ 负载均衡", "load-balance", names, test + "\n    strategy: consistent-hashing"))
    for r in range(len(REGIONS)):
        groups.append((region_select[r], "select", [region_auto[r]] + by_region[r], ""))
        groups.append((region_auto[r], "url-test", by_region[r], test))
    for app in APPS:
        members = ["DIRECT", "🚀 节点选择"] if app == "🎯 全球直连" else ["🚀 节点选择", "♻️ 自动选择"] + region_select + ["DIRECT"]
        groups.append((app, "select", members, ""))
    w.append("proxy-groups:\n")
    for name, kind, members, extra in groups:
        w.append(f"  - name: {q(name)}\n    type: {kind}{extra}\n    proxies:\n")
        for m in members:
            w.append(f"      - {q(m)}\n")
    w.append("rules:\n")
    for i in range(2000):
        target = APPS[i % len(APPS)]
        kind = ("DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "DOMAIN")[i % 3]
        w.append(f"  - {kind},site{i}-{seed}.example,{target}\n")
    for i in range(50):
        w.append(f"  - IP-CIDR,198.18.{i}.0/24,🎯 全球直连,no-resolve\n")
    w.append("  - MATCH,🐟 漏网之鱼\n")
    with open(out, "w") as f:
        f.write("".join(w))
    print(out, NODES, "nodes", len(groups), "groups")


if __name__ == "__main__":
    main()
