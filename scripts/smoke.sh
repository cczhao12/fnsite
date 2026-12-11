#!/usr/bin/env bash
# 本地端到端冒烟测试（不需要 fnOS）：起 core + admin，建自签证书与站点，
# 经 HTTPS 反代到本地 HTTP 上游，检查响应与访问日志。
#
# 用法：bash scripts/smoke.sh [端口基线，默认 18443]
set -uo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BIN="${ROOT}/build/fnsite.exe"
[ -x "${BIN}" ] || BIN="${ROOT}/build/fnsite"
DATA="${ROOT}/build/smoke-data-$(date +%s)"
UPSTREAM_DIR="${ROOT}/build/smoke-upstream"
HTTPS_PORT="${1:-18443}"
UPSTREAM_PORT=$((19100 + RANDOM % 400))
ADMIN_ADDR="127.0.0.1:18787"
export FNSITE_CORE_ADDR="127.0.0.1:18788"
export no_proxy="127.0.0.1,localhost,test.local"
export NO_PROXY="127.0.0.1,localhost,test.local"

fail() { echo "FAIL: $*" >&2; exit 1; }
info() { echo "== $*"; }

cleanup() {
  [ -n "${ADMIN_PID:-}" ] && kill "${ADMIN_PID}" 2>/dev/null
  [ -n "${CORE_PID:-}" ] && kill "${CORE_PID}" 2>/dev/null
  [ -n "${HTTP_PID:-}" ] && kill "${HTTP_PID}" 2>/dev/null
  wait 2>/dev/null
}
trap cleanup EXIT


mkdir -p "${DATA}" "${UPSTREAM_DIR}"
echo "hello-from-fnsite-upstream" > "${UPSTREAM_DIR}/index.html"

info "启动上游 HTTP 服务（:${UPSTREAM_PORT}）"
PY_BIN="$(command -v python3 || command -v python)"
( cd "${UPSTREAM_DIR}" && exec "${PY_BIN}" -m http.server "${UPSTREAM_PORT}" --bind 127.0.0.1 >"${UPSTREAM_DIR}/upstream.log" 2>&1 ) &
HTTP_PID=$!
for _ in $(seq 1 20); do
  curl --noproxy "*" -fsS "http://127.0.0.1:${UPSTREAM_PORT}/" >/dev/null 2>&1 && break
  sleep 0.3
done
curl --noproxy "*" -fsS "http://127.0.0.1:${UPSTREAM_PORT}/" >/dev/null || { cat "${UPSTREAM_DIR}/upstream.log"; fail "上游没起来"; }

info "启动数据面 core"
"${BIN}" core --data "${DATA}" >"${DATA}/core.log" 2>&1 &
CORE_PID=$!
sleep 2

info "启动控制面 admin（${ADMIN_ADDR}）"
"${BIN}" admin --data "${DATA}" --addr "${ADMIN_ADDR}" >"${DATA}/admin.log" 2>&1 &
ADMIN_PID=$!

for _ in $(seq 1 30); do
  curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/api/v1/ping" >/dev/null 2>&1 && break
  sleep 0.5
done
curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/api/v1/ping" >/dev/null || { cat "${DATA}/admin.log"; fail "admin 没起来"; }
info "admin 就绪"

info "创建自签证书"
CERT_JSON=$(curl --noproxy "*" -sS -X POST "http://${ADMIN_ADDR}/api/v1/certificates/selfsigned" \
  -H 'Content-Type: application/json' \
  -d '{"name":"smoke","names":["test.local","*.test.local"]}')
case "${CERT_JSON}" in
  *'"id"'*) : ;;
  *) fail "自签证书失败：${CERT_JSON}" ;;
esac
CERT_ID=$(echo "${CERT_JSON}" | python -c "import json,sys;print(json.load(sys.stdin)['id'])")
echo "   cert_id=${CERT_ID}"

