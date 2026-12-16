#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""台架走查脚本（ROADMAP-V3 · W1）：把换机画像 App 的 UI 链 + SigMark 采集上传 +
后台 device-profile 断言固化成一条命令。

动作全部按 dump 里的文本/类名定位，不写死坐标——坐标只在同一布局里活一次。
今天手工那轮踩过的坑全部内置：键盘盖厂商下拉（先收键盘再点下拉）、Gboard 拼音吃
字母 keyevent（整条链不碰字母输入，机型靠厂商过滤 + 列表滚动找行）、机型行是两级
选择器（点行弹 ListView 弹窗、再点弹窗条目才选中）、应用实验画像弹确认对话框
（保持当前 / 确认实验应用）、清除画像无对话框即清。

用法：
  python bench_profile_walk.py status
  python bench_profile_walk.py clear  [--capture] [--gap-present R] [--gap-absent R] [--expect-model M]
  python bench_profile_walk.py apply --brand Google --row "Pixel 6 · oriole" \
         [--capture] [--gap-present R] [--gap-absent R] [--expect-model M]

环境：
  adb          默认 SIGMARK_ADB 环境变量，缺省用 PATH 上的 adb，--adb 覆盖
  serial       默认 SIGMARK_SERIAL 环境变量，--serial 覆盖
  server/token 默认 http://127.0.0.1:48272 + <仓库根>/output/admin_token.txt，
               --server / --token-file 或环境变量 SIGMARK_QA_URL / SIGMARK_QA_TOKEN 覆盖
