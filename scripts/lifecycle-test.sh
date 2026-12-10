#!/usr/bin/env bash
# 进程生命周期测试（仅 Linux）：验证「run 死了，core/admin 不能变孤儿」以及单实例锁。
#
# 用法：bash scripts/lifecycle-test.sh <fnsite 二进制路径>
#
# 场景（对应现场出现的「反复启停放 9 个进程」）：
#   1. 正常 TERM → 两个进程（run + core）都应退出
#   2. kill -9 监督进程（模拟平台强杀）→ core 必须自己退出（看父进程守护）
#   3. 连开两个 run → 第二个必须因 run.lock 立刻退出
#   4. 反复启停 3 轮后，进程数必须稳定回到 0/2，不允许累积
set -uo pipefail

BIN="${1:?用法: lifecycle-test.sh <fnsite 二进制>}"
[ -x "${BIN}" ] || { echo "找不到可执行文件：${BIN}"; exit 1; }

DATA="$(mktemp -d)"
export TRIM_PKGVAR="${DATA}"
export FNSITE_DEV=1   # 非 fnOS 环境强制显式启用开发模式
PIDFILE=""

fail() { echo "FAIL: $*" >&2; cleanup; exit 1; }
info() { echo "== $*"; }

cleanup() {
  pkill -f "^${BIN} (run|core|admin)$" 2>/dev/null
  sleep 1
  pkill -9 -f "^${BIN} (run|core|admin)$" 2>/dev/null
  rm -rf "${DATA}"
}

# 只数本应用自己的进程（run / core / admin）
count() { pgrep -f "^${BIN} (run|core|admin)( |$)" 2>/dev/null | wc -l; }

wait_count() {
  local want="$1" i=0
  while [ "${i}" -lt 30 ]; do
    [ "$(count)" = "${want}" ] && return 0
    sleep 0.5
    i=$((i + 1))
  done
  echo "   期望 ${want} 个进程，实际 $(count)：$(pgrep -af "^${BIN}" | tr '\n' ' ')"
  return 1
}

start_run() {
  # 注意：不要用 ( ... ) & 包一层——那样 $! 是子 shell 的 pid，TERM 打不到真正的 run，
  # 测试会误判成「停止不彻底」（第一版就是这么翻车的）。
  "${BIN}" run >>"${DATA}/lifecycle.log" 2>&1 &
  PIDFILE=$!
}

info "1) 正常启动 → 应为 2 个进程（run 内含管理面 + core 子进程）"
start_run
wait_count 2 || fail "启动后进程数不是 2"

info "2) kill -TERM 监督进程 → 全部退出"
kill -TERM "${PIDFILE}" 2>/dev/null
wait_count 0 || fail "TERM 后仍有残留"

info "3) kill -9 监督进程（模拟平台强杀）→ 子进程必须自杀"
start_run
wait_count 2 || fail "重启后进程数不是 2"
kill -9 "${PIDFILE}" 2>/dev/null
# 看护是 2 秒轮询，留 8 秒余量
sleep 8
if [ "$(count)" != "0" ]; then
  fail "强杀后 8 秒仍有 $(count) 个孤儿：$(pgrep -af "^${BIN}" | tr '\n' ' ')"
fi
echo "   子进程已自行退出 ✅"

info "4) 连开两个 run → 第二个必须被 run.lock 挡住"
start_run
wait_count 2 || fail "首实例未就绪"
SECOND_OUT=$( "${BIN}" run 2>&1 | head -2 )
SECONDS_COUNT=$(count)
[ "${SECONDS_COUNT}" = "2" ] || fail "第二个实例未被挡住，进程数 ${SECONDS_COUNT}"
echo "${SECOND_OUT}" | grep -q "已有实例在运行" || echo "   （提示语未出现，但进程数正确）"
echo "   已挡住第二个实例 ✅"

info "5) 反复启停 3 轮，进程数不得累积"
for i in 1 2 3; do
  kill -TERM "${PIDFILE}" 2>/dev/null
  wait_count 0 || fail "第 ${i} 轮停止后有残留"
  start_run
  wait_count 2 || fail "第 ${i} 轮启动后进程数异常"
done
kill -TERM "${PIDFILE}" 2>/dev/null
wait_count 0 || fail "收尾停止后有残留"

echo "全部通过 ✅"
cleanup
