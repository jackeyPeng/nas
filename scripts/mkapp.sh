#!/bin/bash
# mkapp.sh — 托管应用打包签名工具（APP-SPEC v0.1 §1 发布物三件套）
#
# 用法:
#   bash scripts/mkapp.sh <app-dir> <out.tar.gz> [key-dir]
#
# 参数:
#   <app-dir>   应用源目录（如 examples/hello-app），须含 manifest.json/
#               icon.png（或 tools/genicon.go 可生成）/main.go/unit.tpl/README.md
#   <out.tar.gz> 输出的应用包路径，同目录下还会生成 <out.tar.gz>.sha256 和 .sig
#               建议按 APP-SPEC §1 发布物三件套命名为 <id>-<manifest 里的
#               version>.tar.gz（如 hello-1.0.0.tar.gz）；文件名与 manifest
#               version 不一致时脚本只警告不中止，但发布渠道建议统一遵守。
#   [key-dir]   ed25519 签名私钥所在目录（须含 dev.key）。
#               不传时需用 --dev-key 显式确认使用入仓开发密钥（私钥已公开
#               已知，签出的包只在本地/测试用的信任锚下有效，详见
#               docs/APP-SPEC.md §1）；正式签包必须显式传入 key-dir 指向
#               市场正式私钥（不在本仓库内，由签发者离线保管），本脚本和
#               本仓库都不持有、不生成真正的正式私钥。
#
# 环境变量:
#   GOARCH      交叉编译目标架构，默认 amd64（纯 Go 无 CGO，可交叉编译；
#               本脚本按当前架构单包，不在一个包里混多架构二进制）
#
# 步骤: 编译 → 组装 <id>-<version>/ 目录 → tar.gz → sha256 → ed25519 签名
set -euo pipefail

RED='\033[0;31m'
GREEN='\033[0;32m'
BLUE='\033[0;34m'
YELLOW='\033[0;33m'
NC='\033[0m'
info() { echo -e "${BLUE}[INFO]${NC} $*"; }
ok() { echo -e "${GREEN}[OK]${NC} $*"; }
warn() { echo -e "${YELLOW}[WARN]${NC} $*" >&2; }
error() {
    echo -e "${RED}[ERROR]${NC} $*" >&2
    exit 1
}

