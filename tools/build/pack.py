#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""打 fnOS 安装包（.fpk）。之前这套步骤散在 .openbitfun/tmp/build<版本>.py 里，现在固化进仓库。

产物（都在 build/）：
  app.tgz                          app/{web,ui} 打成的包
  stage/manifest                   发行用 manifest（带 checksum / platform）
  customIcon_<版本>_x86_64.fpk     最终安装包

打包前先做三道校验，任何一道不过就直接退出，不出半成品：
  1. manifest 的 version 与 src/internal/version/version.go 的 Version 前缀一致
  2. app/ui/customIcon-gateway 与 build/customIcon-gateway 字节一致（否则先跑 build-gateway.ps1）
  3. app/web 是 Vite 前端的最新构建（否则先跑 build-frontend.ps1）

用法：
    python tools/build/pack.py            # 只校验并打印计划
    python tools/build/pack.py --write    # 真打包
"""

import gzip
import hashlib
import io
import os
import re
import shutil
import sys
import tarfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
APP = ROOT / "app"
BUILD = ROOT / "build"
STAGE = BUILD / "stage"
HERE = Path(__file__).resolve().parent

# 进 app.tgz 的两个目录（顺序固定，方便对比）
# web = Vite 前端产物（网关出盘），ui = 网关二进制 + 静态图（图标接口已原生实现，没有 index.cgi）
# 注：privilege/resource 只认包根的 config/，app/ 下不再放副本（上游那份重复的已删）
APP_DIRS = ("web", "ui")
# 跟 fpk 平级放的零散文件
TOP_FILES = ("LICENSE", "ICON.PNG", "ICON_256.PNG")
# fpk 内条目的固定时间戳（可复现打包用）
FIXED_MTIME = 1700000000


def md5_of(p: Path) -> str:
    h = hashlib.md5()
    with open(p, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def fail(msg: str) -> "NoReturn":  # noqa: F821
    print(f"[ERROR] {msg}")
    raise SystemExit(1)


def check_version(manifest_text: str) -> str:
    m = re.search(r"(?m)^version\s*=\s*(\S+)\s*$", manifest_text)
    if not m:
        fail("manifest 里找不到 version")
    ver = m.group(1)
    go = (ROOT / "src" / "internal" / "version" / "version.go").read_text(encoding="utf-8")
    gv = re.search(r'Version\s*=\s*"([^"]+)"', go)
    if not gv:
        fail("src/internal/version/version.go 里找不到 Version 常量")
    go_ver = gv.group(1)
    if go_ver.endswith("-gateway"):
        go_ver = go_ver[: -len("-gateway")]
    if go_ver != ver:
        fail(f"版本不一致：manifest={ver} version.go={gv.group(1)}")
    print(f"[OK   ] 版本一致：{ver}")
    return ver


def check_gateway_binary() -> None:
    built = BUILD / "customIcon-gateway"
    shipped = APP / "ui" / "customIcon-gateway"
    if not built.exists():
        fail("缺少 build/customIcon-gateway，先跑 tools/build/build-gateway.ps1")
    if not shipped.exists():
        fail("缺少 app/ui/customIcon-gateway")
    a, b = md5_of(built), md5_of(shipped)
    if a != b:
        fail(f"app/ui/customIcon-gateway 不是最新构建（build={a} app={b}），先跑 build-gateway.ps1")
    print(f"[OK   ] 网关二进制一致：{a}")


def check_web() -> None:
    web = APP / "web"
    for name in ("portal.html", "admin.html", "favicon.svg"):
        if not (web / name).exists():
            fail(f"缺少 app/web/{name}，先跑 tools/build/build-frontend.ps1")
    assets = web / "assets"
    js = sorted(assets.glob("*.js")) if assets.is_dir() else []
    css = sorted(assets.glob("*.css")) if assets.is_dir() else []
    if not js or not css:
        fail("app/web/assets 里没有构建产物，先跑 tools/build/build-frontend.ps1")
    src_dir = ROOT / "web" / "src"
    newest_src = max((p.stat().st_mtime for p in src_dir.rglob("*") if p.is_file()), default=0)
    built = (web / "portal.html").stat().st_mtime
    if newest_src > built:
        fail("app/web 不是最新构建（web/src 有改动），先跑 tools/build/build-frontend.ps1")
    print(f"[OK   ] 前端产物 app/web：{len(js)} js / {len(css)} css")


def release_manifest(repo_text: str, md5: str) -> str:
    """仓库 manifest（desc 用 \"\"\" 包裹）→ 发行 manifest（desc 用反引号，末尾补 platform/checksum）。"""
    out = []
    for raw in repo_text.replace("\r\n", "\n").split("\n"):
        line = raw.rstrip()
        if not line.strip():
            continue
        m = re.match(r'^desc\s*=\s*"""(.*)"""$', line)
        if m:
            body = m.group(1)
            if "`" in body:
                fail("desc 正文里有反引号，不能换成反引号包裹")
            line = "desc                       = `" + body + "`"
        elif line.startswith("disable_authorization_path"):
            line = "disable_authorization_path = true"
        out.append(line)
    out.append("platform                   = ")
    out.append("checksum                    = " + md5)
    return "\n".join(out)


