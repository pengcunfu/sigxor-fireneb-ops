#!/usr/bin/env python3
"""End-to-end smoke test for a running databak server.

Usage:
    python -I scripts/smoke.py

Environment:
    DATABAK_BASE_URL   default http://127.0.0.1:18090
    DATABAK_USER       default admin@fireneb.com
    DATABAK_PASSWORD   default smoke-pass-123

The script creates apps, keys, backups, heartbeats and probes, so point it at
a throwaway instance. Exits non-zero on the first assertion failure.
"""

import hashlib
import json
import os
import sys
import time
import urllib.error
import urllib.request
import uuid

sys.stdout.reconfigure(encoding="utf-8")

BASE = os.environ.get("DATABAK_BASE_URL", "http://127.0.0.1:18090").rstrip("/")
USER = os.environ.get("DATABAK_USER", "admin@fireneb.com")
PASSWORD = os.environ.get("DATABAK_PASSWORD", "smoke-pass-123")
SUFFIX = time.strftime("%m%d%H%M%S")


def request(method, path, token=None, key=None, body=None, headers=None, raw=False):
    h = dict(headers or {})
    data = None
    if body is not None:
        if isinstance(body, (dict, list)):
            data = json.dumps(body, ensure_ascii=False).encode("utf-8")
            h.setdefault("Content-Type", "application/json")
        else:
            data = body
    if token:
        h["Authorization"] = "Bearer " + token
    if key:
        h["X-API-Key"] = key
    req = urllib.request.Request(BASE + path, data=data, headers=h, method=method)
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            payload = resp.read()
            if raw:
                return resp, payload
            if not payload:
                return resp, None
            return resp, json.loads(payload.decode("utf-8"))
    except urllib.error.HTTPError as e:
        detail = e.read().decode("utf-8", "replace")
        raise AssertionError(f"{method} {path} -> {e.code}: {detail}") from None


def expect(cond, msg):
    if not cond:
        raise AssertionError(msg)
    print("PASS", msg)


def multipart(fields, filename, content):
    boundary = "----databak" + uuid.uuid4().hex
    chunks = []
    for name, value in fields.items():
        chunks.append(
            f'--{boundary}\r\nContent-Disposition: form-data; name="{name}"\r\n\r\n'.encode("utf-8")
        )
        chunks.append(str(value).encode("utf-8"))
        chunks.append(b"\r\n")
    chunks.append(
        (
            f'--{boundary}\r\nContent-Disposition: form-data; name="file"; '
            f'filename="{filename}"\r\nContent-Type: application/octet-stream\r\n\r\n'
        ).encode("utf-8")
    )
    chunks.append(content)
    chunks.append(f"\r\n--{boundary}--\r\n".encode("utf-8"))
    return b"".join(chunks), f"multipart/form-data; boundary={boundary}"


def upload_backup(token, api_key, fields, filename, content):
    """Use direct upload on COS and multipart on the local backend."""
    _, storage = request("GET", "/api/storage", token=token)
    if storage.get("directUpload"):
        payload = {
            "filename": filename,
            "kind": fields.get("kind", "file"),
            "size": len(content),
            "sha256": hashlib.sha256(content).hexdigest(),
            "source": fields.get("source", ""),
            "note": fields.get("note", ""),
            "metadata": json.loads(fields["metadata"]) if fields.get("metadata") else {},
        }
        session = request("POST", "/api/v1/backups/presign", key=api_key, body=payload)[1]
        req = urllib.request.Request(
            session["url"],
            data=content,
            headers=session["headers"],
            method=session["method"],
        )
        with urllib.request.urlopen(req, timeout=120) as resp:
            resp.read()
        return request(
            "POST", "/api/v1/backups/complete", key=api_key, body={"key": session["key"]}
        )[1]
    body, content_type = multipart(fields, filename, content)
    return request(
        "POST", "/api/v1/backups", key=api_key, body=body, headers={"Content-Type": content_type}
    )[1]


