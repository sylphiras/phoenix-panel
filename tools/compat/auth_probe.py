import json, sys, urllib.request, urllib.parse, http.cookiejar
base = sys.argv[1]
def session():
    jar = http.cookiejar.CookieJar()
    op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
    return jar, op
def req(op, jar, method, path, body=None, xsrf=True, accept="application/json"):
    data = None if body is None else json.dumps(body).encode()
    r = urllib.request.Request(base + path, data=data, method=method)
    r.add_header("Accept", accept); r.add_header("Content-Type", "application/json")
    r.add_header("X-Requested-With", "XMLHttpRequest")
    if xsrf:
        for c in jar:
            if c.name == "XSRF-TOKEN":
                r.add_header("X-XSRF-TOKEN", urllib.parse.unquote(c.value))
    try:
        with op.open(r) as resp: raw, st, hdr = resp.read(), resp.status, resp.headers
    except urllib.error.HTTPError as e:
        raw, st, hdr = e.read(), e.code, e.headers
    try: b = json.loads(raw)
    except Exception: b = raw[:200].decode(errors="replace")
    return st, b
jar, op = session()
print("GET login page", req(op, jar, "GET", "/auth/login", accept="text/html")[0], sorted(c.name for c in jar))
print("no csrf", req(op, jar, "POST", "/auth/login", {"user": "admin", "password": "x"}, xsrf=False))
print("bad pw", req(op, jar, "POST", "/auth/login", {"user": "admin", "password": "x"}))
print("no user", req(op, jar, "POST", "/auth/login", {"user": "nobody@example.com", "password": "x"}))
print("empty", req(op, jar, "POST", "/auth/login", {}))
print("good", json.dumps(req(op, jar, "POST", "/auth/login", {"user": "admin", "password": "Password123"})))
print("account", json.dumps(req(op, jar, "GET", "/api/client/account")))
print("login again (guest)", req(op, jar, "POST", "/auth/login", {"user": "admin", "password": "Password123"}))
print("logout", req(op, jar, "POST", "/auth/logout"))
print("after logout", req(op, jar, "GET", "/api/client/account"))
print("checkpoint no session", req(op, jar, "POST", "/auth/login/checkpoint", {"confirmation_token": "x", "authentication_code": "123456"}))
print("checkpoint empty", req(op, jar, "POST", "/auth/login/checkpoint", {}))
print("forgot invalid", req(op, jar, "POST", "/auth/password", {"email": "nope"}))
print("forgot unknown", req(op, jar, "POST", "/auth/password", {"email": "nobody@example.com"}))
print("reset invalid", req(op, jar, "POST", "/auth/password/reset", {"email": "x", "password": "short", "password_confirmation": "no"}))
print("reset bad token", req(op, jar, "POST", "/auth/password/reset", {"token": "abc", "email": "admin@example.com", "password": "Password1234", "password_confirmation": "Password1234"}))
print("reset unknown user", req(op, jar, "POST", "/auth/password/reset", {"token": "abc", "email": "nobody@example.com", "password": "Password1234", "password_confirmation": "Password1234"}))
jar2, op2 = session()
req(op2, jar2, "GET", "/auth/login", accept="text/html")
for i in range(7):
    print("lockout", i, req(op2, jar2, "POST", "/auth/login", {"user": "admin", "password": "bad"}))
