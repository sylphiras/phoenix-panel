import json, sys, re, time, urllib.request, urllib.parse, http.cookiejar
base, logfile = sys.argv[1], sys.argv[2]
jar = http.cookiejar.CookieJar()
class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *a, **k): return None
op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar), NoRedirect)
def req(method, path, body=None):
    r = urllib.request.Request(base + path, data=None if body is None else json.dumps(body).encode(), method=method)
    r.add_header("Accept", "application/json"); r.add_header("Content-Type", "application/json")
    for c in jar:
        if c.name == "XSRF-TOKEN": r.add_header("X-XSRF-TOKEN", urllib.parse.unquote(c.value))
    try:
        with op.open(r) as resp: raw, st = resp.read(), resp.status
    except urllib.error.HTTPError as e: raw, st = e.read(), e.code
    try: return st, json.loads(raw)
    except Exception: return st, raw[:80]
req("GET", "/auth/password")
start = open(logfile, errors="replace").read().__len__()
print("forgot", req("POST", "/auth/password", {"email": "tfa@example.com"}))
time.sleep(3)
log = open(logfile, errors="replace").read()[start:]
m = re.findall(r"/auth/password/reset/([0-9a-f]{64})\?email=([^\s\"\\)]+)", log)
print("mail links found", len(m), m[0][1] if m else None)
print("forgot again (throttled, still success)", req("POST", "/auth/password", {"email": "tfa@example.com"}))
token = m[0][0]
print("reset wrong confirm", req("POST", "/auth/password/reset", {"token": token, "email": "tfa@example.com", "password": "NewPassword1", "password_confirmation": "x"}))
print("reset ok", req("POST", "/auth/password/reset", {"token": token, "email": "tfa@example.com", "password": "Password123", "password_confirmation": "Password123"}))
print("reset reuse", req("POST", "/auth/password/reset", {"token": token, "email": "tfa@example.com", "password": "Password123", "password_confirmation": "Password123"}))
