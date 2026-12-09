"""Authenticated RC400L API client. Login once, reuse the session for any
number of calls. Import or run as a CLI (`python3 rc_api.py <cmd> [args]`).
"""
import hashlib, http.cookiejar, json, pathlib, random, sys, time, base64
import urllib.request

BASE = "http://192.168.1.1"
UA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/120.0.0.0 Safari/537.36"
G_LOWER_NUM = (list("1234567890123") + list("abcdefghijklm") +
               list("4567890123456") + list("nopqrstuvwxyz")) * 5


def _password_decode(s, secret):
    """Inverse of _password_encode. Returns plaintext."""
    b = list(s)
    k = int(secret, 16)
    for i in range(3, -1, -1):
        n = ((k >> (i * 8)) & 0xFF) % len(b)
        b[n], b[i % len(b)] = b[i % len(b)], b[n]
    decoded = base64.b64decode("".join(b)).decode()
    prefix, splic_psw = decoded.split(":", 1)
    # `prefix` is "rnd_hex + 'x' + timestamp_hex"; rnd_hex is the leading hex run
    rnd_hex = prefix.split("x", 1)[0]
    sp = list(splic_psw)
    for i in range(3, -1, -1):
        n = ((k >> (i * 8)) & 0xFF) % len(sp)
        sp[n], sp[i % len(sp)] = sp[i % len(sp)], sp[n]
    num14 = len(rnd_hex) // 2  # 2 hex chars per random byte
    return "".join(sp[num14:])


def _password_encode(password, secret, timestamp_hex, timestamp_start):
    num14 = random.randint(1, 4)
    num255 = [random.randint(0, 255) for _ in range(num14)]
    splice = "".join(G_LOWER_NUM[num255[i]] for i in range(num14 - 1, -1, -1))
    sp = list(splice + password)
    k = int(secret, 16)
    for i in range(4):
        n = ((k >> (i * 8)) & 0xFF) % len(sp)
        sp[n], sp[i % len(sp)] = sp[i % len(sp)], sp[n]
    rnd = "".join(f"{b:02x}" for b in num255)
    ts = format(int(timestamp_hex, 16) + (int(time.time()) - timestamp_start), "x")
    msg = f"{rnd}x{ts}:{''.join(sp)}"
    b = list(base64.b64encode(msg.encode()).decode())
    for i in range(4):
        n = ((k >> (i * 8)) & 0xFF) % len(b)
        b[n], b[i % len(b)] = b[i % len(b)], b[n]
    return "".join(b)


class RC400:
    def __init__(self):
        self.cj = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(
            urllib.request.HTTPCookieProcessor(self.cj))
        self.opener.addheaders = [
            ("User-Agent", UA),
            ("Referer", f"{BASE}/common/home.html"),
        ]

    def call(self, path, payload=None, method="POST"):
        body = b"" if payload is None else json.dumps(payload).encode()
        req = urllib.request.Request(f"{BASE}{path}", data=body, method=method,
                                     headers={"Content-Type": "application/json"})
        with self.opener.open(req, timeout=10) as r:
            raw = r.read()
            ct = r.headers.get("Content-Type", "")
        if "json" in ct or raw[:1] in (b"{", b"["):
            return json.loads(raw)
        return raw.decode("utf-8", "replace")

    def get(self, path):
        req = urllib.request.Request(f"{BASE}{path}", method="GET")
        with self.opener.open(req, timeout=10) as r:
            return r.read().decode("utf-8", "replace")

    def login(self, username, password):
        info = self.call("/goform/GetLoginInfo")
        pri_key, ts_hex = info["priKey"].split("x")
        t0 = int(time.time())
        self.call("/goform/GetPinManageStatus")
        enc = _password_encode(hashlib.md5(password.encode()).hexdigest(),
                               pri_key, ts_hex, t0)
        res = self.call("/goform/login", {
            "username": hashlib.md5(username.encode()).hexdigest(),
            "password": enc,
        })
        if res.get("retcode") != 0:
            raise RuntimeError(f"login failed: {res}")
        return res


def _cli():
    cmd, args = sys.argv[1], sys.argv[2:]
    r = RC400()
    r.login("admin", pathlib.Path("/tmp/rc-pass").read_text().rstrip("\n"))
    if cmd == "call":
        path = args[0]
        payload = json.loads(args[1]) if len(args) > 1 else None
        print(json.dumps(r.call(path, payload), indent=2, default=str))
    elif cmd == "get":
        print(r.get(args[0]))
    else:
        sys.exit(f"unknown command: {cmd}")


if __name__ == "__main__":
    _cli()
