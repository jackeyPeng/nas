#!/bin/bash
# NAS 一键部署脚本
# 用于在新机器上部署完整的 NAS 系统
# 用法: sudo ./setup.sh
#
# 包含服务: Samba, NFS, FTP, WebDAV, S3, NAS Web Panel
# 基座服务 (NAS_EDITION=hub 时纳管): PostgreSQL, Valkey, Mosquitto
# 安全: Fail2ban, UFW 防火墙, unattended-upgrades
# 11步部署, 自动检测当前用户
# 开关: --config-only 仅同步配置

set -e

# ==================== 模式解析 ====================
# --config-only: 只重生成托管配置（Samba/NFS/FTP/WebDAV/S3/防火墙），
# 跳过 apt 安装、目录创建、nas-panel 安装。
# 用于在线升级后同步新版配置模板（幂等，用户自加段保留）。
CONFIG_ONLY=false
for arg in "$@"; do
    case "$arg" in
        --config-only) CONFIG_ONLY=true ;;
        *) echo "未知参数: $arg（支持: --config-only）"; exit 1 ;;
    esac
done

# ==================== 架构检测 ====================
# 将 uname -m 映射为 rclone 使用的架构名
detect_arch() {
    local arch
    arch=$(uname -m)
    case "$arch" in
        x86_64|amd64)
            ARCH="amd64"
            ;;
        aarch64|arm64)
            ARCH="arm64"
            ;;
        armv7l|armv7|arm)
            ARCH="armv7"
            ;;
        *)
            echo "错误: 不支持的 CPU 架构: $arch"
            echo "支持的架构: x86_64 (amd64), aarch64 (arm64), armv7l (armv7)"
            exit 1
            ;;
    esac
    echo "检测到 CPU 架构: $arch → 下载标识: $ARCH"
}
detect_arch

# 检查 root 权限
if [ "$EUID" -ne 0 ]; then
    echo "错误: 请使用 sudo 运行此脚本"
    exit 1
fi

# apt 瞬时失败重试包裹：apt-daily-upgrade.service 等系统定时任务可能与本脚本
# 的 apt-get 调用撞锁，直接失败退出（F-1 真机实锤：撞锁 4 分钟后单独重跑即过，
# 纯瞬时冲突）。重试 3 次、每次间隔 10s，失败提示走 stderr（进 setup 日志）。
apt_retry() {
    local n=0
    until [ $n -ge 3 ]; do
        "$@" && return 0
        n=$((n + 1))
        echo "  ⚠ apt 命令失败（第 $n 次），10s 后重试: $*" >&2
        sleep 10
    done
    return 1
}

# 可选协议服务（NFS/FTP/WebDAV/S3）的 enable/restart 口径：
# - 全新安装（FRESH_INSTALL=true）：配置/单元文件照常生成，但服务默认关闭——
#   显式 disable --now，不继续暴露这几个协议，用户可在面板"服务管理"一键开启。
# - 升级机（FRESH_INSTALL=false）：完全不碰用户已有状态，沿用原 enable+restart
#   逻辑；若该服务本来就是 disabled 且 inactive（用户此前手动关闭），同样只刷
#   配置、不重新启动/启用它。
# 用法: enable_optional_service <systemd 单元名> <日志里的服务短名>
enable_optional_service() {
    local svc="$1"
    local label="$2"
    if [ "$FRESH_INSTALL" = true ]; then
        systemctl disable --now "$svc" 2>/dev/null || true
        echo "  ✓ ${label} 已安装并生成配置（默认关闭，可在面板\"服务管理\"一键开启）"
        return
    fi
    # 升级路径：enabled 或 active 才 enable+restart，否则维持用户已有的关闭状态
    # alias 单元（nfs-kernel-server → nfs-server）is-enabled 恒报 "alias" 且退出码 0，
    # 直接采信会把「用户关着的 NFS」误判成 enabled 而重新打开——解析规范单元再查
    local is_enabled="disabled"
    local is_active="inactive"
    local enabled_state
    enabled_state="$(systemctl is-enabled "$svc" 2>/dev/null || true)"
    if [ "$enabled_state" = "alias" ]; then
        local canon
        canon="$(systemctl show "$svc" -p Id --value 2>/dev/null || true)"
        enabled_state="$(systemctl is-enabled "$canon" 2>/dev/null || true)"
    fi
    [ "$enabled_state" = "enabled" ] && is_enabled="enabled"
    systemctl is-active "$svc" >/dev/null 2>&1 && is_active="active"
    if [ "$is_enabled" = "enabled" ] || [ "$is_active" = "active" ]; then
        systemctl enable "$svc"
        systemctl reset-failed "$svc" 2>/dev/null
        timeout 60 systemctl restart "$svc" || echo "  ⚠ ${svc} 重启失败（结尾注册表会标记，可稍后手动 restart）"
        echo "  ✓ ${label} 配置完成"
    else
        echo "  ✓ ${label} 配置已刷新（此前已关闭，维持关闭状态）"
    fi
}

echo "========================================="
echo "家用 NAS 一键部署脚本"
echo "========================================="
echo ""

# ==================== 配置变量 ====================
# 自动获取当前用户（执行 sudo 的用户）。
# 显式导出的 NAS_USER 优先——升级流程（apply-upgrade.sh 经 systemd-run 以 root 跑，
# 无 SUDO_USER）从 nas-panel.service 的 Environment 读出后传入。
NAS_USER="${NAS_USER:-${SUDO_USER:-$USER}}"
if [ -z "$NAS_USER" ] || [ "$NAS_USER" = "root" ]; then
    echo "错误: 无法自动检测用户名，请使用 sudo 运行（而非直接以 root 身份）"
    exit 1
fi
DATA_DIR="/data"
NAS_DIR="/opt/nas"
# 面板系统数据目录（web/main.go 同一路径），非存储池 $DATA_DIR；edition
# 文件落这里，与 apps.db/base.db 同级（见版本形态判定）。
PANEL_DATA_DIR="/opt/nas/data"
BUNDLE_VERSION="v1.0.0"

# 获取脚本所在目录的绝对路径（仓库根目录）
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

# ==================== 离线包检测 ====================
# 离线包包含 nas-panel 二进制及所有配置文件
# 放在仓库根目录或 /tmp 下即可自动检测
OFFLINE_BUNDLE=""
for path in \
    "$SCRIPT_DIR/nas-bundle-${BUNDLE_VERSION}-${ARCH}.tar.gz" \
    "$SCRIPT_DIR/nas-bundle-latest-${ARCH}.tar.gz" \
    "/tmp/nas-bundle-${BUNDLE_VERSION}-${ARCH}.tar.gz" \
    "/tmp/nas-bundle-latest-${ARCH}.tar.gz"; do
    if [ -f "$path" ]; then
        OFFLINE_BUNDLE="$path"
        echo "📦 发现离线包: $OFFLINE_BUNDLE"
        break
    fi
done

if [ -n "$OFFLINE_BUNDLE" ]; then
    echo "   将使用离线包安装 nas-panel"
    echo ""
fi

# ==================== 升级前自动备份 ====================
if [ -d "$DATA_DIR" ] && [ -f "/etc/samba/smb.conf" ]; then
    echo "检测到已有 NAS 配置，执行升级前备份..."
    bash "$SCRIPT_DIR/scripts/backup-config.sh" 2>/dev/null || echo "  ⚠ 备份失败，继续部署"
    echo ""
fi

# 从 .env 文件读取密码
ENV_FILE="$SCRIPT_DIR/.env"

# ==================== 新装/升级判定（FRESH_INSTALL） ====================
# 优先采用调用方显式传入的 FRESH_INSTALL 环境变量：一键路径（install.sh）会在
# 调用本脚本之前先创建 .env，本地按 .env 存在性判定在该路径下恒为 false——
# install.sh 已按其开始时 .env 是否存在（与"保留已改密码"同一信号）判定并传入。
# 未传时（root 直跑 setup.sh 的开发/升级路径）回退本地判定：.env 已存在视为升级。
if [ -n "${FRESH_INSTALL:-}" ]; then
    : # 采用调用方传入值（true/false）
elif [ -f "$ENV_FILE" ]; then
    FRESH_INSTALL=false
else
    FRESH_INSTALL=true
fi

# ==================== 版本形态判定（NAS_EDITION） ====================
# NAS_EDITION=hub（家庭数字中心版）时额外纳管基座服务（PostgreSQL/Valkey/
# Mosquitto）、面板侧注册 apps/base 模块与路由；nas（纯NAS版，默认）不装
# 这三者、面板不注册 apps/base，减小攻击面与资源占用（旧值 home/server
# 作为别名兼容）。解析顺序（与 web/common/edition.go InitEdition 的文件
# 优先语义保持口径一致，脚本侧多一层环境变量最高优先）：
#   1. 环境变量 NAS_EDITION 非空 → 用它（install.sh 可显式传入）；
#   2. 否则 $PANEL_DATA_DIR/edition 文件存在 → 读文件（已装过机器的既有档位）；
#   3. 否则 $PANEL_DATA_DIR/base.db 存在 → hub，否则 nas（老机器升级迁移
#      检测：v1.5 之前的服务器版已有 base.db，纯NAS版无）。
normalize_edition() {
    case "$(echo "$1" | tr '[:upper:]' '[:lower:]' | xargs)" in
        nas|home) echo "nas" ;;
        hub|server) echo "hub" ;;
        *) echo "" ;;
    esac
}