if [ $# -lt 2 ] || [ $# -gt 3 ]; then
    echo "用法: bash scripts/mkapp.sh <app-dir> <out.tar.gz> [key-dir|--dev-key]"
    exit 1
fi

APP_DIR="$1"
OUT_TARBALL="$2"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

# key-dir 不再有隐式默认值：省略第三个参数即报错，强制调用方做出选择——
# 本地/测试用途显式传 --dev-key（使用入仓开发密钥，私钥已公开已知，仅限
# 本地信任锚场景），正式签包必须显式传入市场正式私钥所在目录。防止「忘了
# 传 key-dir」在正式发布流程里被悄悄当成「我知道我在用开发密钥」。
KEY_ARG="${3:-}"
if [ -z "$KEY_ARG" ]; then
    error "必须显式指定签名密钥来源：本地/测试用 --dev-key；正式签包传 <key-dir>（市场正式私钥目录，不在本仓库内）"
fi
if [ "$KEY_ARG" = "--dev-key" ]; then
    KEY_DIR="$REPO_ROOT/web/modules/apps/testdata/devkey"
    warn "使用入仓开发密钥签名——其私钥已公开已知，签出的包仅在信任该密钥的本地/测试环境下有效，不能用于正式发布"
else
    KEY_DIR="$KEY_ARG"
fi
GOARCH="${GOARCH:-amd64}"

[ -d "$APP_DIR" ] || error "应用目录不存在: $APP_DIR"
APP_DIR="$(cd "$APP_DIR" && pwd)"

MANIFEST="$APP_DIR/manifest.json"
[ -f "$MANIFEST" ] || error "缺少 manifest.json: $MANIFEST"

KEY_FILE="$KEY_DIR/dev.key"
[ -f "$KEY_FILE" ] || error "缺少签名私钥: $KEY_FILE"

command -v go >/dev/null 2>&1 || error "需要 go 命令（未在 PATH 中找到）"

# ── 从 manifest.json 取 id/version（纯 shell，不依赖 jq：按 Go 项目约定本仓库其它
#    脚本也不强制要求 jq；用 python3 解析，python3 是 scripts/gen-sbom.py 等既有依赖） ──
command -v python3 >/dev/null 2>&1 || error "需要 python3（用于解析 manifest.json）"
APP_ID="$(python3 -c "import json; print(json.load(open('$MANIFEST'))['id'])")"
APP_VERSION="$(python3 -c "import json; print(json.load(open('$MANIFEST'))['version'])")"
[ -n "$APP_ID" ] || error "manifest.json 缺少 id 字段"
[ -n "$APP_VERSION" ] || error "manifest.json 缺少 version 字段"

info "打包应用: $APP_ID v$APP_VERSION（GOARCH=$GOARCH）"

# ── 输出文件名版本一致性提示（M1-7）：<out.tar.gz> 文件名可能不含版本号
#    （比如固定叫 release.tar.gz），这不是错误，不abort；但如果文件名里
#    确实带了一个形如 x.y.z 的版本号，且它和 manifest.json 里的 version
#    不一致，很可能是改完 manifest 忘了同步改输出路径——只警告，交给人
#    判断是否有意为之（包本身内容始终以 manifest 为准，不受文件名影响）。
OUT_BASENAME="$(basename "$OUT_TARBALL")"
if [[ "$OUT_BASENAME" =~ ([0-9]+\.[0-9]+\.[0-9]+) ]]; then
    FILENAME_VERSION="${BASH_REMATCH[1]}"
    if [ "$FILENAME_VERSION" != "$APP_VERSION" ]; then
        warn "输出文件名中的版本号 ($FILENAME_VERSION) 与 manifest.json 的 version ($APP_VERSION) 不一致，请确认是否有意为之"
    fi
fi

WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT

PKG_NAME="${APP_ID}-${APP_VERSION}"
PKG_DIR="$WORK_DIR/$PKG_NAME"
mkdir -p "$PKG_DIR/app"

# ── 编译 ─────────────────────────────────────────────────────────
info "交叉编译 linux/$GOARCH ..."
(
    cd "$APP_DIR"
    CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" go build -trimpath -ldflags "-s -w" -o "$PKG_DIR/app/$APP_ID" .
)
ok "二进制: app/$APP_ID ($(du -h "$PKG_DIR/app/$APP_ID" | cut -f1))"

# 二进制执行位：打包侧就设对（0755）。解包侧的 writeAppFiles 统一 0644、
# 由安装器 markExecutables 按 unit Exec* 补执行位——双侧都保证，防 203/EXEC。
chmod 0755 "$PKG_DIR/app/$APP_ID"

# ── manifest / unit.tpl / README ────────────────────────────────
cp "$MANIFEST" "$PKG_DIR/manifest.json"

[ -f "$APP_DIR/unit.tpl" ] || error "缺少 unit.tpl: $APP_DIR/unit.tpl"
cp "$APP_DIR/unit.tpl" "$PKG_DIR/unit.tpl"

if [ -f "$APP_DIR/README.md" ]; then
    cp "$APP_DIR/README.md" "$PKG_DIR/README.md"
fi

# ── icon.png：应用目录自带则直接用，否则用 tools/genicon.go 生成 ──
if [ -f "$APP_DIR/icon.png" ]; then
    cp "$APP_DIR/icon.png" "$PKG_DIR/icon.png"
elif [ -f "$APP_DIR/tools/genicon.go" ]; then
    info "生成 icon.png（tools/genicon.go）..."
    # 工具脚本（genicon）必须按宿主架构运行：交叉打包（GOARCH=arm64）时
    # 不能把目标架构传给 go run，否则 exec format error。
    (cd "$APP_DIR" && GOARCH="$(go env GOHOSTARCH)" GOOS="$(go env GOHOSTOS)" go run tools/genicon.go "$PKG_DIR/icon.png")
else
    error "缺少 icon.png，且无 tools/genicon.go 可生成"
fi
ok "icon.png ($(du -h "$PKG_DIR/icon.png" | cut -f1))"

# ── tar.gz（§1 包布局：根目录固定为 <id>-<version>/） ──────────
mkdir -p "$(dirname "$OUT_TARBALL")"
OUT_TARBALL="$(cd "$(dirname "$OUT_TARBALL")" && pwd)/$(basename "$OUT_TARBALL")"
tar czf "$OUT_TARBALL" -C "$WORK_DIR" "$PKG_NAME"
ok "打包: $OUT_TARBALL ($(du -h "$OUT_TARBALL" | cut -f1))"

# ── sha256 ───────────────────────────────────────────────────────
SHA_FILE="${OUT_TARBALL}.sha256"
sha256sum "$OUT_TARBALL" | awk '{print $1}' >"$SHA_FILE"
ok "摘要: $SHA_FILE ($(cat "$SHA_FILE"))"

# ── ed25519 签名（scripts/appsign，§1「ed25519 签名（对 tar.gz 的 detached
#    signature；验签公钥编译进核心）」） ──────────────────────────
SIG_FILE="${OUT_TARBALL}.sig"
# 签名器同理按宿主架构运行（交叉打包时 GOARCH=arm64 不能用于 go run）。
(cd "$REPO_ROOT" && GOARCH="$(go env GOHOSTARCH)" GOOS="$(go env GOHOSTOS)" go run scripts/appsign/main.go sign "$OUT_TARBALL" "$KEY_FILE" "$SIG_FILE")
ok "签名: $SIG_FILE"

echo ""
ok "三件套就绪: $OUT_TARBALL / $SHA_FILE / $SIG_FILE"
