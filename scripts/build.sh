#!/usr/bin/env bash
# 构建 fnSite 的 fpk 包。
#
#   scripts/build.sh web                       构建前端，并复制到 backend/internal/webui/dist
#   scripts/build.sh backend <版本> <amd64|arm64>  编译 Go 程序到 build/bin/
#   scripts/build.sh package <版本> <amd64|arm64>  组装打包目录并用 fnpack 打包到 build/
#   scripts/build.sh all <版本> [amd64|arm64 ...]  以上全部（默认只有 amd64）
#
# 环境变量：
#   FNPACK         fnpack 可执行文件路径，默认用 PATH 里的 fnpack
#   FNPACK_KEY     开发者私钥文件；和 FNPACK_CERT 都设置时签名，否则加 --nosign（仅供调试）
#   FNPACK_CERT    开发者证书文件
#   CHANNEL        发布渠道，商店版设为 store（应用里不检查 GitHub 上的新版本，由商店负责更新）；默认为空
#   CHANGELOG_FILE 更新日志（release-notes.sh 的输出），写进 manifest 的 changelog，应用中心显示
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BUILD="${ROOT}/build"
FNPACK="${FNPACK:-fnpack}"

die() { echo "错误：$*" >&2; exit 1; }

platform_of() {
    case "$1" in
        amd64) echo x86 ;;
        arm64) echo arm ;;
        *) die "不支持的架构：$1（只支持 amd64、arm64）" ;;
    esac
}

build_web() {
    (cd "${ROOT}/frontend" && npm ci --no-fund --no-audit && npm run build)
    local dst="${ROOT}/backend/internal/webui/dist"
    mkdir -p "${dst}"
    # 用 shell 通配清理而不是 find -exec：某些环境（MSYS/Windows）会因环境变量过大而执行失败
    for p in "${dst}"/* "${dst}"/.[!.]*; do
        [ -e "${p}" ] || continue
        [ "$(basename "${p}")" = ".gitkeep" ] && continue
        rm -rf "${p}"
    done
    cp -r "${ROOT}/frontend/dist/." "${dst}/"
}

build_backend() {
    local version="$1" arch="$2"
    platform_of "${arch}" >/dev/null
    [ -f "${ROOT}/backend/internal/webui/dist/index.html" ] || die "前端还没构建，先执行 scripts/build.sh web"
    mkdir -p "${BUILD}/bin"
    # nobadger/nomysql/nopgx：去掉 Caddy 内置 CA（smallstep）用不到的数据库驱动，约减 6MB
    # 注入版本/构建时间/提交号/渠道：现场 `fnsite version` 一眼看出跑的是哪次代码
    local commit
    commit="$(git -C "${ROOT}" rev-parse --short=12 HEAD 2>/dev/null || echo unknown)"
    if ! git -C "${ROOT}" diff --quiet HEAD -- 2>/dev/null; then
        commit="${commit}-dirty"
    fi
    (cd "${ROOT}/backend" && CGO_ENABLED=0 GOOS=linux GOARCH="${arch}" \
        go build -tags nobadger,nomysql,nopgx -trimpath \
        -ldflags "-s -w \
            -X main.version=${version} \
            -X main.buildTime=$(date -u +%Y-%m-%dT%H:%M:%SZ) \
            -X main.commit=${commit} \
            -X main.channel=${CHANNEL:-}" \
        -o "${BUILD}/bin/fnsite-linux-${arch}" ./cmd/fnsite)
}

package() {
    local version="$1" arch="$2"
    local platform
    platform="$(platform_of "${arch}")"
    local bin="${BUILD}/bin/fnsite-linux-${arch}"
    [ -f "${bin}" ] || die "找不到 ${bin}，先执行 scripts/build.sh backend ${version} ${arch}"

    local stage="${BUILD}/stage-${arch}/fnsite"
    rm -rf "${BUILD}/stage-${arch}"
    mkdir -p "$(dirname "${stage}")"
    # fnpack 要求打包目录以应用名命名
    cp -r "${ROOT}/fpk" "${stage}"
    # git 不保存空目录，fnpack 会检查 wizard/
    mkdir -p "${stage}/app/bin" "${stage}/wizard"
    cp "${bin}" "${stage}/app/bin/fnsite"
    chmod 755 "${stage}/app/bin/fnsite" "${stage}"/cmd/*
    # LICENSE 不放打包目录根下：fnOS 会把根目录的 LICENSE 当作用户协议，安装时弹出让用户同意。
    cp "${ROOT}/LICENSE" "${stage}/app/LICENSE"
    cp "${ROOT}/NOTICE" "${stage}/app/NOTICE"

    sed -i -E "s/^(version[[:space:]]*=).*/\1 ${version}/; s/^(platform[[:space:]]*=).*/\1 ${platform}/" "${stage}/manifest"

    # 把 release-notes.sh 的 Markdown 列表转成应用中心显示的一行（编号，<br/> 分隔）
    if [ -n "${CHANGELOG_FILE:-}" ] && [ -s "${CHANGELOG_FILE}" ]; then
        local changelog="" n=0 item
        while IFS= read -r item; do
            n=$((n + 1))
            changelog+="${changelog:+<br/>}${n}. ${item}"
        done < <(sed -nE 's/^- +//p' "${CHANGELOG_FILE}")
        if [ -n "${changelog}" ]; then
            grep -v '^changelog[[:space:]]*=' "${stage}/manifest" > "${stage}/manifest.new"
            printf 'changelog             = %s\n' "${changelog}" >> "${stage}/manifest.new"
            mv "${stage}/manifest.new" "${stage}/manifest"
        fi
    fi

    local sign=(--nosign)
    if [ -n "${FNPACK_KEY:-}" ] && [ -n "${FNPACK_CERT:-}" ]; then
        sign=(--key "${FNPACK_KEY}" --cert "${FNPACK_CERT}")
    else
        echo "提示：没有设置 FNPACK_KEY / FNPACK_CERT，生成未签名的包（仅供调试）" >&2
    fi

    (cd "$(dirname "${stage}")" && "${FNPACK}" build -d fnsite "${sign[@]}")
    local out
    out="$(find "$(dirname "${stage}")" -maxdepth 1 -name '*.fpk' | head -n 1)"
    [ -n "${out}" ] || die "fnpack 没有生成 fpk"
    mv "${out}" "${BUILD}/fnsite_${version}_${platform}.fpk"
    echo "生成：${BUILD}/fnsite_${version}_${platform}.fpk"
}

cmd="${1:-}"; shift || true
case "${cmd}" in
    web) build_web ;;
    backend) [ $# -eq 2 ] || die "用法：build.sh backend <版本> <架构>"; build_backend "$@" ;;
    package) [ $# -eq 2 ] || die "用法：build.sh package <版本> <架构>"; package "$@" ;;
    all)
        [ $# -ge 1 ] || die "用法：build.sh all <版本> [架构...]"
        version="$1"; shift
        archs=("$@"); [ ${#archs[@]} -gt 0 ] || archs=(amd64)
        build_web
        for a in "${archs[@]}"; do build_backend "${version}" "${a}"; package "${version}" "${a}"; done
        ;;
    *) sed -n '2,13p' "$0"; exit 1 ;;
esac
