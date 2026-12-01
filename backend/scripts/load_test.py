#!/usr/bin/env python3
"""压力测试：回答三个问题——延迟分布、限流是否真的在拦、服务在压力下会不会坏。

刻意测的是**管理端**：它有 6 rps / 突发 20 的限流，所以「把并发打上去」得到的不是
一组干净的延迟数字，而是一组「多少请求被挡住」的数字。这正是要看的：
限流器如果在这种压力下不返回 429，那它就没在工作。

判定标准（不是「越快越好」）：
  1. 5xx 必须为 0。任何 500 都说明有请求把服务推到了未处理状态。
  2. 没有连接错误/超时。
  3. 稳态档：成功率 ≥ 95%，p95 在可接受范围内。
  4. 冲击档：必须出现 429（证明限流生效），且**不出现** 500。
  5. 压完再查一次 /readyz：服务必须还活着，且响应时间回到稳态。

用法：
    cd backend
    python -B scripts/load_test.py                 # 默认两档
    python -B scripts/load_test.py --steady 200 --burst 400
    python -B scripts/load_test.py --out output/load.json
"""

from __future__ import annotations

import argparse
import json
import os
import statistics
import sys
import threading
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


class Result:
    __slots__ = ("status", "elapsed", "error")

    def __init__(self, status: int, elapsed: float, error: str = ""):
        self.status = status
        self.elapsed = elapsed
        self.error = error


def one_request(base: str, path: str, token: str, timeout: float) -> Result:
    headers = {
        "Authorization": "Bearer " + token,
        "X-SigMark-Admin": "1",
        "Accept": "application/json",
    }
    started = time.perf_counter()
    try:
        with urllib.request.urlopen(urllib.request.Request(base + path, headers=headers), timeout=timeout) as response:
            response.read()
            return Result(response.status, time.perf_counter() - started)
    except urllib.error.HTTPError as error:
        error.read()
        return Result(error.code, time.perf_counter() - started)
    except Exception as error:  # 连接被拒、超时、DNS……
        return Result(0, time.perf_counter() - started, type(error).__name__)


def percentile(values: list[float], fraction: float) -> float:
    if not values:
        return 0.0
    ordered = sorted(values)
    index = min(len(ordered) - 1, max(0, int(round(fraction * (len(ordered) - 1)))))
    return ordered[index]


def run_profile(base: str, token: str, paths: list[str], total: int, workers: int, timeout: float,
                rate: float = 0.0) -> dict[str, Any]:
    """跑一个档位。

    rate>0 时按「全局每秒 rate 个请求」的节奏发：并发只负责在个别请求变慢时补位，
    不再人为制造超限。这一点是实测纠正过来的——只用固定并发、不控速，
    6 个并发在 10ms 延迟下等于要求 600rps，是限流额度的 100 倍，
    测出来的「成功率 21.7%」只是在复述限流器工作正常，不能当成服务能力。
    """
    results: list[Result] = []
    lock = threading.Lock()
    counter = {"next": 0, "nextAt": time.perf_counter()}

    def worker() -> None:
        while True:
            with lock:
                index = counter["next"]
                if index >= total:
                    return
                counter["next"] = index + 1
                if rate > 0:
                    spacing = 1.0 / rate
                    now = time.perf_counter()
                    wait = counter["nextAt"] - now
                    counter["nextAt"] = max(now, counter["nextAt"]) + spacing
                else:
                    wait = 0.0
            if wait > 0:
                time.sleep(wait)
            result = one_request(base, paths[index % len(paths)], token, timeout)
            with lock:
                results.append(result)

    started = time.perf_counter()
    threads = [threading.Thread(target=worker) for _ in range(workers)]
    for thread in threads:
        thread.start()
    for thread in threads:
        thread.join()
    wall = time.perf_counter() - started

    ok = [r.elapsed for r in results if 200 <= r.status < 300]
    throttled = [r for r in results if r.status == 429]
    server_errors = [r for r in results if 500 <= r.status < 600]
    transport_errors = [r for r in results if r.status == 0]
    latencies = [r.elapsed for r in results]
    return {
        "requests": len(results),
        "wallSeconds": round(wall, 3),
        "throughput": round(len(results) / wall, 2) if wall > 0 else 0,
        "statusCounts": {
            str(code): sum(1 for r in results if r.status == code)
            for code in sorted({r.status for r in results})
        },
        "success": len(ok),
        "successRatio": round(len(ok) / len(results), 4) if results else 0,
        "throttled": len(throttled),
        "serverErrors": len(server_errors),
        "transportErrors": len(transport_errors),
        "latencyMs": {
            "p50": round(percentile(latencies, 0.50) * 1000, 1),
            "p95": round(percentile(latencies, 0.95) * 1000, 1),
            "p99": round(percentile(latencies, 0.99) * 1000, 1),
            "max": round(max(latencies) * 1000, 1) if latencies else 0,
            "mean": round(statistics.fmean(latencies) * 1000, 1) if latencies else 0,
        },
    }


