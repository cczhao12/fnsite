# fnSite 交接书

> 给接手这个项目的 Agent：这份文档读完就能上手改。
> **第 1 节是用户的硬约束（最不能违反）**，第 7 节是改代码的标准动作，第 8 节是别踩回去的 26 个坑。
> 最后更新：2026-12-12 · 描述的是当时仓库 `main` 的状态；若与最新代码有出入，以代码为准并顺手更新本文。

---

## 0. 三十秒速览

| 项 | 值 |
|---|---|
| 是什么 | fnOS 上的 HTTPS 网关：域名反代 + 证书自动签发（DNS-01）+ 配置快照回滚，内嵌 Vue3 管理 UI |
| 谁用 | 楠哥，**个人自用**，不上架任何商店、不对外发布 |
| 仓库 | `github.com/cczhao12/fnsite`，远端 main `461ef79` |
| 现场 | NAS `F1`：程序 `/vol1/@appcenter/fnsite`，数据 `/vol1/@appdata/fnsite`，运行用户 uid 938 `fnsite` |
| 版本 | `0.1.<GitHub run_number>`，每次推 main 递增；用户最近实测 0.1.14，之后还有修复版，**以 Actions 产物 `fnsite_0.1.N_x86.fpk` 为准** |
| 进程 | 2 个：`fnsite run`（管理面 + supervisor）+ `fnsite core`（内嵌 Caddy），常驻约 78MB |
| 架构一句话 | Vue SPA →（网关注入身份头）→ admin API → `core.sock` → core → `caddy.Load()` |
| 一条命令验收 | `bash scripts/smoke.sh` —— 全绿才算没改坏 |

---

## 1. 用户的硬约束（先看这节）

### 1.1 产品约束

- **自用，不上架**。不创建 GitHub Release（只有 Actions artifact，保留 7 天）；README 首屏已写明。
- **只编 x86（amd64）**。arm64 不构建、不验证。
- **安装包未签名**（`fnpack --nosign`）是可接受状态。不要为了"签名"去申请开发者证书。
- **不做 M4「一键迁移助手」**。用户已从 sitestation 迁完，明确说迁移先不考虑。
- **18790 那个 agent 口默认关闭**。它是给用户 NAS 上脚本/Agent 用的，不是给外部用的。

### 1.2 工程约束

- **不要过度设计**。一个字段 / 一个端点能解决的，不要引新表、新进程、新框架、新依赖。
- **依赖安装先征得同意**，统一装 `D:\devenv`：
  - Go：`D:\devenv\tools\go`、`GOPATH=D:\devenv\cache\go`
  - Python：`D:\devenv\tools\python311`、pip 缓存 `D:\devenv\cache\pip`、镜像阿里云
  - npm 缓存 `D:\devenv\cache\npm`、镜像 npmmirror
  - **不要**装进 WorkBuddy 隔离环境或 C 盘。
- **凭据不进仓库/文档/记忆**：GitHub PAT、Cloudflare Token 只在会话里用，用完提醒用户轮换。
- **不远程操作 NAS 进程**：改完推代码 → CI 出包 → 用户自己在应用中心装。你没有他的设备权限，也不该有。
- **"完成"的定义**：`gofmt` 干净 + `go vet` 通过 + 单测全绿 + `scripts/smoke.sh` 全绿 + CI 绿。少一项都不算。

### 1.3 协作约束（都是用户明确表态过的）

| 规则 | 说明 / 反面案例 |
|---|---|
| **不要每做一步就汇报** | 他说过"一路做到底"。批量做完给一次结论，过程用工具输出自证。 |
| **动 UI 行为 / 删除 / 权限 / 保护类改动，先问一句** | 反面案例：把审计报告的建议"确认提示或禁用"直接实现成「禁止删除」，用户当场问"这什么受保护？" |
| **第三方报告 ≠ 需求** | 报告是输入，取舍要确认。别自己挑最严格的那个选项。 |
| **失败如实说** | 工具失败说明失败点 + 替代路径，不要假装成功。 |
| **文档同步** | 每次改动同步 README / CHANGELOG / docs，并在 `.workbuddy/memory/` 记一笔。 |
| **事实纪律** | 验证过再说；推断标 `[推断]`；不知道就说不知道。 |

---

## 2. 现场环境

### 2.1 NAS 部署

| 项 | 值 |
|---|---|
| 机型 | 飞牛 `F1`，fnOS `1.2.1102`（manifest `os_min_version = 1.2.0401`） |
| 程序目录 | `/vol1/@appcenter/fnsite/`（`bin/fnsite`、`app.sock`、`cmd/`） |
| 数据目录 | `/vol1/@appdata/fnsite/`（state/快照/证书/密钥/日志） |
| 运行用户 | uid **938** `fnsite`（非 root） |
| 管理入口 | 飞牛桌面「HTTPS 网关」→ 网关前缀 `/app/fnsite/` |
| 管理 socket | `app.sock`，只接受统一网关（`trim_http_cgi`，uid 0）连接 |
| 转发进程 | `core`，非 root，绑定站点端口（通常 443） |
| 现状 | vv.cczhao12.cc.cd:443 → Vaultwarden，生产在跑；localhost 站点（FN Connect 本地跳）也在用 |

