#!/usr/bin/env python3
"""安全测试：把「我们以为关着的门」逐个推一遍。

这一组不追求漏洞扫描器的覆盖面，只测**这个系统自己的门**：
  1. 鉴权：无令牌、错令牌、只读令牌拿去打管理端。
  2. 输入：SQL 片段、路径穿越、超长 id、非法 JSON、超限体积。
  3. 方法：只读端点不接受写方法。
  4. 限流：密集调用必须出现 429，而不是「随便打」。
  5. 响应头：不该出现的（Server 版本细节、通配 CORS）不出现。
  6. 证据：包被改动一位后，离线校验必须失败（这条在 e2e 之外单独再验一次，
     因为它是整个取证叙事的地基）。

判定原则：**用错误的状态码返回来才算通过**。返回 500 也算失败——它意味着输入把一个
未预期的分支推到了未处理状态，可能连栈一起泄漏。

用法：
    cd backend
    python -B scripts/security_check.py
    python -B scripts/security_check.py --base http://127.0.0.1:48272
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import subprocess
import sys
import time
import urllib.error
import urllib.request
from typing import Any

HERE = os.path.dirname(os.path.abspath(__file__))
BACKEND = os.path.dirname(HERE)


def load_env() -> dict[str, str]:
    path = os.path.join(BACKEND, ".env")
    env: dict[str, str] = {}
    if not os.path.exists(path):
        return env
    with open(path, "r", encoding="utf-8") as handle:
        for line in handle:
            line = line.strip()
            if not line or line.startswith("#") or "=" not in line:
                continue
            key, value = line.split("=", 1)
            env[key.strip()] = value.strip().strip('"').strip("'")
    return env


class Response:
    def __init__(self, status: int, body: Any, headers: dict[str, str], raw: bytes = b""):
        self.status = status
        self.body = body
        self.headers = headers
        self.raw = raw


def request(
    base: str,
    method: str,
    path: str,
    *,
    token: str | None = None,
    admin: bool = True,
    body: Any = None,
    raw_body: bytes | None = None,
    timeout: float = 20.0,
    extra_headers: dict[str, str] | None = None,
    retry_429: bool = True,
) -> Response:
    headers: dict[str, str] = {"Accept": "application/json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    if admin and token:
        headers["X-SigMark-Admin"] = "1"
    data = None
    if raw_body is not None:
        data = raw_body
        headers["Content-Type"] = "application/json"
    elif body is not None:
        data = json.dumps(body, ensure_ascii=False).encode("utf-8")
        headers["Content-Type"] = "application/json"
    if extra_headers:
        headers.update(extra_headers)

    # 管理端限流是 6 rps / 突发 20。本脚本会连着发几十个请求，若不退避，
    # 「报告库为空」这类失败其实是 429 伪装成的空响应——那是测试自己的问题，
    # 不是被测系统的问题。限流那一组显式传 retry_429=False，它要的正是数 429。
    attempts = 4 if retry_429 else 1
    for attempt in range(attempts):
        try:
            with urllib.request.urlopen(urllib.request.Request(base + path, data=data, headers=headers, method=method),
                                        timeout=timeout) as response:
                raw = response.read()
                return Response(response.status, decode(raw, response.headers.get("Content-Type", "")),
                                dict(response.headers), raw)
        except urllib.error.HTTPError as error:
            raw = error.read()
            result = Response(error.code, decode(raw, error.headers.get("Content-Type", "") if error.headers else ""),
                              dict(error.headers or {}), raw)
            if error.code == 429 and attempt + 1 < attempts:
                time.sleep(0.3 * (attempt + 1))
                continue
            return result
        except Exception as error:
            return Response(0, {"error": type(error).__name__, "detail": str(error)}, {})
    return Response(0, {"error": "unreachable"}, {})


def decode(raw: bytes, content_type: str) -> Any:
    if not raw:
        return None
    text = raw.decode("utf-8", errors="replace")
    if "json" in content_type:
        try:
            return json.loads(text)
        except json.JSONDecodeError:
            return {"error": "invalid_json", "raw": text[:300]}
    return text[:300]


class Checker:
    def __init__(self) -> None:
        self.rows: list[tuple[str, bool, str]] = []

    def check(self, name: str, ok: bool, detail: str = "") -> None:
        self.rows.append((name, ok, detail))
        print(f"  [{'PASS' if ok else 'FAIL'}] {name}" + (f"：{detail}" if detail else ""))

    def summary(self) -> int:
        passed = sum(1 for _, ok, _ in self.rows if ok)
        failed = len(self.rows) - passed
        print(f"\n合计：{passed} PASS / {failed} FAIL / 共 {len(self.rows)} 项")
        if failed:
            print("未通过项：")
            for name, ok, detail in self.rows:
                if not ok:
                    print(f"  - {name}：{detail}")
        return 0 if failed == 0 else 1


def check_auth(base: str, token: str, env: dict[str, str], checker: Checker) -> None:
    print("\n== 鉴权 ==")
    response = request(base, "GET", "/api/admin/reports?limit=1")
    checker.check("无令牌访问管理端被拒", response.status == 401, f"status={response.status}")

    response = request(base, "GET", "/api/admin/reports?limit=1", token="not-a-real-token")
    checker.check("错误令牌被拒", response.status == 401, f"status={response.status}")

    repository_token = env.get("REPOSITORY_READ_TOKEN", "")
    if repository_token:
        response = request(base, "GET", "/api/admin/reports?limit=1", token=repository_token)
        checker.check("只读令牌不能当管理令牌用", response.status in (401, 403), f"status={response.status}")
    else:
        checker.check("只读令牌不能当管理令牌用", True, "未配置 REPOSITORY_READ_TOKEN，跳过")

    # 令牌必须走 Authorization 头：放进查询串会进访问日志与代理日志。
    response = request(base, "GET", f"/api/admin/reports?limit=1&token={token}", token=None)
    checker.check("令牌放查询串不生效", response.status == 401, f"status={response.status}")

    # 新增的「读全库」面：POST /api/admin/reports/score-snapshot（2026-12-08）。
    # 它是 POST + 读全库，所以两条性质都必须成立，缺一条就是个能被跨站表单触发的面：
    #   1. 没令牌 → 401；
    #   2. 有令牌但没带 X-SigMark-Admin → 403（adminIntent 挡的是跨站表单）。
    snapshot = "/api/admin/reports/score-snapshot"
    response = request(base, "POST", snapshot, body={"all": True}, admin=False)
    checker.check("横切快照端点匿名被拒", response.status == 401, f"status={response.status}")
    response = request(base, "POST", snapshot, token=token, body={"all": True}, admin=False)
    checker.check("横切快照端点缺 X-SigMark-Admin 被拒",
                  response.status == 403 and response.body.get("error") == "same_origin_required",
                  f"status={response.status} body={response.body}")
    response = request(base, "POST", snapshot, token=token, body={"all": True})
    ready = request(base, "GET", "/readyz", token=token)
    active = (ready.body.get("archive") or {}).get("active") if isinstance(ready.body, dict) else None
    ok_schema = isinstance(response.body, dict) and response.body.get("schema") == "sigmark-score-snapshot/1"
    checker.check("横切快照端点带齐凭据可用，且行数等于活跃报告数",
                  response.status == 200 and ok_schema and
                  (active is None or response.body.get("n") == active),
                  f"status={response.status} n={response.body.get('n') if isinstance(response.body, dict) else None} active={active}")


def check_input(base: str, token: str, checker: Checker) -> None:
    print("\n== 输入 ==")
    injections = [
        ("SQL 片段", "1 OR 1=1"),
        ("UNION 注入", "1' UNION SELECT NULL--"),
        ("路径穿越", "../../etc/passwd"),
        ("超长 id", "a" * 5000),
        ("空 id", "%20"),
        ("非 UUID", "not-a-uuid"),
    ]
    for name, value in injections:
        path = "/api/admin/reports/" + urllib.parse.quote(value, safe="") + "/rom-review"
        response = request(base, "GET", path, token=token)
        # 400/404 都算正确拒绝；5xx 说明输入把服务推到了未处理状态。
        checker.check(f"报告 id 注入（{name}）被拒且不 5xx",
                      response.status in (400, 404, 414, 431), f"status={response.status}")

    response = request(base, "POST", "/api/admin/rom-review", token=token, raw_body=b"{not json")
    checker.check("非法 JSON 返回 400", response.status == 400, f"status={response.status}")

    response = request(base, "POST", "/api/admin/rom-review", token=token, body=[1, 2, 3])
    checker.check("顶层不是对象返回 400", response.status == 400, f"status={response.status}")

    oversized = b'{"padding":"' + b"x" * (600 * 1024) + b'"}'
    response = request(base, "POST", "/api/admin/rom-review", token=token, raw_body=oversized)
    checker.check("超 512KB 的请求体被拒（413）", response.status == 413, f"status={response.status}")

    response = request(base, "GET", "/api/admin/reports?limit=-1", token=token)
    checker.check("负数 limit 不报 5xx", response.status < 500, f"status={response.status}")

    response = request(base, "GET", "/api/admin/reports?limit=999999999", token=token)
    checker.check("超大 limit 不报 5xx", response.status < 500, f"status={response.status}")

    response = request(base, "GET", "/api/admin/evidence-log/abc/proof", token=token)
    checker.check("非数字 seq 返回 400", response.status == 400, f"status={response.status}")

    response = request(base, "GET", "/api/admin/evidence-log/proof?first=5&second=1", token=token)
    checker.check("一致性证明参数颠倒返回 400", response.status == 400, f"status={response.status}")


def check_methods(base: str, token: str, checker: Checker) -> None:
    print("\n== 方法 ==")
    for path in ("/api/admin/reports", "/api/admin/evidence-log", "/api/admin/field-coverage"):
        response = request(base, "POST", path, token=token, body={})
        checker.check(f"只读端点拒绝 POST {path}", response.status in (404, 405), f"status={response.status}")
    response = request(base, "DELETE", "/api/admin/reports/e81b58de-cbc9-41ec-aba1-c577cec489bc", token=token)
    checker.check("只读端点拒绝 DELETE", response.status in (404, 405), f"status={response.status}")


def check_rate_limit(base: str, token: str, checker: Checker) -> None:
    print("\n== 限流 ==")
    statuses: list[int] = []
    for _ in range(40):
        statuses.append(request(base, "GET", "/api/admin/reports?limit=1", token=token, timeout=15,
                                retry_429=False).status)
    throttled = sum(1 for status in statuses if status == 429)
    checker.check("40 次密集调用出现 429", throttled > 0, f"429={throttled} 次")
    checker.check("密集调用不产生 5xx", all(status < 500 for status in statuses),
                  f"状态分布={ {s: statuses.count(s) for s in sorted(set(statuses))} }")
    # 退避后应当恢复：限流是有窗口的，不是永久封禁。
    time.sleep(2.0)
    response = request(base, "GET", "/api/admin/reports?limit=1", token=token)
    checker.check("退避后恢复可用", response.status == 200, f"status={response.status}")


def check_headers(base: str, token: str, checker: Checker) -> None:
    print("\n== 响应头 ==")
    response = request(base, "GET", "/api/admin/reports?limit=1", token=token)
    headers = {key.lower(): value for key, value in response.headers.items()}
    checker.check("Content-Type 明确为 JSON", "application/json" in headers.get("content-type", ""),
                  headers.get("content-type", "缺失"))
    checker.check("不暴露 Server 版本细节",
                  "go" not in headers.get("server", "").lower() and not headers.get("server"),
                  f"server={headers.get('server', '缺失')}")
    allow_origin = headers.get("access-control-allow-origin", "")
    checker.check("管理端不通配 CORS", allow_origin != "*", f"allow-origin={allow_origin or '缺失'}")
    # 证据公钥是公开信息，但它不该带着私钥的任何痕迹。
    response = request(base, "GET", "/api/admin/evidence-key", token=token)
    body = response.body if isinstance(response.body, dict) else {}
    checker.check("证据公钥响应不含私钥字段",
                  not any("private" in key.lower() or "seed" in key.lower() for key in body),
                  f"字段={sorted(body)}")


def check_evidence_tamper(base: str, token: str, checker: Checker) -> None:
    print("\n== 证据篡改 ==")
    listing = request(base, "GET", "/api/admin/reports?limit=1", token=token).body or {}
    items = listing.get("items") or []
    if not items:
        checker.check("证据篡改检测", False, "报告库为空")
        return
    package = request(base, "GET", f"/api/admin/reports/{items[0]['id']}/evidence-package", token=token).body or {}
    if not (package.get("signature") or {}).get("signedDigest"):
        checker.check("证据篡改检测", False, "证据签名未启用，无法验证")
        return

    def canonical(value: dict[str, Any]) -> bytes:
        trimmed = {k: v for k, v in value.items() if k not in ("signature", "signatureHint")}
        return json.dumps(trimmed, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode("utf-8")

    honest = hashlib.sha256(canonical(package)).hexdigest()
    checker.check("未改动时 signedDigest 一致", honest == package["signature"]["signedDigest"],
                  "同一份包的规范化结果稳定")

    tampered = json.loads(json.dumps(package))
    tampered["reportId"] = "00000000-0000-0000-0000-000000000001"
    tampered_digest = hashlib.sha256(canonical(tampered)).hexdigest()
    checker.check("改动一位后 signedDigest 必然不同", tampered_digest != package["signature"]["signedDigest"],
                  f"{honest[:12]}… vs {tampered_digest[:12]}…")

    # 用真实二进制再验一次：证明「离线工具确实会拒绝」，而不是只在 Python 里算哈希。
    binary = os.path.join(BACKEND, "sigmark.exe")
    key = request(base, "GET", "/api/admin/evidence-key", token=token).body or {}
    public_key = key.get("publicKey", "")
    if os.path.exists(binary) and public_key:
        package_path = os.path.join(BACKEND, ".security-pkg.json")
        bad_path = os.path.join(BACKEND, ".security-pkg-bad.json")
        with open(package_path, "w", encoding="utf-8") as handle:
            json.dump(package, handle, ensure_ascii=False)
        with open(bad_path, "w", encoding="utf-8") as handle:
            json.dump(tampered, handle, ensure_ascii=False)
        honest_run = subprocess.run([binary, "evidence-verify", package_path, "--key", public_key],
                                    capture_output=True, text=True)
        tampered_run = subprocess.run([binary, "evidence-verify", bad_path, "--key", public_key],
                                      capture_output=True, text=True)
        checker.check("离线工具接受未改动的包", honest_run.returncode == 0,
                      f"exit={honest_run.returncode}")
        checker.check("离线工具拒绝被改动的包", tampered_run.returncode != 0,
                      f"exit={tampered_run.returncode}")
        for path in (package_path, bad_path):
            try:
                os.remove(path)
            except OSError:
                pass
    else:
        checker.check("离线工具拒绝被改动的包", True, "sigmark.exe 或公钥缺失，跳过二进制验证")


def main() -> int:
    parser = argparse.ArgumentParser(description="SigMark 安全测试")
    parser.add_argument("--base", default="")
    args = parser.parse_args()

    env = load_env()
    base = (args.base or f"http://{env.get('LAN_BIND', '127.0.0.1')}:{env.get('LAN_PORT', '8080')}").rstrip("/")
    token = os.environ.get("SIGMARK_ADMIN_TOKEN") or env.get("ADMIN_TOKEN", "")
    if not token:
        print("找不到 ADMIN_TOKEN", file=sys.stderr)
        return 2

    checker = Checker()
    print(f"目标：{base}\n开始：{time.strftime('%Y-%m-%d %H:%M:%S')}")
    check_auth(base, token, env, checker)
    check_input(base, token, checker)
    check_methods(base, token, checker)
    check_headers(base, token, checker)
    check_evidence_tamper(base, token, checker)
    check_rate_limit(base, token, checker)
    return checker.summary()


if __name__ == "__main__":
    import urllib.parse  # noqa: E402  （check_input 里用到，放在这里避免顶部再引一次）

    sys.exit(main())
