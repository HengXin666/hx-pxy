"""The upstream of the 7000-node fixture (#193): a Mihomo with 8 shadowsocks listeners on 127.0.0.1:30001-30008
going DIRECT, so the alive nodes of gen_sub.py really reach generate_204.
usage: upstream.py <dir>  (writes <dir>/config.yaml; run: mihomo -d <dir>)"""
import os
import sys

from gen_sub import PASSWORD

out = sys.argv[1]
os.makedirs(out, exist_ok=True)
lines = ["mixed-port: 0", "allow-lan: false", "mode: direct", "log-level: warning", "listeners:"]
for port in range(30001, 30009):
    lines.append(f"  - {{name: ss{port}, type: shadowsocks, port: {port}, listen: 127.0.0.1, cipher: aes-128-gcm, "
                 f"password: {PASSWORD}, udp: true}}")
open(os.path.join(out, "config.yaml"), "w").write("\n".join(lines) + "\n")
