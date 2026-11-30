#!/usr/bin/env bash
# 生成一个版本的更新日志（Markdown 列表），用作 GitHub Release 说明，也是应用里“新版本”弹窗的内容。
# 用法：scripts/release-notes.sh <tag>
# 取上一个 v* tag 到 <tag> 的提交标题：feat → 新增，fix → 修复，refactor/perf/style → 改进，其余不列出。
set -euo pipefail

tag="${1:?用法：release-notes.sh <tag>}"
prev="$(git describe --tags --abbrev=0 --match 'v*' "${tag}^" 2>/dev/null || true)"
range="${prev:+${prev}..}${tag}"

git log --no-merges --reverse --pretty='%s' "${range}" |
    sed -nE \
        -e 's/^feat(\([^)]*\))?!?: */- 新增：/p' \
        -e 's/^fix(\([^)]*\))?!?: */- 修复：/p' \
        -e 's/^(refactor|perf|style)(\([^)]*\))?!?: */- 改进：/p'
