#!/usr/bin/env python3
"""Send the same API requests to a real Pterodactyl panel and to Phoenix,
both using the same database, and report any difference in status code or
JSON body.

    python3 compare.py http://127.0.0.1:8090 http://127.0.0.1:8091 <token> cases.json

Each case is {"name", "method", "path", "body"?, "normalize"?: [keys],
"cleanup"?: {"method","path"}}. Values of keys listed in "normalize" are
replaced before comparing (for ids and timestamps that differ because both
panels create their own rows). "{id}" in a cleanup path is replaced with the
created object's attributes.id.

A scenario is {"scenario": name, "normalize"?: [keys], "steps": [case...]}.
Its steps run in order against Pterodactyl, then against Phoenix, so each
panel works on its own rows. A step may have "capture": {"var": "dotted.path"}
to save a value from its response; "{var}" in later paths and string body
values is replaced with it. Steps with "compare": false only set things up. "before_sql" statements
run (through $COMPAT_MYSQL, default "mysql -uroot ptero") before each
panel's run, to reset state such as the activity log. A case or step with
"deviation": "why" documents an intentional difference and is not compared.
"""
import json
import sys
import urllib.error
import urllib.request


def call(base, token, method, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(base + path, data=data, method=method)
    if isinstance(token, tuple):
        # ("raw", header): a literal Authorization header, or none at all.
        if token[1] is not None:
            req.add_header("Authorization", token[1])
    else:
        req.add_header("Authorization", "Bearer " + token)
    req.add_header("Accept", "application/json")
    req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            raw = resp.read()
            status = resp.status
    except urllib.error.HTTPError as e:
        raw = e.read()
        status = e.code
    try:
        parsed = json.loads(raw) if raw.strip() else None
    except ValueError:
        parsed = {"<non-json>": raw[:300].decode(errors="replace")}
    return status, parsed


def normalize(value, keys, hosts):
    if isinstance(value, dict):
        return {k: ("<norm>" if k in keys else normalize(v, keys, hosts)) for k, v in value.items()}
    if isinstance(value, list):
        return [normalize(v, keys, hosts) for v in value]
    if isinstance(value, str):
        for h in hosts:
            value = value.replace(h, "<host>")
    return value


def diff(a, b, path=""):
    out = []
    if type(a) is not type(b):
        return [f"{path}: {json.dumps(a)[:200]} != {json.dumps(b)[:200]}"]
    if isinstance(a, dict):
        if list(a.keys()) != list(b.keys()) and set(a.keys()) == set(b.keys()):
            out.append(f"{path}: key order {list(a.keys())} != {list(b.keys())}")
        for k in sorted(set(a) | set(b)):
            if k not in a:
                out.append(f"{path}.{k}: missing in pterodactyl")
            elif k not in b:
                out.append(f"{path}.{k}: missing in phoenix")
            else:
                out += diff(a[k], b[k], f"{path}.{k}")
    elif isinstance(a, list):
        if len(a) != len(b):
            out.append(f"{path}: length {len(a)} != {len(b)}")
        for i, (x, y) in enumerate(zip(a, b)):
            out += diff(x, y, f"{path}[{i}]")
    elif a != b:
        out.append(f"{path}: {json.dumps(a)[:200]} != {json.dumps(b)[:200]}")
    return out


def lookup(value, path):
    for part in path.split("."):
        if isinstance(value, list):
            value = value[int(part)]
        elif isinstance(value, dict):
            value = value.get(part)
        else:
            return None
    return value


def totp(secret, offset=0):
    import base64, hashlib, hmac, struct, time
    key = base64.b32decode(secret.upper() + "=" * (-len(secret) % 8))
    h = hmac.new(key, struct.pack(">Q", int(time.time()) // 30 + offset), hashlib.sha1).digest()
    o = h[-1] & 15
    return "%06d" % ((struct.unpack(">I", h[o:o + 4])[0] & 0x7FFFFFFF) % 1000000)


def substitute(value, env):
    if isinstance(value, dict):
        return {k: substitute(v, env) for k, v in value.items()}
    if isinstance(value, list):
        return [substitute(v, env) for v in value]
    if isinstance(value, str):
        for k, v in env.items():
            if value == "{totp:" + k + "}":
                return totp(str(v))
            if value == "{" + k + "}":
                return v
            value = value.replace("{" + k + "}", str(v))
    return value


def run_sql(statements):
    import os, shlex, subprocess
    cmd = shlex.split(os.environ.get("COMPAT_MYSQL", "mysql -uroot ptero"))
    for stmt in statements:
        subprocess.run(cmd + ["-e", stmt], check=True)


def token_for(step, token):
    """A step or case with "as": "name" uses the token given as
    name=token in $COMPAT_TOKENS (comma separated). "auth": "<header>" sends
    that literal Authorization header instead, and "auth": null sends none."""
    import os
    if "auth" in step:
        return ("raw", step["auth"])
    if "as" not in step:
        return token
    pairs = dict(p.split("=", 1) for p in os.environ.get("COMPAT_TOKENS", "").split(",") if "=" in p)
    return pairs[step["as"]]


def run_scenario(base, token, scenario):
    """A scenario's "sleep" waits that many seconds first (to let per-server
    throttles reset); a step's "sql" runs statements before that step."""
    import time
    time.sleep(scenario.get("sleep", 0))
    run_sql(scenario.get("before_sql", []))
    env, out = {}, []
    for step in scenario["steps"]:
        run_sql(step.get("sql", []))
        status, body = call(base, token_for(step, token), step["method"], substitute(step["path"], env), substitute(step.get("body"), env))
        for var, path in step.get("capture", {}).items():
            env[var] = lookup(body, path)
        out.append((status, body))
    return out


def report(name, results, keys, hosts, deviation=None):
    (s1, b1), (s2, b2) = [(s, normalize(b, keys, hosts)) for s, b in results]
    if deviation:
        # A known, intentional difference (usually a Pterodactyl bug).
        print(f"dev  {name}: {deviation}")
        return True
    problems = []
    if s1 != s2:
        problems.append(f"status {s1} != {s2}")
    problems += diff(b1, b2)
    if problems:
        print(f"FAIL {name}")
        for p in problems[:15]:
            print("   ", p)
        return False
    print(f"ok   {name}")
    return True


def main():
    ptero, phoenix, token, cases_file = sys.argv[1:5]
    cases = json.load(open(cases_file))
    hosts = [ptero, phoenix]
    failures = 0
    total = 0
    for case in cases:
        if "scenario" in case:
            a = run_scenario(ptero, token, case)
            b = run_scenario(phoenix, token, case)
            keys = set(case.get("normalize", []))
            for step, ra, rb in zip(case["steps"], a, b):
                if step.get("compare", True):
                    total += 1
                    if not report(f"{case['scenario']}: {step['name']}", [ra, rb], keys | set(step.get("normalize", [])), hosts, step.get("deviation")):
                        failures += 1
            continue
        total += 1
        results = []
        for base in (ptero, phoenix):
            status, body = call(base, token_for(case, token), case["method"], case["path"], case.get("body"))
            if "cleanup" in case and isinstance(body, dict) and status < 300:
                c = case["cleanup"]
                cid = (body.get("attributes") or {}).get("id")
                call(base, token, c["method"], c["path"].replace("{id}", str(cid)))
            results.append((status, body))
        if not report(case["name"], results, set(case.get("normalize", [])), hosts, case.get("deviation")):
            failures += 1
    print(f"\n{total - failures}/{total} cases match")
    sys.exit(1 if failures else 0)


if __name__ == "__main__":
    main()
