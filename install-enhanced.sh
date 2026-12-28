#!/bin/sh
# SublinkPro 增强版安装/更新脚本（Linux amd64/arm64）。
# 固定版本安装，下载同标签 SHA256SUMS 校验，保留已有数据目录和已有服务文件。

set -eu

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

DEFAULT_VERSION='v1.3.3-enhanced.4'
RELEASES_URL_BASE="${SUBLINK_RELEASES_URL_BASE:-https://github.com/barogram/SublinkPro/releases/download}"
INSTALL_DIR="${SUBLINK_INSTALL_DIR:-/usr/local/bin}"
BINARY_PATH="$INSTALL_DIR/sublinkpro"
DATA_DIR="${SUBLINK_DATA_DIR:-/var/lib/sublinkpro}"
SERVICE_NAME='sublinkpro'
SERVICE_FILE="${SUBLINK_SERVICE_FILE:-/etc/systemd/system/$SERVICE_NAME.service}"

VERSION="$DEFAULT_VERSION"
TMP_DIR=''
TMP_BINARY=''

print_info() { printf "${BLUE}[信息]${NC} %s\n" "$1"; }
print_success() { printf "${GREEN}[成功]${NC} %s\n" "$1"; }
print_warning() { printf "${YELLOW}[警告]${NC} %s\n" "$1"; }
print_error() { printf "${RED}[错误]${NC} %s\n" "$1" >&2; }

usage() {
    cat <<EOF
用法: sh install-enhanced.sh [--version <tag>]

安装或更新 SublinkPro 增强版到 ${BINARY_PATH}，并创建/启动 systemd 服务 ${SERVICE_NAME}。
默认固定版本: $DEFAULT_VERSION
示例: sh install-enhanced.sh --version v1.3.3-enhanced.4
脚本从 https://github.com/barogram/SublinkPro/releases 下载二进制和 SHA256SUMS。
EOF
}

check_root() {
    if [ "$(id -u)" != '0' ]; then
        print_error '该脚本必须以 root 身份运行。'
        exit 1
    fi
}

cleanup() {
    if [ -n "$TMP_BINARY" ]; then
        rm -f "$TMP_BINARY"
    fi
    if [ -n "$TMP_DIR" ] && [ -d "$TMP_DIR" ]; then
        rm -rf "$TMP_DIR"
    fi
}

parse_args() {
    while [ "$#" -gt 0 ]; do
        case "$1" in
            --version)
                if [ "$#" -lt 2 ]; then
                    print_error '--version 需要指定版本标签。'
                    usage >&2
                    exit 1
                fi
                VERSION="$2"
                shift 2
                ;;
            --version=*)
                VERSION="${1#*=}"
                shift
                ;;
            --help|-h)
                usage
                exit 0
                ;;
            *)
                print_error "不支持的参数: $1"
                usage >&2
                exit 1
                ;;
        esac
    done
}

validate_version() {
    if ! printf '%s\n' "$VERSION" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+-enhanced\.[0-9]+$'; then
        print_error "版本标签格式不正确: ${VERSION}（示例: ${DEFAULT_VERSION}）"
        exit 1
    fi
}

detect_platform() {
    os=$(uname -s)
    if [ "$os" != 'Linux' ]; then
        print_error "仅支持 Linux，当前系统: $os"
        exit 1
    fi
    machine=$(uname -m)
    case "$machine" in
        x86_64|amd64) asset='sublinkPro-linux-amd64' ;;
        aarch64|arm64) asset='sublinkPro-linux-arm64' ;;
        *) print_error "不支持的 CPU 架构: ${machine}（仅支持 amd64 / arm64）"; exit 1 ;;
    esac
}

check_dependencies() {
    for command_name in curl mktemp awk grep tr mkdir chmod mv rm; do
        if ! command -v "$command_name" >/dev/null 2>&1; then
            print_error "缺少依赖命令: $command_name"
            exit 1
        fi
    done
}

fetch_file() {
    if ! curl --fail --silent --show-error --location --connect-timeout 15 --max-time 300 --output "$2" "$1"; then
        print_error "下载失败: $1"
        exit 1
    fi
}

sha256_of() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$1" | awk '{print $1}'
    elif command -v openssl >/dev/null 2>&1; then
        openssl dgst -sha256 "$1" | awk '{print $NF}'
    else
        print_error '缺少 sha256sum、shasum 或 openssl，无法校验安装包。'
        exit 1
    fi
}

