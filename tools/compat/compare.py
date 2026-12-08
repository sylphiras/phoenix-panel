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
"""
import json
import sys
import urllib.error
import urllib.request


def call(base, token, method, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(base + path, data=data, method=method)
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


def main():
    ptero, phoenix, token, cases_file = sys.argv[1:5]
    cases = json.load(open(cases_file))
    hosts = [ptero, phoenix]
    failures = 0
    for case in cases:
        results = []
        for base in (ptero, phoenix):
            status, body = call(base, token, case["method"], case["path"], case.get("body"))
            if "cleanup" in case and isinstance(body, dict) and status < 300:
                c = case["cleanup"]
                cid = (body.get("attributes") or {}).get("id")
                call(base, token, c["method"], c["path"].replace("{id}", str(cid)))
            results.append((status, normalize(body, set(case.get("normalize", [])), hosts)))
        (s1, b1), (s2, b2) = results
        problems = []
        if s1 != s2:
            problems.append(f"status {s1} != {s2}")
        problems += diff(b1, b2)
        if problems:
            failures += 1
            print(f"FAIL {case['name']}")
            for p in problems[:15]:
                print("   ", p)
        else:
            print(f"ok   {case['name']}")
    print(f"\n{len(cases) - failures}/{len(cases)} cases match")
    sys.exit(1 if failures else 0)


if __name__ == "__main__":
    main()
