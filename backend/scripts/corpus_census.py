#!/usr/bin/env python3
"""把归档语料数一遍，输出可贴进文档的那张表。

## 为什么需要它

2026-12-08 我在文档里写错了两处普查数字（把 `conflict:` 行里的通道名数成「路径」，
于是 1 份冲突报告被算成 4 条可读路径，并把「多数是 unknown」写进了结论）。数字错了，
依据它的判断就全错——而当时那份 SQL 只存在于对话里，没有别人能重跑。

这个脚本就是那条 SQL 的固定形态：**任何写进文档的份数都必须能由它复现**。

## 口径（与 docs/SECURITY-SCORE.md §2.3 一致）

- 「可读路径」= `rro: / idmap: / vendor_dir: / product_dir: / system_ext_dir: / odm_dir:`
  里取值不是 `unknown`（目录可读但无 AOSP 命名的文件）也不是 `denied`（列举被拒）的那些；
- **先剥掉 `conflict:` 行再数**——冲突行里带着两个通道名，不剥就会重复计数（P4a 的现场）。

用法：
    cd backend
    python -B scripts/corpus_census.py            # 人读的表
    python -B scripts/corpus_census.py --json     # 机器读

需要 docker（用 `docker exec` 进库跑一条只读 SQL），与其它 QA 脚本同一路子。
退出码：0 = 数完了；2 = 找不到数据库容器或查询失败。
"""

from __future__ import annotations

import argparse
import json
import subprocess
import sys

CENSUS_SQL = r"""
with oe as (
  select r.id,
         (select p->>'status' from jsonb_array_elements(r.body->'parameters') p
           where p->>'group' = 'environment' and p->>'key' = 'overlayEvidence') as status,
         (select p->>'value' from jsonb_array_elements(r.body->'parameters') p
           where p->>'group' = 'environment' and p->>'key' = 'overlayEvidence') as value
  from reports r
  where r.trashed_at is null
),
plain as (
  select id, status, value,
         (select string_agg(chunk, ' / ')
            from unnest(string_to_array(coalesce(value, ''), ' / ')) as chunk
           where chunk not like 'conflict:%') as body
  from oe
),
shape as (
  select id, status, value, body,
         (select count(*) from regexp_matches(
            body, '(?:rro|idmap|vendor_dir|product_dir|system_ext_dir|odm_dir):([a-z0-9_,]+)', 'g') m
            where m[1] not in ('unknown', 'denied')) as readable_paths,
         (select count(distinct m[1]) from regexp_matches(
            body, '(?:rro|idmap|vendor_dir|product_dir|system_ext_dir|odm_dir):([a-z0-9_,]+)', 'g') m
            where m[1] not in ('unknown', 'denied')) as distinct_values,
         (value like '%conflict:%') as has_conflict,
         length(coalesce(value, '')) as length
  from plain
)
select coalesce(status, '<no-row>') as status,
       case when status = 'AVAILABLE' then readable_paths else -1 end as readable_paths,
       case when status = 'AVAILABLE' then distinct_values else -1 end as distinct_values,
       coalesce(has_conflict, false) as has_conflict,
       count(*) as n
from shape
group by 1, 2, 3, 4
order by n desc;

-- 总量
select 'total' as what, count(*) as n from reports where trashed_at is null;
"""


def find_container(explicit: str) -> str:
    if explicit:
        return explicit
    try:
        out = subprocess.check_output(
            ["docker", "ps", "--filter", "label=com.docker.compose.service=db",
             "--format", "{{.Names}}"],
            text=True, timeout=15,
        ).strip().splitlines()
    except Exception as error:  # noqa: BLE001 -  محیط 不对时给一句人话
        raise SystemExit(f"找不到 docker：{error}") from error
    if not out:
        raise SystemExit("没有正在运行的 db 容器（`docker compose ps` 里看一下）")
    return out[0]


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--container", default="")
    parser.add_argument("--json", action="store_true")
    args = parser.parse_args()

    container = find_container(args.container)
    try:
        raw = subprocess.check_output(
            ["docker", "exec", "-i", container, "psql", "-U", "sigmark", "-d", "sigmark", "-A", "-F", "|", "-t", "-c", CENSUS_SQL],
            text=True, timeout=60,
        )
    except subprocess.CalledProcessError as error:
        print(f"查询失败：{error}", file=sys.stderr)
        return 2

    rows: list[dict] = []
    total = 0
    for line in raw.strip().splitlines():
        parts = line.split("|")
        # 第二条语句只回一列对：`total|75`。先认它，再按五列解析形状行——
        # 顺序反了就会把总量丢掉（第一版就是这么错的：AVAILABLE 63 / UNAVAILABLE -63）。
        if parts and parts[0] == "total":
            total = int(parts[1])
            continue
        if len(parts) != 5:
            continue
        rows.append({
            "status": parts[0],
            "readable_paths": int(parts[1]),
            "distinct_values": int(parts[2]),
            "has_conflict": parts[3] == "t",
            "n": int(parts[4]),
        })

    if args.json:
        print(json.dumps({"total": total, "shapes": rows}, ensure_ascii=False, indent=1))
        return 0

    print(f"活跃报告 {total} 份\n")
    print(f"{'该行状态':<12} {'可读路径':>8} {'不同取值':>8} {'conflict':>9} {'份数':>5}  含义")
    print("-" * 78)
    for row in rows:
        if row["status"] != "AVAILABLE":
            meaning = "该行没读到（字段四态），路径通道没跑"
        elif row["has_conflict"]:
            meaning = "两条可读路径互相矛盾 → 计 15 分"
        elif row["readable_paths"] >= 3:
            meaning = "≥3 条路径且一致 → 这条通道真的核过"
        elif row["readable_paths"] == 2:
            meaning = "恰好 2 条路径且一致 → 也核过，但只有两条"
        else:
            meaning = "只有 1 条路径 → 没有可比对的对象（缺口）"
        readable = "-" if row["readable_paths"] < 0 else str(row["readable_paths"])
        distinct = "-" if row["distinct_values"] < 0 else str(row["distinct_values"])
        conflict = "是" if row["has_conflict"] else "否"
        print(f"{row['status']:<12} {readable:>8} {distinct:>8} {conflict:>9} {row['n']:>5}  {meaning}")

    available = sum(row["n"] for row in rows if row["status"] == "AVAILABLE")
    corroborated = sum(row["n"] for row in rows if row["status"] == "AVAILABLE" and not row["has_conflict"] and row["readable_paths"] >= 2)
    corroborated_many = sum(row["n"] for row in rows if row["status"] == "AVAILABLE" and not row["has_conflict"] and row["readable_paths"] >= 3)
    corroborated_two = corroborated - corroborated_many
    uncorroborated = sum(row["n"] for row in rows if row["status"] == "AVAILABLE" and row["readable_paths"] < 2)
    conflicts = sum(row["n"] for row in rows if row["has_conflict"])
    unavailable = total - available
    print("-" * 78)
    # 拆开写：上一版把「3 条路径一致」和「2 条路径一致」印成同一句话，
    # 于是有人（包括我自己）把「核过 44」和「核过 45」混着读。数字必须能一行对一行地复现。
    print(f"该行 AVAILABLE {available} / UNAVAILABLE {unavailable}；"
          f"核过 {corroborated}（≥3 条路径 {corroborated_many} + 恰好 2 条 {corroborated_two}）、"
          f"没核成 {uncorroborated}、冲突 {conflicts}")
    print("（文档里引用的份数必须与这张表一致；不一致就是文档过期，改文档，不要改表）")
    return 0


if __name__ == "__main__":
    sys.exit(main())
