#!/usr/bin/env bash
# 写操作压力测试（仅 Linux）：验证「改配置 = 热加载，不重启进程」以及快照不爆炸。
#
# 用法：bash scripts/stress-test.sh <fnsite 二进制路径>
#
# 断言：
#   1. 连续 12 次写操作后，进程 PID 集合完全不变（证明走的是 core.sock reload，不是重启进程组）
#   2. 日志中「已启动」的行数不增加
#   3. 快照一次变更一条，且超过滚动上限（10）后裁剪到 10 份
#   4. 每次写完都真的生效（GET 能读到最新值）
set -uo pipefail

BIN="${1:?用法: stress-test.sh <fnsite 二进制路径>}"
[ -x "${BIN}" ] || { echo "找不到可执行文件：${BIN}"; exit 1; }

DATA="$(mktemp -d)"
export TRIM_PKGVAR="${DATA}"
export FNSITE_DEV=1
ADMIN="127.0.0.1:18899"
WRITES=12
MAX_SNAPSHOTS=10   # 与 store.maxSnapshots 保持一致
RPID=""

info() { echo "== $*"; }

cleanup() {
  [ -n "${RPID}" ] && kill "${RPID}" 2>/dev/null
  sleep 1
  rm -rf "${DATA}"
}

fail() {
  echo "FAIL: $*" >&2
  if [ -f "${DATA}/run.log" ]; then
    echo "---- run.log（末尾 20 行）----"
    tail -20 "${DATA}/run.log"
  fi
  echo "---- 当前进程 ----"
  pgrep -af "${BIN}" || true
  cleanup
  exit 1
}
trap cleanup EXIT

# ---- 工具函数：必须定义在任何调用之前 ----
count() { pgrep -f "^${BIN} (run|core)( |$)" 2>/dev/null | wc -l; }
pids_of() { pgrep -f "^${BIN} (run|core)( |$)" 2>/dev/null | sort | tr '\n' ' '; }

wait_for_count() {
  local want="$1" i=0
  while [ "${i}" -lt 40 ]; do
    [ "$(count)" = "${want}" ] && return 0
    sleep 0.5
    i=$((i + 1))
  done
  return 1
}

snap_count() {
  curl --noproxy "*" -fsS "http://${ADMIN}/api/v1/snapshots" \
    | python -c "import json,sys;print(len(json.load(sys.stdin).get('snapshots') or []))"
}

info "启动（run = 管理面 + supervisor，core 为子进程）"
FNSITE_DEV=1 "${BIN}" run --data "${DATA}" --addr "${ADMIN}" >>"${DATA}/run.log" 2>&1 &
RPID=$!

for _ in $(seq 1 40); do
  curl --noproxy "*" -fsS "http://${ADMIN}/api/v1/ping" >/dev/null 2>&1 && break
  sleep 0.5
done
curl --noproxy "*" -fsS "http://${ADMIN}/api/v1/ping" >/dev/null || fail "管理面没起来"

wait_for_count 2 || fail "期望 run+core 两个进程，实际 $(count)"
BEFORE=$(pids_of)
echo "   启动后 PID: ${BEFORE}"

STARTED_BEFORE=$(grep -c "已启动" "${DATA}/run.log" 2>/dev/null || true)
STARTED_BEFORE=${STARTED_BEFORE:-0}

info "连续 ${WRITES} 次写操作（建站点，逐个换端口避免冲突）"
for i in $(seq 1 "${WRITES}"); do
  PORT=$((19000 + i))
  BODY=$(python -c "
import json;print(json.dumps({'name':'s${i}','enabled':True,'host':'s${i}.example.com','port':${PORT},
 'upstreams':[{'url':'http://127.0.0.1:8000','weight':1}]}))")
  CODE=$(curl --noproxy "*" -sS -o /dev/null -w "%{http_code}" -X POST "http://${ADMIN}/api/v1/sites" \
    -H 'Content-Type: application/json' -d "${BODY}")
  [ "${CODE}" = "200" ] || fail "第 ${i} 次写入失败（HTTP ${CODE}）"
done

info "断言 1：进程未重启"
AFTER=$(pids_of)
[ "${BEFORE}" = "${AFTER}" ] || fail "写操作导致进程变化：${BEFORE} → ${AFTER}"
echo "   PID 未变 ✅"

info "断言 2：没有新的「已启动」日志"
STARTED_AFTER=$(grep -c "已启动" "${DATA}/run.log" 2>/dev/null || true)
STARTED_AFTER=${STARTED_AFTER:-0}
[ "${STARTED_BEFORE}" = "${STARTED_AFTER}" ] || fail "出现重启日志（${STARTED_BEFORE} → ${STARTED_AFTER}）"
echo "   无重启日志 ✅"

info "断言 3：快照一次一条，且滚动裁剪到 ${MAX_SNAPSHOTS} 份"
SNAPS=$(snap_count)
EXPECT="${MAX_SNAPSHOTS}"
[ "${WRITES}" -lt "${MAX_SNAPSHOTS}" ] && EXPECT="${WRITES}"
[ "${SNAPS}" = "${EXPECT}" ] || fail "快照数量应为 ${EXPECT}，实际 ${SNAPS}"
echo "   ${SNAPS} 份 ✅（一次变更一条 + 超出裁剪）"

info "断言 4：最新写入已生效"
COUNT=$(curl --noproxy "*" -fsS "http://${ADMIN}/api/v1/sites" \
  | python -c "import json,sys;print(len(json.load(sys.stdin).get('sites') or []))")
[ "${COUNT}" = "${WRITES}" ] || fail "站点数应为 ${WRITES}，实际 ${COUNT}"
echo "   ${WRITES} 个站点 ✅"

echo "全部通过 ✅"
