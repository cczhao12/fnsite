# fnSite · 飞牛 fnOS 的 HTTPS 网关

> 单端口按域名分流，证书全自动，开源可自编译。fnOS 原生应用：无 Docker，常驻进程不以 root 运行。

> **自用说明**：这是本人的自用工具，**不上架任何应用商店或软件仓库**，也不对外发布版本。
> 仓库里的 GitHub Actions 只做「检查 + 编译 x86 版 + 打一个 .fpk artifact」，不创建 Release。
> 因此安装包不签名（`fnpack --nosign`）也没关系——只有自己这台 NAS 会装它。

**状态：已在自己 NAS 上安装运行。** 后端、前端、打包脚本、CI 都在仓库里。
本地端到端验证见 `scripts/smoke.sh`（TLS 反代、SAN 完整性、HSTS、访问日志、快照回滚、UI 资源）。

> **接手这个项目的 Agent 先读 [`docs/HANDOVER.md`](docs/HANDOVER.md)**：硬约束、代码地图、改需求的
> 标准动作、已踩过的坑清单、当前待办，一份文档够上手。

English: fnSite is a native fnOS app that terminates HTTPS on a single port, routes by hostname to services on your NAS or LAN, and manages Let's Encrypt certificates automatically — **wildcard and apex in one certificate**, which is what most Caddy-based tools get wrong. It embeds the Caddy core, runs as a non-root uid, and builds entirely from source.

## 功能

| 模块 | 现在能做什么 |
|---|---|
| 证书 | DNS-01 自动签发（Cloudflare / 阿里云 / 腾讯云），**一条记录 = 一次订单 = 一张证书含全部标识**，签发后比对 SAN，缺一即报错；到期前 30 天自动续期并热加载；导入 PEM（校验配对/覆盖/过期）；内置 CA 自签并可下载根证书；导出需输入证书名二次确认并写审计 |
| 站点 | 域名 → NAS 或局域网服务；每站点独立端口（443 可共享，按 SNI 分流）；证书自动匹配或手动绑定；HTTP→HTTPS 跳转（独立端口）；HSTS；请求体上限；客户端真实 IP 头（XFF / X-Real-IP / 不加）；WebSocket 自动透传或关闭；多上游 + 健康检查 + 加权轮询；路径前缀分流；IP 白/黑名单 |
| 可观测 | 访问日志（域名/状态/耗时/来源 IP，UI 可筛选，列宽可拖、长请求就地展开、一键清空）；证书与操作事件审计（含操作者）；概览页待处理项（缺证书、快到期、签发失败） |
| 安全 | DNS 凭据 AES-256-GCM 加密，AAD 绑定 ID，主密钥与密文分离；管理面只经飞牛统一网关（`app.sock`，仅对端 uid=0）；非管理员只读；配置每次修改前快照，滚动保留 10 份可一键回滚 |
| 配网 | 一键生成 AdGuard Home 重写与 mihomo（DIRECT 规则 + nameserver-policy）片段 |

**有意不做**（理由见 `docs/M0-方案设计.md` §6）：DDNS（用飞牛自带）、TCP/UDP 转发、NTRIP/RTK 直通。

## 三步开始

1. **DNS 凭据**：填入 Cloudflare Token / 阿里云 AK / 腾讯云密钥，保存时会真实写一条 `_fnsite-selftest` TXT 再删掉——能读不代表能写，这一步专门验证写权限。
2. **证书**：填 `example.com` 与 `*.example.com`，一次签发签进同一张证书（SAN 完整）；到期前自动续期。
3. **站点**：填 `域名:443 → http://127.0.0.1:8000`，保存即生效（失败自动回滚并说明原因）。

## 界面

同一套代码两套版式：**≥768px 走桌面表格，≤767px 换成单列卡片**，所以在飞牛 App 里用手机打开不会出现
「整页比屏幕宽、要左右拖着看」的情况。

- **桌面**：内容区跟随窗口（上限 1600px）。飞牛 App 的窗口能到 1500+ 宽，卡在 1080 会两边各留一大片空白。
- **日志表**：列宽可拖——按住表头右边缘拖动，松手记住；双击分隔线或点「恢复默认列宽」复位。
  域名 / 来源 IP / 操作 / 对象放不下时单行省略、悬停看全称；列宽总和超过窗口时表格自己横向滚动，
  不会把「请求」列压成一字一行。
