#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""把 app/dist/index.html（已压缩的 SPA bundle）里写死的老 CGI 前缀换到网关前缀。

dist 是构建产物，这个脚本是可重复执行的对账工具：
  * 每处替换都断言命中次数（0 表示已打过补丁，>1 说明上游结构变了要人工看）
  * 默认只打印，加 --write 才落盘

用法：
    python tools/patch-dist.py            # 只检查
    python tools/patch-dist.py --write    # 落盘
"""

import sys
from pathlib import Path

DIST = Path(__file__).resolve().parent.parent / "app" / "dist" / "index.html"

# (说明, 老串, 新串)
RULES = [
    (
        "SPA <base>",
        '<base href="/cgi/ThirdParty/customIcon/index.cgi/">',
        '<base href="/app/customIcon/">',
    ),
    (
        "Vue Router history base",
        'Lde("/cgi/ThirdParty/customIcon/index.cgi/")',
        'Lde("/app/customIcon/")',
    ),
    (
        "url 字段占位符",
        'placeholder:"内部链接输入相对访问路径，外部链接输入完整URL地址"',
        'placeholder:"内部链接填网关相对路径，如 /app/customIcon/?toURL=目标地址；外部链接填完整URL"',
    ),
    (
        "自定义URL 占位符",
        'placeholder:"反向代理或公网访问时，可设置自定义URL"',
        'placeholder:"FN Connect 中继/外网访问需填 /app/customIcon/?toURL=目标地址 或反代地址"',
    ),
    (
        "自定义URL 说明文字",
        "反向代理用户：可设置自定义反向代理地址，在非局域网模式下，将优先使用该地址进行访问。",
        "FN Connect（中继）或外网访问：必须填网关相对路径 /app/customIcon/?toURL=目标地址，"
        "或反代/组网可直达的地址，非局域网模式下优先使用该地址。",
    ),
]


def main() -> int:
    write = "--write" in sys.argv[1:]
    if not DIST.exists():
        print(f"找不到 {DIST}")
        return 2

    raw = DIST.read_bytes()
    text = raw.decode("utf-8")

    dirty = False
    ok = True
    for label, old, new in RULES:
        n_old = text.count(old)
        n_new = text.count(new)
        if n_old == 1 and n_new == 0:
            text = text.replace(old, new)
            dirty = True
            print(f"[PATCH] {label}: 命中 1 处，已替换")
        elif n_old == 0 and n_new >= 1:
            print(f"[OK   ] {label}: 已是新前缀（命中 {n_new} 处）")
        else:
            ok = False
            print(f"[ERROR] {label}: 老串命中 {n_old} 处 / 新串命中 {n_new} 处，需人工核对")

    # 兜底：不允许残留老前缀
    legacy = text.count("/cgi/ThirdParty/customIcon")
    if legacy:
        ok = False
        print(f"[ERROR] 仍有 {legacy} 处 /cgi/ThirdParty/customIcon 残留")

    if not ok:
        return 1

    if dirty:
        if write:
            DIST.write_bytes(text.encode("utf-8"))
            print(f"[SAVED] {DIST}  ({len(raw)} -> {len(text.encode('utf-8'))} bytes)")
        else:
            print("[DRY-RUN] 未落盘，加 --write 生效")
    else:
        print("[DONE] 无需改动")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
