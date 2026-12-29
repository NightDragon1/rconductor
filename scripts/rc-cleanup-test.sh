#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Tests rc-cleanup.sh against a server on 127.0.0.1 that plays forge, ghcr.io, Docker Hub
# and local registry (logins, pages, signatures). Cases per registry: list changes
# nothing; delete removes exactly the RCs that are final and only their parts, and every
# image that stays keeps its platforms and signatures; a second run finds nothing; an
# unreadable registry is left out. Also: missing or wrong login, no image. ghcr.io: orphans
# go, also without any RC; a 404 counts as deleted only if the entry is gone; new ones and what a tagged image needs indirectly stay.
# Never calls a real service. Needs python3.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
python3 -I - "$here/rc-cleanup.sh" <<'PY'
import json, hashlib, threading, subprocess, re, os, sys, tempfile, base64, time
from http.server import ThreadingHTTPServer, BaseHTTPRequestHandler
from urllib.parse import urlparse, parse_qs

SCRIPT = sys.argv[1]


def dg(b):
    return "sha256:" + hashlib.sha256(b).hexdigest()


class Repo:
    def __init__(s):
        s.m = {}
        s.t = {}

    def put(s, o, *tags):
        b = json.dumps(o).encode()
        d = dg(b)
        s.m[d] = b
        for t in tags:
            s.t[t] = d
        return d

    def image(s, seed, *tags, shared=None):
        ch = [shared or s.put({"cfg": seed + a}) for a in ("amd", "arm")]
        d = s.put({"manifests": [{"digest": c} for c in dict.fromkeys(ch)], "x": seed}, *tags)
        for x in [d] + list(dict.fromkeys(ch)):
            sig = s.put({"sig": x})
            s.put({"manifests": [{"digest": sig}], "for": x}, "sha256-" + x[7:])
        return d


def world():
    W = {}
    r = Repo()
    r.image("10", "1.0", "1.0.x")
    r.image("10rc1", "1.0-rc1")
    r.image("10rc2", "1.0-rc2")
    r.image("11", "1.1", "1.1.x", "1.x", "1.1-rc2")
    r.image("11rc1", "1.1-rc1")
    r.image("12rc", "1.2-rc1")
    r.image("09", "0.9", "0.9-rc1x")
    sh = r.put({"cfg": "sharedplat"})
    r.image("13", "1.3", shared=sh)
    r.image("13rc", "1.3-rc1", shared=sh)
    r.image("2", "2.0")
    r.image("2rc", "2.0-rc1")  # image final, no release
    # A signature of a signature: only an indirect way leads to it.
    top = r.t["sha256-" + r.t["1.0"][7:]]
    deep = r.put({"sig": "deep"})
    r.put({"manifests": [{"digest": deep}], "for": top}, "sha256-" + top[7:])
    # Attached by the field subject only, and one more attached to that one.
    sub = r.put({"cfg": "attached", "subject": {"digest": r.t["1.0"]}})
    sub2 = r.put({"cfg": "attached", "subject": {"digest": sub}})
    W["deep"] = {deep, r.t["sha256-" + top[7:]], sub, sub2}
    # Orphans: a whole image without a tag, and the signature of an image that is gone.
    before = set(r.m)
    r.image("lost")
    gone = r.put({"sig": "gone"})
    r.put({"manifests": [{"digest": gone}]}, "sha256-" + "ab" * 32)
    W["orphans"] = set(r.m) - before
    W["new"] = {r.put({"cfg": "release running"})}
    W["repo"] = r
    W["rel"] = [
        {"id": i, "tag_name": t, "draft": bool(dr), "assets": [{"name": "SHA256SUMS"}, {"name": "SHA256SUMS.sigstore.json"}]}
        for i, (t, dr) in enumerate(
            [
                ("v1.0", 0),
                ("v1.0-rc1", 0),
                ("v1.0-rc2", 0),
                ("v1.1", 0),
                ("v1.1-rc1", 0),
                ("v1.1-rc2", 0),
                ("v1.2-rc1", 0),
                ("v1.3", 0),
                ("v1.3-rc1", 0),
                ("v2.0", 1),
                ("v2.0-rc1", 0),
            ]
            + [("v0.%d" % k, 0) for k in range(20, 70)],
            100,
        )
    ]
    W["log"] = []
    W["fail"] = W["deny"] = W["gone"] = None
    return W


W = None


