#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""把 overlay/{ui.css,ui.js} 注入 app/dist/index.html。

dist 是上游构建产物、没有前端源码，界面优化只能以「覆盖层」的形式随包分发。
源文件放在仓库根的 overlay/（不进安装包），产物是 dist/index.html 里的一个块。
这个脚本是幂等的对账工具（与 patch-dist.py 同一套路数）：

  * 已注入过就整块替换，不重复叠加
  * 每次替换都断言：标记块唯一、落在 </head> 之前、<div id="app"> 仍在
  * 默认只打印，加 --write 才落盘

用法：
    python tools/inject-ui.py            # 只检查
    python tools/inject-ui.py --write    # 落盘
"""

import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DIST = ROOT / "app" / "dist" / "index.html"
CSS = ROOT / "overlay" / "ui.css"
JS = ROOT / "overlay" / "ui.js"

BEGIN = "<!-- customIcon-ui-overlay:start -->"
END = "<!-- customIcon-ui-overlay:end -->"


def build_block(css: str, js: str) -> str:
    for token, name, text in (("</style", "ui.css", css), ("</script", "ui.js", js),
                              ("</head", "覆盖层", css + js)):
        if token in text.lower():
            raise SystemExit(f"{name} 里不允许出现 {token}，会提前闭合注入块")
    return (
        BEGIN
        + "\n<style id=\"ci-ui-overlay\">\n"
        + css.strip()
        + "\n</style>\n<script id=\"ci-ui-overlay\">\n"
        + js.strip()
        + "\n</script>\n"
        + END
    )


def main() -> int:
    write = "--write" in sys.argv[1:]
    try:
        sys.stdout.reconfigure(encoding="utf-8")
    except Exception:
        pass

    for p in (DIST, CSS, JS):
        if not p.exists():
            print(f"[ERROR] 缺少文件：{p}")
            return 2

    text = DIST.read_bytes().decode("utf-8")
    block = build_block(CSS.read_text(encoding="utf-8"), JS.read_text(encoding="utf-8"))

    n_begin = text.count(BEGIN)
    n_end = text.count(END)
    n_head = text.count("</head>")
    ok = True

    if n_head != 1:
        print(f"[ERROR] </head> 命中 {n_head} 处，应为 1 处")
        return 1

    if n_begin == 0 and n_end == 0:
        new_text = text.replace("</head>", "    " + block + "\n  </head>", 1)
        action = "首次注入"
    elif n_begin == 1 and n_end == 1:
        start = text.index(BEGIN)
        stop = text.index(END) + len(END)
        old = text[start:stop]
        if old == block:
            print("[OK   ] 覆盖层已是最新，无需改动")
            return 0
        new_text = text[:start] + block + text[stop:]
        action = f"整块替换（{len(old)} -> {len(block)} 字节）"
    else:
        print(f"[ERROR] 标记块不配对：start={n_begin} end={n_end}，需人工核对")
        return 1

    # 注入后断言
    if new_text.count(BEGIN) != 1 or new_text.count(END) != 1:
        ok = False
        print("[ERROR] 注入后标记块不唯一")
    if new_text.index(BEGIN) > new_text.index("</head>"):
        ok = False
        print("[ERROR] 注入块落在 </head> 之后")
    if '<div id="app"></div>' not in new_text:
        ok = False
        print("[ERROR] 挂载点 <div id=\"app\"></div> 丢失")
    if new_text.count("</head>") != 1:
        ok = False
        print("[ERROR] 注入后 </head> 数量异常")

    if not ok:
        return 1

    old_bytes = len(text.encode("utf-8"))
    new_bytes = len(new_text.encode("utf-8"))
    print(f"[PATCH] {action}")
    print(f"[INFO ] dist {old_bytes} -> {new_bytes} 字节（+{new_bytes - old_bytes}）")

    if write:
        DIST.write_bytes(new_text.encode("utf-8"))
        print(f"[SAVED] {DIST}")
    else:
        print("[DRY-RUN] 未落盘，加 --write 生效")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
