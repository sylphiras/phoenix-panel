import json, sys, time, hmac, hashlib, struct, base64, urllib.request, urllib.parse, http.cookiejar
sys.path.insert(0, "/tmp/authprobe")
base, mode = sys.argv[1], sys.argv[2]
def code(secret, counter):
    key = base64.b32decode(secret)
    h = hmac.new(key, struct.pack(">Q", counter), hashlib.sha1).digest()
    o = h[-1] & 15
    return "%06d" % ((struct.unpack(">I", h[o:o+4])[0] & 0x7fffffff) % 1000000)
def session():
    jar = http.cookiejar.CookieJar()
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *a, **k): return None
    return jar, urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar), NoRedirect)
def req(op, jar, method, path, body=None):
    r = urllib.request.Request(base + path, data=None if body is None else json.dumps(body).encode(), method=method)
    r.add_header("Accept", "application/json"); r.add_header("Content-Type", "application/json")
    for c in jar:
        if c.name == "XSRF-TOKEN": r.add_header("X-XSRF-TOKEN", urllib.parse.unquote(c.value))
    try:
        with op.open(r) as resp: raw, st, h = resp.read(), resp.status, resp.headers
    except urllib.error.HTTPError as e: raw, st, h = e.read(), e.code, e.headers
    try: b = json.loads(raw)
    except Exception: b = raw[:80].decode(errors="replace")
    if isinstance(b, dict) and "data" in b and isinstance(b["data"], dict):
        if "confirmation_token" in b["data"]: b["data"]["confirmation_token"] = "<64:%d>" % len(b["data"]["confirmation_token"])
        if "user" in b["data"]: b["data"]["user"] = b["data"]["user"]["username"]
    loc = h.get("Location")
    return (st, b, loc) if loc else (st, b)
S = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
if mode == "2fa":
    jar, op = session(); req(op, jar, "GET", "/auth/password")
    st, b = req(op, jar, "POST", "/auth/login", {"user": "tfa@example.com", "password": "Password123"})
    print("login 2fa", st, b)
    tok = [c for c in []]
    # fetch raw token again (unmasked) by repeating login
    r = urllib.request.Request(base + "/auth/login", data=json.dumps({"user": "tfa", "password": "Password123"}).encode(), method="POST")
    r.add_header("Accept", "application/json"); r.add_header("Content-Type", "application/json")
    for c in jar:
        if c.name == "XSRF-TOKEN": r.add_header("X-XSRF-TOKEN", urllib.parse.unquote(c.value))
    token = json.loads(op.open(r).read())["data"]["confirmation_token"]
    print("wrong confirmation", req(op, jar, "POST", "/auth/login/checkpoint", {"confirmation_token": "nope", "authentication_code": "123456"}))
    c = code(S, int(time.time()) // 30)
    print("non numeric", req(op, jar, "POST", "/auth/login/checkpoint", {"confirmation_token": token, "authentication_code": "abc"}))
    print("valid code", req(op, jar, "POST", "/auth/login/checkpoint", {"confirmation_token": token, "authentication_code": c}))
    print("logout", req(op, jar, "POST", "/auth/logout"))
    r = urllib.request.Request(base + "/auth/login", data=json.dumps({"user": "tfa", "password": "Password123"}).encode(), method="POST")
    r.add_header("Accept", "application/json"); r.add_header("Content-Type", "application/json")
    for x in jar:
        if x.name == "XSRF-TOKEN": r.add_header("X-XSRF-TOKEN", urllib.parse.unquote(x.value))
    token = json.loads(op.open(r).read())["data"]["confirmation_token"]
    print("reused code", req(op, jar, "POST", "/auth/login/checkpoint", {"confirmation_token": token, "authentication_code": c}))
    print("bad recovery", req(op, jar, "POST", "/auth/login/checkpoint", {"confirmation_token": token, "recovery_token": "nope"}))
    print("recovery", req(op, jar, "POST", "/auth/login/checkpoint", {"confirmation_token": token, "recovery_token": "recovery1"}))
    print("page while logged in", req(op, jar, "GET", "/auth/login"))
elif mode == "lockout":
    jar, op = session(); req(op, jar, "GET", "/auth/password")
    for i in range(7):
        print("lockout", i, req(op, jar, "POST", "/auth/login", {"user": "admin", "password": "bad"}))
elif mode == "pages":
    jar, op = session()
    for p in ["/", "/server/abc", "/account", "/auth/login", "/auth/password/reset/xyz"]:
        st = req(op, jar, "GET", p)
        print("page", p, st[0], st[2] if len(st) > 2 else "")
