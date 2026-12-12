# 变更记录

格式参考 Keep a Changelog，版本号遵循语义化版本。

## [Unreleased]

### Added
- `docs/HANDOVER.md`：交接书——用户硬约束、运行时环境、代码地图、写路径说明、数据模型、
  改需求的 checklist、26 个已踩过的坑（含守护测试）、当前待办。
- M0 方案设计（`docs/M0-方案设计.md`）：选型、架构、第 5 章取舍、验收映射。
- 上游溯源与继承边界（`docs/UPSTREAM.md`）。
- `internal/model`：状态结构 + 校验（host:port 唯一、证书绑定、CIDR、域名规则）。
- `internal/secret`：AES-256-GCM 凭据加密，AAD 绑定 ID，密文与主密钥分离。
- `internal/store`：原子写 + 20 版本快照 + 一键回滚，读坏文件自动退回最近快照。
- 单测：model / secret / store 全绿。
- `internal/acme`：ACME 签发（acmez + libdns 三家 provider）、自签内置 CA、导入校验、
  **SAN 完整性校验**（缺任一标识即失败，不静默降级）、凭据连通性测试（写→删一条 selftest TXT）、
  区域探测（SOA 只认 Answer 且 owner 匹配）。

### Verified
- 真实签发（Let's Encrypt 生产，2026-12-10）：`cczhao12.cc.cd` + `*.cczhao12.cc.cd` 一次订单
  → 一张证书，SAN 含两者，耗时 27s；测试环境同流程 33s。
- Cloudflare Token 的 DNS 写权限（建/读/删 TXT）实测通过。
- 签发后域名下无残留 `_acme-challenge` 记录（清理链路实测）。

- `internal/engine`：只保留必要 Caddy 模块（http / headers / requestbody / reverseproxy / tls / events / logging），
  去掉 fileserver、filestorage 与 caddy-dns（证书改由 acmez 直接申请）。
- `internal/caddycfg`：state → Caddy JSON 生成器（端口分组、按 host 分流、跳转、HSTS、请求体上限、
  真实 IP 头、多上游 + 健康检查 + 负载均衡、路径分流、IP 白黑名单、WS 开关、证书池按站点收敛）。
- `internal/core`：数据面进程，内嵌 Caddy + `core.sock` 命令通道；每次生效的配置会留一份到 `logs/last-config.json`。
- `internal/admin`：管理 API（站点/证书/凭据/快照/日志/设置/概览/客户端配置生成）、app.sock 鉴权、
  凭据加密读写、异步签发与续期调度、共享目录同步、通知渠道（Webhook/Bark/Telegram）。
- `cmd/fnsite`：`run`（监督 core+admin，崩了退避重启）/ `admin` / `core` / `version` / `doctor`。
- `internal/platform/dev`：非 fnOS 环境的开发平台，便于本机联调（生产不启用）。
- 前端：Vue3 + Vite 重写（概览/站点/证书/日志/设置），移动端底部导航、明暗主题跟随系统。
- `scripts/smoke.sh`：端到端冒烟（自签 + HTTPS 反代 + HSTS + 访问日志 + 快照回滚 + UI 资源）。
- **本机 agent 接口**（默认关闭）：`127.0.0.1:18790` + Bearer token（AES 加密存库、UI 可重置），
  与飞牛网关鉴权并存；`PUT /sites/by-host/{host}` 幂等 upsert、`?dry_run=1` 只校验并返回生成的配置、
  agent 通道禁止导出私钥、证书申请按小时限流；操作以 `actor=agent:<name>` 记入审计。