**启动/停止脚本 `fpk/cmd/main` 的三个关键点**（改动前务必理解）：

```bash
pids()      # 只匹配监督进程：pgrep -f "^${BIN}( run)?$"
all_pids()  # 匹配三类：run | core | admin  ← stop 必须按这个集合杀
# stop: TERM 整组 → 等 10 秒 → KILL → 再确认（有残留写日志）
# start: 先清理「没有 run 但有 core/admin」的孤儿，再启动
```

### 2.2 数据目录布局

```
@appdata/fnsite/
├─ state.json            唯一配置来源（声明式）
├─ snapshots/            每次修改前的快照（滚动 10 份，语义去重）
├─ secrets/master.key    AES-256 主密钥（0600）
├─ secrets/cred/*.bin    DNS 凭据密文（AAD 绑凭据 ID）
├─ secrets/agent-token   agent 通道 token 密文（开启过才有）
├─ certs/<cert_id>/      fullchain.pem / privkey.pem
├─ logs/access.jsonl     访问日志（Caddy 滚动，20MB × 8）
├─ logs/events.jsonl     证书事件 + 操作审计
├─ logs/last-config.json 最近一次生效的 Caddy 配置（排障用）
├─ caddy/                内嵌 Caddy 的 HOME/XDG
├─ core.sock             admin ↔ core 命令通道（0600，同 uid）
└─ run.lock              单实例锁（内容为监督进程 pid）
```

备份就备份 `@appdata/fnsite/`；只备份密文时必须连 `secrets/master.key` 一起，否则凭据不可恢复。

### 2.3 认证链路（别绕过去）

```
浏览器 → nginx(www-data) → trim_http_cgi(root) → app.sock(unix)
                                  ↑ 注入并覆盖 X-Trim-Userid / Username / Isadmin
```

- `platform/fnos.Identify()`：缺 `X-Trim-*` 头 → 拒绝（"未经飞牛统一网关"）。
- `platform/fnos/peer.go`：只接受 uid==0 的对端（网关），其它 uid 直接断开。
- 非管理员只能读（`Isadmin != true` 的写请求返回 403「只能查看」）。
- 本机 agent 通道是**第三条路**：`127.0.0.1:<agent_port>` + Bearer token，默认关闭，见 §4.4。

---

## 3. 代码地图

### 3.1 后端（`backend/`）

| 包 | 职责 | 改动时注意 |
|---|---|---|
| `internal/model` | `State` 结构、`Normalize`（补默认值）、`Validate`、`IsInternalHost`、`ValidateName`/`ValidateHostname`、`Covers` | 改字段必同步 Normalize + Validate + 前端；校验规则一处改，全部入口生效 |
| `internal/store` | state.json 原子读写、快照（10 份 / 语义去重 / `SaveQuiet` / `RollbackLast`）、`discardedEntries` 告警、`CertFiles` | 快照别退回 sha 比对（`updated_at` 每次都变）；`last_test` 不参与比较 |
| `internal/secret` | AES-256-GCM，AAD 绑 ID，密文与 master.key 分离 | 任何新秘密都走这里，别自己写文件 |
| `internal/acme` | acmez 签发（多标识一张证书）、SAN 校验、自签内置 CA、导入三重校验、凭据连通性测试、区域探测、续期 | **不要用 certmagic**（一名字一张证书）；清理按 token 记账 |
| `internal/dnscheck` | TXT 传播检查（只问权威服务器，绕开递归否定缓存） | Changed for fnSite，导出 `WaitForTXT` |
| `internal/caddycfg` | **state → Caddy JSON 纯函数**（端口分组/按 Host 分流/跳转/HSTS/body/真实 IP/多上游+健康检查/LB/路径/ACL/WS/证书池收敛/403 兜底） | 这是最容易"生成错就全站挂"的一层：只有纯函数 + 单测，不要塞 IO |
| `internal/engine` | 内嵌 Caddy，`Apply` 串行化 | 只 import 必要模块（见 §8 第 6/7 条） |
| `internal/core` | 数据面：内嵌 Caddy + `core.sock`（`reload` / `status`），落 `last-config.json` | 写配置**不重启进程**；启动 bind 失败要指名占用者 |
| `internal/admin` | 管理 API、网关鉴权、`mutate` 写路径、异步签发/续期、通知、日志、快照、agent 通道 | 所有写操作必须经 `mutate`，别绕过它直接 Save |
| `internal/platform/fnos` | 网关鉴权 + peer uid 校验 | 不要放宽"缺头即拒绝" |
| `internal/platform/dev` | 本机调试平台（**零鉴权**） | 必须显式 `--addr` 或 `FNSITE_DEV=1` 才允许，防止误用 |
| `internal/netinfo` | 端口探测 + `/proc` 反查占用者 | 通知文案里要用它给出 "被 nginx(pid) 占用" |
| `internal/procguard` | 子进程盯父进程（2s 轮询 `getppid`） | 不要改用 `PR_SET_PDEATHSIG`（见 §8 第 11 条） |
| `internal/runlock` | flock 单实例锁 | 非 Unix 是空实现，本地调试正常 |
| `internal/webui` | `go:embed all:dist` 内嵌前端 | `dist/.gitkeep` 必须留着 |
| `cmd/fnsite` | `run` / `admin` / `core` / `version` / `doctor` | `run` 内含管理面 + supervisor，只把 core 拆子进程 |

