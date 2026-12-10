# fnSite · 飞牛 fnOS 的 HTTPS 网关

> 单端口按域名分流，证书全自动，开源可自编译。fnOS 原生应用（无 Docker，常驻进程不以 root 运行）。

**Status: M1 开发中（证书模块）。** 当前仓库可编译、地基包有单测；应用尚不能安装运行。

English: fnSite is a native fnOS app that terminates HTTPS on a single port, routes by hostname to services on your NAS or LAN, and manages Let's Encrypt certificates (wildcard + apex in one cert) automatically. It embeds the Caddy core, runs as a non-root uid, and is fully buildable from source with GitHub Actions.

## 为什么做这个

原先的方案是「Docker 里的 nginx + 宿主机 acme.sh」：能用，但加一个服务要手写 conf、改证书范围、手动 reload；证书状态只能命令行查；改坏无快照可回滚。fnSite 把这些变成三个表单。

## 三步开始（M6 后可用）

1. **DNS 凭据**：填入 Cloudflare / 阿里云 / 腾讯云的 API Token，保存时自动测试连通。
2. **证书**：选一个域名填 `example.com` 与 `*.example.com`，一次签发签进同一张证书（SAN 完整），到期前 30 天自动续期并热加载。
3. **站点**：填 `域名:443 → http://127.0.0.1:8000`，按域名自动匹配证书，可选 HTTP 跳转、HSTS、路径分流、多上游、IP 白名单。

## 数据与目录

```
@appdata/fnsite/
├─ state.json            唯一配置来源（含快照历史索引）
├─ snapshots/            每次修改前的多版本快照（保留 20 份，可一键回滚）
├─ secrets/master.key    AES-256 主密钥（0600）
├─ secrets/cred/*.bin    DNS 凭据密文（AES-256-GCM，AAD 绑定 ID）
├─ certs/<cert_id>/      各证书 fullchain.pem / privkey.pem
├─ certs-share/          经“文件管理”共享给其它容器的副本（可选开启）
├─ logs/access-*.jsonl   访问日志（按天轮转）
├─ logs/events.jsonl     证书事件 + 操作审计
└─ caddy/                内嵌 Caddy 的 HOME/XDG
```

**备份就备份 `@appdata/fnsite/`。** 只备份密文时请连 `secrets/master.key` 一起备份，否则凭据不可恢复。
`cert-share/` 内是**明文私钥**，仅在你显式开启时存在，请自行控制该目录的访问权限。

## 与 Site Station 的关系

fnSite 的 **fnOS 平台适配层、打包脚本、CI 骨架**派生自 [Site Station](https://github.com/mrxxaxx/sitestation)（Apache-2.0），
证书、存储、站点模型、管理 API 为重写。详见 [`docs/UPSTREAM.md`](docs/UPSTREAM.md)。

差异要点（相对 sitestation v0.1.0）：

| 方面 | sitestation | fnSite |
|---|---|---|
| 证书 SAN | 通配符与裸域可能不同证书 | 一次签发一张证书含全部标识，签发后校验 SAN 并报错 |
| 凭据存储 | 明文 JSON | AES-256-GCM，AAD 绑定，密钥分离 |
| 配置回滚 | 单份 `.bak` 兜底 | 20 份历史快照，UI 一键回滚 |
| 站点 | 单上游 | 多上游 + 健康检查 + 加权轮询、路径分流、IP 白名单 |
| 客户端配网 | 无 | 一键生成 AdGuard rewrite / mihomo 规则片段 |
| DDNS / TCP-UDP 转发 / NTRIP | 无 | 无（有意不做，理由见 `docs/M0-方案设计.md` §6） |

## 从源码构建

```bash
bash scripts/build.sh web                 # 前端 → backend/internal/webui/dist
bash scripts/build.sh backend 0.1.0 amd64 # 交叉编译 Linux amd64
bash scripts/build.sh package 0.1.0 amd64 # 需要 Linux 版 fnpack
```

打 tag（`v*`）时 GitHub Actions 自动产出 `.fpk` 并附 SHA256 到 Release。
**未签名包仅供调试**，正式安装请使用签名包。

## 许可

Apache License 2.0，见 [`LICENSE`](LICENSE)、[`NOTICE`](NOTICE)。
