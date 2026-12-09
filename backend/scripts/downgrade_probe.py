#!/usr/bin/env python3
"""端到端探针：旧格式字段会不会让整份报告被拒。

## 为什么要有它

2026-12-10 加了「字段级降级」：单个字段的值格式过时不再整份 400，而是该字段记
`UNAVAILABLE/INVALID_VALUE` 后按未读归档。单元测试证明了这个逻辑，
但**单元测试证明不了「线上那一份真的会接受」**——中间还隔着 HTTP 契约、限流、
字段集闸门、幂等比较。

真机上那两份 2026/12/4 的旧报告正好是这个形状（`environment.fileIntegrity` 是旧格式），
但设备 ADB 不稳，不能每次改动都指望人手点一次。所以这个探针直接模拟设备上报：

1. 从库里取一份**已接受**的真实报告正文（这样除目标字段外全部合法）；
2. 把 `environment.fileIntegrity` 改成旧格式（不含 `sizes=`）；
3. 换一个新的 `requestId`，按 App 的头部契约 POST 到 `/api/v1/reports`；
4. 断言：**200 接受**，并且该字段落库后是 `UNAVAILABLE / INVALID_VALUE`。

## 它能证明什么、不能证明什么

- 能证明：线上这份二进制对「旧格式字段」的处理确实是降级，不是拒收；
- 不能证明：设备端上传链路本身（那要真机）。

用法：
    python -B backend/scripts/downgrade_probe.py
    python -B backend/scripts/downgrade_probe.py --base http://127.0.0.1:8080
"""
import argparse
import json
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid

DB_CONTAINER = "sigmark-lan-db-1"
OLD_STYLE_VALUE = "legacy-format:2e1f|9a3c"  # 旧版采集器的写法：不含 sizes= 前缀


def psql(sql: str) -> str:
    result = subprocess.run(
        ["docker", "exec", DB_CONTAINER, "psql", "-U", "sigmark", "-d", "sigmark", "-t", "-A", "-c", sql],
        capture_output=True, text=True, check=True,
    )
    return result.stdout.strip()


def fetch_seed_report() -> dict:
    raw = psql("select body::text from reports where trashed_at is null order by received_at desc limit 1")
    if not raw:
        sys.exit("库里没有可用报告作种子")
    return json.loads(raw)