### 3.2 前端（`frontend/`）

- Vue3 + Vite + TypeScript，**没有 UI 框架**（不要引入 Element/Ant，保持轻量）。
- `src/api.ts`：`fetch` 封装，base 为空（靠网关前缀与相对路径）。
- `src/views/`：`Overview` `Sites` `Certs` `Logs` `Settings`。
- `src/components/`：`Modal` `Field` `Toggle`。
- 主题：CSS 变量 + `prefers-color-scheme`；移动端底部导航。
- **手机端（≤767px）另有一套规则**，动前端时别踩回去：
  - 表格一律加 `class="tbl-cards"`（标签竖排）或 `class="tbl-log"`（日志小卡）。裸 `<table>`
    在 390 宽会把整页撑到 456 / 746 宽——`<meta viewport>` 一撑宽，用户看到的就是"界面错位、
    左右拖着看"。新增表格必须选一种，`td` 上写 `data-label="列名"`。
  - 弹窗高度认 `--appvh`（`src/viewport.ts` 从 `visualViewport` 写进 `:root`），不认 `vh/dvh`；
    标题吸顶、`.modal-foot` 吸底，中间是 `.modal` 自己的滚动区。
  - 弹窗打开期间 `body.page-locked`（`position: fixed` + 记滚动位置），`Modal.vue` 挂载/卸载时
    自动加减；桌面宽度不锁。
  - 表单控件在手机宽度下统一 16px——低于 16px 时 iOS 聚焦会自动放大整页。
  - `.grid` 在手机上强制单列（`grid-template-columns: 1fr`）。自动列会让同一行的两个输入框
    因为标签换行而一高一低、宽窄不一，看着像"没对齐"。
  - 开关 `.switch` 必须写 `min-height: 0`：手机段有 `button { min-height: 36px }`，
    不加就会把 26px 的轨道拉到 36px，圆点贴顶、下沿空一截，看着很怪。
    说明文字 + 开关的行用 `.toggle-row`（不换行，开关贴右、文字自己折行）。
  - 长 URL / 代码块要有 `overflow-wrap: anywhere`（`.pre` 已加），否则一个 curl 示例就能把页面撑宽。
  - 电脑端日志表用 `table-layout: fixed` + 固定列宽（见 `style.css` 的 `@media (min-width: 768px)`）；
    `td { overflow-wrap: anywhere }` 是兜底——去掉它，一条 `?access_token=...` 的 URI 能把整张表撑出卡片。
    给固定列写 `white-space: nowrap` 时必须给足宽度，否则日期会压到下一列上。
  - 长内容不要直接铺开：用 `.req` 单元格模式（`<td class="req">` 里包 `.req-text` + `.req-toggle`），
    折叠态一行省略号（手机两行 clamp），点「展开」看全文。逻辑在 `Logs.vue` 的 `openRows`，
    按行号记状态，自动刷新不会丢。新表格要折叠就照抄这套 class，别再自己写一套 clamp。
  - `.app` 的 `max-width` 是 1600：飞牛 App 的窗口能到 1500+ 宽，压到 1080 会两边各留一大片空白。
  - **`<td>` 不要改 `display`**：`display:flex` 会让单元格退出表格布局，浏览器补一层匿名单元格，
    边框与相邻列全错位。要横排就在 td 里再套一层 `.req-row`（日志的请求列就是这么做的）。
  - 日志的「耗时」列分两种语义：`status=101` 是 WebSocket 升级成功，Caddy 在**连接断开时**才落日志，
    `duration_ms` 是整条连接的存活时长（实测 826s 级），所以 101 行渲染成 `13m46s` + 灰色「连接」小标
    （`Logs.vue` 的 `isWS` / `fmtLifetime` / `fmtDuration`），状态列显绿色「WebSocket」徽标；
    其余行仍是 `XXX ms`。**只改渲染**——`duration_ms` 原值、筛选、排序、自动刷新都别动。
    新加耗时相关展示时先想清楚「这条是不是长连接」，别再出现 `826353 ms` 这种误导。
  - 日志表的列宽可拖（`Logs.vue` 的 `cols` + `<colgroup>`，0 表示吃剩余宽度），存在
    `localStorage['fnsite.logs.cols']`，双击分隔线或点「恢复默认列宽」重置。拖宽后表格允许
    比容器宽，由 `.tbl-wrap { overflow-x: auto }` 横向滚动——别再写「等比压扁」那套，
    压到 120px 的请求列会让表头和徽章叠在一起。手机端 colgroup 不生效（`min-width: 0 !important`）。
- `vite.config.ts` 的 `base: './'` 不能改（网关挂在 `/app/fnsite/` 下）。

### 3.3 打包与脚本