class H(BaseHTTPRequestHandler):
    def log_message(s, *a):
        pass

    def out(s, c, b=b"", h={}):
        if not isinstance(b, bytes):
            b = json.dumps(b).encode()
        s.send_response(c)
        for k, v in h.items():
            s.send_header(k, v)
        s.send_header("Content-Length", str(len(b)))
        s.end_headers()
        if s.command != "HEAD":
            s.wfile.write(b)

    def go(s):
        n = int(s.headers.get("Content-Length") or 0)
        body = s.rfile.read(n) if s.command == "POST" else b""
        u = urlparse(s.path)
        q = parse_qs(u.query)
        p = u.path
        a = s.headers.get("Authorization", "")
        r = W["repo"]
        host = "http://127.0.0.1:%d" % PORT
        if W["fail"] and re.search(W["fail"], s.command + " " + p):
            return s.out(500)
        if s.command == "DELETE":
            W["log"].append(p)
            if W["deny"] and re.search(W["deny"], p):  # no right to delete: 404 like GitHub
                return s.out(404)
        if p == "/v2/auth/token":
            j = json.loads(body)
            return (
                s.out(200, {"access_token": "hubjwt"})
                if j == {"identifier": "hu", "secret": 'h"p\\w'}
                else s.out(401)
            )
        if p == "/v2/":
            return s.out(401, h={"WWW-Authenticate": f'Bearer realm="{host}/auth",service="My Registry"'})
        if p == "/auth":
            assert q["service"] == ["My Registry"], q
            cred = base64.b64decode(a[6:]).decode() if a else ""
            sc = q["scope"][0]
            ok = "pull"
            if "delete" in sc and cred == 'cl:p"w':
                ok = "pull,delete"
            return s.out(200, {"token": ok})
        if p.startswith("/api/"):
            if a != "token T":
                return s.out(401)
            pg = int(q.get("page", ["1"])[0])
            sl = lambda l: l[(pg - 1) * 50 : pg * 50]
            if p.endswith("/releases"):
                return s.out(200, sl(W["rel"]))
            m = re.search(r"/releases/(\d+)$", p)
            if m and s.command == "GET":
                return s.out(200 if [x for x in W["rel"] if x["id"] == int(m[1])] else 404)
            if m:
                W["rel"] = [x for x in W["rel"] if x["id"] != int(m[1])]
                return s.out(204)
            ids = {d: i for i, d in enumerate(sorted(ALL))}
            m = re.search(r"/users/Own/packages/container/app/versions(?:/(\d+))?$", p)
            if m and m[1]:
                d = sorted(ALL)[int(m[1])]
                if s.command == "GET":
                    return s.out(200 if d in r.m else 404)
                r.m.pop(d)
                r.t = {t: x for t, x in r.t.items() if x != d}
                return s.out(204)
            if m:
                return s.out(
                    200,
                    sl(
                        [
                            {
                                "id": ids[d],
                                "name": d,
                                "updated_at": time.strftime(
                                    "%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() - (3600 if d in W["new"] else 90000))
                                ),
                                "metadata": {"container": {"tags": [t for t, x in r.t.items() if x == d]}},
                            }
                            for d in sorted(r.m)
                        ]
                    ),
                )
        m = re.match(r"/v2/repositories/ns/app/tags/(.+)/$", p)
        if m:
            if a != "Bearer hubjwt":
                return s.out(403)
            if s.command == "GET":
                return s.out(200 if m[1] in r.t else 404)
            if W["gone"] and m[1] in r.t:  # someone else was faster
                r.t.pop(m[1])
                return s.out(404)
            r.t.pop(m[1])
            return s.out(204)
        if a not in ("Bearer pull", "Bearer pull,delete"):
            return s.out(401)
        if p.endswith("/tags/list"):
            l = sorted(r.t)
            k = int(q.get("from", ["0"])[0])
            h = {}
            if k + 7 < len(l):
                h = {"Link": f'<{p}?n=7&from={k+7}>; rel="next"'}
            return s.out(200, {"tags": l[k : k + 7]}, h)
        m = re.search(r"/manifests/(.+)$", p)
        ref = m[1]
        if s.command == "DELETE":
            if "delete" not in a:
                return s.out(401)
            r.m.pop(ref)
            r.t = {t: x for t, x in r.t.items() if x != ref}
            return s.out(202)
        d = r.t.get(ref, ref)
        return s.out(200, r.m[d], {"Docker-Content-Digest": d}) if d in r.m else s.out(404)

    do_GET = do_HEAD = do_POST = do_DELETE = go


S = ThreadingHTTPServer(("127.0.0.1", 0), H)
PORT = S.server_port
threading.Thread(target=S.serve_forever, daemon=True).start()


def run(mode, kind, fail=None, fresh=True, deny=None, gone=None, none=False, **ex):
    global W, ALL
    if fresh:
        W = world()
        ALL = set(W["repo"].m)
    W["fail"], W["deny"], W["gone"] = fail, deny, gone
    W["log"] = []
    B = f"http://127.0.0.1:{PORT}"
    e = {
        "PATH": os.environ["PATH"],
        "API": B + "/api/v1",
        "TOKEN": "T",
        "GITHUB_REPOSITORY": "Own/App",
        "IMAGES": "App",
        "HUB_USER": "hu",
        "HUB_TOKEN": 'h"p\\w',
        "REGISTRY_USER": "cl",
        "REGISTRY_PASSWORD": 'p"w',
        "HUB_API_URL": B,
    }
    e.update(
        {
            "ghcr": {"GHCR": "true", "GHCR_URL": B},
            "hub": {"HUB_NS": "NS", "HUB_REGISTRY_URL": B},
            "reg": {"REGISTRY": f"127.0.0.1:{PORT}"},
        }[kind]
    )
    e.update(ex)
    d = tempfile.mkdtemp()
    if none:
        open(d + "/.image", "w").write("none\n")
    p = subprocess.run(["bash", SCRIPT, mode], env=e, capture_output=True, text=True, cwd=d)
    return p.returncode, p.stdout + p.stderr