### Changed
- **手机端界面（≤767px）重做一轮**，功能与接口一律未动：
  - 表格换卡片：概览的站点/证书、日志的访问/事件、历史版本、上游探测结果都在 390 宽下按
    「标签 + 值」竖排，页面不再被表格撑到 456 / 746 宽（此前手机上要左右拖着看）。
  - 弹窗改底部整宽面板：标题吸顶、保存按钮吸底，中间内容自己滚；高度按 `visualViewport`
    的真实高度算（`--appvh`），键盘弹出、App 工具栏收放都不会把按钮顶出屏幕。
  - 弹窗打开期间锁住背后的页面（`body.page-locked`），关闭时还原滚动位置；桌面宽度不锁，
    避免没有滚动条时内容横向抖一下。
  - 输入框在手机宽度下统一 16px（iOS 聚焦不再自动放大整页）；按钮、开关加大到手指点得准的尺寸。
  - 设置页表单在手机上改成一行一个字段：原来的自动双列里，标签一段换行就让同一行的两个输入框
    一高一低、左右宽窄也不一致，现在所有输入框同宽同基线。
  - 开关重画：轨道 44×26、圆点 22 带投影，关是浅灰、开是主色，圆点不再贴在轨道上沿
    （根因是手机段 `button{min-height:36px}` 把 26px 的轨道拉高了）。
    说明文字 + 开关的行（`.toggle-row`）不再把开关挤到第二行独占一行。
  - 代码块（curl 示例）与长 URL 允许任意位置折行，不再把卡片撑宽。
  - 文案小修：设置页 `**不能**` 的多余星号、证书到期时间两侧的孤零零括号。
- **电脑端日志表的换行**：改为固定列宽（各列默认宽度见下条，可拖），「请求」列吃剩下宽度，一条带 `access_token` 的 URI 现在在格子里折行，不再把表格顶到卡片外面；
  时间列不换行、超长才省略号。`td` 全局加 `overflow-wrap: anywhere` 兜底，其它表格的长 host、长路径同样不会溢出。
- **电脑端内容区跟随窗口**：`.app` 的 `max-width` 从 1080 放宽到 1600，飞牛 App 里那种 1500+ 宽的窗口
  不再左右各留一大片空白；窗口本身很宽时仍然居中有上限，不会把表格拉成一条。
- **日志表列宽可拖**：表头右边缘拖动调宽（双击或点「恢复默认列宽」复位），记在浏览器里；
  域名 / 来源 IP / 操作 / 对象放不下时单行省略、悬停看全称，不再折成两三行；
  列宽总和超过窗口时表格自己横向滚动，不会把请求列压成一字一行。
- **一键清空日志**：日志页右上角「清空」（点一下变「确认清空」，4 秒内不点自动还原），
  新增 `POST /api/v1/logs/clear`（`kind=access|events|all`），只截断文件不删除——
  删掉文件后 Caddy 的 writer 会继续往已 unlink 的 inode 写，界面看起来像「清了没生效」。
  清空动作本身写一条 `logs.clear` 审计。
- **日志行对齐修正**：`.req` 单元格之前被写成 `display: flex`，单元格不再是 table-cell，
  浏览器会套一层匿名单元格，行内边框和相邻列都错开；改成单元格内再套一层 `.req-row` 横排，
  现在每列与表头的 x/宽度逐一相等、行高统一。
- **事件 / 审计视图排整齐**：固定列宽 + 省略号，操作者以「action · actor」内联显示，
  长详情沿用折叠。
- **耗时列区分「连接时长」与「请求耗时」**：`status=101`（WebSocket 升级成功）的行，
  Caddy 是在**连接断开时**才落日志，`duration` 记的是整条连接的存活时长（实测 826s、856s、260s），
  以前直接渲染成 `826353 ms`，看着像请求处理了 13 分钟。现在 101 行显示存活时长
  （`<60s` → `45s`，`>=60s` → `13m46s`，`>=1h` → `2h5m`）并带一个灰色「连接」小标，
  悬停 tooltip 说明「时间列是断开时刻，建立时刻 ≈ 时间 − 时长」；状态列 101 改显绿色
  「WebSocket」徽标（`title="101 Switching Protocols"`）。非 101 行仍是 `XXX ms` 完全不变，
  底层 `duration_ms` 数值、筛选、排序、自动刷新都没动——只改渲染层。
  状态筛选多一个 `101 · WebSocket` 选项；默认列宽 状态 96 / 耗时 104 以放得下新徽标。
- **日志长请求可折叠**：请求 / 详情折成一行（手机两行）带省略号，右侧「展开 / 收起」切换，
  展开后按 760px 宽度折行；鼠标悬停有 tooltip 说明。自动刷新不会把已展开的行收回去。
