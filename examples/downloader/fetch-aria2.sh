#!/usr/bin/env bash
# fetch-aria2.sh 下载 aria2 静态二进制（musl 静态构建，无共享库依赖）到
# assets/aria2c，供 aria2.go 的 //go:embed assets/aria2c 嵌入。固定版本
# URL + sha256 强校验，任一环节失败即非零退出，不猜测、不降级。
#
# 来源：abcfy2/aria2-static-build release 1.37.0
#   https://github.com/abcfy2/aria2-static-build/releases/tag/1.37.0
# aria2 本身 1.37.0 源码（GPL-2.0-or-later）：
#   https://github.com/aria2/aria2/releases/tag/release-1.37.0
set -euo pipefail
cd "$(dirname "$0")"

ARCH="${1:-amd64}"
case "$ARCH" in
    amd64)
        ARIA2_ZIP_URL="https://github.com/abcfy2/aria2-static-build/releases/download/1.37.0/aria2-x86_64-linux-musl_static.zip"
        ARIA2_ZIP_SHA256="e0a09b12ef67f35f8a8e4fdddbec851d235b7c31da549d0578bff459032b499a"
        ;;
    arm64|aarch64)
        ARCH="arm64"
        ARIA2_ZIP_URL="https://github.com/abcfy2/aria2-static-build/releases/download/1.37.0/aria2-aarch64-linux-musl_static.zip"
        ARIA2_ZIP_SHA256="0c681a89a40e0f82d1f5137608e86257eb0af201459c002941ea098f2b8c26b6"
        ;;
    *)
        echo "用法: $0 [amd64|arm64]" >&2
        exit 2
        ;;
esac

mkdir -p assets

curl -fsSL -o assets/aria2c.zip "$ARIA2_ZIP_URL"
echo "${ARIA2_ZIP_SHA256}  assets/aria2c.zip" | sha256sum -c -

# 解包到临时文件再原子替换：失败时不残留半截 assets/aria2c。
# 优先 unzip；机器上没有 unzip 时用 python3 标准库 zipfile 兜底（真机验收时
# 测试机无 unzip 暴露过此问题）。
TMP_ARC="assets/.aria2c.extract.$$"
rm -f "$TMP_ARC"
if command -v unzip >/dev/null 2>&1; then
    unzip -p assets/aria2c.zip aria2c > "$TMP_ARC"
else
    python3 - "$TMP_ARC" <<'PY'
import sys, zipfile
with zipfile.ZipFile("assets/aria2c.zip") as z:
    data = z.read("aria2c")
with open(sys.argv[1], "wb") as f:
    f.write(data)
PY
fi
if [ ! -s "$TMP_ARC" ]; then
    echo "错误: 解包 aria2c 失败（空文件）" >&2
    rm -f "$TMP_ARC"
    exit 1
fi
chmod 0755 "$TMP_ARC"
mv -f "$TMP_ARC" assets/aria2c
rm -f assets/aria2c.zip

echo "已下载并校验 aria2c (${ARCH}) -> assets/aria2c"