| 文件 | 作用 |
|---|---|
| `fpk/manifest` | `appname=fnsite`、`platform=x86`、`display_name=HTTPS 网关`、`ctl_stop=true` |
| `fpk/cmd/main` | 启停脚本（见 §2.1） |
| `fpk/app/ui/config` | `gatewayPrefix=/app/fnsite`、`gatewaySocket=app.sock` |
| `scripts/build.sh` | `web` / `backend <ver> <arch>` / `package <ver> <arch>` / `all`；自动注入 version/buildTime/commit/channel；有 `FNPACK_KEY+CERT` 则签名，否则 `--nosign` |
| `scripts/smoke.sh` | 端到端：自签 → 站点 → HTTPS 反代 → HSTS → 日志 → 快照回滚 → 凭据校验 → agent 通道 → localhost → 同端口双站点 → 真冲突 → UI 资源 |
| `scripts/stress-test.sh` | 12 次写操作后断言：**PID 集合不变**、无重启日志、快照正好 10 份 |
| `scripts/lifecycle-test.sh` | TERM 停止 / `kill -9` 强杀后 core 自退 / 第二个 run 被锁挡 / 反复启停 3 轮 |
| `.github/workflows/build.yml` | 唯一工作流：check（gofmt/vet/单测/vue-tsc）→ package（amd64 + .fpk + SHA256）→ 上面两个测试 → artifact `fnsite-x86`（7 天），**不建 Release** |

---

## 4. 一次改动怎么生效（必须理解）

### 4.1 写路径（这是全系统最关键的 20 行）

```
HTTP 请求 → handleXxx → s.mutate(actor, note, fn)
                              ├─ s.mu.Lock()                 串行化，防并发写坏 state
                              ├─ Store.Load()                 读当前状态
                              ├─ fn(st)                       在内存态上改（校验失败即返回，不落盘）
                              ├─ Store.Save()                 原子写 + 快照（语义有变才留）
                              ├─ Core.Reload()                core.sock 发 {"cmd":"reload"}
                              │    └─ core 进程内 caddy.Load(newConfig)
                              └─ 失败 → Store.RollbackLast() → 再 Reload 旧配置 → 报错给用户
```

**要点**：

- 写配置**不 fork、不 restart 进程**。`scripts/stress-test.sh` 就是守护这一点（PID 不变）。
- 配置生成错 → `caddy.Load` 拒绝 → 自动回滚 + 中文错误。不要绕过 `mutate` 直接 `Store.Save`，那会失去回滚。
- 只改运行时字段（`last_test`、进度）用 `mutateQuiet`（不建快照）。
- 自己写 state 的脚本要记住：`PUT /settings` 是**全量替换**（未传字段回默认值）。

### 4.2 读路径

`GET /api/v1/state` 返回整个 state（含 settings/sites/certificates/credentials，**凭据只回掩码**）。

### 4.3 dry-run（给 agent 自检用）

`POST/PUT /sites`、`PUT /sites/by-host/{host}` 支持 `?dry_run=1`：只在状态副本上跑
`Normalize → Validate → caddycfg.Build`，返回生成的 Caddy 配置，**不落盘、不重载**。
注意：它不验证 Caddy 真能加载（那由 `mutate` 的回滚兜底）。

### 4.4 本机 agent 通道

| 项 | 值 |
|---|---|
| 监听 | `127.0.0.1:<settings.agent_port>`（默认 18790），**默认关闭** |
| 鉴权 | `Authorization: Bearer fns_…`；token AES 加密存 `secrets/agent-token`，constant-time 比较，UI 可轮换 |
| 权限 | 同管理员，但**禁止导出私钥**（403）；证书申请按小时限流（默认 5，可调） |
| 审计 | `actor=agent:<X-Agent-Name>` |
| 幂等 | `PUT /api/v1/sites/by-host/{host}`（有则改、无则建，返回 `created`） |

### 4.5 完整 API 路由

```
GET  /ping /overview /state /providers /sites /credentials /certificates
     /snapshots /logs/access /logs/events /agent /clientconfig /selfca.pem
POST /sites  /sites/{id}/toggle  /sites/{id}/probe
PUT  /sites/{id}  /sites/by-host/{host}  /settings
DEL  /sites/{id}  /credentials/{id}  /certificates/{id}
POST /credentials  /credentials/{id}/test  /certificates  /certificates/import
     /certificates/selfsigned  /certificates/{id}/retry  /snapshots/{id}/restore
     /agent/rotate
POST /logs/clear                    （body {"kind":"access"|"events"|"all"}，写审计 logs.clear）
GET  /certificates/{id}/export       （需 confirm=证书名，写审计，agent 禁止）
```

清空日志**只截断不删除**：Caddy 的 file writer 一直握着 `access*.jsonl` 的 fd 在追加，
删文件后它会继续往已 unlink 的 inode 里写，界面上就会出现「点了清空、刷新还是空的、但日志文件
越写越大」的假象。`os.Truncate(p, 0)` 之后 O_APPEND 从头写，新记录正常可见。

---

## 5. 数据模型速查

### 5.1 Site