- **长请求 / 长详情**：折成一行（手机两行）带省略号，右侧「展开 / 收起」就地铺开，展开后限宽 760px 折行；
  自动刷新不会把已展开的行收回去。
- **清空日志**：右上角「清空」，点一下变「确认清空」，4 秒内不点自动还原，防手滑。
- **弹窗**：手机上从底部升起，标题吸顶、按钮吸底，高度按 `visualViewport` 实时算——键盘弹出、
  App 工具栏收放都不会把保存按钮顶出屏幕；打开期间锁住背后页面，滑到弹窗尽头不会带动整页弹动。
- **表单**：手机上一行一个字段、控件统一 16px（iOS 聚焦不再自动放大整页），开关是 44×26 的自绘轨道。

改动这些时先看 `docs/HANDOVER.md` §3.2 的「手机端规则」，那里记着几条不能踩回去的原因。

## 数据目录

```
@appdata/fnsite/
├─ state.json            唯一配置来源
├─ snapshots/            每次修改前的快照（滚动保留 10 份）
├─ secrets/master.key    AES-256 主密钥（0600）
├─ secrets/cred/*.bin    DNS 凭据密文
├─ certs/<cert_id>/      fullchain.pem / privkey.pem
├─ logs/access-<date>.jsonl  访问日志（Caddy 按天滚动，单文件 20MB 上限）
├─ logs/events.jsonl     证书事件 + 操作审计
├─ logs/last-config.json 最近一次生效的 Caddy 配置（排障用）
└─ caddy/                内嵌 Caddy 的 HOME/XDG
```

**备份就备份 `@appdata/fnsite/`**；只备份密文时必须连 `secrets/master.key` 一起，否则凭据不可恢复。

若开启「同步到文件管理」，证书会写到 `文件管理 › 应用文件 › fnsite › certs/<域名>/`（私钥 0600，内容是**明文私钥**，请自行控制访问）。

## 构建

只编 x86（amd64）：

```bash
bash scripts/build.sh web                  # 前端 → backend/internal/webui/dist
bash scripts/build.sh backend 0.1.0 amd64  # 交叉编译 Linux 二进制
bash scripts/build.sh package 0.1.0 amd64  # 需要 Linux 版 fnpack
```

推到 main 后，GitHub Actions 的 `build` 工作流会产出 `fnsite-x86` artifact（`.fpk` + SHA256），
从 Actions 页面下载即可；**不会生成 Release**。artifact 名固定 `fnsite-x86`（`.fpk` + `SHA256SUMS.txt`），版本号是 `0.1.<github.run_number>`，保留 7 天后自动过期。

本地开发（不需要 fnOS）：

```bash
cd backend && go build -o ../build/fnsite ./cmd/fnsite
../build/fnsite core  --data ./dev-data &
FNSITE_CORE_ADDR=127.0.0.1:18788 ../build/fnsite admin --data ./dev-data --addr 127.0.0.1:8787
# 打开 http://127.0.0.1:8787
```

`bash scripts/smoke.sh` 会起一套完整环境做端到端验证（自签证书 + HTTPS 反代 + 日志 + 回滚 + UI）。

## 从旧方案迁移（目前走 API）

M4 的「一键迁移助手」（读 sitestation 的 state.json 自动导入）还没做。等价迁移可以直接调管理 API 完成，
顺序是「凭据 → 证书 → 站点」，注意**凭据字段必须放在 `fields` 里**（平铺会被拒绝，这是有意为之）：

```bash
BASE=https://<你的域名>/app/fnsite/api/v1   # 经飞牛网关访问；本地调试用 http://127.0.0.1:8787/api/v1

# 1) DNS 凭据（保存时会真实写一条 selftest TXT 再删掉）
curl -sS -X POST "$BASE/credentials" -H 'Content-Type: application/json' -d '{
  "name": "Cloudflare", "provider": "cloudflare",
  "fields": {"api_token": "cfat_..."}, "domain": "example.com"
}'

# 2) 证书（names 里裸域与泛域名一起给，签成同一张）
curl -sS -X POST "$BASE/certificates" -H 'Content-Type: application/json' -d '{
  "name": "主域", "names": ["example.com","*.example.com"],
  "credential_id": "<上一步返回的 id>", "publish_share": false
}'

# 3) 站点
curl -sS -X POST "$BASE/sites" -H 'Content-Type: application/json' -d '{
  "name": "内网服务", "enabled": true, "host": "vv.example.com", "port": 443,
  "upstreams": [{"url":"http://127.0.0.1:8000","weight":1}],
  "tls": {"mode":"auto","cert_id":""}, "hsts": false
}'
```