info "创建站点 test.local:${HTTPS_PORT} -> 127.0.0.1:${UPSTREAM_PORT}"
SITE_BODY=$(cat <<JSON
{"name":"smoke","enabled":true,"host":"test.local","port":${HTTPS_PORT},
 "upstreams":[{"url":"http://127.0.0.1:${UPSTREAM_PORT}","weight":1}],
 "tls":{"mode":"pinned","cert_id":"${CERT_ID}"},
 "hsts":true,"hsts_max_age":31536000,"body_limit_mb":525,
 "client_ip_header":"x-forwarded-for","ws":"auto","lb":"round_robin"}
JSON
)
SITE_JSON=$(curl --noproxy "*" -sS -X POST "http://${ADMIN_ADDR}/api/v1/sites" -H 'Content-Type: application/json' -d "${SITE_BODY}")
case "${SITE_JSON}" in
  *'"site"'*) : ;;
  *) fail "创建站点失败：${SITE_JSON}" ;;
esac
SITE_ID=$(echo "${SITE_JSON}" | python -c "import json,sys;print(json.load(sys.stdin)['site']['id'])")

sleep 1
info "直连 443/自定义端口验证（--resolve 绕过 DNS）"
BODY=$(curl --noproxy "*" -fsS -k --resolve "test.local:${HTTPS_PORT}:127.0.0.1" "https://test.local:${HTTPS_PORT}/") \
  || { cat "${DATA}/core.log"; cat "${DATA}/admin.log"; fail "HTTPS 反代失败"; }
echo "   响应：${BODY}"
echo "${BODY}" | grep -q "hello-from-fnsite-upstream" || fail "上游内容不对"

info "校验证书 SAN 与签发者"
echo | openssl s_client -connect "127.0.0.1:${HTTPS_PORT}" -servername test.local 2>/dev/null \
  | openssl x509 -noout -subject -issuer -ext subjectAltName 2>/dev/null | sed 's/^/   /'

info "校验 HSTS 响应头"
curl --noproxy "*" -fsSI -k --resolve "test.local:${HTTPS_PORT}:127.0.0.1" "https://test.local:${HTTPS_PORT}/" \
  | grep -i "strict-transport-security" | sed 's/^/   /' || fail "缺少 HSTS 头"

info "访问日志"
curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/api/v1/logs/access?limit=3" \
  | python -c "
import json,sys
d=json.load(sys.stdin)
for e in d.get('entries',[]):
    print('   ', e['ts'][:19], e['host'], e['method'], e['uri'], e['status'], int(e['duration_ms']),'ms', e['remote_ip'])
if not d.get('entries'): print('   (空)')
"

info "概览与待处理项"
curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/api/v1/overview" \
  | python -c "
import json,sys
d=json.load(sys.stdin)
print('   core_ok:', d['core_ok'], '| listen:', d['listen'])
print('   sites:', [(s['host'], s['cert_ok']) for s in d['sites']])
print('   pending:', d['pending'])
"

info "快照回滚：改一次配置，再回到改之前"
CHANGED=$(echo "${SITE_BODY}" | python -c "import json,sys;d=json.load(sys.stdin);d['body_limit_mb']=600;print(json.dumps(d))")
curl --noproxy "*" -fsS -X PUT "http://${ADMIN_ADDR}/api/v1/sites/${SITE_ID}" -H 'Content-Type: application/json' -d "${CHANGED}" >/dev/null \
  || fail "修改站点失败"
