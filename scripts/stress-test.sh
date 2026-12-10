#!/usr/bin/env bash
# 写操作压力测试（仅 Linux）：验证「改配置 = 热加载，不重启进程」以及快照不爆炸。
#
# 用法：bash scripts/stress-test.sh <fnsite 二进制路径>
#
# 断言：
#   1. 连续 12 次写操作后，进程 PID 集合完全不变（证明走的是 core.sock reload，不是重启进程组）
#   2. info.log 中「已启动」的行数不增加
#   3. 快照数量 == 写操作次数（一次变更一条，不重复、不指数增长）
#   4. 每次写完都真的生效（GET 能读到最新值）
set -uo pipefail

BIN="${1:?用法: stress-test.sh <fnsite 二进制路径>}"
[ -x "${BIN}" ] || { echo "找不到可执行文件：${BIN}"; exit 1; }

DATA="$(mktemp -d)"
export TRIM_PKGVAR="${DATA}"
export FNSITE_DEV=1
ADMIN="127.0.0.1:18899"

fail() { echo "FAIL: $*" >&2; cleanup; exit 1; }
info() { echo "== $*"; }
cleanup() {
  [ -n "${RPID:-}" ] && kill "${RPID}" 2>/dev/null
  sleep 1
  rm -rf "${DATA}"
}
trap cleanup EXIT

pids_of() { pgrep -f "^${BIN} (run|core)$" 2>/dev/null | sort | tr '\n' ' '; }

info "启动（run = 管理面 + core 子进程）"
FNSITE_DEV=1 "${BIN}" run --data "${DATA}" --addr "${ADMIN}" >>"${DATA}/run.log" 2>&1 &
RPID=$!
for _ in $(seq 1 40); do
  curl --noproxy "*" -fsS "http://${ADMIN}/api/v1/ping" >/dev/null 2>&1 && break
  sleep 0.5
done
curl --noproxy "*" -fsS "http://${ADMIN}/api/v1/ping" >/dev/null || fail "管理面没起来"

# 等 run 与 core 都在（core 由 run 启动，有先后）
for _ in $(seq 1 20); do
  [ "$(count)" = "2" ] && break
  sleep 0.5
done
if [ "$(count)" != "2" ]; then
  echo "   run.log："; tail -20 "${DATA}/run.log"
  echo "   当前进程："; pgrep -af "${BIN}" || true
  fail "期望 run+core 两个进程，实际 $(count)"
fi
BEFORE=$(pids_of)
echo "   启动后 PID: ${BEFORE}"

STARTED_LINES_BEFORE=$(grep -c "已启动" "${DATA}/run.log" 2>/dev/null || echo 0)

info "连续 12 次写操作（建站点，逐个改端口避免冲突）"
for i in $(seq 1 12); do
  PORT=$((19000 + i))
  BODY=$(python -c "
import json;print(json.dumps({'name':'s${i}','enabled':True,'host':'s${i}.example.com','port':${PORT},
 'upstreams':[{'url':'http://127.0.0.1:8000','weight':1}]}))")
  CODE=$(curl --noproxy "*" -sS -o /dev/null -w "%{http_code}" -X POST "http://${ADMIN}/api/v1/sites" \
    -H 'Content-Type: application/json' -d "${BODY}")
  [ "${CODE}" = "200" ] || fail "第 ${i} 次写入失败（HTTP ${CODE}）"
done

AFTER=$(pids_of)
STARTED_LINES_AFTER=$(grep -c "已启动" "${DATA}/run.log" 2>/dev/null || echo 0)

info "断言 1：进程未重启"
[ "${BEFORE}" = "${AFTER}" ] || fail "写操作导致进程变化：${BEFORE} → ${AFTER}"
echo "   PID 未变 ✅"

info "断言 2：没有新的「已启动」日志"
[ "${STARTED_LINES_BEFORE}" = "${STARTED_LINES_AFTER}" ] || fail "出现重启日志（${STARTED_LINES_BEFORE} → ${STARTED_LINES_AFTER}）"
echo "   无重启日志 ✅"

info "断言 3：快照一次一条，且滚动上限 10"
SNAPS=$(curl --noproxy "*" -fsS "http://${ADMIN}/api/v1/snapshots" | python -c "import json,sys;print(len(json.load(sys.stdin).get('snapshots') or []))")
# 12 次写入 > 上限 10 → 应被裁剪到正好 10 份（一次变更一条，超出按时间从旧到新丢弃）
if [ "${SNAPS}" -ne 10 ]; then
  fail "快照数量应为 10（滚动上限），实际 ${SNAPS}"
fi
echo "   10 份 ✅（一次变更一条 + 超出裁剪）"

info "断言 4：最新写入已生效"
COUNT=$(curl --noproxy "*" -fsS "http://${ADMIN}/api/v1/sites" | python -c "import json,sys;print(len(json.load(sys.stdin).get('sites') or []))")
[ "${COUNT}" = "12" ] || fail "站点数应为 12，实际 ${COUNT}"
echo "   12 个站点 ✅"

echo "全部通过 ✅"
