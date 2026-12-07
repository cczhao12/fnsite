#!/usr/bin/env python3
"""README 截图用的示例数据：清空目标机上 Site Station 的全部数据，再写入一套固定的示例。

用法：python scripts/demo-data.py <ssh 目标，例如 user@host>

- 目标机上要已安装 Site Station，ssh 用户能免密 sudo（经管理 socket 调接口，和网关一样带 X-Trim-* 头）。
- 会删除目标机上所有站点、证书、客户端证书、DNS 凭据和日志，只能用在测试机上。
- 示例里没有真实域名和凭据：域名都是 example.com / .lan，凭据是假值，上传的证书由本脚本现场生成。
- 需要本机 Python 装有 cryptography。
"""
import datetime as dt
import json
import subprocess
import sys

from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.x509.oid import NameOID

CURL = (
    'sudo curl -s --unix-socket /var/apps/sitestation/target/app.sock -H "X-Trim-Userid: 1000" -H "X-Trim-Username: admin" '
    '-H "Sec-Fetch-Site: same-origin" -H "Content-Type: application/json"'
)
APP = 'sitestation'
# 去掉每份凭据的 last_test（state.json 和 .bak 都改，原子替换，保持应用用户属主）
STRIP = (
    "import json,os\n"
    "for p in ['/vol1/@appdata/sitestation/state.json','/vol1/@appdata/sitestation/state.json.bak']:\n"
    " s=json.load(open(p))\n"
    " [c.pop('last_test',None) for c in s['credentials']]\n"
    " t=p+'.tmp'; f=open(t,'w'); json.dump(s,f,ensure_ascii=False,indent=2); f.flush(); os.fsync(f.fileno()); f.close(); os.chmod(t,0o600); os.replace(t,p)"
)


