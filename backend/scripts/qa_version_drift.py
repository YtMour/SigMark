#!/usr/bin/env python3
"""版本漂移审计：哪些机器还在跑旧版 App。

## 为什么要这个脚本

报告库里 24 个 App 版本共存（1.21.2 到 1.43.11）。版本本身不是问题——
问题是「哪台机器最新一次采集还在旧版上」：旧版意味着旧字段集（fs 版本低），
低字段集的报告在新通道上成片 missing/unread，看板把「App 旧」读成「机器可疑」。
2026-12-17 的 dm1q 现场就是教材：12-08 语料裁剪留了 fs25 的报告当 latest，
provenance/selinux/attestation 全 missing——那不是设备没回答，是 App 没问。

## 口径

- 只数**活报告**（trashed_at IS NULL）且**绑了资产**的（asset_id NOT NULL）：
  S 看板是「同一台机器」的指标，没绑资产的报告进不了资产行。
- 每资产取**最新一份活报告**的 app.version；漂移 = 最新版本号 < 舰队最大版本号。
- 未绑资产的报告单独普查（版本分布），它们不判漂移但抬分母。
- 版本比较按 versionCode（括号里的数字），不按语义版本串——
  「1.43.11 (105)」的 105 才是安装覆盖的依据（AGENTS 10）。

## 用法

    python -B backend/scripts/qa_version_drift.py            # 在服务器宿主上跑
    SIGMARK_PSQL="docker exec sigmark-lan-db-1 psql -U sigmark -d sigmark" \
        python -B backend/scripts/qa_version_drift.py        # 自定义 psql 前缀

退出码：0 = 有输出就算成功（审计是给人读的，不是门禁）；2 = psql 跑不通。
"""

import os
import re
import subprocess
import sys

PSQL = os.environ.get(
    "SIGMARK_PSQL",
    "docker exec sigmark-lan-db-1 psql -U sigmark -d sigmark",
).split()

VERSION_RE = re.compile(r"^(\d+)\.(\d+)\.(\d+)\s*\((\d+)\)")


def query(sql: str) -> list[str]:
    out = subprocess.run(PSQL + ["-t", "-A", "-c", sql], capture_output=True, text=True)
    if out.returncode != 0:
        sys.stderr.write(out.stderr)
        raise SystemExit(2)
    return [line for line in out.stdout.splitlines() if line.strip()]


def version_key(raw: str):
    """「1.43.11 (105)」→ (1, 43, 11, 105)；解析不了就排到最后。"""
    m = VERSION_RE.match(raw.strip())
    if not m:
        return (-1, -1, -1, -1)
    return tuple(int(g) for g in m.groups())


def main() -> None:
    # 每资产**最新一份活报告**的 app.version（DISTINCT ON + ORDER BY received_at DESC）。
    # 不用按资产聚合 max(version)：「最大版本串」不等于「最新一份」——
    # 一台机器升级后又降级采集是常事，审计要的是最新那份在哪个版本上。
    latest_rows = query(
        """
        WITH live AS MATERIALIZED (
            SELECT r.id AS rid, r.asset_id AS aid, r.received_at,
                   (SELECT p->>'value' FROM jsonb_array_elements(r.body->'parameters') p
                     WHERE jsonb_typeof(p)='object' AND p->>'group'='app'
                       AND p->>'key'='version' LIMIT 1) AS ver
              FROM reports r
             WHERE r.trashed_at IS NULL AND r.asset_id IS NOT NULL
        )
        SELECT DISTINCT ON (aid) aid::text, ver, received_at::text
          FROM live
         ORDER BY aid, received_at DESC
        """
    )
    fleet_rows = query(
        """
        SELECT coalesce(p->>'value','?') AS ver, count(*) AS n
          FROM reports r, jsonb_array_elements(r.body->'parameters') p
         WHERE r.trashed_at IS NULL AND p->>'group'='app' AND p->>'key'='version'
         GROUP BY 1
        """
    )
    unbound_rows = query(
        """
        SELECT coalesce(p->>'value','?') AS ver, count(*) AS n
          FROM reports r, jsonb_array_elements(r.body->'parameters') p
         WHERE r.trashed_at IS NULL AND r.asset_id IS NULL
           AND p->>'group'='app' AND p->>'key'='version'
         GROUP BY 1 ORDER BY 2 DESC
        """
    )

    fleet = [(line.split("|")[0].strip(), int(line.split("|")[1])) for line in fleet_rows]
    unbound = [(line.split("|")[0].strip(), int(line.split("|")[1])) for line in unbound_rows]
    fleet_max = max(fleet, key=lambda kv: version_key(kv[0]))[0]
    fleet_max_key = version_key(fleet_max)

    print("版本漂移审计")
    print(f"  舰队最大版本：{fleet_max}")
    print()

    drifted, fresh = [], []
    for line in latest_rows:
        aid, ver, received = [part.strip() for part in line.split("|", 2)]
        key = version_key(ver)
        row = (aid[:8], ver or "?", received, key < fleet_max_key)
        (drifted if row[3] else fresh).append(row)

    print(f"绑资产的最新报告（漂移 {len(drifted)} / 共 {len(latest_rows)}）：")
    print(f"  {'资产':<10} {'版本':<18} {'最新采集':<26} 漂移")
    for aid, ver, received, _ in sorted(drifted + fresh, key=lambda r: r[1]):
        mark = "← 漂移" if version_key(ver) < fleet_max_key else ""
        print(f"  {aid:<10} {ver:<18} {received[:24]:<26} {mark}")
    print()

    print("未绑资产的报告（版本分布，不判漂移）：")
    for ver, n in sorted(unbound, key=lambda kv: version_key(kv[0]), reverse=True):
        print(f"  {ver:<18} {n:>3} 份")
    print()
    print(f"全部版本（{len(fleet)} 个）：")
    for ver, n in sorted(fleet, key=lambda kv: version_key(kv[0]), reverse=True):
        print(f"  {ver:<18} {n:>3} 份")


if __name__ == "__main__":
    main()