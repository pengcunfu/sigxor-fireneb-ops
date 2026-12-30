#!/usr/bin/env python3
"""End-to-end smoke test for a running SigxorOperations local HTTP service.

Usage:
    python -I scripts/smoke.py

Environment:
    SIGXOROPERATIONS_BASE_URL   default http://127.0.0.1:18090 (desktop listen_port)
    SIGXOROPERATIONS_USER       default admin@fireneb.com
    SIGXOROPERATIONS_PASSWORD   default smoke-pass-123

The script creates apps, keys, backups, heartbeats and probes, so point it at
a throwaway instance. Exits non-zero on the first assertion failure.
"""

import hashlib
import json
import os
import re
import sys
import time
import urllib.error
import urllib.request
import uuid

sys.stdout.reconfigure(encoding="utf-8")

BASE = os.environ.get("SIGXOROPERATIONS_BASE_URL", "http://127.0.0.1:18090").rstrip("/")
USER = os.environ.get("SIGXOROPERATIONS_USER", "admin@fireneb.com")
PASSWORD = os.environ.get("SIGXOROPERATIONS_PASSWORD", "smoke-pass-123")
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
    boundary = "----sigxoroperations" + uuid.uuid4().hex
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
    expect(api_key.startswith("sxo_"), "API key issued once with sxo_ prefix")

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
    request("PUT", "/api/settings", token=token, body={"site_name": "sigxoroperations 冒烟"})
    expect(request("GET", "/api/settings", token=token)[1]["site_name"] == "sigxoroperations 冒烟", "settings update persists")

    storage = request("GET", "/api/storage", token=token)[1]
    expect(storage["kind"] in ("local", "cos"), "storage backend info exposed")
    storage_cfg = request("GET", "/api/storage/config", token=token)[1]
    expect(storage_cfg["backend"] in ("local", "cos") and "cos" in storage_cfg, "storage config readable")
    storage_test = request("POST", "/api/storage/test", token=token)[1]
    expect(storage_test["ok"] is True, "storage write/delete self-test succeeds")

    # admin download via cookie-less bearer should also work
    _, admin_dl = request("GET", f"/api/backups/{backup_id}/download", token=token, raw=True)
    expect(admin_dl == payload, "admin download endpoint works")

    run_agent_checks(token, api_key)
    run_license_checks(token)

    print("\nAll smoke checks passed.")


def code_of(fn):
    """Run fn() and return the HTTP status code, swallowing the expected
    AssertionError raised by request() on non-2xx responses."""
    try:
        fn()
        return 200
    except AssertionError as exc:
        m = re.search(r"-> (\d+):", str(exc))
        return int(m.group(1)) if m else 0


def run_agent_checks(token, api_key):
    print("\nagent monitoring:")
    _, host = request("POST", "/api/hosts", token=token, body={"name": "smoke-host"})
    host_id = host["id"]
    _, key = request("POST", f"/api/hosts/{host_id}/keys", token=token)
    agent_key = key["key"]

    # Rule first: it must exist before the report lands for the engine to see it.
    request("POST", "/api/metric-rules", token=token, body={
        "name": "smoke-cpu", "hostId": host_id, "metric": "cpu_usage",
        "operator": "gt", "threshold": 5, "durationTicks": 1, "severity": "info",
    })

    report = {
        "machineId": "smoke-machine-1", "hostname": "smoke-host", "os": "linux",
        "osVersion": "test", "arch": "amd64", "agentVersion": "smoke",
        "snapshot": {
            "ts": int(time.time() * 1000), "cpuUsage": 10.0, "cpuCores": 4,
            "memTotal": 8589934592, "memUsed": 4294967296, "memAvail": 4294967296,
            "memUsagePct": 50.0, "netRxBps": 1024, "netTxBps": 2048, "uptimeSec": 60,
            "disks": [{"mount": "/", "total": 100, "used": 25, "usedPct": 25.0}],
        },
        "processes": [{"pid": 1, "name": "smoked", "cpuPercent": 1.0, "memPercent": 0.5}],
        "services": [{"name": "smoked.service", "isActive": True, "activeState": "active"}],
    }
    resp, body = request("POST", "/api/v1/agent/report", headers={"X-Agent-Key": agent_key}, body=report)
    expect(resp.status == 200 and body["status"] == "online", "agent report accepted and host online")
    expect(code_of(lambda: request("POST", "/api/v1/agent/report", body=report)) == 401,
           "agent report without key is rejected")
    expect(code_of(lambda: request("POST", "/api/v1/agent/report", key=agent_key, body=report)) == 401,
           "agent key cannot be used as app key")

    _, detail = request("GET", f"/api/hosts/{host_id}", token=token)
    expect(detail["status"] == "online" and detail["os"] == "linux", "host detail shows agent data")
    _, hist = request("GET", f"/api/hosts/{host_id}/metrics/history?metric=cpu_usage", token=token)
    expect(len(hist["points"]) >= 1, "metric history returns points")
    _, procs = request("GET", f"/api/hosts/{host_id}/processes", token=token)
    expect(procs["items"][0]["name"] == "smoked", "process sample stored")

    events = request("GET", "/api/events?per=20", token=token)[1]
    expect(any(e["kind"] == "metric_firing" for e in events["items"]), "metric rule fired on report")


def run_license_checks(token):
    print("\nlicense:")
    _, lic = request("POST", "/api/licenses", token=token, body={
        "machine_code": "SMOKE-MACHINE-01", "name": "smoke", "days": 365,
    })
    license_id = lic["id"]
    resp, body = request("POST", "/api/v1/licenses/verify", body={"machine_code": "SMOKE-MACHINE-01"})
    expect(resp.status == 200 and body["status"] == "success" and body["days_remaining"] >= 364,
           "license verify ok")
    expect(code_of(lambda: request("POST", "/api/v1/licenses/verify", body={"machine_code": "SMOKE-UNKNOWN-01"})) == 404,
           "unknown machine 404")
    expect(code_of(lambda: request("POST", f"/api/licenses/{license_id}/revoke", token=token)) == 200,
           "license revoked")
    expect(code_of(lambda: request("POST", "/api/v1/licenses/verify", body={"machine_code": "SMOKE-MACHINE-01"})) == 403,
           "revoked license verify 403")
    expect(code_of(lambda: request("POST", f"/api/licenses/{license_id}/restore", token=token)) == 200,
           "license restored")
    expect(code_of(lambda: request("POST", f"/api/licenses/{license_id}/extend", token=token, body={"days": 30})) == 200,
           "license extended")
    _, stats = request("GET", "/api/licenses/stats", token=token)
    expect(stats["total"] >= 1 and stats["active"] >= 1, "license stats aggregate")
    _, audits = request("GET", "/api/license-audits", token=token)
    expect(len(audits["items"]) >= 3, "license audit log recorded")


if __name__ == "__main__":
    try:
        main()
    except AssertionError as exc:
        print("FAIL", exc, file=sys.stderr)
        sys.exit(1)
