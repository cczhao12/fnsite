"""最小化验证 Cloudflare Token 是否具备 Zone:DNS:Edit（ACME DNS-01 的硬要求）。

流程：建一条 _fnsite-selftest TXT → 读回确认 → 立即删除。
不碰任何既有记录；失败即中止，绝不留下残渣。
"""
import json
import sys
import urllib.error
import urllib.request

TOKEN = sys.argv[1]
ZONE_ID = sys.argv[2]
NAME = "_fnsite-selftest.cczhao12.cc.cd"
API = "https://api.cloudflare.com/client/v4"


def call(method, path, body=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(API + path, data=data, method=method)
    req.add_header("Authorization", "Bearer " + TOKEN)
    req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=20) as r:
            return r.status, json.loads(r.read())
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read())


def show(tag, code, payload):
    ok = payload.get("success")
    print(f"{tag}: HTTP {code} success={ok}")
    for err in payload.get("errors") or []:
        print(f"   error {err.get('code')}: {err.get('message')}")
    return ok


code, payload = call("POST", f"/zones/{ZONE_ID}/dns_records", {
    "type": "TXT",
    "name": NAME,
    "content": "fnsite-selftest",
    "ttl": 60,
})
if not show("创建 TXT", code, payload):
    print("结论：该 Token 没有 DNS 写权限，ACME DNS-01 无法工作")
    sys.exit(1)

rec_id = payload["result"]["id"]
print("   record id:", rec_id[:10] + "...")

code, payload = call("GET", f"/zones/{ZONE_ID}/dns_records/{rec_id}")
read_ok = show("读回记录", code, payload)

code, payload = call("DELETE", f"/zones/{ZONE_ID}/dns_records/{rec_id}")
del_ok = show("删除记录", code, payload)

if read_ok and del_ok:
    print("结论：Token 具备 Zone:DNS:Edit，可用于 ACME DNS-01；测试记录已清理")
else:
    print("警告：清理未确认成功，请手动检查 " + NAME)
    sys.exit(2)