## 内部主机名（localhost 等单级名）

UI 里单级主机名站点（`localhost`、`nas`）会显示「系统流量依赖」标识，提示这类站点
承载系统流量（fnOS FN Connect 本地跳按 Host=`localhost` 路由），删除前请三思。

**state.json 异常条目告警**：保存前若发现磁盘上有「内存态与上次写出的状态都不认识」的站点/证书
条目（典型：运行期间 state.json 被改坏、解析失败回退快照后，坏条目会在下次保存时被抹掉），
会写入一条 `state.discard` 事件告警并打印到日志，而不是静默丢弃。

TLS 的 SNI / HTTP 的 Host 匹配是纯字符串比对，与"是不是公网域名"无关。fnOS 的 FN Connect
本地跳 TLS ClientHello 里 SNI 和 Host 都是 `localhost`，所以网关必须能配 host=`localhost`
的站点 + 覆盖 `localhost` 的证书——本应用支持：

- 自签 / 导入证书的 names 可以填单级主机名（`localhost`、`nas`、`my-nas`）；
- 站点 host 可以是单级主机名；
- **ACME（Let's Encrypt）签发保持严格**：单级名签不出来（DNS-01 要求公网域名），
  报错时会提示改用自签。

## 接口约定（容易踩）

- `PUT /api/v1/settings` 是**全量替换**：没传的字段会被写回默认值（`false` / `0` / 空字符串）。
  脚本或 agent 改单个字段时，请先 `GET /api/v1/state` 取完整 `settings`，改完再整体 PUT。
- DNS 凭据字段必须放在 `fields` 对象里（`{"provider":"cloudflare","fields":{"api_token":"…"}}`），
  平铺会返回 `unknown field` 错误——这是有意为之：静默丢凭据比报错伤人。
- 凭据的「测试」只在显式给了测试域名时才真的执行；没给就只是保存，并标为「未测试」而不是「失败」。
- `POST /api/v1/logs/clear` 清日志，body `{"kind":"access"|"events"|"all"}`。**只截断文件、不删除**：
  Caddy 的 writer 一直握着 `access*.jsonl` 的句柄在追加，删掉文件后它会继续往已经 unlink 的 inode 里写，
  界面上会变成「点了清空、刷新还是空、文件却越写越大」。清空动作本身写一条 `logs.clear` 审计。

## 给本机 Agent 的写接口（可选，默认关闭）

设置页 →「本机 agent 接口」→ 启用 → 生成 token（**只显示一次**）。它额外监听 `127.0.0.1:18790`，
与飞牛网关无关，供 NAS 上的脚本/Agent 直接调。

```bash
TOKEN=fns_xxx
BASE=http://127.0.0.1:18790/api/v1

# 幂等 upsert：有则改、无则建（返回 created true/false）
curl -sS -X PUT "$BASE/sites/by-host/vv.example.com" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"内网服务","enabled":true,"host":"vv.example.com","port":443,
       "upstreams":[{"url":"http://127.0.0.1:8000","weight":1}]}'

# 先自检：只校验 + 返回会生成的 Caddy 配置，不落盘不重载
curl -sS -X PUT "$BASE/sites/by-host/vv.example.com?dry_run=1" ...同上...
```

**边界（有意为之）**：

| 允许 | 禁止/限制 |
|---|---|
| 站点、证书（签发/重试/删除）、凭据、快照回滚、日志、设置 | **导出证书私钥**（403） |
| 读状态（凭据只回掩码） | 读凭据明文（任何接口都不返回） |
| — | 证书申请每小时上限（默认 5，可在设置改；`-1` 不限） |

每次操作以 `actor=agent:<X-Agent-Name>` 写入审计日志；token 存加密库，随时可在 UI 重置（旧值立即失效）。
监听失败（端口被占）会在设置页显示原因，不影响应用其余功能。

## 架构