def main(target: str) -> None:

    def ssh(cmd: str, inp: str | None = None) -> str:
        r = subprocess.run(['ssh', target, cmd], input=inp, capture_output=True, text=True, encoding='utf-8')
        if r.returncode:
            sys.exit(f'ssh 失败：{r.stderr.strip()}')
        return r.stdout

    def api(method: str, path: str, body=None):
        url = f'http://localhost/app/sitestation/api/{path}'
        if body is None:
            out = ssh(f'{CURL} -X {method} {url}')
        else:
            out = ssh(f'{CURL} -X {method} --data-binary @- {url}', json.dumps(body, ensure_ascii=False))
        j = json.loads(out) if out.strip() else None
        if isinstance(j, dict) and 'error' in j:
            sys.exit(f'{method} {path}：{j["error"]}')
        return j

    # —— 清空：先删引用别人的（站点引用证书，证书引用凭据），日志最后清 ——
    for s in api('GET', 'sites'):
        api('DELETE', f'sites/{s["id"]}')
    for c in api('GET', 'clients'):
        if c['state'] != 'revoked':  # 有效的客户端证书要先吊销才能删
            api('PUT', f'clients/{c["id"]}/revoke')
        api('DELETE', f'clients/{c["id"]}')
    for c in api('GET', 'certs'):
        api('DELETE', f'certs/{c["id"]}')
    for c in api('GET', 'credentials'):
        api('DELETE', f'credentials/{c["id"]}')
    api('DELETE', 'logs')

    # 静态目录站点用的目录（不给应用授权，截图里正好展示“目录无读权限”）
    ssh('sudo mkdir -p /vol1/1000/downloads')

    # —— DNS 凭据：三家各一份，假值 ——
    for name, prov, vals in [
        ('个人', 'alidns', {'access_key_id': 'LTAI5tExampleKeyId0000', 'access_key_secret': 'ExampleSecret000000000000000000'}),
        ('工作室', 'tencentcloud', {'secret_id': 'AKIDExampleSecretId00000000000000', 'secret_key': 'ExampleSecretKey0000000000000000'}),
        ('Cloudflare', 'cloudflare', {'api_token': 'ExampleCloudflareToken000000000000000000'}),
    ]:
        api('POST', 'credentials', {'name': name, 'provider': prov, 'values': vals})

    # —— 证书：一张上传的泛域名证书，一张自签 ——
    wild = api('POST', 'certs', upload_cert(['*.example.com', 'example.com'], days_used=20, days_left=70))
    lan = api('POST', 'certs', {'source': 'self', 'names': ['nas.lan']})

    # —— 站点：和旧截图同样的规模，只有下载站有问题 ——
    # 默认端口 80/443，地址里不带端口（目标机上 80/443 要空着）
    settings = api('GET', 'settings')
    api('PUT', 'settings', {**settings, 'default_http_port': 80, 'default_https_port': 443})
    port = 443

    def site(name, host, kind, target, cert='', redirect=True, mtls=False, browse=False):
        return api('POST', 'sites', {
            'name': name, 'host': host, 'proto': 'https', 'port': port, 'redirect': redirect,
            'kind': kind, 'upstream': target if kind == 'proxy' else '', 'dir': target if kind == 'dir' else '',
            'browse': browse, 'hsts': False, 'mtls': mtls, 'cert_id': cert, 'enabled': True,
        })['id']

    site('Gitea', 'git.example.com', 'proxy', 'http://127.0.0.1:3000')
    site('相册', 'photos.example.com', 'proxy', 'http://192.168.1.20:2342')
    home = site('Home Assistant', 'home.example.com', 'proxy', 'http://192.168.1.30:8123', mtls=True)
    site('fnOS', 'nas.lan', 'proxy', 'https://127.0.0.1:5667', cert=lan['id'], redirect=False)
    site('下载站', 'dl.example.com', 'dir', '/vol1/1000/downloads', browse=True)

    # —— 客户端证书 ——
    api('POST', 'clients', {'name': '我的手机', 'years': 1, 'sites': [home]})
    api('POST', 'clients', {'name': '笔记本', 'years': 0, 'sites': []})

    # —— 凭据显示“未测试”：保存时会自动测一次（假值必然未通过），接口没有清除测试结果的办法，
    # 所以停掉应用，以应用用户身份去掉 state.json（和 .bak）里的 last_test，再启动 ——
    ssh(f'sudo appcenter-cli stop {APP} >/dev/null && sudo -u {APP} -g {APP} python3 -c "{STRIP}" && sudo appcenter-cli start {APP} >/dev/null')
    ssh(f'until {CURL} http://localhost/app/sitestation/api/status 2>/dev/null | grep -q running; do sleep 1; done')

    print(f'完成：5 个站点（端口 {port}），证书 {wild["id"]} / {lan["id"]}，2 张客户端证书，3 份 DNS 凭据（未测试）')


def upload_cert(names: list[str], days_used: int, days_left: int) -> dict:
    """生成一张由示例 CA 签发的证书，返回上传接口要的结构。"""
    now = dt.datetime.now(dt.timezone.utc)
    ca_key = ec.generate_private_key(ec.SECP256R1())
    ca_name = x509.Name([x509.NameAttribute(NameOID.ORGANIZATION_NAME, 'Example CA'), x509.NameAttribute(NameOID.COMMON_NAME, 'Example CA')])
    key = ec.generate_private_key(ec.SECP256R1())
    cert = (
        x509.CertificateBuilder()
        .subject_name(x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, names[0])]))
        .issuer_name(ca_name)
        .public_key(key.public_key())
        .serial_number(x509.random_serial_number())
        .not_valid_before(now - dt.timedelta(days=days_used))
        .not_valid_after(now + dt.timedelta(days=days_left))
        .add_extension(x509.SubjectAlternativeName([x509.DNSName(n) for n in names]), critical=False)
        .sign(ca_key, hashes.SHA256())
    )
    return {
        'source': 'upload',
        'cert_pem': cert.public_bytes(serialization.Encoding.PEM).decode(),
        'key_pem': key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()).decode(),
    }


if __name__ == '__main__':
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    main(sys.argv[1])