install_binary() {
    print_info "正在下载 SublinkPro 增强版 ${VERSION}（${asset}）..."
    if ! TMP_DIR=$(mktemp -d "${TMPDIR:-/tmp}/sublinkpro-install.XXXXXX"); then
        print_error '无法创建临时目录。'
        exit 1
    fi
    if ! mkdir -p "$INSTALL_DIR" || ! TMP_BINARY=$(mktemp "$INSTALL_DIR/.sublinkpro-download.XXXXXX"); then
        print_error "无法在安装目录中创建临时文件: $INSTALL_DIR"
        exit 1
    fi

    base_url="$RELEASES_URL_BASE/$VERSION"
    fetch_file "$base_url/SHA256SUMS" "$TMP_DIR/SHA256SUMS"
    fetch_file "$base_url/$asset" "$TMP_BINARY"

    expected=$(awk -v name="$asset" '{ file=$2; sub(/^\*/, "", file) } file == name { print $1; exit }' "$TMP_DIR/SHA256SUMS" | tr 'A-F' 'a-f')
    if ! printf '%s\n' "$expected" | grep -Eq '^[0-9a-f]{64}$'; then
        print_error "SHA256SUMS 中缺少 $asset 的有效校验值。"
        exit 1
    fi
    actual=$(sha256_of "$TMP_BINARY" | tr 'A-F' 'a-f')
    if [ "$actual" != "$expected" ]; then
        print_error "安装包校验失败: $asset 的 SHA256 与 SHA256SUMS 不一致。"
        exit 1
    fi
    if ! chmod 755 "$TMP_BINARY"; then
        print_error "无法设置可执行权限: $TMP_BINARY"
        exit 1
    fi
    if ! mkdir -p "$DATA_DIR/db" "$DATA_DIR/template" "$DATA_DIR/logs" "$DATA_DIR/backups"; then
        print_error "无法创建数据目录: $DATA_DIR"
        exit 1
    fi
    if ! mv -f "$TMP_BINARY" "$BINARY_PATH"; then
        print_error "无法替换二进制文件: $BINARY_PATH"
        exit 1
    fi
    TMP_BINARY=''
    print_success "已安装 ${BINARY_PATH}（${VERSION}）"
}

create_service() {
    if [ -f "$SERVICE_FILE" ]; then
        print_info "保留已有服务文件，不覆盖: $SERVICE_FILE"
        return 0
    fi
    if ! mkdir -p "$(dirname "$SERVICE_FILE")"; then
        print_error "无法创建服务目录: $SERVICE_FILE"
        exit 1
    fi
    cat > "$SERVICE_FILE" <<EOF
[Unit]
Description=SublinkPro Enhanced
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=$DATA_DIR
ExecStart=$BINARY_PATH
Restart=on-failure
RestartSec=5

# 离线恢复模式：仅在需要时取消注释，恢复完成或正常启动前务必恢复注释。
# 说明见 docs/user/features/backup.zh-CN.md
#Environment=SUBLINK_RESTORE_MODE=1

[Install]
WantedBy=multi-user.target
EOF
    if ! chmod 644 "$SERVICE_FILE"; then
        print_error "无法设置服务文件权限: $SERVICE_FILE"
        exit 1
    fi
    print_success "已创建 systemd 服务: $SERVICE_FILE"
}

start_service() {
    if ! command -v systemctl >/dev/null 2>&1; then
        print_warning "未检测到 systemctl，请按需手动启动: $BINARY_PATH"
        return 0
    fi
    systemctl daemon-reload >/dev/null 2>&1 || print_warning 'systemctl daemon-reload 失败。'
    systemctl enable "$SERVICE_NAME" >/dev/null 2>&1 || print_warning "systemctl enable $SERVICE_NAME 失败。"
    if systemctl restart "$SERVICE_NAME" >/dev/null 2>&1; then
        print_success "服务 $SERVICE_NAME 已启动或重启。"
    else
        print_warning "服务 $SERVICE_NAME 启动失败，请检查: journalctl -u $SERVICE_NAME"
    fi
}

print_summary() {
    print_info "版本: $VERSION"
    print_info "二进制: $BINARY_PATH"
    print_info "数据目录: ${DATA_DIR}（db、template、logs、backups）"
    print_info "服务: ${SERVICE_NAME}（${SERVICE_FILE}）"
    print_info '默认监听: http://127.0.0.1:8000（请通过反向代理或防火墙控制公网访问）'
    print_info '默认账号: admin / 123456（请登录后立即修改）'
    print_warning "升级前请备份 $DATA_DIR/db、$DATA_DIR/template 和 $DATA_DIR/backups；卸载时保留这些目录即可保留数据。"
}

main() {
    parse_args "$@"
    check_root
    validate_version
    detect_platform
    check_dependencies
    trap cleanup 0
    trap 'exit 1' HUP INT TERM
    install_binary
    create_service
    start_service
    print_summary
}

main "$@"