```
浏览器 ─→ fnOS 网关(nginx → trim_http_cgi, uid 0) ─unix app.sock(0666, 校验 SO_PEERCRED)─→ fnsite admin
                                                                                            │ core.sock(0600)
内网设备 ─https://域名:443─────────────→ fnsite core（内嵌 Caddy，非 root，仅 net_bind_service）←┘
                                              │ proxy_pass
                                              ▼
                                    127.0.0.1:8000 / 192.168.6.x:端口
```

- **admin**：管理 API、ACME（acmez + libdns）、状态与密钥；不监听任何对外端口。
- **core**：只做 TLS 终止与转发，不持有任何秘密（除证书私钥）；配置由 admin 生成后经 `core.sock` 下发，`caddy.Load` 失败自动回滚。

## 与 Site Station 的关系

fnOS 平台适配层、打包脚本、CI 骨架派生自 [Site Station](https://github.com/mrxxaxx/sitestation)（Apache-2.0），
证书、存储、站点模型、管理 API、前端为重写。溯源与逐文件边界见 [`docs/UPSTREAM.md`](docs/UPSTREAM.md)。

| 方面 | Site Station v0.1.0 | fnSite |
|---|---|---|
| 证书 SAN | 通配符与裸域可能落成两张证书 | 一次订单一张证书含全部标识，签发后校验，缺一即失败 |
| 凭据存储 | 明文 JSON | AES-256-GCM，AAD 绑定，密钥分离 |
| 配置回滚 | 单份 `.bak` 兜底 | 10 份滚动快照，UI 一键回滚 |
| 站点 | 单上游 | 多上游 + 健康检查 + 负载均衡、路径分流、IP 白名单、独立跳转端口 |
| 客户端配网 | 无 | 生成 AGH / mihomo 片段 |

（本项目为自用，仓库不发布版本、不提交应用商店；上面的对照只是记录设计差异。）

## 快照与回滚

每次**影响生成配置**的修改前存一份 `state.json` 快照（站点/证书/设置变动；`last_test` 这类运行时字段不留档）。
滚动保留**最近 10 份**，超出按时间从旧到新裁剪；内容与当前状态语义相同（只差 `updated_at`）时不重复存。
UI「设置 → 历史版本」可一键回滚到任意一份。

## 进程模型与自愈

> 写配置走「`core.sock` → `caddy.Load()`」热加载，**不会重启进程**：
> `scripts/stress-test.sh` 连续 12 次写操作后断言 PID 集合不变、日志无「已启动」新增、快照一次一条。

`fnsite run` 一个进程里同时承载**管理面**与**监督逻辑**，只把 `core`（转发）拆成子进程：
core 异常退出会自动重启（退避 1s→60s）；core 还会盯着父进程——**被强杀（OOM / 平台 kill -9）时，
core 会在 2 秒内自行退出**，不会留下占着端口的孤儿。
两个进程的常驻内存约 70–80MB（早期三进程版本是 ~114MB）。`scripts/lifecycle-test.sh` 覆盖了「正常停止 / 强杀 / 重复启动 / 反复启停」
四种场景，并在 CI 里跑。

## 已知限制

- 只编译 **x86（amd64）**；arm64 不构建（自用机器是 x86）。
- 安装包未签名（`fnpack --nosign`）。自用装自己的机器没问题；若哪天想上架，需要在 `developer.fnnas.com` 申请开发者证书并设置 `FNPACK_KEY` / `FNPACK_CERT`（打包脚本已支持，`build.sh` 会自动改用签名）。
- 通知渠道支持 Webhook / Bark / Telegram；飞牛系统通知的开放 API 尚未确认，暂未接入。
- 手机端版式只在 Chromium 内核下逐项量过；本机装不上 Playwright 的 WebKit，iOS 内嵌 webview（飞牛 App）
  的实际观感需要实机确认——改手机端样式时请按「先量 Chromium、再等实机反馈」的流程走。
- 日志列宽记在浏览器 `localStorage`，换浏览器或清缓存会回到默认值；它只是显示偏好，不进 `state.json`。
- 证书绑定（手动指定）要求同一 `域名:端口` 只有一张证书——这是 Caddy 全局证书池的现实约束，UI 会阻止冲突。

## 许可

Apache License 2.0，见 [`LICENSE`](LICENSE)、[`NOTICE`](NOTICE)。
