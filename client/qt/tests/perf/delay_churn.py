"""16 concurrent POST /proxies/{name}/delay against the mock for SECS seconds (big_groups.sh, #136).

The mock answers after 120-1020 ms and publishes a full `groups` event after each one, as hx-pxyd's
ProxyDelay notifies groups after every single test.
"""
import random
import sys
import threading
import time
import urllib.parse
import urllib.request

port, token_file, secs, big = sys.argv[1], sys.argv[2], float(sys.argv[3]), int(sys.argv[4])
token = open(token_file).read().strip()
end = time.time() + secs
done = [0]
lock = threading.Lock()


def worker():
    while time.time() < end:
        i = random.randrange(big)
        name = "probe-%04d 198.51.100.%d:%d" % (i, i % 250, 1080 + i % 900)
        url = "http://127.0.0.1:%s/api/v1/client/proxies/%s/delay" % (port, urllib.parse.quote(name, safe=""))
        req = urllib.request.Request(url, data=b"{}", method="POST",
                                     headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"})
        try:
            urllib.request.urlopen(req, timeout=15).read()
            with lock:
                done[0] += 1
        except Exception as e:  # a slow mock under load is part of what is measured
            print("error", e)


threads = [threading.Thread(target=worker) for _ in range(16)]
for t in threads:
    t.start()
for t in threads:
    t.join()
print("requests", done[0])
