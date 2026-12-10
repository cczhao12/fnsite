#!/usr/bin/env bash
# 生成一个版本的更新日志（Markdown 列表），用作 GitHub Release 说明，也是应用里“新版本”弹窗的内容。
# 用法：scripts/release-notes.sh <tag>
# 有 scripts/release-notes/<tag>.md 时直接用它（例如首个正式版要写全部功能）；
# 否则取上一个 v* tag 到 <tag> 的提交标题：feat → 新增，fix → 修复，refactor/perf/style → 改进，其余不列出。
# 列表项写进安装包时只取“- ”开头的行，其中不能有 #（manifest 里 # 之后会被截掉）。
set -euo pipefail

tag="${1:?用法：release-notes.sh <tag>}"
file="$(cd "$(dirname "$0")" && pwd)/release-notes/${tag}.md"
if [ -f "${file}" ]; then
    cat "${file}"
    exit 0
fi
prev="$(git describe --tags --abbrev=0 --match 'v*' "${tag}^" 2>/dev/null || true)"
range="${prev:+${prev}..}${tag}"

git log --no-merges --reverse --pretty='%s' "${range}" |
    sed -nE \
        -e 's/^feat(\([^)]*\))?!?: */- 新增：/p' \
        -e 's/^fix(\([^)]*\))?!?: */- 修复：/p' \
        -e 's/^(refactor|perf|style)(\([^)]*\))?!?: */- 改进：/p'