| 字段 | 含义 | 约束 / 默认 |
|---|---|---|
| `host` | 匹配域名 | `ValidateHostname`：允许单级名（`localhost`）；不允许空白/`/`/`:`/非法字符 |
| `port` | HTTPS 监听端口 | 1–65535；**同 host + 同 port 才冲突**（同端口不同 host 是正常配置） |
| `http_port` | HTTP 跳转端口 | `0 = 不跳转`；>0 时 308 到 `https://host[:port]{uri}` |
| `upstreams[]` | `{url, weight}` | 协议写在 URL scheme 里（无独立 `proto` 字段）；https 上游自动加 `transport.tls` |
| `lb` | 负载均衡 | 默认 `round_robin` |
| `health` | `{path, interval, timeout, expect}` | 可选；有则开主动健康检查 |
| `tls` | `{mode: auto / pinned, cert_id}` | auto = 按 `Covers(host)` 自动挑证书；pinned 必须存在且覆盖 |
| `hsts` / `hsts_max_age` / `hsts_subdomains` | HSTS | 默认 31536000，只有 tls 可用时生效 |
| `body_limit_mb` | 请求体上限 | 默认 10 |
| `client_ip_header` | 真实 IP 头 | `none` / `X-Forwarded-For` / `X-Real-IP` |
| `ws` | WebSocket | `auto`（透传）/ `off` |
| `routes[]` | 路径前缀分流 | 以 `/` 开头，`/a` 精确前缀、`/a/*` 通配 |
| `acl` | `{mode: allow / deny, cidrs[]}` | CIDR 必须合法 |
| `rate_limit` | `{rps, burst}` | 可选；0 表示不限 |
| `enabled` | 是否生效 | 停用不占端口、不出配置 |

### 5.2 Certificate

| 字段 | 说明 |
|---|---|
| `source` | `acme`（DNS-01）/ `self`（内置 CA 自签）/ `import`（上传 PEM） |
| `names` | 一张证书的全部标识（裸域 + 泛域名一起给，签进同一张） |
| `credential_id` | ACME 必填；自签/导入忽略 |
| `status` | `pending` / `ready` / `failed`；`renewDue` 跳过 pending，启动时 `resumePending` 兜底 |
| `san_actual` / `san_ok` | 签发后比对：实际 SAN 与申请列表不一致 → 失败（不静默降级） |
| `not_before` / `not_after` | 到期前 `renew_days`（默认 30）自动续期 |

校验分流：`source == acme` 用 `ValidateName`（**必须至少两级**）；`self`/`import` 用 `ValidateHostname`（允许单级）。

### 5.3 其他

- **Credential**：`provider` ∈ `cloudflare | aliyun | tencentcloud`；`last_test` 为 `null` 表示"未测试"（不是失败）。
- **Settings**：`acme_email`、`acme_staging`、`renew_days`(7–60)、`log_keep_days`(1–365)、`publish_share`、
  `agent_api`、`agent_port`、`agent_issue_per_hour`、`notify{webhook, bark, telegram, on_renew, on_fail}`。
- **Normalize 默认值**：`ws=auto`、`lb=round_robin`、`body_limit_mb=10`、`hsts_max_age=31536000`、
  `log_keep_days=14`、`renew_days=30`、`agent_port=18790`、`agent_issue_per_hour=5`。

### 5.4 状态契约

- `state.json` 是唯一真理；UI、API、agent 通道都改它。
- 每次语义变化留一份快照，**滚动 10 份**；语义相同（只差 `updated_at` / `last_test`）不留。
- 保存前若发现"磁盘上有、内存态和上次写出都没有"的条目将被抹掉 → 写 `state.discard` 事件告警（不静默）。

---

## 6. 本地开发与验证

### 6.1 环境（Windows + Git Bash）

```bash
export PATH="/d/devenv/tools/go/bin:$PATH"
export GOPATH="D:/devenv/cache/go"
export GOMODCACHE="D:/devenv/cache/go/pkg/mod"
export GOCACHE="D:/devenv/cache/go/build"
export GOPROXY="https://goproxy.cn,direct"
export npm_config_registry=https://registry.npmmirror.com

# GitHub 推送：环境变量里的 http_proxy 端口会变（不可靠），固定用本机 mihomo：
env -u http_proxy -u https_proxy git -c http.proxy=http://127.0.0.1:7890 push <url> ...
```

- Go 1.27.1 / Node 22 已就位；`go.mod` 是 `go 1.27`。
- 第一次构建前端需要 `cd frontend && npm ci`（`node_modules` 已被清理，属过程文件）。
- 本地 curl 测试**必须加 `--noproxy '*'`**，否则会被系统代理 CONNECT 成 502（踩过）。

### 6.2 构建与运行

```bash
# 后端（本机 Windows）
cd backend && go build -o ../build/fnsite.exe ./cmd/fnsite && ../build/fnsite.exe version

# 本机跑一整套（不需要 fnOS）
FNSITE_CORE_ADDR=127.0.0.1:18788 ./build/fnsite.exe core --data ./dev-data &
./build/fnsite.exe admin --data ./dev-data --addr 127.0.0.1:8787
# 打开 http://127.0.0.1:8787

# 出包（只需 Linux 版 fnpack）
bash scripts/build.sh web
bash scripts/build.sh backend 0.1.0 amd64
bash scripts/build.sh package 0.1.0 amd64     # 无 FNPACK_KEY/CERT 时自动 --nosign
```