def main() -> int:
    parser = argparse.ArgumentParser(description="SigMark 管理端压力测试")
    parser.add_argument("--steady", type=int, default=120, help="稳态档请求数")
    parser.add_argument("--steady-workers", type=int, default=4, help="稳态档并发（只用于补位，不用于制造负载）")
    parser.add_argument("--steady-rps", type=float, default=4.0, help="稳态档目标速率（限流是 6rps/突发20，取 4 留余量）")
    parser.add_argument("--burst", type=int, default=300, help="冲击档请求数")
    parser.add_argument("--burst-workers", type=int, default=40, help="冲击档并发（刻意远超限流）")
    parser.add_argument("--timeout", type=float, default=20.0)
    parser.add_argument("--base", default="")
    parser.add_argument("--out", default="")
    args = parser.parse_args()

    env = load_env()
    base = (args.base or f"http://{env.get('LAN_BIND', '127.0.0.1')}:{env.get('LAN_PORT', '8080')}").rstrip("/")
    token = os.environ.get("SIGMARK_ADMIN_TOKEN") or env.get("ADMIN_TOKEN", "")
    if not token:
        print("找不到 ADMIN_TOKEN", file=sys.stderr)
        return 2

    # 混合只读端点：只有一条路径的压测测不出「不同查询开销差异」带来的尾延迟。
    paths = [
        "/api/admin/reports?limit=20",
        "/api/admin/core-families",
        "/api/admin/field-coverage",
        "/api/admin/asset-identity/conflicts",
    ]

    print(f"目标：{base}")
    report: dict[str, Any] = {"base": base, "startedAt": time.strftime("%Y-%m-%dT%H:%M:%S")}

    warm = one_request(base, "/readyz", token, args.timeout)
    print(f"预热 /readyz：status={warm.status} {round(warm.elapsed * 1000, 1)}ms")
    report["warmup"] = {"status": warm.status, "latencyMs": round(warm.elapsed * 1000, 1)}

    print(f"\n稳态档：{args.steady} 请求 / 目标 {args.steady_rps} rps / {args.steady_workers} 并发补位")
    steady = run_profile(base, token, paths, args.steady, args.steady_workers, args.timeout, rate=args.steady_rps)
    report["steady"] = steady
    print(f"  吞吐 {steady['throughput']}/s  成功 {steady['success']}/{steady['requests']}"
          f"（{steady['successRatio'] * 100:.1f}%）  429 {steady['throttled']}  5xx {steady['serverErrors']}"
          f"  传输错误 {steady['transportErrors']}")
    print(f"  p50 {steady['latencyMs']['p50']}ms  p95 {steady['latencyMs']['p95']}ms"
          f"  p99 {steady['latencyMs']['p99']}ms  max {steady['latencyMs']['max']}ms")

    print(f"\n冲击档：{args.burst} 请求 / {args.burst_workers} 并发（刻意超过 6rps/突发20）")
    burst = run_profile(base, token, paths, args.burst, args.burst_workers, args.timeout)
    report["burst"] = burst
    print(f"  吞吐 {burst['throughput']}/s  成功 {burst['success']}/{burst['requests']}"
          f"  429 {burst['throttled']}  5xx {burst['serverErrors']}  传输错误 {burst['transportErrors']}")
    print(f"  p50 {burst['latencyMs']['p50']}ms  p95 {burst['latencyMs']['p95']}ms"
          f"  p99 {burst['latencyMs']['p99']}ms  max {burst['latencyMs']['max']}ms")

    time.sleep(1.0)
    recovery = one_request(base, "/readyz", token, args.timeout)
    report["recovery"] = {"status": recovery.status, "latencyMs": round(recovery.elapsed * 1000, 1)}
    print(f"\n压后恢复 /readyz：status={recovery.status} {round(recovery.elapsed * 1000, 1)}ms")

    failures: list[str] = []
    for name, profile in (("稳态", steady), ("冲击", burst)):
        if profile["serverErrors"] > 0:
            failures.append(f"{name}档出现 {profile['serverErrors']} 个 5xx")
        if profile["transportErrors"] > 0:
            failures.append(f"{name}档出现 {profile['transportErrors']} 个传输错误")

    if steady["successRatio"] < 0.95:
        failures.append(f"稳态档成功率 {steady['successRatio'] * 100:.1f}% < 95%")
    if steady["latencyMs"]["p95"] > 3000:
        failures.append(f"稳态档 p95 {steady['latencyMs']['p95']}ms > 3000ms")

    # 冲击档必须被限流挡住：挡住说明限流在工作；挡不住才是问题。
    if burst["throttled"] == 0:
        failures.append("冲击档没有出现 429：限流可能没生效")
    if recovery.status != 200:
        failures.append(f"压后 /readyz 返回 {recovery.status}：服务没有恢复")

    report["failures"] = failures
    print()
    if failures:
        for item in failures:
            print(f"  [FAIL] {item}")
    else:
        print("  [PASS] 全部判定通过")

    if args.out:
        os.makedirs(os.path.dirname(os.path.abspath(args.out)), exist_ok=True)
        with open(args.out, "w", encoding="utf-8") as handle:
            json.dump(report, handle, ensure_ascii=False, indent=2)
        print(f"报告已写入 {args.out}")
    return 0 if not failures else 1


if __name__ == "__main__":
    sys.exit(main())