- 快照滚动上限从 20 调回 **10**（与 M0 §5.3 一致），并加 `TestSnapshotRollingCap`：
  写 25 次后必须只剩 10 份，且保留的是最新 10 份（避免「保留最旧、删掉最新」这类反向裁剪）。

- 未知字段报错按端点给提示：`/credentials` 才提示「字段要放进 fields」，`/sites` 提示
  「上游地址写 upstreams[].url、跳转端口是 http_port」，不再把凭据模板粘到站点错误里。
- 快照只记「语义上真的变了」的变更：与当前 state 逐字段比较（忽略 updated_at），
  内容相同不建快照；`last_test` 这类运行时字段改走 `SaveQuiet`，不再产生历史版本。
- 开发模式必须显式启用：缺少 `TRIM_APPDEST` 且未指定 `--addr` / `FNSITE_DEV=1` 时**拒绝启动**，
  避免正式安装误落到「不校验身份」的开发平台。

- **进程模型精简**：`run` 不再单独拉 admin 子进程，改为「一个进程 = 管理面 + supervisor」，
  只保留 core 作为子进程。省掉一整个 Go 运行时的 RSS（现场实测 ~37MB），
  同时减少一层「父进程被强杀后留孤儿」的链路；`admin` / `core` 子命令保留，供本机调试。
- 常驻进程默认 `GOGC=50`（可用环境变量覆盖）：网关配好就不动，没必要让堆涨到 2× 存活对象。

### Fixed
- **state.json 异常条目被静默抹掉**（补充报告 P1）：保存前三方对比（磁盘 − 内存态 − 上次写出的
  状态），发现「应用从未写过的」站点/证书条目被抹掉时写 `state.discard` 事件 + 日志告警。
  典型触发路径：state.json 被改坏 → 解析失败回退快照 → 下次保存把坏条目抹掉（此前无声无息）。

- **localhost 站点被删导致链路静默下线**（补充报告复盘）：手工注入的 localhost 站点在 UI 里
  与同端口同上游的站点"看似重复"被删，trim-connect 本地跳按 Host=localhost 路由时命中兜底 403。
  现在：内部主机名站点（单级名）**禁止删除**（API 409），只能停用；UI 显示「系统流量依赖」标识、
  删除按钮置灰并说明原因。删除防护对 UI 与 agent 通道同时生效。

- **单级主机名（localhost）被拒**（第三方审计报告，fnOS FN Connect 场景）：
  `ValidateName` 把"能写进证书的字符串"等同于"公网域名"。现在拆成两个校验：
  自签/导入证书与站点 host 用 `ValidateHostname`（允许单级名），
  ACME 签发保持 `ValidateName` 严格（单级名签不出来，报错时提示改用自签）。
  冒烟脚本新增验收步骤：自签证书含 localhost → host=localhost 站点 → SNI/Host 均通。

- **凭据编辑被误判为“测试失败”**（第三方审计发现）：`PUT /credentials/{id}` 原先强制跑真实 DNS 测试，
  没填域名就记一条失败。现在只有显式给域名才测；未给则保存并保持“未测试”，
  前端 toast 如实展示测试结果（失败时带原因），编辑框与“测试”按钮会预填该凭据在用的域名。
- **快照被 last_test 污染**：`sameSemanticState` 之前只忽略 `updated_at`，
  每次凭据测试都算“配置变了”并挤掉一份历史。现在 `last_test` 也不参与比较。
- **签发被中断后证书永久卡在 pending**：启动时新增 `resumePending`，
  把超过 2 分钟仍未在跑的 pending 证书重新入队（`renewDue` 本来就跳过 pending）。
- **未匹配域名返回空响应**：每个监听端口的最后加一条 `403 该域名未在 fnSite 中配置` 兜底路由，
  避免 SNI 命中泛域名证书却给出空白页（也减少服务指纹）。
- **概览缺 ACME 邮箱提醒**：有 ACME 证书但邮箱为空时进「待处理」。
- 审计文案：`PUT /sites/by-host` 新建时记「新建站点」而不是「更新站点」。