LIMIT=$(curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/api/v1/state" | python -c "import json,sys;print(json.load(sys.stdin)['sites'][0]['body_limit_mb'])")
[ "${LIMIT}" = "600" ] || fail "修改没生效（body_limit=${LIMIT}）"
SNAP=$(curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/api/v1/snapshots" | python -c "import json,sys;d=json.load(sys.stdin);print(d['snapshots'][0]['id'] if d['snapshots'] else '')")
[ -n "${SNAP}" ] || fail "没有快照"
curl --noproxy "*" -fsS -X POST "http://${ADMIN_ADDR}/api/v1/snapshots/${SNAP}/restore" >/dev/null || fail "回滚失败"
LIMIT=$(curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/api/v1/state" | python -c "import json,sys;print(json.load(sys.stdin)['sites'][0]['body_limit_mb'])")
[ "${LIMIT}" = "525" ] || fail "回滚后配置未恢复（body_limit=${LIMIT}）"
curl --noproxy "*" -fsS -k --resolve "test.local:${HTTPS_PORT}:127.0.0.1" "https://test.local:${HTTPS_PORT}/" >/dev/null \
  || fail "回滚后站点不可用"
echo "   回滚后配置恢复为 525，站点仍可访问 ✅"

info "凭据字段校验（扁平 api_token 必须被拒绝）"
BAD=$(curl --noproxy "*" -sS -X POST "http://${ADMIN_ADDR}/api/v1/credentials" -H 'Content-Type: application/json' \
  -d '{"name":"x","provider":"cloudflare","api_token":"dummy"}')
case "${BAD}" in
  *fields*) echo "   已拒绝并提示字段要放在 fields 里 ✅" ;;
  *) fail "未知字段未被拒绝（现场 bug 回归）：${BAD}" ;;
esac
EMPTY=$(curl --noproxy "*" -sS -X POST "http://${ADMIN_ADDR}/api/v1/credentials" -H 'Content-Type: application/json' \
  -d '{"name":"x","provider":"cloudflare","fields":{}}')
case "${EMPTY}" in
  *api_token*) echo "   空 fields 被拒绝并指出缺 api_token ✅" ;;
  *) fail "空 fields 未被拒绝：${EMPTY}" ;;
esac

info "错误提示不串台（站点未知字段不应提凭据 fields）"
BAD_SITE=$(curl --noproxy "*" -sS -X POST "http://${ADMIN_ADDR}/api/v1/sites" -H 'Content-Type: application/json' \
  -d '{"name":"x","host":"x.example.com","port":8443,"proto":"http"}')
echo "${BAD_SITE}" | grep -q "proto" || fail "错误信息应指出未知字段 proto：${BAD_SITE}"
echo "${BAD_SITE}" | grep -q "fields" && fail "站点报错里不该出现凭据 fields 提示（串台）：${BAD_SITE}"
echo "   提示正确 ✅"