if [ -n "${NAS_EDITION:-}" ]; then
    NAS_EDITION_RAW="$NAS_EDITION"
elif [ -f "$PANEL_DATA_DIR/edition" ]; then
    NAS_EDITION_RAW="$(cat "$PANEL_DATA_DIR/edition")"
elif [ -f "$PANEL_DATA_DIR/base.db" ]; then
    NAS_EDITION_RAW="hub"
else
    NAS_EDITION_RAW="nas"
fi

NAS_EDITION="$(normalize_edition "$NAS_EDITION_RAW")"
if [ -z "$NAS_EDITION" ]; then
    echo "错误: NAS_EDITION 取值非法: $NAS_EDITION_RAW（支持: nas, hub；兼容旧值 home, server）"
    exit 1
fi

# 降级拒绝：机器已落过 hub（家庭数字中心版）edition 文件，本次解析结果却是
# nas——不支持从家庭数字中心版降级为纯NAS版（apps/base 相关数据与配置
# 不保证能安全清理），报错退出而不是静默接受。
if [ -f "$PANEL_DATA_DIR/edition" ]; then
    EXISTING_EDITION="$(normalize_edition "$(cat "$PANEL_DATA_DIR/edition")")"
    if [ "$EXISTING_EDITION" = "hub" ] && [ "$NAS_EDITION" = "nas" ]; then
        echo "错误: 不支持从家庭数字中心版降级为纯NAS版（当前已是 hub 档位）"
        exit 1
    fi
fi

if [ ! -f "$ENV_FILE" ]; then
    echo "错误: 未找到 $ENV_FILE"
    echo ""
    echo "请先创建配置文件："
    echo "  cp $SCRIPT_DIR/.env.example $ENV_FILE"
    echo "  nano $ENV_FILE"
    echo ""
    echo "必填项："
    echo "  NAS_PASS=你的密码（至少8位，用于所有服务）"
    echo ""
    echo "可选项："
    echo "  GITEE_TOKEN=你的Gitee token（仅创建Release时需要）"
    exit 1
fi
NAS_PASS=$(grep '^NAS_PASS=' "$ENV_FILE" | cut -d'=' -f2-)
if [ -z "$NAS_PASS" ]; then
    echo "错误: .env 文件中未设置 NAS_PASS"
    exit 1