- **进程泄漏（现场高优先级）**：反复「打开/停止/启动」后出现 4 套 run+core+admin（9 进程、365MB），
  表现为 `core.sock` 被老 core 占着、443 却是新 core 在服务。修法：
  1. `core`/`admin` 启动时挂「父进程看护」（2 秒轮询 `getppid`，父进程变了就退出），
     Go 里不能用 `PR_SET_PDEATHSIG`（父线程会迁移，行为不可靠）；
  2. `fpk/cmd/main` 的 `stop` 改为杀**整组**（run + core + admin），TERM→等待→KILL→再确认；
  3. `start` 前先清理「没有监督进程、却有 core/admin 残留」的孤儿；
  4. 新增 `scripts/lifecycle-test.sh`（TERM 停止 / kill -9 强杀 / 重复启动 / 反复启停）并接入 CI。
- **凭据字段静默丢失**（现场发现）：`api_token` 平铺在顶层时，普通 JSON 解码会忽略它，
  于是存下一份空凭据、直到签发才报「Cloudflare 需要 API Token」。现在
  `readJSON` 改为严格解码（未知字段直接报错并提示 `fields` 写法），
  且在保存入口用 `acme.ValidateCredential` 校验各服务商必填字段。
- **凭据「测试」找不到区域**（现场发现）：测试路径直接问公共 DNS，NAS 若把 53 端口劫持到
  本地 AdGuard 或封掉出站，就会报「找不到 DNS 区域」，而签发在别的时机碰巧成功。
  现在区域解析改为「配置的 DNS + `/etc/resolv.conf` + 公共 DNS」按序去重尝试，
  失败时把每个候选与解析器的失败原因写进错误信息；同时 `sanitizeDomain` 容忍用户
  粘贴 `*.example.com` / `_acme-challenge.…` / `_fnsite-selftest.…` 这类写法。
- Caddy v2.11 的日志配置：访问日志输出移到顶层 `logging`，server 上只保留开关；同时修正
  `roll_keep_for`→`roll_size_mb`/`roll_keep_days`（旧写法直接导致 Caddy 拒绝整个配置）。
- 补齐 `http.handlers.headers` / `http.handlers.request_body` 模块注册，否则首次下发配置就被拒绝。
- Windows 下 unix socket 的 chmod/删除限制：本地调试改用 `FNSITE_CORE_ADDR` 走 TCP 回环。
- **挑战记录清理按 challenge token 记账**：裸域与泛域名的 DNS-01 记录同名
  （都是 `_acme-challenge.<域>`），原先用域名做键，第二条挑战会覆盖第一条的记账，
  导致每次签发漏删一条 TXT（真实签发后实测到 2 条残留，已修并加回归用例）。
- 清理改用独立超时上下文：acmez 结束订单后传入的 ctx 可能已取消，原先会静默失败。
- **区域探测**只认 Answer 段且 SOA owner 匹配：原先看权威区段会把
  `_acme-challenge.example.com` 误判成区域，进而向 DNS 服务商要错 zone（生产签发时暴露）。

### Changed
- 快照滚动上限从 20 调回 **10**（与 M0 §5.3 一致），并加 `TestSnapshotRollingCap`：
  写 25 次后必须只剩 10 份，且保留的是最新 10 份（避免「保留最旧、删掉最新」这类反向裁剪）。

- 未知字段报错按端点给提示：`/credentials` 才提示「字段要放进 fields」，`/sites` 提示
  「上游地址写 upstreams[].url、跳转端口是 http_port」，不再把凭据模板粘到站点错误里。
- 快照只记「语义上真的变了」的变更：与当前 state 逐字段比较（忽略 updated_at），
  内容相同不建快照；`last_test` 这类运行时字段改走 `SaveQuiet`，不再产生历史版本。
- 开发模式必须显式启用：缺少 `TRIM_APPDEST` 且未指定 `--addr` / `FNSITE_DEV=1` 时**拒绝启动**，
  避免正式安装误落到「不校验身份」的开发平台。

- 从 Site Station 继承 fnOS 平台层、打包脚本与 CI，应用标识改为 `fnsite`。