info "快照不重复（语义未变的写入不留快照）"
S0=$(curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/api/v1/snapshots" | python -c "import json,sys;print(len(json.load(sys.stdin).get('snapshots') or []))")
# 再提交一次完全相同的站点（端口冲突会 400，所以改个无害字段再改回来）
SETTINGS=$(curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/api/v1/state" | python -c "import json,sys;print(json.dumps(json.load(sys.stdin)['settings']))")
curl --noproxy "*" -fsS -X PUT "http://${ADMIN_ADDR}/api/v1/settings" -H 'Content-Type: application/json' -d "${SETTINGS}" >/dev/null
S1=$(curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/api/v1/snapshots" | python -c "import json,sys;print(len(json.load(sys.stdin).get('snapshots') or []))")
[ "${S0}" = "${S1}" ] || fail "重复提交相同设置却新增了快照：${S0} → ${S1}"
echo "   未新增 ✅（${S1} 份）"

info "agent 通道（本机 token 写接口）"
AGENT_PORT=$((18800 + RANDOM % 100))
SETTINGS_JSON=$(python -c "
import json;print(json.dumps({'acme_email':'smoke@example.com','acme_staging':False,'renew_days':30,
 'log_keep_days':14,'publish_share':False,'agent_api':True,'agent_port':${AGENT_PORT},
 'agent_issue_per_hour':2,'notify':{'webhook':'','bark':'','telegram':'','on_renew':False,'on_fail':True}}))")
curl --noproxy "*" -fsS -X PUT "http://${ADMIN_ADDR}/api/v1/settings" -H 'Content-Type: application/json' \
  -d "${SETTINGS_JSON}" >/dev/null || fail "开启 agent 接口失败"
sleep 1
AGENT_TOKEN=$(curl --noproxy "*" -fsS -X POST "http://${ADMIN_ADDR}/api/v1/agent/rotate" \
  | python -c "import json,sys;print(json.load(sys.stdin)['token'])")
echo "   端口 ${AGENT_PORT}，token 前缀 $(echo "${AGENT_TOKEN}" | cut -c1-12)…"

A_BASE="http://127.0.0.1:${AGENT_PORT}/api/v1"
curl --noproxy "*" -fsS -H "Authorization: Bearer ${AGENT_TOKEN}" "${A_BASE}/ping" >/dev/null \
  || fail "agent token 调不通"

info "agent dry-run（不落盘）"
AGENT_BODY=$(python -c "
import json;print(json.dumps({'name':'agent','enabled':True,'host':'agent.example.com','port':8455,
 'upstreams':[{'url':'http://127.0.0.1:${UPSTREAM_PORT}','weight':1}]}))")
DRY=$(curl --noproxy "*" -sS -X PUT "${A_BASE}/sites/by-host/agent.example.com?dry_run=1" \
  -H "Authorization: Bearer ${AGENT_TOKEN}" -H 'Content-Type: application/json' -d "${AGENT_BODY}")
echo "${DRY}" | python -c "import json,sys;d=json.load(sys.stdin);sys.exit(0 if d.get('dry_run') else 1)" \
  || fail "dry-run 响应异常：${DRY}"
echo "${DRY}" | grep -q "agent.example.com" || fail "dry-run 未返回配置"
COUNT=$(curl --noproxy "*" -fsS "${ADMIN_ADDR}/api/v1/sites" | python -c "import json,sys;print(len(json.load(sys.stdin).get('sites') or []))")
[ "${COUNT}" = "1" ] || fail "dry-run 不应落盘，站点数变成 ${COUNT}"
echo "   未落盘 ✅"

info "agent 幂等 upsert（两次 → 同一条记录）"
UP1=$(curl --noproxy "*" -sS -X PUT "${A_BASE}/sites/by-host/agent.example.com" \
  -H "Authorization: Bearer ${AGENT_TOKEN}" -H 'Content-Type: application/json' -d "${AGENT_BODY}")
echo "${UP1}" | python -c "import json,sys;sys.exit(0 if json.load(sys.stdin).get('created') is True else 1)" \
  || fail "首次 upsert 应 created=true：${UP1}"
AGENT_BODY2=$(python -c "
import json;print(json.dumps({'name':'agent2','enabled':True,'host':'agent.example.com','port':8455,
 'upstreams':[{'url':'http://127.0.0.1:${UPSTREAM_PORT}','weight':1}]}))")
UP2=$(curl --noproxy "*" -sS -X PUT "${A_BASE}/sites/by-host/agent.example.com" \
  -H "Authorization: Bearer ${AGENT_TOKEN}" -H 'Content-Type: application/json' -d "${AGENT_BODY2}")
echo "${UP2}" | python -c "import json,sys;sys.exit(0 if json.load(sys.stdin).get('created') is False else 1)" \
  || fail "二次 upsert 应 created=false：${UP2}"
COUNT=$(curl --noproxy "*" -fsS "${ADMIN_ADDR}/api/v1/sites" | python -c "import json,sys;print(len(json.load(sys.stdin).get('sites') or []))")
[ "${COUNT}" = "2" ] || fail "应新增 1 条（共 2），实际 ${COUNT}"
echo "   复用同一条记录 ✅"

info "agent 不能导出私钥"
CODE=$(curl --noproxy "*" -sS -o /dev/null -w "%{http_code}" -H "Authorization: Bearer ${AGENT_TOKEN}" \
  "${A_BASE}/certificates/${CERT_ID}/export?confirm=smoke")
[ "${CODE}" = "403" ] || fail "导出私钥应 403，实际 ${CODE}"
echo "   已拒绝（403）✅"

info "关闭 agent 接口后端口应释放"
curl --noproxy "*" -fsS -X PUT "http://${ADMIN_ADDR}/api/v1/settings" -H 'Content-Type: application/json' \
  -d "$(echo "${SETTINGS_JSON}" | python -c "
import json,sys;d=json.load(sys.stdin);d['agent_api']=False;print(json.dumps(d))")" >/dev/null
sleep 1
curl --noproxy "*" -sS -m 2 "${A_BASE}/ping" >/dev/null 2>&1 && fail "关闭后端口仍可访问"
echo "   已释放 ✅"

info "单级主机名 localhost（fnOS FN Connect 场景）"
LOC_CERT=$(curl --noproxy "*" -sS -X POST "http://${ADMIN_ADDR}/api/v1/certificates/selfsigned" \
  -H 'Content-Type: application/json' \
  -d '{"name":"local","names":["localhost","test.localhost","other.localhost"]}')
echo "${LOC_CERT}" | python -c "import json,sys;sys.exit(0 if json.load(sys.stdin).get('id') else 1)" \
  || fail "自签证书含 localhost 应成功：${LOC_CERT}"
LOC_ID=$(echo "${LOC_CERT}" | python -c "import json,sys;print(json.load(sys.stdin)['id'])")
LOC_BODY=$(python -c "
import json;print(json.dumps({'name':'local','enabled':True,'host':'localhost','port':18446,
 'upstreams':[{'url':'http://127.0.0.1:${UPSTREAM_PORT}','weight':1}],
 'tls':{'mode':'pinned','cert_id':'${LOC_ID}'}}))")
LOC_SITE=$(curl --noproxy "*" -sS -X POST "http://${ADMIN_ADDR}/api/v1/sites" -H 'Content-Type: application/json' -d "${LOC_BODY}")
echo "${LOC_SITE}" | python -c "import json,sys;sys.exit(0 if json.load(sys.stdin).get('site') else 1)" \
  || fail "host=localhost 的站点应创建成功：${LOC_SITE}"
LOC_SITE_ID=$(echo "${LOC_SITE}" | python -c "import json,sys;print(json.load(sys.stdin)['site']['id'])")
sleep 1
# 验收 3/4：SNI=localhost 握手成功 + Host=localhost 路由到上游
curl --noproxy "*" -fsSk --resolve "localhost:18446:127.0.0.1" "https://localhost:18446/" -o /dev/null \
  || fail "SNI=localhost 握手失败"
CODE=$(curl --noproxy "*" -sS -o /dev/null -w "%{http_code}" -k --resolve "localhost:18446:127.0.0.1" "https://localhost:18446/")
[ "${CODE}" = "200" ] || fail "Host=localhost 未路由到上游（HTTP ${CODE}）"
echo "   自签证书含 localhost + host=localhost 站点，SNI/Host 均通 ✅"

info "同端口建第二条站点（不同 host，验收第 2 条）"
SAME_PORT_BODY=$(python -c "
import json;print(json.dumps({'name':'other','enabled':True,'host':'other.localhost','port':18446,
 'upstreams':[{'url':'http://127.0.0.1:${UPSTREAM_PORT}','weight':1}],'tls':{'mode':'auto'}}))")
SAME_PORT=$(curl --noproxy "*" -sS -X POST "http://${ADMIN_ADDR}/api/v1/sites" -H 'Content-Type: application/json' -d "${SAME_PORT_BODY}")
echo "${SAME_PORT}" | python -c "import json,sys;sys.exit(0 if json.load(sys.stdin).get('site') else 1)" \
  || fail "同端口（18446）建第二条站点应成功：${SAME_PORT}"
sleep 1
CODE_B=$(curl --noproxy "*" -sS -o /dev/null -w "%{http_code}" -k --resolve "other.localhost:18446:127.0.0.1" "https://other.localhost:18446/")
[ "${CODE_B}" = "200" ] || fail "同端口第二条站点未路由（HTTP ${CODE_B}）"
CODE_A=$(curl --noproxy "*" -sS -o /dev/null -w "%{http_code}" -k --resolve "localhost:18446:127.0.0.1" "https://localhost:18446/")
[ "${CODE_A}" = "200" ] || fail "同端口第一条站点未路由（HTTP ${CODE_A}）"
echo "   同端口两站点并存，Host 各自路由 200 ✅"

info "真冲突仍被拦（同 host 同端口重复，验收第 4 条）"
DUP_CODE=$(curl --noproxy "*" -sS -o /dev/null -w "%{http_code}" -X POST "http://${ADMIN_ADDR}/api/v1/sites" \
  -H 'Content-Type: application/json' \
  -d '{"name":"dup","enabled":true,"host":"localhost","port":18446,"upstreams":[{"url":"http://127.0.0.1:1","weight":1}],"tls":{"mode":"auto"}}')
[ "${DUP_CODE}" = "400" ] || fail "同 host 同端口重复应 400，实际 ${DUP_CODE}"
echo "   真冲突被拦（400）✅"

info "localhost 站点可删除、可启停（删除保护已按需求移除）"
DEL_CODE=$(curl --noproxy "*" -sS -o /dev/null -w "%{http_code}" -X DELETE "http://${ADMIN_ADDR}/api/v1/sites/${LOC_SITE_ID}")
[ "${DEL_CODE}" = "200" ] || fail "删除 localhost 站点应 200，实际 ${DEL_CODE}"
echo "   删除可用 ✅"


info "UI 首页与静态资源"
curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/" | grep -q 'id="app"' || fail "UI index.html 异常"
JS=$(curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/" | grep -o 'assets/index-[A-Za-z0-9_-]*\.js' | head -1)
curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/${JS}" -o /dev/null || fail "静态资源 404：${JS}"
curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/sites" | grep -q 'id="app"' || fail "SPA 回退失效"
echo "   index.html / JS / SPA 回退 均正常"

info "state.json 异常条目保护（解析失败回退快照后，保存应告警而非静默抹掉）"
# 模拟"运行期间有人改坏 state.json"：加一条 port 为字符串的坏站点，
# 模型解析失败 → Load 回退到最近快照（内存态没有这条）→ 保存时旧文件里有、内存没有 → 应告警
DATA_WIN=$(${PY_BIN:-python} -c "import sys;print(sys.argv[1].replace('/e/','E:/',1))" "${DATA}")
python -c "
import json
p = r'${DATA_WIN}/state.json'
d = json.load(open(p))
d.setdefault('sites', []).append({'id':'inj999','name':'injected','host':'injected.example.com','port':'18447','enabled':True,
  'upstreams':[{'url':'http://127.0.0.1:1','weight':1}],'tls':{'mode':'auto'},'client_ip_header':'none',
  'ws':'auto','lb':'round_robin','body_limit_mb':10})
json.dump(d, open(p,'w'), ensure_ascii=False, indent=2)
"
SETTINGS=$(curl --noproxy "*" -fsS "http://${ADMIN_ADDR}/api/v1/state" | python -c "import json,sys;print(json.dumps(json.load(sys.stdin)['settings']))")
curl --noproxy "*" -fsS -X PUT "http://${ADMIN_ADDR}/api/v1/settings" -H 'Content-Type: application/json' -d "${SETTINGS}" >/dev/null
sleep 1
if grep -q "state.discard" "${DATA}/logs/events.jsonl" 2>/dev/null && grep -q "injected.example.com" "${DATA}/logs/events.jsonl" 2>/dev/null; then
  echo "   异常条目被抹掉时留下告警事件 ✅"
else
  fail "异常条目被静默抹掉，没有告警事件"
fi

info "全部通过 ✅"