def tar_app(out: Path) -> None:
    # gzip 头里 mtime 写 0，同样的内容每次打出来字节一致（checksum 才不会天天变）
    with open(out, "wb") as raw:
        with gzip.GzipFile(fileobj=raw, mode="wb", mtime=0) as gz:
            with tarfile.open(fileobj=gz, mode="w") as tf:
                for top in APP_DIRS:
                    base = APP / top
                    if not base.exists():
                        fail(f"缺少目录：{base}")
                    tf.add(base, arcname=top, recursive=False)
                    for root, dirs, files in os.walk(base):
                        dirs.sort()
                        files.sort()
                        for d in dirs:
                            p = Path(root) / d
                            tf.add(p, arcname=str(p.relative_to(APP)), recursive=False)
                        for f in files:
                            p = Path(root) / f
                            tf.add(p, arcname=str(p.relative_to(APP)), recursive=False)


def tar_fpk(out: Path) -> None:
    def add(p: Path, arc: str) -> None:
        ti = tf.gettarinfo(str(p), arcname=arc)
        # 固定时间戳 / 属主，保证同样内容打出来的 fpk 字节一致
        ti.mtime = FIXED_MTIME
        ti.uid = ti.gid = 0
        ti.uname = ti.gname = ""
        if p.is_file():
            with open(p, "rb") as f:
                tf.addfile(ti, f)
        else:
            tf.addfile(ti)

    with open(out, "wb") as raw:
        with gzip.GzipFile(fileobj=raw, mode="wb", mtime=0) as gz:
            with tarfile.open(fileobj=gz, mode="w") as tf:
                add(STAGE, ".")
                for p in sorted(STAGE.iterdir()):
                    add(p, "./" + p.name)
                    if p.is_dir():
                        for sub in sorted(p.rglob("*")):
                            add(sub, "./" + str(sub.relative_to(STAGE)).replace("\\", "/"))


def main() -> int:
    write = "--write" in sys.argv[1:]
    try:
        sys.stdout.reconfigure(encoding="utf-8")
    except Exception:
        pass

    manifest_path = ROOT / "manifest"
    repo_text = manifest_path.read_text(encoding="utf-8")
    ver = check_version(repo_text)
    check_gateway_binary()
    check_web()

    fpk = BUILD / f"customIcon_{ver}_x86_64.fpk"
    print(f"[PLAN ] app.tgz = app/{{{','.join(APP_DIRS)}}}  →  {fpk.relative_to(ROOT)}")
    if not write:
        print("[DRY-RUN] 未落盘，加 --write 生效")
        return 0

    BUILD.mkdir(exist_ok=True)
    app_tgz = BUILD / "app.tgz"
    if app_tgz.exists():
        app_tgz.unlink()
    tar_app(app_tgz)
    app_md5 = md5_of(app_tgz)
    print(f"[OK   ] app.tgz {app_tgz.stat().st_size} 字节  md5={app_md5}")

    rel = release_manifest(repo_text, app_md5)
    rel_path = BUILD / "manifest"
    io.open(rel_path, "w", encoding="utf-8", newline="\n").write(rel)

    if STAGE.exists():
        shutil.rmtree(STAGE)
    STAGE.mkdir(parents=True)
    shutil.copy2(app_tgz, STAGE / "app.tgz")
    shutil.copy2(rel_path, STAGE / "manifest")
    for f in TOP_FILES:
        if not (ROOT / f).exists():
            fail(f"缺少文件：{f}")
        shutil.copy2(ROOT / f, STAGE / f)
    # cmd/ 里只有 fnOS 生命周期脚本 + lib/，Go 源码在 src/，不会进包
    for d in ("cmd", "config"):
        shutil.copytree(ROOT / d, STAGE / d)

    if fpk.exists():
        fpk.unlink()
    tar_fpk(fpk)
    print(f"[OK   ] fpk {fpk.stat().st_size} 字节  md5={md5_of(fpk)}  ({fpk.relative_to(ROOT)})")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