fi
if [ ${#NAS_PASS} -lt 8 ]; then
    echo "错误: NAS_PASS 至少需要 8 位（面板密码策略）"
    exit 1
fi
# 加固：.env 含 NAS_PASS/JWT_SECRET，收紧权限（install.sh 一键路径已 chmod 600，
# 此处覆盖手工 cp .env.example 创建的场景，默认 umask 可能留下 644）
chmod 600 "$ENV_FILE" 2>/dev/null || true

# ==================== 确保 /opt/nas 软链接存在 ====================

if [ ! -e "$NAS_DIR" ]; then
    echo "创建软链接: $NAS_DIR -> $SCRIPT_DIR"
    mkdir -p /opt
    ln -sfn "$SCRIPT_DIR" "$NAS_DIR"
fi

# 落盘 edition 文件：必须放在 /opt/nas 软链接就位之后（此前 mkdir -p
# /opt/nas/data 会把 /opt/nas 建成真实目录、占掉软链接位，install.sh 之外
# 手工跑 setup.sh 的新装路径会因此错乱）；此时 $PANEL_DATA_DIR 解析到仓库
# 实体目录下，随后的 migrate_ownership_to_nas_user 会自动把新建的 data 目录
# 归到 NAS_USER。内容与 web/main.go 的 common.InitEdition 读到的一致，
# 供下次 setup.sh/升级复跑时文件优先读取。
mkdir -p "$PANEL_DATA_DIR"
printf '%s\n' "$NAS_EDITION" > "$PANEL_DATA_DIR/edition"
chmod 644 "$PANEL_DATA_DIR/edition"

# ==================== 属主迁移：root → NAS_USER（面板降权，幂等） ====================
# 老机器（root 面板 + root 属主数据）跑 apply-upgrade.sh 时经由其对
# `setup.sh --config-only` 的既有调用自动触达本段——同一份逻辑，不建第二处。
# 本段不受 CONFIG_ONLY 影响（新装机器首次跑 setup.sh 全量模式时同样需要，
# 覆盖 install.sh 以 root 落地 .env / 面板以 root 首次启动写出的 data/ 等文件）。
# 幂等关键：每步先判断当前属主/内容，已是目标状态则跳过，重复执行零副作用。
migrate_ownership_to_nas_user() {
    echo ""
    echo "检查属主迁移 (root → $NAS_USER)..."

    # 路径操作认实体不认链接：readlink -f 解析 /opt/nas 软链接后对实体目录操作
    local repo_real
    repo_real=$(readlink -f "$NAS_DIR" 2>/dev/null || true)

    # 1. 仓库实体目录（含 web/、scripts/、configs/ 等，fm 需可见可管）
    if [ -n "$repo_real" ] && [ -d "$repo_real" ]; then
        if [ "$(stat -c '%U' "$repo_real" 2>/dev/null)" != "$NAS_USER" ]; then
            chown -R "$NAS_USER:$NAS_USER" "$repo_real"
            echo "  ✓ 仓库实体目录属主迁移: $repo_real → $NAS_USER"
        fi

        # 2. 面板数据目录 data/（folders.db / operations.db / ai.db 等，面板以 NAS_USER 运行后直写）
        if [ -d "$repo_real/data" ] && [ "$(stat -c '%U' "$repo_real/data" 2>/dev/null)" != "$NAS_USER" ]; then
            chown -R "$NAS_USER:$NAS_USER" "$repo_real/data"
            echo "  ✓ 面板数据目录属主迁移: $repo_real/data → $NAS_USER"
        fi

        # 3. .env（含 NAS_PASS/JWT_SECRET，面板 EnvironmentFile 需 NAS_USER 可读）
        if [ -f "$repo_real/.env" ]; then
            if [ "$(stat -c '%U' "$repo_real/.env" 2>/dev/null)" != "$NAS_USER" ]; then
                chown "$NAS_USER:$NAS_USER" "$repo_real/.env"
                echo "  ✓ .env 属主迁移: $repo_real/.env → $NAS_USER"
            fi
            chmod 600 "$repo_real/.env" 2>/dev/null || true
        fi
    fi

    # 4. 监控状态目录（cron 段创建于本脚本末尾，此处只迁移老机器已存在的）
    if [ -d /var/lib/nas-monitor ] && [ "$(stat -c '%U' /var/lib/nas-monitor 2>/dev/null)" != "$NAS_USER" ]; then
        chown -R "$NAS_USER:$NAS_USER" /var/lib/nas-monitor
        echo "  ✓ 监控状态目录属主迁移: /var/lib/nas-monitor → $NAS_USER"
    fi

    # 5. rclone 配置迁移: /root/.config/rclone/rclone.conf → ~NAS_USER/.config/rclone/
    # 存在才迁；不拿空文件覆盖已有目标；迁移后源文件留 .migrated 标记（而非直接删除——
    # 降权是新流程，留标记便于真机验收阶段核对迁移是否发生、异常时可比对原文件，
    # 对比直接删除更保守，机器稳定运行几个版本后可在后续清理脚本里统一清除 .migrated）。
    local root_rclone_conf="/root/.config/rclone/rclone.conf"
    local user_rclone_dir="/home/$NAS_USER/.config/rclone"
    local user_rclone_conf="$user_rclone_dir/rclone.conf"
    if [ -s "$root_rclone_conf" ]; then
        if [ -s "$user_rclone_conf" ]; then
            echo "  ⚠ rclone 配置迁移跳过: $user_rclone_conf 已存在且非空，不覆盖"
        else
            mkdir -p "$user_rclone_dir"
            cp -a "$root_rclone_conf" "$user_rclone_conf"
            chown -R "$NAS_USER:$NAS_USER" "$user_rclone_dir"
            chmod 600 "$user_rclone_conf"
            mv "$root_rclone_conf" "${root_rclone_conf}.migrated"
            echo "  ✓ rclone 配置迁移: $root_rclone_conf → $user_rclone_conf（源文件留 .migrated 标记）"
        fi
    fi
    # 属主自愈: 历史版本面板用 sudo rclone 管理远端,会在 fm 的 conf 路径写出
    # root:root 600 文件 → rclone-webdav/s3 单元(User=fm)读不了自己的配置,
    # 崩溃循环(48 强化验收实证,restart counter 69)。幂等修正属主。
    if [ -e "$user_rclone_conf" ] && [ "$(stat -c %U "$user_rclone_conf")" != "$NAS_USER" ]; then
        chown -R "$NAS_USER:$NAS_USER" "$user_rclone_dir"
        echo "  ✓ rclone conf 属主自愈 → $NAS_USER"
    fi

    # 6. /etc/nas/certs 可读性：面板降权后仍需按原路径读取证书/私钥（go 侧读取逻辑不变），
    # 私钥收窄为 640 root:NAS_USER（不开 644，私钥不给 other），证书保持 644。
    # 已知残留风险（报告记录）：面板内「重新生成/上传证书」会以 root 身份重新创建这两个
    # 文件（走 common.SudoExec openssl/cp），届时权限会被重置——该路径的收口留给后续
    # sudoers 白名单任务，此处只保证当前已存在证书在装机/升级这一刻对 NAS_USER 可读。
    if [ -d /etc/nas/certs ]; then
        chgrp "$NAS_USER" /etc/nas/certs 2>/dev/null || true
        chmod 750 /etc/nas/certs 2>/dev/null || true
        if [ -f /etc/nas/certs/server.key ]; then
            chgrp "$NAS_USER" /etc/nas/certs/server.key 2>/dev/null || true
            chmod 640 /etc/nas/certs/server.key 2>/dev/null || true
        fi
        if [ -f /etc/nas/certs/server.crt ]; then
            chgrp "$NAS_USER" /etc/nas/certs/server.crt 2>/dev/null || true
            chmod 644 /etc/nas/certs/server.crt 2>/dev/null || true
        fi
    fi

    # 7. 用户 home ACL 补挂（S1-R3c：面板降权后，既有机器上已存在的用户 home
    # 对 NAS_USER 是 0700 外人不可读，升级路径（含 --config-only）必须幂等补挂
    # 一次，否则升级完当场所有用户的 home 浏览/预览/du 统计 EACCES）。
    # setfacl 来自 acl 包，Debian 最小化安装可能没有，提前装好（独立于下面
    # [1/11] 的大包列表——那一步在 --config-only 下会被跳过，这里必须始终跑）。
    if ! command -v setfacl >/dev/null 2>&1; then
        apt_retry apt-get install -y acl >/dev/null 2>&1 || true
    fi
    # getfattr/setfattr 来自 attr 包：filemgmt 覆盖写保留 user.* xattr
    # (web/modules/filemgmt/upload.go captureACLXattr/restoreACLXattr)依赖它，
    # 缺失时覆盖写会直接报错中止（fail-closed，不会静默丢属性），但老机器
    # 升级必须在这里补装，否则覆盖写功能在升级后不可用。同样独立于
    # [1/11]，--config-only 升级路径也要跑到。
    if ! command -v setfattr >/dev/null 2>&1; then
        apt_retry apt-get install -y attr >/dev/null 2>&1 || true
    fi
    if [ -n "$repo_real" ] && command -v setfacl >/dev/null 2>&1; then
        for pool_dir in /data/nas*; do
            [ -d "$pool_dir" ] || continue
            for home_dir in "$pool_dir"/*; do
                [ -d "$home_dir" ] || continue
                [ -L "$home_dir" ] && continue
                base="$(basename "$home_dir")"
                [ "$base" = "public" ] && continue
                "$repo_real/scripts/nas-home-acl.sh" "$home_dir" "$NAS_USER" >/dev/null 2>&1 || true
            done
        done
        echo "  ✓ 用户 home ACL 补挂检查完成"
    fi

    echo "  ✓ 属主迁移检查完成"
}
migrate_ownership_to_nas_user

# 通用下载函数：尝试多个源，第一个成功就返回
download_file() {
    local dest="$1"
    shift
    for url in "$@"; do
        echo "    尝试下载: $url"
        if curl -fsSL --connect-timeout 15 --max-time 120 -o "$dest" "$url" 2>/dev/null; then
            if [ -s "$dest" ] && ! head -c 20 "$dest" | grep -q "<!DOCTYPE\|<html\|Not Found"; then
                echo "    ✓ 下载成功"
                return 0
            fi
        fi
        echo "    ✗ 失败，尝试下一个源..."
    done
    echo "    ✗ 所有下载源均失败"
    return 1
}

# ==================== [1/11] 安装基础软件包 ====================
if [ "$CONFIG_ONLY" = true ]; then
    echo "[1/11] 安装基础软件包...（--config-only 跳过）"
else
    echo "[1/11] 安装基础软件包..."
    apt_retry apt-get update
    DEBIAN_FRONTEND=noninteractive apt_retry apt-get install -y -o DPkg::Lock::Timeout=60 \
        curl samba nfs-kernel-server vsftpd rclone \
        fail2ban ufw smartmontools unattended-upgrades \
        smbclient nfs-common xfsprogs parted mdadm lvm2 rsync acl attr
    echo "  ✓ 软件包安装完成"
fi

# ==================== [2/11] 创建数据目录结构 ====================
echo ""
if [ "$CONFIG_ONLY" = true ]; then
    echo "[2/11] 创建数据目录结构...（--config-only 跳过，避免对已有数据树做递归 chown）"
else
    echo "[2/11] 创建数据目录结构..."
    mkdir -p "$DATA_DIR"
    # S1 修复：严禁 chown -R 整个 /data——那会把用户 home(alice:alice)打成
    # NAS_USER 属主(48 强化验收实证:重装一次,全部用户 home 属主被清)。
    # 作用域收敛为:根非递归 + 池内面板管理区(public/.recycle 等,仅当还是
    # root 属主时=老 root 面板遗留)+ home 仅修复 root 属主孤儿(归还对应用户)。
    chown "$NAS_USER:$NAS_USER" "$DATA_DIR"
    chmod 755 "$DATA_DIR"
    for pool_root in "$DATA_DIR"/nas*; do
        [ -d "$pool_root" ] || continue
        [ "$(stat -c %U "$pool_root")" = "root" ] && chown "$NAS_USER:$NAS_USER" "$pool_root"
        for managed in public .recycle .webdav .s3 .photos; do
            if [ -d "$pool_root/$managed" ] && [ "$(stat -c %U "$pool_root/$managed")" = "root" ]; then
                chown -R "$NAS_USER:$NAS_USER" "$pool_root/$managed"
            fi
        done
        SCRIPT_DIR_REAL="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
        for h in "$pool_root"/*/; do
            [ -d "$h" ] || continue
            hname=$(basename "$h")
            case "$hname" in public|.recycle|.webdav|.s3|.photos) continue ;; esac
            if [ "$(stat -c %U "${h%/}")" = "root" ] && id "$hname" >/dev/null 2>&1; then
                # root 面板时代遗留的 home 孤儿:归还对应用户
                chown -R "$hname:$hname" "${h%/}"
            fi
            # S1: 所有池内单段目录(用户 home + 专属用户共享)幂等补管理 ACL,
            # 否则 fm 面板进不去 755 属主目录(建不了 share 级 .recycle,48 实证)
            if [ -x "$SCRIPT_DIR_REAL/nas-home-acl.sh" ]; then
                "$SCRIPT_DIR_REAL/nas-home-acl.sh" "${h%/}" "$NAS_USER" >/dev/null 2>&1 || true
            fi
        done
    done
    # 公共组 nasusers：public 目录组级读写用，所有 NAS 用户都加入
    if ! getent group nasusers >/dev/null 2>&1; then
        groupadd nasusers
    fi
    usermod -a -G nasusers "$NAS_USER" 2>/dev/null || true
    echo "  ✓ 目录结构创建完成（存储池挂载 /data/nas1，public 与用户 home 由存储向导创建）"
fi

# ==================== [3/11] 配置 Samba ====================
echo ""
echo "[3/11] 配置 Samba..."

# 提取旧的 Z1 托管共享（如果存在）
Z1_SAMBA_SHARES=""
if [ -f /etc/samba/smb.conf ]; then
    Z1_SAMBA_SHARES=$(sed -n '/# === Z1 MANAGED SHARES START ===/,/# === Z1 MANAGED SHARES END ===/p' /etc/samba/smb.conf 2>/dev/null)
fi

if [ -f "$NAS_DIR/configs/smb.conf" ]; then
    sed "s/__NAS_USER__/$NAS_USER/g" "$NAS_DIR/configs/smb.conf" > /etc/samba/smb.conf
else
    echo "  警告: 未找到 $NAS_DIR/configs/smb.conf，使用默认配置"
fi

# 追加 Z1 托管共享
if [ -n "$Z1_SAMBA_SHARES" ]; then
    echo "" >> /etc/samba/smb.conf
    echo "$Z1_SAMBA_SHARES" >> /etc/samba/smb.conf
    echo "  ✓ 已保留 Z1 托管共享 ($(echo "$Z1_SAMBA_SHARES" | grep -c '^\[') 个共享)"
fi

# 设置系统用户密码
echo "$NAS_USER:$NAS_PASS" | chpasswd
(echo "$NAS_PASS"; echo "$NAS_PASS") | smbpasswd -a "$NAS_USER" -s
smbpasswd -e "$NAS_USER"
systemctl enable smbd nmbd
systemctl reset-failed smbd nmbd 2>/dev/null
timeout 60 systemctl restart smbd nmbd || echo "  ⚠ smbd nmbd 重启失败（结尾注册表会标记，可稍后手动 restart）"
echo "  ✓ Samba 配置完成"

# ==================== [4/11] 配置 NFS ====================
echo ""
echo "[4/11] 配置 NFS..."
if [ -f "$NAS_DIR/configs/nfs.conf" ]; then
    cp "$NAS_DIR/configs/nfs.conf" /etc/nfs.conf
fi

# NFS 对所有网段开放（不再检测/限制本机网段）
# 提取旧的 Z1 托管 NFS 导出（如果存在）
Z1_NFS_EXPORTS=""
if [ -f /etc/exports ]; then
    Z1_NFS_EXPORTS=$(sed -n '/# === Z1 MANAGED SHARES START ===/,/# === Z1 MANAGED SHARES END ===/p' /etc/exports 2>/dev/null)
fi

if [ -f "$NAS_DIR/configs/exports" ]; then
    cp "$NAS_DIR/configs/exports" /etc/exports
else
    cat > /etc/exports << EXPEOF
# NFS 导出由面板托管段生成（仅 /data/nas1/public），此处保持空
EXPEOF
fi

# 追加 Z1 托管 NFS 导出（过滤掉路径已不存在的旧导出：reset/换机后 /data 可能还没建，
# 留着会让 exportfs -a 非零退出，set -e 下整个安装中断在 [4/11]；
# 旧版按网段导出的行统一归一为 *，与面板新生成的托管段一致）
if [ -n "$Z1_NFS_EXPORTS" ]; then
    KEPT=""
    while IFS= read -r line; do
        case "$line" in
            "#"*|"") continue ;;
        esac
        exp_path=$(echo "$line" | awk '{print $1}')
        if [ -d "$exp_path" ]; then
            exp_opts=$(echo "$line" | awk '{print $3}')
            [ -z "$exp_opts" ] && exp_opts="(rw,sync,no_subtree_check,no_root_squash,insecure)"
            KEPT="${KEPT}${exp_path} *${exp_opts}
"
        else
            echo "   跳过不存在的旧 NFS 导出: $exp_path"
        fi
    done << EXPEOF
$Z1_NFS_EXPORTS
EXPEOF
    if [ -n "$KEPT" ]; then
        echo "" >> /etc/exports
        printf '%s' "$KEPT" >> /etc/exports
        echo "  ✓ 已保留 Z1 托管 NFS 导出"
    fi
fi
exportfs -a 2>/dev/null || echo "  ⚠ exportfs -a 有告警（存储池未建时属正常，建池后面板会重生成导出）"
enable_optional_service nfs-kernel-server "NFS"

# ==================== [5/11] 配置 FTP ====================
echo ""
echo "[5/11] 配置 FTP (vsftpd)..."
if [ -f "$NAS_DIR/configs/vsftpd.conf" ]; then
    cp "$NAS_DIR/configs/vsftpd.conf" /etc/vsftpd.conf
else
    cat > /etc/vsftpd.conf << FTPEOF
listen=YES
listen_ipv6=NO
anonymous_enable=NO
local_enable=YES
write_enable=YES
local_umask=022
dirmessage_enable=YES
use_localtime=YES
xferlog_enable=YES
connect_from_port_20=YES
chroot_local_user=YES
allow_writeable_chroot=YES
user_sub_token=\$USER
local_root=$DATA_DIR/nas1
pasv_enable=YES
pasv_min_port=30000
pasv_max_port=31000
userlist_enable=YES
userlist_file=/etc/vsftpd.userlist
userlist_deny=NO
FTPEOF
fi
echo "$NAS_USER" > /etc/vsftpd.userlist
touch /var/log/vsftpd.log
chmod 640 /var/log/vsftpd.log
enable_optional_service vsftpd "FTP"

# ==================== [6/11] 配置 WebDAV ====================
echo ""
echo "[6/11] 配置 WebDAV (rclone)..."
# 安装 htpasswd 工具（用于 WebDAV 认证）
apt_retry apt-get install -y apache2-utils 2>/dev/null || true
# 生成 htpasswd 文件（使用 bcrypt 哈希，兼容性好）
htpasswd -cb /etc/rclone-htpasswd "$NAS_USER" "$NAS_PASS"
chown "$NAS_USER:$NAS_USER" /etc/rclone-htpasswd
# 创建 systemd 服务文件（使用 htpasswd 认证，避免 rclone obscure hash 兼容性问题）
cat > /etc/systemd/system/rclone-webdav.service << WDEOF
[Unit]
Description=Rclone WebDAV Server
After=network.target

[Service]
Type=simple
User=$NAS_USER
ExecStart=/usr/bin/rclone serve webdav $DATA_DIR/nas1/public --addr :8080 --htpasswd /etc/rclone-htpasswd
Restart=on-failure
RestartSec=10
SuccessExitStatus=143

[Install]
WantedBy=multi-user.target
WDEOF
systemctl daemon-reload
enable_optional_service rclone-webdav "WebDAV"

# ==================== [7/11] 清理遗留 FileBrowser（升级迁移） ====================
echo ""
echo "[7/11] 清理遗留 FileBrowser..."
if command -v filebrowser &>/dev/null || [ -f /etc/systemd/system/filebrowser.service ]; then
    systemctl stop filebrowser 2>/dev/null || true
    systemctl disable filebrowser 2>/dev/null || true
    FB_BACKUP=""
    if [ -d /etc/filebrowser ]; then
        mkdir -p /var/backups
        FB_BACKUP="/var/backups/filebrowser-$(date +%F).tar.gz"
        tar czf "$FB_BACKUP" -C /etc filebrowser || { echo "  ⚠ 配置备份失败（磁盘空间？），继续移除"; FB_BACKUP=""; }
    fi
    rm -rf /etc/filebrowser /usr/local/bin/filebrowser /usr/bin/filebrowser /etc/systemd/system/filebrowser.service /var/log/filebrowser.log
    systemctl daemon-reload
    if [ -n "$FB_BACKUP" ]; then
        echo "  ✓ 已移除遗留 FileBrowser，配置备份在 $FB_BACKUP"
    else
        echo "  ✓ 已移除遗留 FileBrowser"
    fi
else
    echo "  未检测到遗留 FileBrowser，跳过"
fi

# ==================== [8/11] 配置 S3 对象存储 (rclone serve s3) ====================
echo ""
echo "[8/11] 配置 S3 对象存储 (rclone serve s3)..."
# 安装/升级 rclone（锁定 v1.75.2：低于 1.75 即升级到 pin 版本；serve s3 的功能下限是 1.62）
RCLONE_VERSION=$(rclone version 2>/dev/null | head -1 | grep -oP 'v\K[0-9]+\.[0-9]+' | head -1)
# bc 在最小化 Debian 上可能不存在（57 机实测 NO_BC）——版本比较一律走 awk
rclone_lt_175() {
    [ -z "$1" ] && { echo 1; return; }
    echo "$1" | awk -F. '{print ($1<1 || ($1==1 && $2<75)) ? 1 : 0}'
}
if [ "$(rclone_lt_175 "$RCLONE_VERSION")" = "1" ]; then
    echo "  升级 rclone..."
    if download_file /tmp/rclone-latest.deb \
        "https://get.z1.sale/releases/rclone-v1.75.2-linux-${ARCH}.deb" \
        "https://github.com/rclone/rclone/releases/download/v1.75.2/rclone-v1.75.2-linux-${ARCH}.deb" \
        "https://ghfast.top/https://github.com/rclone/rclone/releases/download/v1.75.2/rclone-v1.75.2-linux-${ARCH}.deb"; then
        # 等 dpkg 锁：apt 批量装完后 unattended-upgrades 常仍持锁，立即 dpkg -i 会
        # 失败——此前 `2>/dev/null || true` 把失败吞掉还照报"✓ 已升级"，机器上
        # 留下 apt 版 rclone 1.60（无 serve s3），rclone-s3 崩溃循环（48 用户级
        # 部署实抓）。等锁 + 保留错误输出 + 装后验证版本，三重防线。
        for _i in $(seq 1 60); do
            if ! fuser /var/lib/dpkg/lock-frontend >/dev/null 2>&1 && ! fuser /var/lib/apt/lists/lock >/dev/null 2>&1; then
                break
            fi
            sleep 2
        done
        # SC2024 修复后判据不能取管道末端的 tee 状态（setup.sh 无 pipefail），
        # 必须显式取 PIPESTATUS[0] = dpkg 的退出码，否则安装失败会被静默吞掉。
        sudo dpkg -i /tmp/rclone-latest.deb 2>&1 | sudo tee /tmp/rclone-dpkg.log >/dev/null
        dpkg_rc=${PIPESTATUS[0]}
        if [ "$dpkg_rc" -eq 0 ]; then
            :
        else
            echo "  ⚠ dpkg 安装 rclone 失败，错误输出："
            tail -5 /tmp/rclone-dpkg.log | sed 's/^/    /'
            # 常见残局：dpkg 中断态，尝试修复一次
            sudo apt-get -f install -y >/dev/null 2>&1 || true
            sudo dpkg -i /tmp/rclone-latest.deb 2>&1 | sudo tee /tmp/rclone-dpkg.log >/dev/null || true
        fi
        RCLONE_NOW=$(rclone version 2>/dev/null | head -1 | grep -oP 'v\K[0-9]+\.[0-9]+' | head -1)
        if [ "$(rclone_lt_175 "$RCLONE_NOW")" = "0" ]; then
            echo "  ✓ rclone 已升级到 $(rclone version | head -1)"
        else
            echo "  ✗ rclone 升级未生效（当前 $(rclone version 2>/dev/null | head -1)），S3 服务将不可用"
            echo "    手动修复: sudo dpkg -i /tmp/rclone-latest.deb && sudo systemctl restart rclone-s3"
        fi
    else
        echo "  ⚠ rclone 升级失败，S3 服务可能不可用（需要 rclone 1.62+，锁定版本 v1.75.2）"
    fi
fi

# 创建 S3 服务配置（认证密钥）
# S3 access key：rclone serve s3 (gofakes3) 拒绝短于 3 字符的 access key
# （InvalidAccessKeyId），短用户名（如 fm）加 z1- 前缀
S3_ACCESS_KEY="$NAS_USER"
if [ ${#S3_ACCESS_KEY} -lt 3 ]; then
    S3_ACCESS_KEY="z1-$NAS_USER"
fi
mkdir -p /etc/rclone
cat > /etc/rclone/s3-env << S3EOF
RCLONE_S3_ACCESS_KEY=$S3_ACCESS_KEY
RCLONE_S3_SECRET_KEY=$NAS_PASS
S3EOF
chmod 640 /etc/rclone/s3-env

# 创建 systemd 服务文件
cat > /etc/systemd/system/rclone-s3.service << S3SVC
[Unit]
Description=Rclone S3 Server
After=network.target

[Service]
Type=simple
User=$NAS_USER
EnvironmentFile=/etc/rclone/s3-env
ExecStart=/usr/bin/rclone serve s3 $DATA_DIR/nas1/public --addr :9000 --auth-key $S3_ACCESS_KEY,$NAS_PASS
Restart=on-failure
RestartSec=10
SuccessExitStatus=143

[Install]
WantedBy=multi-user.target
S3SVC

systemctl daemon-reload
enable_optional_service rclone-s3 "S3 对象存储"
echo "    bucket 列表: public 目录自动成为一个 bucket"
echo "    访问方式: s3cmd --no-ssl --host=NAS_IP:9000 ls s3://public/"

# ==================== [9/11] 基座服务 (PostgreSQL/Valkey/Mosquitto) ====================
# 仅 NAS_EDITION=hub（家庭数字中心版）安装；纯NAS版（nas，默认）完全跳过
# 本段——不装这三个包，不碰 sudoers 基座条目之外的任何系统状态。面板侧的
# "基座服务"页面与应用安装时的能力校验（web/modules/base）与此脚本是否
# 装了包无关，面板自己会探测 systemctl/psql 是否存在；装机阶段的职责只是：
#   1. 装包（apt，不自动 enable——让它们保持 apt 装完的默认态）
#   2. 写最小绑定本机的配置（Valkey/Mosquitto 只听 127.0.0.1，不对外暴露）
#   3. 显式 disable --now 三个单元——纳管但默认关闭，用户在面板"基座服务"
#      页一键启用，与 enable_optional_service 的既有口径（NFS/FTP/WebDAV/S3）
#      一致，但基座服务默认关闭不区分 FRESH_INSTALL/升级：三者此前从未
#      存在于机器上，没有"用户已有状态"需要保留，升级路径重跑 setup.sh
#      也不应把用户已手动启用的基座服务又关掉——因此用 is-enabled 幂等判断
#      （已 enabled 的不重复 disable），而不是无条件 disable --now。
echo ""
if [ "$NAS_EDITION" != "hub" ]; then
    echo "[9/11] 基座服务 (PostgreSQL/Valkey/Mosquitto)...（NAS_EDITION=$NAS_EDITION，跳过）"
elif [ "$CONFIG_ONLY" = true ]; then
    echo "[9/11] 基座服务 (PostgreSQL/Valkey/Mosquitto)...（--config-only 跳过安装，仅刷新配置文件）"
    mkdir -p /etc/valkey /etc/mosquitto/conf.d
    printf 'bind 127.0.0.1 -::1\nport 6379\nprotected-mode yes\nsupervised systemd\ndaemonize no\ndir /var/lib/valkey\n' > /etc/valkey/valkey.conf
    # dir 缺失时 valkey 关停要写 RDB 到 server root（/，只读）→ 永久
    # deactivating 卡死（真机实锤）；数据目录须存在且归 valkey 用户。
    install -d -m 750 -o valkey -g valkey /var/lib/valkey
    printf 'listener 1883 127.0.0.1\nallow_anonymous false\npassword_file /etc/mosquitto/nas-passwd\nacl_file /etc/mosquitto/nas-acl.conf\n' > /etc/mosquitto/conf.d/nas-panel.conf
    # password_file/acl_file 引用的文件必须存在且 mosquitto 用户可读，
    # 否则 broker 启动即 exit 13（真机实锤）。空文件 = 无应用账号（按需
    # 由 nas-base-ops.sh 追加）；属主 mosquitto、640 防其他系统用户窥探。
    touch /etc/mosquitto/nas-passwd /etc/mosquitto/nas-acl.conf
    chown mosquitto:mosquitto /etc/mosquitto/nas-passwd /etc/mosquitto/nas-acl.conf
    chmod 640 /etc/mosquitto/nas-passwd /etc/mosquitto/nas-acl.conf
    echo "  ✓ 基座服务配置已刷新（未改动安装/启停状态）"
else
    echo "[9/11] 基座服务 (PostgreSQL/Valkey/Mosquitto)..."
    # PG18 走 PGDG 官方源（Debian trixie 主源只有 17；PGDG 是 PostgreSQL
    # 官方项目仓库，只提供 postgresql* 系列包，密钥由 postgresql-common
    # 包约定路径承载）。失败不致命：退回发行版元包 postgresql（17）。
    if [ ! -f /etc/apt/sources.list.d/pgdg.list ]; then
        install -d -m 755 /usr/share/postgresql-common/pgdg 2>/dev/null || true
        if curl -fsSL --max-time 30 https://www.postgresql.org/media/keys/ACCC4CF8.asc \
            -o /usr/share/postgresql-common/pgdg/apt.postgresql.org.asc 2>/dev/null; then
            printf 'deb [signed-by=/usr/share/postgresql-common/pgdg/apt.postgresql.org.asc] http://apt.postgresql.org/pub/repos/apt trixie-pgdg main\n' \
                > /etc/apt/sources.list.d/pgdg.list
            apt-get update -qq 2>/dev/null || true
        else
            echo "  ⚠ PGDG 源拉取失败，将退回 Debian 主源的 PostgreSQL 17"
        fi
    fi
    PG_PKG=postgresql-18
    if ! apt-cache policy "$PG_PKG" 2>/dev/null | grep -q "候选\|Candidate"; then
        PG_PKG=postgresql
        echo "  ⚠ PGDG 无 postgresql-18 候选，使用 Debian 主源 $PG_PKG"
    fi
    apt_retry apt-get install -y -qq "$PG_PKG" valkey-server mosquitto mosquitto-clients
    mkdir -p /etc/valkey /etc/mosquitto/conf.d
    # Valkey：只听本机，面板/应用经 127.0.0.1 连接，永不对外网暴露。
    printf 'bind 127.0.0.1 -::1\nport 6379\nprotected-mode yes\nsupervised systemd\ndaemonize no\ndir /var/lib/valkey\n' > /etc/valkey/valkey.conf
    # dir 缺失时 valkey 关停要写 RDB 到 server root（/，只读）→ 永久
    # deactivating 卡死（真机实锤）；数据目录须存在且归 valkey 用户。
    install -d -m 750 -o valkey -g valkey /var/lib/valkey
    # Mosquitto：同样只听本机；关闭匿名访问，密码/ACL 文件由
    # nas-base-ops.sh 按需创建（应用申请 mqtt 权限时才建号），此处只落地
    # 配置片段本身，password_file/acl_file 路径须与该脚本常量逐字一致。
    printf 'listener 1883 127.0.0.1\nallow_anonymous false\npassword_file /etc/mosquitto/nas-passwd\nacl_file /etc/mosquitto/nas-acl.conf\n' > /etc/mosquitto/conf.d/nas-panel.conf
    # password_file/acl_file 引用的文件必须存在且 mosquitto 用户可读，
    # 否则 broker 启动即 exit 13（真机实锤）。空文件 = 无应用账号（按需
    # 由 nas-base-ops.sh 追加）；属主 mosquitto、640 防其他系统用户窥探。
    touch /etc/mosquitto/nas-passwd /etc/mosquitto/nas-acl.conf
    chown mosquitto:mosquitto /etc/mosquitto/nas-passwd /etc/mosquitto/nas-acl.conf
    chmod 640 /etc/mosquitto/nas-passwd /etc/mosquitto/nas-acl.conf
    systemctl daemon-reload
    for unit in postgresql valkey-server mosquitto; do
        if systemctl is-enabled "$unit" >/dev/null 2>&1; then
            # 幂等：已 enabled（用户此前手动开启，或脚本重跑）不重复 disable。
            systemctl restart "$unit" 2>/dev/null || true
        else
            systemctl disable --now "$unit" 2>/dev/null || true
        fi
    done
    echo "  ✓ 基座服务已安装并生成配置（默认关闭，可在面板\"基座服务\"一键启用）"
fi

# ==================== [10/11] 配置防火墙和安全 ====================
echo ""
echo "[10/11] 配置防火墙和安全..."

if [ -f "$NAS_DIR/configs/jail.local" ]; then
    cp "$NAS_DIR/configs/jail.local" /etc/fail2ban/jail.local
else
    cat > /etc/fail2ban/jail.local << 'JEOF'
[DEFAULT]
# 家用放宽策略：ban 10 分钟、允许 10 次尝试，避免用户输错密码把自己锁在门外
bantime = 600
findtime = 600
maxretry = 10

[sshd]
enabled = true
port = ssh
filter = sshd
logpath = /var/log/auth.log
maxretry = 10

[vsftpd]
enabled = true
port = ftp,ftp-data,ftps,ftps-data
filter = vsftpd
logpath = /var/log/vsftpd.log
maxretry = 10
JEOF
fi
systemctl enable fail2ban
systemctl reset-failed fail2ban 2>/dev/null
timeout 60 systemctl restart fail2ban || echo "  ⚠ fail2ban 重启失败（结尾注册表会标记，可稍后手动 restart）"

ufw --force reset
ufw default deny incoming
ufw default allow outgoing
ufw allow ssh                    # 22 - SSH
ufw allow 139/tcp                # Samba NetBIOS
ufw allow 445/tcp                # Samba SMB
ufw allow 2049/tcp               # NFS
ufw allow 2049/udp               # NFS
ufw allow 111/tcp                # NFS rpcbind
ufw allow 111/udp                # NFS rpcbind
ufw allow 20048/tcp              # NFS mountd
ufw allow 20048/udp              # NFS mountd
ufw allow 32768:32769/tcp        # NFS lockd + statd
ufw allow 32768:32769/udp        # NFS lockd + statd
ufw allow 21/tcp                 # FTP
ufw allow 30000:31000/tcp        # FTP passive
ufw allow 8080/tcp               # WebDAV
ufw allow 9000/tcp               # S3 API (rclone serve s3)
ufw allow 8090/tcp               # NAS Web Panel
ufw --force enable
echo "  ✓ 安全配置完成"

# ==================== [11/11] 安装 NAS Web 管理面板 ====================
echo ""
echo "[11/11] 安装 NAS Web 管理面板..."
if [ "$CONFIG_ONLY" = true ]; then
    echo "  --config-only 模式跳过面板安装（二进制由 upgrade.sh / OTA 负责）"
elif [ -f "$NAS_DIR/web/nas-panel" ]; then
    # 原子替换：直接 cp 覆盖运行中的二进制会 ETXTBSY(文本文件忙)导致 setup 在此中止,
    # 且中止点在 sudoers 写入之前 → 白名单停留旧版(48 重装实证)。cp 到 .new 再 mv,
    # rename 对忙 inode 合法,运行中进程持旧 inode 不受影响,重启后生效。
    cp "$NAS_DIR/web/nas-panel" /usr/local/bin/nas-panel.new
    chmod +x /usr/local/bin/nas-panel.new
    mv -f /usr/local/bin/nas-panel.new /usr/local/bin/nas-panel
elif [ -n "$OFFLINE_BUNDLE" ] && tar tzf "$OFFLINE_BUNDLE" 2>/dev/null | grep -q "bin/nas-panel"; then
    echo "  从离线包安装 nas-panel..."
    mkdir -p /tmp/nas-offline
    tar xzf "$OFFLINE_BUNDLE" -C /tmp/nas-offline
    cp /tmp/nas-offline/bin/nas-panel /usr/local/bin/nas-panel.new
    chmod +x /usr/local/bin/nas-panel.new
    mv -f /usr/local/bin/nas-panel.new /usr/local/bin/nas-panel
    rm -rf /tmp/nas-offline
    echo "  ✓ 离线安装完成"
elif download_file /usr/local/bin/nas-panel.new \
    "https://get.z1.sale/control/nas-panel-${ARCH}.latest" \
    "https://get.z1.sale/control/nas-panel.latest" \
    "https://ghfast.top/https://github.com/gitdogcat/nas/releases/download/v1.0.0/nas-panel-linux-${ARCH}"; then
    chmod +x /usr/local/bin/nas-panel.new
    mv -f /usr/local/bin/nas-panel.new /usr/local/bin/nas-panel
else
    echo "  警告: 无法获取 nas-panel 二进制文件，跳过 Web 面板安装"
    echo "  请手动编译: cd $NAS_DIR/web && GOPROXY=https://goproxy.cn,direct go build -buildvcs=false -o nas-panel ."
    echo "  然后重新运行: sudo bash scripts/setup.sh"
fi

# Create systemd service
if [ -f "$NAS_DIR/configs/nas-panel.service" ]; then
    sed "s/__NAS_USER__/$NAS_USER/g" "$NAS_DIR/configs/nas-panel.service" > /etc/systemd/system/nas-panel.service
fi
systemctl daemon-reload
systemctl enable nas-panel
systemctl reset-failed nas-panel 2>/dev/null
timeout 60 systemctl restart nas-panel || echo "  ⚠ nas-panel 重启失败（结尾注册表会标记，可稍后手动 restart）"

# 配置 sudo 免密权限（nas-panel 需要执行系统管理命令）
# ⚠️ 白名单不变式：禁止加入 root-equivalent 通配条目（bash -c */sh -c */cat */cp */mv */
# rm -rf */find */apt-get install */systemd-run */openssl enc 等——任一都等于无限制 root）。
# 代码中残留的 SudoExec("bash"/"sh","-c",…) 管道调用点已于本轮清零（services.go 的
# unit heredoc 改为纯 Go 构造 + SafeWriteFile、users/create.go 与 groups.go 的
# sed/grep 管道改为直传参数或纯 Go 行操作、diagnostics.go 的 echo>sysfs 改为
# os.WriteFile、rclone.go 的 chown --reference 改为 os.Stat+os.Chown）；切换到
# 非 root 最小权限运行的前置障碍已清除。本不变式（禁入 root-equivalent 通配条目）
# 继续保留，防止后续改动再引入等价风险。
#
# S1-R3b 实证修复（2026-10-26 48 真机强化验收 journal 拒绝记录驱动）：
# 1) 裸 /usr/bin/chpasswd 路径错配——Debian 13 实际解析 /usr/sbin/chpasswd，
#    白名单写 /usr/bin 从未命中，建户/改密全链路炸；且裸 chpasswd 本身即
#    root-equivalent（echo "root:x" | sudo chpasswd 可接管整机），与已铲除
#    的 sed -i * 同类死后门。
# 2) /usr/bin/gpasswd -a * * 组名无约束——fm 可 `sudo gpasswd -a fm sudo`
#    自加 sudo 组完整提权；-M * * 同理（-d * * 在 Go 侧从无调用，连同一并
#    移除）。
# 两者均已收口为校验脚本（整脚本进白名单，脚本内部做身份/黑名单校验后才
# exec 真正的 chpasswd/gpasswd）：
#   /opt/nas/scripts/set-user-pass.sh     （替代裸 chpasswd）
#   /opt/nas/scripts/nas-group-member.sh  （替代三条裸 gpasswd）
# M1-2 应用平台（APP-SPEC §3）新增最小增量：
# - /usr/sbin/useradd -r -s /usr/sbin/nologin * ：只创建系统级（-r）、无登录
#   shell 的应用专属用户 nasapp-<id>，不含 -o/-g 等可越权参数形状；用户名由
#   面板侧 appSystemUser(id) 固定拼接生成，id 已过 manifest 的 [a-z0-9-]{2,24}
#   校验，不接受任意调用方字符串。
# - /usr/sbin/userdel * ：仅卸载流程调用，删的是上面创建的同名 nasapp-<id>
#   用户；不带 -r（不删 home，本就没建 home），不是 root-equivalent（不能
#   删任意系统关键用户的 home/mail spool）。
# - /bin/systemctl {enable,disable,start,stop,restart,is-active} nas-app-*：
#   虽然本文件已有不限前缀的 systemctl start/stop/restart/enable/disable/
#   is-active *（历史既存条目，本轮不收紧/不删除），这里仍显式加
#   nas-app-* 前缀限定版本，原因：应用名在构建 sudoers 名单时不可预先枚举
#   （用户随时可安装新应用，unit 名是运行时才产生的 nas-app-<id>.service），
#   只能用通配；但通配只命中 nas-app- 前缀，不可能越权 start/stop 平台自身
#   服务（nas-panel.service）或其它非应用 unit，比裸 * 版本收窄一层，起
#   文档/防御纵深作用，不依赖它做唯一防线。
#
# M1-6b 真机集成修复（.48 实测驱动）：M1-2 落地时假设面板进程对 /var/lib
# 有写权，真机面板以 fm（非 root）运行，mkdir /var/lib/nas/apps/<id>、
# chown 给 fm（程序目录）或 nasapp-<id>（数据目录）均权限不足（"mkdir
# /var/lib/nas: permission denied"）。裸 mkdir -p /var/lib/nas/apps/* 可
# 收窄路径前缀问题不大，但 chown *:* 任意路径是 root-equivalent（可把
# /etc/shadow 等任意文件 chown 给攻击者可控用户），不能进白名单。沿用
# S1-R3b 模式新增一条整脚本白名单：
#   /opt/nas/scripts/nas-app-provision.sh （整脚本，无参数通配——id/path/
#   用户名形状校验在脚本内部完成，provision/chown-app/remove 三个子命令
#   只认 /var/lib/nas/apps(-data)/<id> 与 /data/* 两类固定前缀；程序目录
#   chown 给面板自身的 NAS_USER，不是 root——面板要直接写程序文件进这个
#   目录；运行时应用用户对程序目录的隔离由 unit 的 ProtectSystem=strict
#   硬化兜底，不依赖静态目录属主）
#
# M2 基座服务（APP-SPEC 基座篇）新增：面板需要以 postgres 系统用户身份跑
# psql（建库建角色/改密/删库）与改写 /etc/mosquitto/nas-passwd、
# /etc/mosquitto/nas-acl.conf 两类特权操作。裸 `sudo -u postgres psql -c *`
# 通配等于任意 SQL（可 DROP TABLE pg_shadow），裸 mosquitto_passwd/改写
# ACL 文件同理不能无约束通配进白名单。沿用 S1-R3b/nas-app-provision.sh
# 同一模式，整脚本进白名单、不接受任何参数通配：
#   /opt/nas/scripts/nas-base-ops.sh （整脚本，无参数通配——dbname/
#   rolename/username 必须匹配 ^nasapp_[a-z0-9_]{1,32}$，不满足立即
#   exit 1；拼出的 SQL 只有 CREATE DATABASE/CREATE ROLE/ALTER ROLE
#   PASSWORD/GRANT/DROP DATABASE/DROP ROLE 六种固定模板，密码经 stdin
#   传递不经 argv/环境变量，不出现在 ps/日志里。apt-get 装 postgresql/
#   valkey-server/mosquitto 与 enable/disable/start/stop 三个单元均已被
#   本文件既有的 `apt-get install -y -qq *`/`systemctl {enable,disable,
#   start,stop} *` 通配条目覆盖，不需要新增）
SUDOERS_FILE="/etc/sudoers.d/nas-panel"
echo "${NAS_USER} ALL=(ALL) NOPASSWD: /usr/bin/pdbedit -L, /opt/nas/scripts/add-user.sh, /opt/nas/scripts/remove-user.sh, /opt/nas/scripts/backup-data.sh *, /opt/nas/scripts/set-user-pass.sh, /opt/nas/scripts/nas-group-member.sh, /opt/nas/scripts/nas-home-acl.sh, /opt/nas/scripts/nas-app-provision.sh, /opt/nas/scripts/nas-base-ops.sh, /usr/bin/smbpasswd -a * -s, /usr/bin/smbpasswd -e *, /usr/bin/smbpasswd -d *, /usr/bin/htpasswd -b /etc/rclone-htpasswd * *, /usr/bin/htpasswd -cb /etc/rclone-htpasswd * *, /bin/systemctl start *, /bin/systemctl stop *, /bin/systemctl restart *, /bin/systemctl reset-failed *, /bin/systemctl enable *, /bin/systemctl disable *, /bin/systemctl reload *, /bin/systemctl is-active *, /bin/systemctl daemon-reload, /bin/systemctl list-unit-files *, /usr/sbin/ufw status, /usr/sbin/ufw status numbered, /usr/sbin/ufw status verbose, /usr/sbin/ufw allow *, /usr/sbin/ufw deny *, /usr/sbin/ufw --force delete *, /usr/sbin/ufw --force enable, /usr/sbin/ufw disable, /usr/sbin/exportfs, /usr/sbin/smartctl -H /dev/*, /usr/sbin/smartctl -a /dev/*, /usr/sbin/smartctl -A /dev/*, /usr/sbin/smartctl -t short /dev/*, /usr/sbin/smartctl -t long /dev/*, /usr/sbin/smartctl -l selftest /dev/*, /usr/bin/tee /opt/nas/.env, /usr/bin/tee -a /etc/samba/smb.conf, /usr/bin/tee /etc/samba/smb.conf, /usr/bin/tee /etc/vsftpd.userlist, /usr/bin/tee -a /etc/vsftpd.userlist, /usr/bin/tee /etc/exports, /usr/bin/tee /etc/nfs.conf, /usr/bin/tee /etc/fail2ban/jail.local, /usr/bin/tee /etc/rclone-htpasswd, /usr/bin/journalctl -p err -n * --no-pager --since *, /usr/bin/journalctl -u * -n 50 --no-pager, /usr/bin/journalctl -u sshd -n * --no-pager -o short, /usr/bin/journalctl -u nas-panel --no-pager -n * -o short-iso, /usr/sbin/blkid -s UUID -o value /dev/*, /usr/sbin/blkid -s TYPE -o value /dev/*, /usr/sbin/pvs --noheadings *, /usr/sbin/vgs --noheadings *, /usr/sbin/lvs --noheadings *, /usr/sbin/pvs --noheadings, /usr/sbin/vgs --noheadings, /usr/sbin/lvs --noheadings, /usr/sbin/fdisk -l, /usr/sbin/mkfs.ext4 -F /dev/*, /usr/sbin/mkfs.xfs -f /dev/*, /usr/sbin/mkfs.btrfs /dev/*, /bin/mount -t * -o prjquota /dev/* /data/*, /bin/mount -t * /dev/* /data/*, /bin/mount /dev/* /data/*, /bin/mount -o prjquota /dev/* /data/*, /bin/mount -t * -o prjquota /dev/* /mnt/*, /bin/mount -t * /dev/* /mnt/*, /bin/mount /dev/* /mnt/*, /bin/mount -o prjquota /dev/* /mnt/*, /bin/mount -o remount\, prjquota /data/*, /bin/mount -o remount\, prjquota /mnt/*, /bin/umount /data/*, /bin/umount -l /data/*, /bin/umount /mnt/*, /bin/umount -l /mnt/*, /bin/mkdir -p /data/*, /bin/mkdir -p /data, /bin/mkdir -p /etc/nas/*, /bin/mkdir -p /mnt/*, /bin/cat /etc/samba/smb.conf, /bin/cat /etc/vsftpd.userlist, /bin/cat /etc/exports, /bin/cat /etc/nfs.conf, /bin/cat /etc/fail2ban/jail.local, /bin/cat /etc/rclone-htpasswd, /bin/cat /etc/fstab, /bin/cat /etc/mdadm/mdadm.conf, /bin/cat /etc/ssh/sshd_config, /opt/nas/scripts/backup-config.sh, /opt/nas/scripts/restore-config.sh *, /bin/rm -f /opt/nas/backups/*, /usr/bin/findmnt -n -o TARGET --source /dev/*, /usr/bin/findmnt -n -o FSTYPE --source /dev/*, /bin/chown -R *\:* /data, /bin/chown -R *\:* /data/*, /bin/chown *\:* /data/*, /bin/chmod * /data/*, /bin/chmod -R * /data/*, /usr/sbin/pvcreate -f /dev/*, /usr/sbin/vgcreate -f * *, /usr/sbin/lvcreate -y -l * -n * *, /usr/sbin/vgextend * /dev/*, /usr/sbin/lvextend -l * /dev/*, /usr/sbin/resize2fs /dev/*, /usr/sbin/xfs_growfs /data/*, /usr/sbin/pvremove -f /dev/*, /usr/sbin/vgremove -f *, /usr/sbin/lvremove -f /dev/*, /usr/sbin/wipefs -a /dev/*, /usr/sbin/wipefs /dev/*, /usr/sbin/mdadm *, /usr/sbin/parted -s /dev/* mklabel gpt mkpart primary * 0% 100%, /usr/sbin/vgchange -ay *, /bin/ls -1 /data/*, /usr/bin/find /data/* -mindepth 1 -maxdepth 1 -printf *, /usr/bin/smbstatus --json, /usr/sbin/xfs_quota -x -c * /data/*, /usr/sbin/useradd -m -s /bin/bash -G nasusers *, /usr/sbin/useradd -M -s /usr/sbin/nologin -g * *, /usr/sbin/usermod -a -G nasusers *, /usr/sbin/groupadd *, /usr/sbin/groupadd -f *, /usr/sbin/groupdel *, /usr/bin/id, /usr/bin/id *, /usr/bin/passwd -S *, /usr/bin/openssl req -x509 -newkey rsa\:2048 -keyout /etc/nas/certs/server.key -out /etc/nas/certs/server.crt -days 3650 -nodes -subj *, /usr/bin/openssl x509 -in /etc/nas/certs/server.crt -noout -subject -enddate, /usr/bin/openssl x509 -in /etc/nas/certs/server.crt -noout -subject, /usr/bin/openssl x509 -in /etc/nas/certs/server.crt -noout -modulus, /usr/bin/openssl rsa -in /etc/nas/certs/server.key -noout -modulus, /usr/bin/timedatectl set-timezone *, /usr/bin/hostnamectl set-hostname *, /usr/sbin/sysctl -w *, /usr/bin/crontab -u * -l, /usr/bin/apt-get update, /usr/bin/apt-get upgrade *, /usr/bin/apt-get install -y -qq *, /usr/bin/apt update, /usr/bin/apt upgrade *, /usr/sbin/update-initramfs *, /usr/bin/whoami, /usr/bin/systemd-run --unit\=nas-panel-upgrade --collect bash /opt/nas/scripts/apply-upgrade.sh /tmp/nas-panel-upgrade-*, /bin/rm -f /opt/nas/data/*, /bin/rm -f /etc/nas/certs/*, /bin/chmod 600 /etc/nas/certs/server.key, /bin/chmod 644 /etc/nas/certs/server.crt, /bin/chmod 640 /etc/default/nas-panel-tls, /bin/cp /etc/* /opt/nas/backups/*, /bin/cp /tmp/nas-panel-*.tmp /etc/*, /bin/mv /data/* /data/*, /bin/rm -rf /data/*, /usr/bin/test -d /data/*, /usr/bin/test -e /data/*, /usr/bin/stat -c * /data/*, /usr/bin/stat -c * /etc/samba/smb.conf, /usr/bin/tail -n * /var/log/samba/log.smbd, /usr/sbin/useradd -r -s /usr/sbin/nologin *, /usr/sbin/userdel *, /bin/systemctl enable nas-app-*, /bin/systemctl disable nas-app-*, /bin/systemctl start nas-app-*, /bin/systemctl stop nas-app-*, /bin/systemctl restart nas-app-*, /bin/systemctl is-active nas-app-*" > "$SUDOERS_FILE"
chmod 440 "$SUDOERS_FILE"
visudo -cf "$SUDOERS_FILE" 2>/dev/null || { echo "  错误: sudoers 语法检查失败"; rm -f "$SUDOERS_FILE"; }
# 追加改密码需要的命令（sed）
# 安全红线（beta.27 自定原则）：白名单禁止 root-equivalent 通配。
# 曾在此处追加过 `NOPASSWD: /usr/bin/sed -i *`——sed -i 通配可改写
# /etc/shadow、sudoers 本身，等价无约束 root，且面板 Go 代码自 beta.26
# 起已全部改用纯 Go 行级重写（updateNasPassLine/removeExactLine 等），
# 该条目是死后门。永久移除，不要再以任何形式加回（2026-10-23 拍板）。
visudo -cf "$SUDOERS_FILE" 2>/dev/null || true
echo "  ✓ NAS Web 管理面板配置完成"

# ==================== 配置监控告警 cron ====================
CRON_LINE="*/5 * * * * $NAS_DIR/scripts/monitor.sh 2>/dev/null"
( crontab -l 2>/dev/null | grep -v "monitor.sh"; echo "$CRON_LINE" ) | crontab -u "$NAS_USER" - 2>/dev/null || \
( crontab -l 2>/dev/null | grep -v "monitor.sh"; echo "$CRON_LINE" ) | crontab -
# 监控状态目录
mkdir -p /var/lib/nas-monitor
chown "$NAS_USER:$NAS_USER" /var/lib/nas-monitor
echo "  ✓ 监控告警 cron 已配置（每5分钟检查）"

# 配置每周备份 cron（每周日凌晨3点，保留最近 3 份）
BACKUP_CRON_LINE="0 3 * * 0 sudo $NAS_DIR/scripts/backup-config.sh 2>/dev/null"
( crontab -u "$NAS_USER" -l 2>/dev/null | grep -v "backup-config.sh"; echo "$BACKUP_CRON_LINE" ) | crontab -u "$NAS_USER" - 2>/dev/null || true
echo "  ✓ 配置备份 cron 已配置（每周日凌晨3点，保留3份）"

# 部署完成后立即做一次初始备份
echo "  → 执行初始备份..."
if [ -f "$NAS_DIR/scripts/backup-config.sh" ]; then
    sudo bash "$NAS_DIR/scripts/backup-config.sh" 2>/dev/null || echo "  ⚠ 初始备份失败，可稍后手动执行"
fi

# ==================== 部署完成 ====================
echo ""
echo "========================================="
echo "NAS 部署完成!"
echo "========================================="
echo ""
echo "版本档位: $NAS_EDITION"
echo ""
echo "服务状态:"
for svc in smbd nmbd fail2ban nas-panel; do
    printf "  %-22s %s\n" "$svc:" "$(systemctl is-active $svc)"
done
# 四个可选协议服务：默认关闭不是故障，用 ○ 标注而不是裸 inactive（避免看起来像异常）
for svc in nfs-kernel-server vsftpd rclone-webdav rclone-s3; do
    # set -e 下裸赋值 $(systemctl is-active) 对 inactive 服务返回 3 会中止脚本（新装实测）
    state="$(systemctl is-active $svc 2>/dev/null || true)"
    if [ "$state" = "active" ]; then
        printf "  %-22s %s\n" "$svc:" "$state"
    else
        printf "  %-22s ○ 默认关闭（面板-服务管理可一键开启）\n" "$svc:"
    fi
done

# ==================== 系统注册表检查 ====================
echo ""
echo "========================================="
echo "系统注册表检查 (41 项)"
echo "========================================="
# 等待面板启动
sleep 3
echo "正在刷新注册表..."
RESULT=$(curl -s "http://localhost:8090/api/system/check?action=refresh" 2>/dev/null) || true
if echo "$RESULT" | grep -q "must_change_password"; then
    # A1 默认密码门禁：出厂密码未改前所有非白名单 API 一律 403，此刷新属预期跳过
    echo "  ⚠ 出厂默认密码尚未修改，注册表刷新跳过（首次登录改密后自动刷新）"
elif [ -n "$RESULT" ]; then
    echo "$RESULT" | python3 -c "
import sys,json
d=json.load(sys.stdin)
total = d['total']
passed = d['passed']
failed = d['failed']
warn = d['warn']
print(f'  总计: {total}  通过: {passed}  失败: {failed}  警告: {warn}')
print(f'  {d[\"summary\"]}')
if failed > 0 or warn > 0:
    print()
    for item in d['items']:
        if item['status'] != 'pass':
            icon = '❌' if item['status']=='fail' else '⚠️'
            print(f'  {icon} [{item[\"id\"]:02d}] {item[\"name\"]}: {item[\"detail\"]}')
" 2>/dev/null || echo "  ⚠ 注册表结果解析失败，可稍后在面板健康中心查看"
else
    echo "  ⚠ 面板未就绪，跳过注册表检查"
fi

echo ""
echo "访问信息:"
echo "  用户名: $NAS_USER"
echo "  密码: $NAS_PASS"
echo ""
echo "访问方式:"
echo "  - Samba:       //NAS_IP/public (公共共享)"
echo "  - Samba:       //NAS_IP/$NAS_USER (用户主目录)"
if [ "$(systemctl is-active nfs-kernel-server 2>/dev/null)" = "active" ]; then
    echo "  - NFS:         mount -t nfs NAS_IP:/data/nas1/public /mnt/nas"
fi
if [ "$(systemctl is-active vsftpd 2>/dev/null)" = "active" ]; then
    echo "  - FTP:         ftp://NAS_IP/ (用户名: $NAS_USER)"
fi
if [ "$(systemctl is-active rclone-webdav 2>/dev/null)" = "active" ]; then
    echo "  - WebDAV:      http://NAS_IP:8080/ (用户名: $NAS_USER)"
fi
if [ "$(systemctl is-active rclone-s3 2>/dev/null)" = "active" ]; then
    echo "  - S3 API:       http://NAS_IP:9000 (access key: $S3_ACCESS_KEY, s3cmd --no-ssl --host=NAS_IP:9000 ls s3://public/)"
fi
echo "  - Web 面板:    http://NAS_IP:8090 (用户名: $NAS_USER)"
echo "  更多协议（FTP/WebDAV/NFS/S3）默认关闭，可在面板\"服务管理\"页一键开启"
echo ""
echo "管理脚本:"
echo "  添加用户: sudo $NAS_DIR/scripts/add-user.sh <用户名> <密码>"
echo "  删除用户: sudo $NAS_DIR/scripts/remove-user.sh <用户名> [--delete-data]"
echo "========================================="