`run` 也可以带 `--data` / `--addr`（本地/CI 用）；生产从 `TRIM_PKGVAR` 取数据目录。

### 6.3 测试纪律（改完必跑）

```bash
cd backend && gofmt -l . && go vet ./... && go test ./...
cd frontend && npm run check          # vue-tsc，CI 会跑；npm run build 不做类型检查
bash scripts/smoke.sh                 # 端到端，全绿才算没改坏
bash scripts/stress-test.sh build/bin/fnsite-linux-amd64   # 需要 Linux 二进制
bash scripts/lifecycle-test.sh build/bin/fnsite-linux-amd64
```

三个脚本各自守护什么：

| 脚本 | 守护的行为 |
|---|---|
| `smoke.sh` | 证书签发/绑定、HTTPS 反代、HSTS、访问日志、快照回滚、凭据校验、agent 通道、单级主机名、同端口多站点、真冲突拦截、UI 资源 |
| `stress-test.sh` | 写配置是热加载：PID 不变、无重启日志、快照一次一条且滚动 10 |
| `lifecycle-test.sh` | 停止杀整组、强杀后 core 自退、重复启动被锁挡、反复启停不累积 |

### 6.4 CI 与版本

- 只有一个工作流 `.github/workflows/build.yml`：`check` → `package`（amd64）→ 两个脚本测试 → artifact。
- 版本号 = `0.1.${{ github.run_number }}`；ldflags 注入 `version / buildTime / commit / channel`。
- 工作区有未提交改动时 commit 会带 `-dirty` 后缀（看到 `-dirty` 说明包不是干净构建）。
- **不建 Release**；产物在 Actions → 对应 run → Artifacts → `fnsite-x86`（7 天过期）。

### 6.5 推送

- PAT 向用户要（**不要写进任何文件**）；推送走 `http://127.0.0.1:7890`。
- 本机 Git Credential Manager 已存有 `cczhao12` 的凭据：**用普通 URL 推送**（`https://github.com/cczhao12/fnsite.git`），
  让助手自动提供，别把 token 拼进地址。聊天里给过的 PAT 可能已过期（实测 401 Bad credentials），
  遇到认证失败先去 GCM 里取，或向用户要新的。
- 如果远端历史与本地分叉（历史上用过 commit-tree 推送，远端 commit 与本地 hash 不同）：
  用 `git commit-tree <本地树> -p FETCH_HEAD` 生成新提交再推，能把"内容"推上去而不改远端历史。
  先 `git fetch` 确认 `FETCH_HEAD`，再用 `git rev-parse HEAD^{tree}` 取树。

---

## 7. 改需求的标准动作

### A. 给站点加一个字段（最常见）

1. `model.Site` 加字段（json tag 用小写下划线）。
2. `Normalize` 补默认值；`Validate` 加范围/取值校验（错误信息写中文人话）。
3. `caddycfg.Build` 里生成对应 Caddy 配置（`siteRoute` / `responseHeaders` / `server` 层）。
4. `caddycfg_test.go` 断言生成的 JSON（用 `dig` 取路径，别只断言字符串包含）。
5. 前端 `Sites.vue` 的表单 + 列表展示（`form` 初值也要加，否则编辑会把字段清零）。
6. 单测：model 校验边界 + admin 400 用例（非法值）。
7. `smoke.sh` 加一条端到端断言（创建 → 验证行为）。
8. README 字段表 / CHANGELOG 同步。
9. `gofmt` / `vet` / `go test` / `npm run check` / `smoke` 全绿 → 推 → 等 CI 绿。

### B. 改校验规则

- 只改 `model`，所有入口（UI / API / agent）自动生效。
- 先确认"这是用户要的吗"：放宽校验（如 localhost）通常没问题，收紧/保护类先问。
- 补边界测试；smoke 里加一条"该被拒的确实被拒"。

### C. 改 Caddy 行为

- 只改 `internal/caddycfg`（纯函数）+ 单测；**不要碰 core**。
- 单测跑 `go test ./internal/caddycfg`；若要真验，跑 smoke（它会实际起 core）。
- 新增 handler 模块时记得在 `internal/engine` 里 `import _`，否则配置被拒。

### D. 加 API 端点

- `admin/server.go` 的 `routes()` 注册（Go 1.22 风格 `"METHOD /path/{param}"`）。
- handler 里：严格读 body（`readJSON` 已 `DisallowUnknownFields`）、`mutate` 写、`events.Add` 审计。
- agent 通道共用同一套 handler，注意权限边界（导出私钥那种要显式禁）。

### E. 前端改动

- 改完 `npm run check`（vue-tsc），再 `npm run build`，然后 `bash scripts/build.sh web` 拷进 `webui/dist`。
- `dist` 目录必须保留 `.gitkeep`（`go:embed all:dist` 要求非空）。
- 不要在 `Sites.vue` 里用 `isInternal` 这类前端判定做"禁止"类业务逻辑——后端才是权威。

### F. 依赖

