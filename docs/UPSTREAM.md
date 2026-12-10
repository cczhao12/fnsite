# 上游来源与继承边界

fnSite 的 **fnOS 平台适配层与打包/构建骨架** 派生自 Site Station（作者 mrxxaxx），
按 Apache License 2.0 使用。本文件记录溯源信息，便于后续审计与跟进上游修复。

## 上游

| 项 | 值 |
|---|---|
| 仓库 | https://github.com/mrxxaxx/sitestation |
| 取用时 commit | `4180dfb22dadca9c1a1df92c7b2abea317187517` |
| commit 日期 | 2026-12-09 04:53:25 +0800 |
| 许可 | Apache License 2.0（见 `LICENSE`），第三方清单见 `NOTICE` |

## 继承（基线上做了 fnSite 适配的机械修改）

| 路径 | 说明 | 本地改动 |
|---|---|---|
| `fpk/manifest` | 应用声明 | `appname=fnsite`、`display_name=HTTPS 网关`、`desktop_applaunchname=fnsite.main`、`desc` 重写 |
| `fpk/config/privilege` | 以 root 启动以便降权 | 无 |
| `fpk/config/resource` | 数据共享与 API scope | 共享目录名改为 `fnsite/certs` |
| `fpk/cmd/main` | 启停脚本（`setpriv` 降权 + 保留 `net_bind_service`） | 二进制名改为 `fnsite` |
| `fpk/cmd/*`、`fpk/wizard/*`、`fpk/app/ui/*` | 安装/升级/卸载回调、卸载向导、桌面入口 | 应用名与标题改名 |
| `backend/internal/platform/fnos/` | 统一网关 socket、`SO_PEERCRED` 校验、`X-Trim-*` 鉴权、openapi、数据共享 | 仅 import 路径 |
| `backend/internal/engine/` | 内嵌 Caddy 的 `Load` 串行化与证书事件桥 | 去掉 fileserver/filestorage/caddy-dns，补 headers/requestbody/logging 模块（配置生成变了，所需模块也随之变化） |
| `backend/internal/dnscheck/` | 加验证记录后直接问权威服务器（绕开递归 DNS 否定缓存） | 新增导出函数 `WaitForTXT`，供 `internal/acme` 复用；已在文件头标注 Changed for fnSite |
| `backend/internal/webui/` | 前端资源 `go:embed` | 无 |
| `scripts/build.sh`、`scripts/release-notes.sh` | 构建与发布日志 | 产物名改为 `fnsite` |
| `.github/workflows/release.yml` | 三段式发布流水线（web → backend 双架构 → package） | 产物名改为 `fnsite` |
| `LICENSE`、`NOTICE` | 许可与第三方归属 | 未修改（必须保留） |

按 Apache-2.0 §4(b)，上述被修改的文件已在文件头或改动处标注 `Changed for fnSite`（脚本类以注释形式标注）。

## 重写（不复用上游实现）

以下模块与上游设计存在结构性冲突，按 M0 §3.0 的结论重写：

| 路径 | 上游实现 | 重写原因 |
|---|---|---|
| `backend/internal/model/` | 状态结构 | 站点需支持多上游、路径分流、ACL、独立端口与 HTTP 跳转端口、证书绑定约束 |
| `backend/internal/store/` | 单份 `.bak` 容错 | 委托书要求多版本快照与一键回滚；且需与加密密钥库解耦 |
| `backend/internal/secret/` | **明文 JSON** 存凭据 | 委托书 4.4 要求 AES-GCM 加密、密钥与数据分离、AAD 绑定 |
| `backend/internal/acme/` | Caddy 按“名字”托管多张证书 | 该模型导致裸域不进入 SAN（委托书 3.5-5）；改用 acmez `ObtainCertificateForSANs`：一条记录 = 一次订单 = 一张证书含全部标识，签发后校验 SAN |
| `backend/internal/caddycfg/` | 单上游、单证书选择 | 需按新模型生成多上游/健康检查/路径分流/ACL/跳转/HSTS 配置 |
| `backend/internal/admin/`、`server/` | 单进程 API | 改为 admin/core 双角色，管理面与转发面用 `core.sock` 通信 |
| `frontend/` | Vue3 + Element Plus 前端 | 未继承：按新 API 重写为无 UI 框架的轻量 SPA（网关前缀、五种页面、移动端布局） |

## 与上游保持距离的纪律

- **可以**向上游报 issue / 提 PR（尤其是平台层 bug），但不指望上游接受 fnSite 的主干改动。
- **不做**自动 merge 上游：平台层如有重要修复，人工 cherry-pick 并在本文件登记。
- 每次 cherry-pick 后更新本文件的 commit 字段。