def post(base: str, payload: dict) -> tuple[int, str]:
    request = urllib.request.Request(
        base + "/api/v1/reports",
        data=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
        headers={
            "Content-Type": "application/json",
            # 契约：必须是这个客户端标识，且**不许带 Origin**（带了会被当成浏览器请求拒掉）
            "X-SigMark-Client": "android-lan",
        },
        method="POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=20) as response:
            return response.status, response.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as error:
        return error.code, error.read().decode("utf-8", "replace")


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--base", default="http://192.168.1.114:48272")
    args = parser.parse_args()

    seed = fetch_seed_report()
    report_id = str(uuid.uuid4())
    seed["requestId"] = str(uuid.uuid4())
    # 只保留**上报契约接受**的顶层字段。
    # 库里的正文比上报契约多几个键（`id` 落库时写的、`receivedAt` 服务端写的），
    # 而 submit 是 `decodeStrict`——多一个未知字段就 400，且错误详情只进日志不进响应，
    # 所以不能靠响应试错，必须按 Report 的 json tag 白名单过滤。
    accepted = {
        "schemaVersion", "requestId", "capturedAtEpochMs", "model", "androidApi", "appVersion",
        "collectorVersion", "fieldSetVersion", "network", "wifiBand", "radio",
        "metrics", "feedback", "parameters", "coverage",
    }
    dropped = sorted(set(seed) - accepted)
    seed = {key: value for key, value in seed.items() if key in accepted}
    print(f"剥掉契约外字段：{dropped}")

    parameters = seed.get("parameters") or []
    # 去掉证明链与挑战值：种子报告带着**已经被用过**的一次性挑战值，
    # 直接重投会被判 `attestation_challenge_invalid`（防重放），那是另一个机制在正常工作，
    # 与本探针要验的「值格式降级」无关。
    parameters = [
        parameter for parameter in parameters
        if not (parameter.get("group") == "environment"
                and parameter.get("key") in ("attestationChain", "attestationChallenge"))
    ]
    seed["parameters"] = parameters
    target = None
    for parameter in parameters:
        if parameter.get("group") == "environment" and parameter.get("key") == "fileIntegrity":
            target = parameter
            break
    if target is None:
        sys.exit("种子报告里没有 environment.fileIntegrity，换一份种子")

    before_status = target.get("status")
    target["value"] = OLD_STYLE_VALUE
    target["status"] = "AVAILABLE"
    target.pop("reason", None)

    print(f"种子：{len(parameters)} 行参数，目标字段原状态 {before_status}")
    print(f"改成旧格式：{OLD_STYLE_VALUE!r}")
    print(f"POST {args.base}/api/v1/reports  (id={report_id})")

    # 库里的正文带 `id`（落库时写的），但**上报契约不接受它**：
    # 服务端用 `decodeStrict` 严格解码，多一个未知字段就 400 `unknown field "id"`。
    # 所以这里按服务端的报错逐个剥掉未知顶层字段——比手写一份白名单更不容易随契约漂移。
    for attempt in range(6):
        status, body = post(args.base, seed)
        if status in (200, 201) or "unknown field" not in body:
            break
        unknown = body.split('unknown field "')[1].split('"')[0]
        print(f"  第 {attempt + 1} 次：服务端不认字段 {unknown!r}，剥掉重试")
        seed.pop(unknown, None)
    print(f"HTTP {status}: {body[:300]}")

    # **服务端自己分配 reportId**（客户端那行 `id` 根本不在契约里，是被剥掉的），
    # 所以查库要用响应里的 reportId —— 第一版拿本地 uuid 去查，永远查不到。
    stored_id = report_id
    try:
        stored_id = json.loads(body).get("reportId") or report_id
    except json.JSONDecodeError:
        pass

    # 容一点：服务端落库是异步还是同步由实现决定，等一秒再查。
    time.sleep(1.0)
    stored = psql(
        # status / reason 在**参数对象里**，不是 reports 表的列——第一次写成列名，psql 直接报错。
        "select coalesce(p->>'status','(null)') || '|' || coalesce(p->>'reason','') "
        f"from reports r, jsonb_array_elements(r.body->'parameters') p "
        f"where r.id='{stored_id}' and p->>'group'='environment' and p->>'key'='fileIntegrity'"
    )
    count = psql(f"select count(*) from reports where id='{stored_id}'")

    print(f"落库行数：{count}")
    print(f"落库状态：{stored or '(查不到)'}")

    # 创建成功是 **201**，不是 200——第一版写死 200，明明降级生效却判成失败。
    ok = status in (200, 201) and count == "1" and stored.startswith("UNAVAILABLE|")
    if ok:
        print("结论：**降级生效** —— 报告被接受，目标字段按未读归档")
        print(f"      清理用：delete from reports where id='{stored_id}';")
    else:
        print("结论：**不符合预期** —— 要么被拒收，要么字段状态不是 UNAVAILABLE")

    # ── 反例：**结构性错误仍然必须 400** ────────────────────────────────
    #
    # 只证明「旧格式能被接受」是不够的：那样一个把 `status` 写成 `BOGUS` 的报告也会被
    # 当成「值不合法」降级，于是任何垃圾都能进库。这条反例钉的是降级口径的另一半——
    # **值不合法 ≠ 结构不合法**。
    print()
    print("=== 反例：status 写成不认识的值（结构性错误，必须拒收）===")
    broken = json.loads(json.dumps(seed))  # 深拷贝，别改坏上面那份
    broken["requestId"] = str(uuid.uuid4())
    for parameter in broken.get("parameters") or []:
        if parameter.get("group") == "environment" and parameter.get("key") == "fileIntegrity":
            parameter["status"] = "BOGUS"
            parameter["value"] = OLD_STYLE_VALUE
            break
    broken_status, broken_body = post(args.base, broken)
    print(f"HTTP {broken_status}: {broken_body[:200]}")
    if broken_status in (200, 201):
        print("结论：**不符合预期** —— 结构性错误被接受了，降级口径放得太宽")
        return 1
    print("结论：**符合预期** —— 结构性错误仍然整份拒收（降级只对「值不合法」开口）")
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