- Go：加 `go.mod` 依赖前先问；`GOPROXY=goproxy.cn`，然后 `go mod tidy`。
- npm：`npm ci`（有 lockfile）；不要随意升级主版本。
- 禁止引入前端 UI 框架 / 状态管理库（项目刻意保持无框架）。

---

## 8. 不可回归的 26 个坑（都真实踩过）

| # | 现象 | 根因 | 现在的做法 | 守护 |
|---|---|---|---|---|
| 1 | 裸域没进 SAN | certmagic 是"一名字一张证书" | acmez `ObtainCertificateForSANs`，一次订单一张证书，签发后校验 SAN | `acme_test.go` + 真实签发 |
| 2 | `expected 1 zone, got 0` | 区域探测把权威区段 SOA 当命中 | 只认 Answer 段，且 SOA owner == 被问名字 | 单测 + 生产实测 |
| 3 | 域名下残留 `_acme-challenge` TXT | 裸域与泛域记录同名，按域名记账互相覆盖 | 按 `challenge.Token` 记账；清理用 `WithoutCancel` + 30s 超时 | `solver_test.go`（双清理/已取消 ctx/幂等） |
| 4 | 凭据测试报"找不到区域"，签发却正常 | 只问公共 DNS；NAS 把 53 劫持到 AdGuard | `Resolvers()` = 配置 + `/etc/resolv.conf` + 公共；错误里带每个解析器的失败原因 | `validate_test.go` + 现场验证 |
| 5 | 签发被杀后证书永久 pending | `renewDue` 跳过 pending，启动不扫描 | `resumePending()`：>2 分钟且无 job 的 pending 重新入队 | `admin` 单测 |
| 6 | 首次下发配置被 Caddy 拒绝 | v2.11 日志输出必须放顶层 `logging`，server 上只能 `logs:{}` | 顶层 `logging.logs.default`；滚动字段 `roll_size_mb`/`roll_keep_days` | `caddycfg_test.go` + smoke |
| 7 | 配置被拒：unknown module | handler 模块没 import | `engine` 显式 `import _` `headers`/`requestbody`（`static_response` 在 caddyhttp 包内） | smoke（真加载） |
| 8 | 未知 Host 返回空响应 | 无兜底路由，SNI 命中泛域名证书但无站点 | 每个监听端口最后加 403 兜底（`terminal: true`） | `TestFallbackRouteIsLast` |
| 9 | 启停脚本以为"没在跑"反复启动（叠 12 进程） | `pgrep -x -f $BIN` 要求整条命令行相等，带 `run/core/admin` 参数匹配不上 | `pids()` 用 `^BIN( run)?$`；`all_pids()` 覆盖三类 | `lifecycle-test.sh` |
| 10 | `stop` 后进程还在，只能外部 KILL | 监督循环里 `cmd.Wait()` 阻塞，ctx 取消后回不到循环，父子死等 | `Wait` 放 goroutine，`select` 等"子进程退出"或"ctx 结束"；TERM→5s→KILL | `lifecycle-test.sh` |
| 11 | 父进程被强杀后留孤儿占端口 | 子进程收不到任何信号 | `procguard.WatchParent` 轮询 `getppid`（**不要用 `PR_SET_PDEATHSIG`**：父线程级，goroutine 会迁移） | `lifecycle-test.sh` |
| 12 | 重复启动叠第二套 | 启停脚本误判 | `runlock` flock `run.lock`；第二实例打印"已有实例"后退出 | `lifecycle-test.sh` |
| 13 | 一次保存产生 3 条快照 | `last_test` 等运行时字段也走 `mutate` | `SaveQuiet` 不建快照；快照按语义比较（忽略 `updated_at`/`last_test`） | `snapshot_test.go` |
| 14 | 快照停在 20 条 | 实现 20、文档写 10 | `maxSnapshots = 10`；裁剪保留最新 10 份 | `TestSnapshotRollingCap`（防反向裁剪） |
| 15 | state.json 改坏后条目静默消失 | 解析失败回退快照 → 下次保存抹掉坏条目 | `discardedEntries` 三方对比 → `state.discard` 事件告警 | `discard_test.go` + smoke |
| 16 | 凭据保存成功但 token 是空的 | 扁平 `api_token` 被普通解码静默忽略 | `DisallowUnknownFields` + `ValidateCredential`（按服务商必填） | `json_test.go` + smoke |
| 17 | 站点报错里出现"凭据字段要放 fields" | 未知字段提示写死了凭据模板 | 按端点给提示（`/credentials` vs `/sites`） | smoke 断言 |
| 18 | 保存凭据被标"测试失败" | PUT 强制跑 DNS 测试，没域名就记失败 | 只有显式给 `domain` 才测；未测试 `last_test = null` | `creds_test.go` + smoke |
| 19 | `localhost` 建不了证书/站点 | `ValidateName` 要求至少两级 | `ValidateName`（ACME 严格）/ `ValidateHostname`（允许单级）分流 | `model_test.go` + smoke（SNI/Host 双通） |
| 20 | localhost 站点停用后开不回来 | `checkPortFree` 把"同端口"一律当冲突 | 只有同 host + 同 port 才冲突；端口被自家站点占用时跳过 OS 探测 | `TestSamePortDifferentHostCanReenable` |
| 21 | 删了 localhost 站点导致整条外链静默下线 | FN Connect 本地跳按 Host=localhost 路由，删除后命中 403 兜底 | **不禁止删除**（用户否决了保护），只保留 UI「系统流量依赖」badge 提示 | 已移除保护，保留提示 |
| 22 | 删除受保护按钮灰掉 | 把报告"确认或禁用"直接实现成"禁止" | 已按用户要求回退；UI 行为改动前先问 | 用户验收 |
| 23 | CI 报 `go:embed all:dist` 失败 | 目录为空（.gitkeep 被删） | 保留 `backend/internal/webui/dist/.gitkeep` | CI |
| 24 | CI 在 x64 上跑 arm64 二进制 | 交叉编译产物无法执行 | 只在 `matrix.arch == amd64` 时自检 | CI |
| 25 | `build.sh web` 在 MSYS 报 `environment too large` | `find -exec` 参数过多 | 改 shell 通配循环清理 | build.sh |
| 26 | 本地 curl 全 502 | 走了系统代理（CONNECT） | 所有本机测试 curl 加 `--noproxy '*'` | smoke |