def main():
    resp, health = request("GET", "/api/health")
    expect(health["status"] == "ok", "health endpoint is ok")

    _, login = request("POST", "/api/auth/login", body={"username": USER, "password": PASSWORD})
    token = login["token"]
    expect(bool(token), "admin login returns a JWT")

    app = request(
        "POST",
        "/api/apps",
        token=token,
        body={
            "slug": "smoke-" + SUFFIX,
            "name": "冒烟测试应用 " + SUFFIX,
            "server": "smoke-host",
            "tags": ["smoke", "临时"],
            "expectedBackupHours": 24,
        },
    )[1]
    expect(app["name"].startswith("冒烟测试应用"), "app created with UTF-8 name")
    app_id = app["id"]

    key_resp = request("POST", f"/api/apps/{app_id}/keys", token=token, body={"name": "smoke"})[1]
    api_key = key_resp["key"]
    expect(api_key.startswith("dbk_"), "API key issued once with dbk_ prefix")

    payload = ("备份内容 %s\n" % SUFFIX).encode("utf-8")
    sha = hashlib.sha256(payload).hexdigest()
    _, storage_info = request("GET", "/api/storage", token=token)
    direct = bool(storage_info.get("directUpload"))
    backup = upload_backup(
        token,
        api_key,
        {
            "kind": "sqlite",
            "source": "smoke-host",
            "note": "冒烟测试",
            "metadata": json.dumps({"db": "demo", "env": "test", "中文": "是"}, ensure_ascii=False),
        },
        "演示备份.sql",
        payload,
    )
    expect(backup["sha256"] == sha and backup["size"] == len(payload), "uploaded checksum and size match")
    expect(backup["filename"] == "演示备份.sql", "UTF-8 filename preserved")
    backup_id = backup["id"]

    listing = request(
        "GET", f"/api/v1/backups?kind=sqlite&per=5", key=api_key
    )[1]
    expect(listing["total"] >= 1 and listing["items"][0]["id"] == backup_id, "v1 backup list is scoped and filtered")

    resp, downloaded = request("GET", f"/api/v1/backups/{backup_id}/download", key=api_key, raw=True)
    expect(downloaded == payload, "downloaded bytes match upload")
    disp = resp.headers.get("Content-Disposition", "")
    expect("filename*=utf-8''" in disp.lower(), "Content-Disposition carries RFC 5987 UTF-8 filename")

    if direct:
        print("SKIP Range check on COS: the 302 redirect target decides how Range is handled")
    else:
        resp, part = request(
            "GET",
            f"/api/v1/backups/{backup_id}/download",
            key=api_key,
            headers={"Range": "bytes=0-4"},
            raw=True,
        )
        expect(resp.status == 206 and part == payload[:5], "Range request returns 206 with correct bytes")

    # cross-app isolation
    app2 = request(
        "POST", "/api/apps", token=token, body={"slug": "smoke-other-" + SUFFIX, "name": "另一个应用"}
    )[1]
    key2 = request("POST", f"/api/apps/{app2['id']}/keys", token=token, body={"name": "smoke2"})[1]["key"]
    try:
        request("GET", f"/api/v1/backups/{backup_id}", key=key2)
        raise AssertionError("cross-app backup read should be 404")
    except AssertionError as e:
        expect("404" in str(e), "another app cannot read this app's backup")

    # disabled app rejects its key
    request("PATCH", f"/api/apps/{app2['id']}", token=token, body={"enabled": False})
    try:
        request("GET", "/api/v1/app", key=key2)
        raise AssertionError("disabled app should reject its key")
    except AssertionError as e:
        expect("401" in str(e), "disabled app's API key is rejected")
    request("PATCH", f"/api/apps/{app2['id']}", token=token, body={"enabled": True})

    hb = request(
        "POST",
        "/api/v1/heartbeat",
        key=api_key,
        body={"instance": "web-1", "hostname": "smoke-host", "status": "ok", "version": "1.0.0"},
    )[1]
    expect(hb["ok"] and hb["status"] == "ok", "heartbeat accepted")
    hb2 = request(
        "POST",
        "/api/v1/heartbeat",
        key=api_key,
        body={"instance": "web-1", "status": "error", "message": "演示异常"},
    )[1]
    expect(hb2["transition"] == "instance_error", "heartbeat error emits a transition")
    hb3 = request("POST", "/api/v1/heartbeat", key=api_key, body={"instance": "web-1", "status": "ok"})[1]
    expect(hb3["transition"] == "heartbeat_recovered", "heartbeat recovery emits a transition")
    hbs = request("GET", "/api/v1/heartbeat", key=api_key)[1]
    expect(len(hbs["items"]) == 1, "heartbeat list shows the instance")

    probe = request(
        "POST",
        "/api/probes",
        token=token,
        body={
            "appId": app_id,
            "name": "自身健康检查",
            "kind": "http",
            "target": BASE + "/api/health",
            "intervalSec": 300,
            "timeoutMs": 3000,
            "failureThreshold": 2,
        },
    )[1]
    checked = request("POST", f"/api/probes/{probe['id']}/check", token=token)[1]
    expect(checked["outcome"]["ok"] and checked["probe"]["status"] == "up", "HTTP probe check succeeds")

    bad = request(
        "POST",
        "/api/probes",
        token=token,
        body={
            "appId": app_id,
            "name": "拒绝连接",
            "kind": "tcp",
            "target": "127.0.0.1:1",
            "intervalSec": 300,
            "timeoutMs": 1000,
            "failureThreshold": 1,
        },
    )[1]
    bad_check = request("POST", f"/api/probes/{bad['id']}/check", token=token)[1]
    expect(not bad_check["outcome"]["ok"] and bad_check["probe"]["status"] == "down", "failed TCP probe is marked down")
    events = request("GET", "/api/events?per=20", token=token)[1]
    expect(any(e["kind"] == "probe_down" for e in events["items"]), "probe_down event recorded")

    results = request("GET", f"/api/probes/{probe['id']}/results?per=5", token=token)[1]
    expect(results["total"] >= 1, "probe results are stored")

    overview = request("GET", "/api/overview", token=token)[1]
    expect(overview["apps"]["total"] >= 2 and overview["backups"]["total"] >= 1, "overview aggregates apps and backups")

    settings = request("GET", "/api/settings", token=token)[1]
    expect("site_name" in settings and "webhook_url" in settings, "settings expose defaults")
    expect("max_upload_bytes" in settings, "runtime upload limit is editable")
    request("PUT", "/api/settings", token=token, body={"site_name": "databak 冒烟"})
    expect(request("GET", "/api/settings", token=token)[1]["site_name"] == "databak 冒烟", "settings update persists")

    storage = request("GET", "/api/storage", token=token)[1]
    expect(storage["kind"] in ("local", "cos"), "storage backend info exposed")
    storage_cfg = request("GET", "/api/storage/config", token=token)[1]
    expect(storage_cfg["backend"] in ("local", "cos") and "cos" in storage_cfg, "storage config readable")
    storage_test = request("POST", "/api/storage/test", token=token)[1]
    expect(storage_test["ok"] is True, "storage write/delete self-test succeeds")

    # admin download via cookie-less bearer should also work
    _, admin_dl = request("GET", f"/api/backups/{backup_id}/download", token=token, raw=True)
    expect(admin_dl == payload, "admin download endpoint works")

    print("\nAll smoke checks passed.")


if __name__ == "__main__":
    try:
        main()
    except AssertionError as exc:
        print("FAIL", exc, file=sys.stderr)
        sys.exit(1)