def norm():
    return {t for t in W["repo"].t if not t.startswith("sha256-")}


KEEP = {"1.0", "1.0.x", "1.1", "1.1.x", "1.x", "1.1-rc2", "1.2-rc1", "0.9", "0.9-rc1x", "1.3", "2.0", "2.0-rc1"}


def intact():
    r = W["repo"]
    for t in norm():
        d = r.t[t]
        for x in [d] + [c["digest"] for c in json.loads(r.m[d]).get("manifests", [])]:
            assert x in r.m, (t, x)
            si = r.t["sha256-" + x[7:]]
            assert json.loads(r.m[si])["manifests"][0]["digest"] in r.m


for k in ("ghcr", "hub", "reg"):
    c, o = run("list", k)
    assert c == 0 and not W["log"], o
    c, o = run("delete", k)
    assert c == 0, o
    assert norm() == KEEP, (k, norm() ^ KEEP)
    intact()
    assert {x["tag_name"] for x in W["rel"] if "rc" in x["tag_name"]} == {"v1.2-rc1", "v2.0-rc1"}
    lost = {"sha256-" + d[7:] for d in W["orphans"]} | {"sha256-" + "ab" * 32} if k != "ghcr" else set()
    sig = [t for t in W["repo"].t if t.startswith("sha256-") and "sha256:" + t[7:] not in W["repo"].m and t not in lost]
    assert not sig, (k, sig)
    r = W["repo"]
    assert W["deep"] <= set(r.m) and W["new"] <= set(r.m), k
    if k == "ghcr":
        assert not W["orphans"] & set(r.m)
        reach, n = set(r.t.values()), 0
        while len(reach) != n:  # nothing orphaned: every manifest is reachable
            n = len(reach)
            for d in list(reach):
                reach.update(c["digest"] for c in json.loads(r.m[d]).get("manifests", []))
        assert set(r.m) == reach | W["new"] | W["deep"]
        assert "less than a day" in o, o
    c, o = run("delete", k, fresh=False)
    assert c == 0 and "Deleting: 0" in o and not W["log"], o
    c, o = run("delete", k, fail="(HEAD|GET) .*/manifests/1.0.x|sha256:")
    assert c == 1 and not [x for x in W["log"] if "releases" not in x], o
    print("ok:", k)
c, o = run("list", "ghcr")
assert o.count("orphan") == len(W["orphans"]) + 1, o
# Orphans without any RC; a part that cannot be read stops everything in this repository.
W = world()
W["repo"].t = {t: d for t, d in W["repo"].t.items() if "-rc" not in t or t == "1.1-rc2"}
W["rel"] = [x for x in W["rel"] if "-rc" not in x["tag_name"]]
ALL = set(W["repo"].m)
c, o = run("delete", "ghcr", fresh=False)
assert c == 0 and not W["orphans"] & set(W["repo"].m) and W["deep"] <= set(W["repo"].m), o
intact()
leaf = next(iter(world()["deep"]))
c, o = run("delete", "ghcr", fail="manifests/" + leaf)
assert c == 1 and not [x for x in W["log"] if "releases" not in x], o
c, o = run("delete", "reg", REGISTRY_PASSWORD="")
assert c == 1 and "FAIL" in o and "1.0-rc1" in norm()
c, o = run("delete", "hub", HUB_TOKEN="x")
assert c == 1 and "1.0-rc1" in norm()
for k, path in (("ghcr", "/versions/"), ("hub", "/tags/"), ("reg", "/manifests/"), ("ghcr", "/releases/")):
    c, o = run("delete", k, deny=path)
    assert c == 1 and "FAIL" in o and "still there" in o, (k, o)
    assert "1.0-rc1" in norm() or path == "/releases/", k
c, o = run("delete", "hub", gone=True)
assert c == 0 and "FAIL" not in o and "1.0-rc1" not in norm(), o
c, o = run("delete", "reg", fail="/releases")
assert c == 1 and not W["log"], o
c, o = run("delete", "reg", IMAGES="")
assert c == 0
# A final release without its files (its run goes on, or broke off) is not final yet.
for none, files in ((True, []), (True, [{"name": "SHA256SUMS"}]), (False, [])):
    W = world()
    ALL = set(W["repo"].m)
    for x in W["rel"]:
        if x["tag_name"] == "v1.0":
            x["assets"] = files
    c, o = run("delete", "reg", fresh=False, none=none)
    left = {x["tag_name"] for x in W["rel"] if "-rc" in x["tag_name"]}
    assert c == 0 and {"v1.0-rc1", "v1.0-rc2"} <= left and "v1.1-rc1" not in left, ("final release without files", none, files, o)
    assert none or "1.0-rc1" in norm(), ("final release without files", o)
print("rc-cleanup.sh: all cases ok")
PY