"""
import argparse
import json
import os
import re
import subprocess
import sys
import time
import urllib.request
import xml.etree.ElementTree as ET

_REPO = os.path.abspath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", ".."))
ADB_DEFAULT = os.environ.get("SIGMARK_ADB", "adb")
SERIAL_DEFAULT = os.environ.get("SIGMARK_SERIAL", "")
SERVER_DEFAULT = "http://127.0.0.1:48272"
TOKEN_FILE_DEFAULT = os.path.join(_REPO, "output", "admin_token.txt")
DUMP_PATH = "/sdcard/bench_ui.xml"
LOCAL_DUMP = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "output", "bench_ui.xml")

PROFILE_APP = "com.ym.deviceprofile/com.ym.deviceprofile.MainActivity"
SIGMARK_APP = "com.sigmark.app/com.sigmark.app.MainActivity"


class Node:
    __slots__ = ("text", "bounds", "cls", "x1", "y1", "x2", "y2", "in_listview", "depth")

    def __init__(self, elem, in_listview, depth):
        self.text = elem.get("text") or ""
        self.bounds = elem.get("bounds") or ""
        self.cls = elem.get("class") or ""
        m = re.match(r"\[(\d+),(\d+)\]\[(\d+),(\d+)\]", self.bounds)
        if m:
            self.x1, self.y1, self.x2, self.y2 = (int(g) for g in m.groups())
        else:
            self.x1 = self.y1 = self.x2 = self.y2 = 0
        self.in_listview = in_listview
        self.depth = depth

    @property
    def cx(self):
        return (self.x1 + self.x2) // 2

    @property
    def cy(self):
        return (self.y1 + self.y2) // 2


class Bench:
    def __init__(self, adb, serial, server, token):
        self.adb = adb
        self.serial = serial
        self.server = server.rstrip("/")
        self.token = token

    # ---- adb -------------------------------------------------------------
    def sh(self, cmd, timeout=60):
        p = subprocess.run([self.adb, "-s", self.serial, "shell", cmd],
                           capture_output=True, timeout=timeout)
        return p.stdout.decode("utf-8", "replace")

    def tap(self, x, y):
        self.sh(f"input tap {x} {y}")

    def dump(self):
        self.sh(f"uiautomator dump {DUMP_PATH}")
        raw = self.sh(f"cat {DUMP_PATH}")
        if raw.startswith("﻿"):
            raw = raw.lstrip("﻿")
        # uiautomator dump 经 shell 管道回来是 utf-8；cat 二进制场景兜底 utf-16
        try:
            root = ET.fromstring(raw)
        except ET.ParseError:
            root = ET.fromstring(raw.encode("utf-16").decode("utf-16"))
        nodes = []

        def walk(e, in_lv, depth):
            lv = in_lv or e.get("class", "").endswith("ListView")
            nodes.append(Node(e, lv, depth))
            for c in e:
                walk(c, lv, depth + 1)

        walk(root, False, 0)
        return nodes

    # ---- 定位 -------------------------------------------------------------
    @staticmethod
    def find(nodes, text, exact=True, cls=None, in_listview=None):
        for n in nodes:
            t = n.text.strip()
            if exact:
                if t != text:
                    continue
            elif text not in t:
                continue
            if cls and not n.cls.endswith(cls):
                continue
            if in_listview is not None and n.in_listview != in_listview:
                continue
            return n
        return None

    @staticmethod
    def find_all(nodes, text):
        return [n for n in nodes if n.text.strip() == text]

    def tap_text(self, nodes, text, exact=True, cls=None, in_listview=None, why=""):
        n = self.find(nodes, text, exact, cls, in_listview)
        if n is None:
            raise SystemExit(f"[walk] 找不到按钮/节点：{text!r}（{why}）")
        self.tap(n.cx, n.cy)
        time.sleep(1.5)
        return n

    # ---- 画像 App ---------------------------------------------------------
    def launch_profile_app(self):
        # force-stop 重开：滚动位置、品牌选择、搜索框残留全部归零，
        # 否则上一轮留在底部的滚动位置会让厂商下拉不在 dump 里（滚回顶部
        # 的 swipe 在活进程上并不总是生效——活进程的 ScrollView 吃不吃
        # 坐标 swipe 看心情，重开最稳）。
        self.sh("input keyevent KEYCODE_WAKEUP")
        self.sh("am force-stop com.ym.deviceprofile")
        time.sleep(1)
        self.sh("am start -n " + PROFILE_APP)
        time.sleep(4)

    def header_state(self, nodes):
        for n in nodes:
            t = n.text
            if "已启用" in t or "未启用" in t:
                m = re.search(r"第\s*(\d+)\s*代", t)
                return ("enabled" if "已启用" in t else "disabled",
                        int(m.group(1)) if m else None, t.replace("\n", " "))
        return ("unknown", None, "")

    def ensure_brand(self, nodes, brand):
        spinners = [n for n in nodes if n.cls.endswith("Spinner")]
        # 厂商下拉的当前值：Spinner 里的 CheckedTextView（不在 ListView 弹窗里）
        cur = None
        for n in nodes:
            if n.cls.endswith("CheckedTextView") and not n.in_listview and n.text.strip() in BRANDS:
                cur = n
                break
        if cur and cur.text.strip() == brand:
            print(f"[walk] 厂商已是 {brand}")
            return
        target = None
        if spinners:
            target = spinners[0]
        elif cur:
            target = cur
        if target is None:
            raise SystemExit("[walk] 找不到厂商下拉")
        self.tap(target.cx, target.cy)
        time.sleep(2)
        d2 = self.dump()
        item = self.find(d2, brand, exact=True, cls="CheckedTextView", in_listview=True)
        if item is None:
            raise SystemExit(f"[walk] 厂商下拉里没有 {brand!r}")
        self.tap(item.cx, item.cy)
        time.sleep(2)

    def model_selector(self, nodes):
        """机型行 = 目标机型卡里带 ▼ 的选择器行：CheckedTextView、文本含「 · 」、
        y 在系列下拉与「应用实验画像」按钮之间。点它弹机型列表弹窗（ListView），
        弹窗内部自己滚——不碰搜索框，搜索框那条路每次都撞 Gboard 的翻译按钮。"""
        series = self.find(nodes, "全部系列", cls="CheckedTextView")
        apply_btn = self.find(nodes, "应用实验画像")
        if not series or not apply_btn:
            return None
        for n in nodes:
            if (n.cls.endswith("CheckedTextView") and " · " in n.text
                    and not n.in_listview
                    and n.y1 > series.y2 and n.y2 < apply_btn.y1):
                return n
        return None

    def select_row(self, row):
        nodes = self.dump()
        sel = self.model_selector(nodes)
        if sel is None:
            raise SystemExit("[walk] 找不到机型选择器行")
        self.tap(sel.cx, sel.cy)   # 弹机型列表
        time.sleep(2)
        d2 = self.dump()
        lv = next((n for n in d2 if n.cls.endswith("ListView")), None)
        item = None
        for attempt in range(10):
            item = self.find(d2, row, exact=True, cls="CheckedTextView", in_listview=True)
            if item:
                break
            if lv is None:
                raise SystemExit("[walk] 机型列表弹窗没开")
            self.sh(f"input swipe {lv.cx} {lv.y2 - 20} {lv.cx} {lv.y1 + 20} 250")
            time.sleep(1)
            d2 = self.dump()
            lv = next((n for n in d2 if n.cls.endswith("ListView")), lv)
        if item is None:
            raise SystemExit(f"[walk] 弹窗滚到底也没有 {row!r}")
        self.tap(item.cx, item.cy)
        time.sleep(2)
        d3 = self.dump()
        if self.find(d3, "应用实验画像") is None:
            raise SystemExit("[walk] 选中机型后主页面丢了")

    def apply_profile(self, row):
        self.ensure_brand(self.dump(), brand_of(row))
        self.select_row(row)
        nodes = self.dump()
        self.tap_text(nodes, "应用实验画像", why="应用前")
        time.sleep(2)
        d2 = self.dump()
        ok = self.find(d2, "确认实验应用")
        if ok:
            self.tap(ok.cx, ok.cy)
            time.sleep(4)
        d3 = self.dump()
        state, gen, raw = self.header_state(d3)
        print(f"[walk] 应用后头部：{raw!r}")
        if state != "enabled":
            raise SystemExit("[walk] 应用后头部不是「已启用」")
        return gen

    def clear_profile(self):
        self.launch_profile_app()
        nodes = self.dump()
        self.tap_text(nodes, "清除画像", why="清除")
        time.sleep(3)
        d2 = self.dump()
        state, gen, raw = self.header_state(d2)
        print(f"[walk] 清除后头部：{raw!r}")
        if state != "disabled":
            raise SystemExit("[walk] 清除后头部不是「未启用」")

    # ---- SigMark 采集上传 ---------------------------------------------------
    def capture(self):
        self.sh("am force-stop com.sigmark.app")
        time.sleep(2)
        self.sh("input keyevent KEYCODE_WAKEUP")
        self.sh("am start -n " + SIGMARK_APP)
        time.sleep(5)
        self.tap_text(self.dump(), "整体获取", why="采集")
        time.sleep(22)
        self.tap_text(self.dump(), "上传报告", why="上传入口")
        time.sleep(3)
        nodes = self.dump()
        self.tap_text(nodes, "全部上传", why="批量上传")
        time.sleep(8)
        d2 = self.dump()
        done = self.find(d2, "批量上传完成", exact=False)
        if not done:
            raise SystemExit("[walk] 没看到「批量上传完成」")
        print("[walk] " + done.text.strip().replace("\n", " "))
        self.sh("input keyevent KEYCODE_BACK")

    # ---- 后台断言 -----------------------------------------------------------
    def api(self, path):
        req = urllib.request.Request(self.server + path,
                                     headers={"Authorization": "Bearer " + self.token})
        with urllib.request.urlopen(req, timeout=30) as r:
            return json.loads(r.read().decode("utf-8"))

    def latest_report_id(self):
        page = self.api("/api/admin/reports?limit=1")
        return page["items"][0]["id"]

    def device_profile(self, report_id):
        return self.api(f"/api/admin/reports/{report_id}/device-profile")

    def verify(self, before_id, gap_present=None, gap_absent=None, expect_model=None):
        new_id = None
        for _ in range(10):
            time.sleep(3)
            new_id = self.latest_report_id()
            if new_id != before_id:
                break
        if new_id == before_id:
            raise SystemExit("[walk] 后台没见到新报告")
        dp = self.device_profile(new_id)
        score = dp.get("score") or {}
        und = [u.get("reason") for u in (score.get("undetermined") or [])]
        print(f"[walk] 报告 {new_id}：value={score.get('value')} band={score.get('band')}")
        print("[walk] undetermined: " + ", ".join(und) if und else "[walk] undetermined: （空）")
        if gap_present and gap_present not in und:
            raise SystemExit(f"[walk] 断言失败：{gap_present} 没出声")
        if gap_absent and gap_absent in und:
            raise SystemExit(f"[walk] 断言失败：{gap_absent} 不该出声却出了")
        if expect_model:
            body = self.api(f"/api/admin/reports/{new_id}")
            if isinstance(body, list) and body:
                body = body[0]
            rep = (body.get("report") or {}) if isinstance(body, dict) else {}
            model = rep.get("model")
            if model is None and isinstance(rep.get("parameters"), dict):
                model = rep["parameters"].get("model")
            print(f"[walk] 报告 model={model!r}")
            if model != expect_model:
                raise SystemExit(f"[walk] 断言失败：model={model!r} != {expect_model!r}")
        print("[walk] 断言通过")
        return new_id


BRANDS = {"Google", "Samsung", "OnePlus", "Xiaomi", "OPPO", "vivo", "Motorola", "Sony", "ASUS", "Nothing"}


def brand_of(row):
    # 行文本形如 "Pixel 6 · oriole" / "OnePlus 10 Pro · NE2213"；品牌由 --brand 显式给，
    # 这里只做缺省推断
    low = row.lower()
    if low.startswith("pixel") or "google" in low:
        return "Google"
    if low.startswith("oneplus"):
        return "OnePlus"
    if low.startswith("xiaomi") or low.startswith("redmi"):
        return "Xiaomi"
    if low.startswith("samsung") or low.startswith("galaxy"):
        return "Samsung"
    return "Google"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("action", choices=["status", "clear", "apply"])
    ap.add_argument("--brand")
    ap.add_argument("--row")
    ap.add_argument("--capture", action="store_true")
    ap.add_argument("--gap-present")
    ap.add_argument("--gap-absent")
    ap.add_argument("--expect-model")
    ap.add_argument("--adb", default=os.environ.get("ADB", ADB_DEFAULT))
    ap.add_argument("--serial", default=os.environ.get("ANDROID_SERIAL", SERIAL_DEFAULT))
    ap.add_argument("--server", default=os.environ.get("SIGMARK_QA_URL", SERVER_DEFAULT))
    ap.add_argument("--token-file", default=os.environ.get("SIGMARK_TOKEN_FILE", TOKEN_FILE_DEFAULT))
    args = ap.parse_args()

    token = os.environ.get("SIGMARK_QA_TOKEN")
    if not token and os.path.exists(args.token_file):
        with open(args.token_file, encoding="utf-8-sig") as f:
            token = f.read().strip()
    if not token:
        token = ""

    b = Bench(args.adb, args.serial, args.server, token)

    if args.action == "status":
        b.launch_profile_app()
        state, gen, raw = b.header_state(b.dump())
        print(f"[walk] 头部：{state} gen={gen} {raw!r}")
        return

    if args.action == "clear":
        before = b.latest_report_id()
        b.clear_profile()
        if args.capture:
            b.capture()
            b.verify(before, args.gap_present, args.gap_absent, args.expect_model)
        return

    # apply
    if not args.row:
        raise SystemExit("apply 需要 --row")
    brand = args.brand or brand_of(args.row)
    before = b.latest_report_id()
    b.launch_profile_app()
    gen = b.apply_profile(args.row)
    print(f"[walk] 第 {gen} 代已应用：{args.row}")
    if args.capture:
        b.capture()
        b.verify(before, args.gap_present, args.gap_absent, args.expect_model)


if __name__ == "__main__":
    main()