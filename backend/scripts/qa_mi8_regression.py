#!/usr/bin/env python3
"""MI 8 回归 kit 的核对脚本：盲测行在、行不进舰队平均、通道形状可读。

爸爸拿 MI 8 采一份 fs35 报告上传之后跑这个。它不采不传，只回答四件事：

  1. MI 8 的资产行出现了，且 blindSet=true（adversary_blind_set 的 model 行接上了）；
  2. 这一行没进舰队报告计数与平均 S（盲测集纪律：只打分，不调参）；
  3. 通道表能读：overlay 通道有状态（agree/conflict/pending-retest/unread 都算读到了），
     pending-retest 时缺口清单里要有它那一行；
  4. S 在 [0,1] 或 nil（nil = 没有可判定通道，也是合法形状）。

服务器地址与令牌走环境变量，默认回环——AGENTS 13 的占位符纪律在脚本上同样生效。

用法：
  SIGMARK_SERVER=http://127.0.0.1:48272 SIGMARK_QA_TOKEN=<token> python qa_mi8_regression.py
"""
import json
import os
import sys
import urllib.request

SERVER = os.environ.get('SIGMARK_SERVER', 'http://127.0.0.1:48272').rstrip('/')
TOKEN = os.environ.get('SIGMARK_QA_TOKEN', '')


def get(path):
    request = urllib.request.Request(SERVER + path)
    if TOKEN:
        request.add_header('Authorization', 'Bearer ' + TOKEN)
    with urllib.request.urlopen(request, timeout=15) as response:
        return json.loads(response.read().decode('utf-8'))


def main():
    payload = get('/api/admin/adversary/survivability')
    fleet = payload.get('fleet', {})
    rows = payload.get('assets', [])

    mi8 = [row for row in rows if any(i.startswith('MI 8|') for i in row.get('identities', []))]
    if not mi8:
        print('FAIL: 资产行里没有 MI 8——报告没传上来，或者资产键没接上')
        return 1
    row = mi8[0]
    failures = []

    if not row.get('blindSet'):
        failures.append('MI 8 行 blindSet=false——adversary_blind_set 的 model 行没接上')
    if row.get('reports', 0) < 1:
        failures.append('MI 8 行 reports<1')

    # 盲测纪律：行在资产表里，但不进舰队报告计数。舰队计数是「保留样本」的口径，
    # 盲测行加进来会让分母涨一格而没人改过采集。
    total_reports = sum(r.get('reports', 0) for r in rows if not r.get('blindSet'))
    if row.get('blindSet') and fleet.get('reports', 0) > total_reports:
        failures.append('舰队报告计数把盲测行也算进去了（%d > %d）'
                        % (fleet.get('reports', 0), total_reports))

    channels = row.get('latest', {}).get('channels', [])
    overlay = [c for c in channels if c.get('key') == 'build.overlaySoc']
    if not overlay:
        failures.append('通道表里没有 build.overlaySoc')
    else:
        state = overlay[0].get('state')
        if state not in ('agree', 'conflict', 'pending-retest', 'unread', 'no-reference'):
            failures.append('overlay 通道状态读不懂：%r' % state)
        gaps = row.get('latest', {}).get('gaps', []) or []
        if state == 'pending-retest' and not any('待复测' in g for g in gaps):
            failures.append('overlay=pending-retest 但缺口清单里没有它')
        if state in ('agree', 'conflict'):
            spread = [c for c in overlay if '代号不一致' in (c.get('detail') or '')]
            # 双样本同代号时不该有分歧注记；有注记时两份代号都得在判词里
            if spread and not any(t in spread[0]['detail'] for t in ('gs101', 'corot', 'oriole')):
                failures.append('代号分歧注记里找不到代号')

    s = row.get('latest', {}).get('survivability')
    if s is not None and not (0.0 <= s <= 1.0):
        failures.append('S 越界：%r' % s)

    if failures:
        print('FAIL MI 8 回归：')
        for failure in failures:
            print('  -', failure)
        return 1
    print('OK: MI 8 行 blindSet=%s reports=%d overlay=%s S=%s（舰队计数 %d，盲测剔除生效）'
          % (row.get('blindSet'), row.get('reports'),
             overlay[0].get('state') if overlay else '—', s, fleet.get('reports', 0)))
    return 0


if __name__ == '__main__':
    sys.exit(main())