---

## 9. 当前状态与待办

### 已完成

证书（ACME 多标识/自签/导入/导出/续期）、站点（反代/多上游/健康检查/LB/路径/ACL/HSTS/body/真实 IP/WS）、
凭据加密与连通性测试、快照回滚、访问/审计日志、通知（Webhook/Bark/TG）、客户端配网片段、
agent 本机通道、单级主机名、同端口多站点、进程自愈、三套测试脚本、CI。

### 明确不做

- M4 一键迁移助手（用户已迁完，明确说不考虑）。
- arm64 构建。
- GitHub Release。

### 待用户决定 / 待用户操作

| 项 | 状态 |
|---|---|
| `v0.1.0` Release 仍在仓库（与"不发包"冲突） | 用户一直没答复是否删除，别擅自删 |
| ACME 邮箱未填 | 概览会提示；填了才收得到 LE 到期/吊销通知 |
| Vaultwarden 的 `server: Rocket` 头 | 可选需求（站点级"删除上游响应头"），未做，要做先问 |
| 手工注入的 localhost 站点 | 建议用户在 UI 里重建一遍（重建后归模型管理） |
| `build/` 下 2 个 0 字节悬空符号链接 | 环境的删除守卫拒绝处理；资源管理器可删，无影响 |

---

## 10. 接手第一小时

1. 读这四份：`docs/HANDOVER.md`（本文）→ `docs/M0-方案设计.md`（为什么这么设计 + 进展表）→ `docs/UPSTREAM.md`（fork 边界）→ `README.md`。
2. 验证工具链：`go version`（1.27.x）、`node -v`（22）、`go build ./...`、`cd frontend && npm ci && npm run check`。
3. 跑基线：`go test ./...` + `bash scripts/smoke.sh`，确认干净再动手。
4. 只读看现场（如果用户给权限）：`ps -o pid,uid,user,rss,cmd -C fnsite`、`fnsite version`、`ls -la /vol1/@appdata/fnsite`。
5. 向用户确认两件事：这轮要改什么、有没有 UI 行为/删除/权限类的改动（有就先说明方案再动手）。
6. 按 §7 的清单改，按 §6.3 验证，按 §6.5 推送。

---

## 11. 关键文件索引

| 想改什么 | 去哪 |
|---|---|
| 站点字段 / 校验 | `backend/internal/model/model.go`（`Site`、`Normalize`、`(*Site).Validate`、`(*State).Validate`） |
| Caddy 配置长什么样 | `backend/internal/caddycfg/caddycfg.go`（`Build`、`siteRoute`、`fallbackRoute`、`pickCerts`） |
| API 行为 / 新增端点 | `backend/internal/admin/server.go`（`routes`）、`api.go`（`handleSite*`、`handleCred*`、`mutate`） |
| 证书签发 | `backend/internal/admin/certs.go`（`runIssue`、`finishIssue`、`resumePending`）、`internal/acme/*` |
| 续期 / 日志清理 / 通知 | `backend/internal/admin/maintenance.go` |
| 数据落盘 / 快照 | `backend/internal/store/store.go`（`Save`、`SaveQuiet`、`snapshots`、`discardedEntries`） |
| agent 通道 | `backend/internal/admin/agent.go` |
| 进程监督 | `backend/cmd/fnsite/main.go`（`run`、`supervise`）、`internal/procguard`、`internal/runlock` |
| 启停脚本 | `fpk/cmd/main` |
| UI 页面 | `frontend/src/views/*.vue`、`frontend/src/api.ts` |
| 打包 | `fpk/manifest`、`scripts/build.sh`、`.github/workflows/build.yml` |

---

## 12. 一句话总结

**这是一个"声明式配置 + 生成 Caddy 配置 + 失败自动回滚"的网关。**
改它的正确姿势永远是：改 `state` 模型 → 改纯函数 `caddycfg` → 补齐前端与测试 → 跑 smoke → 推 CI。
不要引入第二套真相，不要绕过 `mutate`，不要在没有测试的情况下动 `caddycfg`。
