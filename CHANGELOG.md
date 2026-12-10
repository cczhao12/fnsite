# 变更记录

格式参考 Keep a Changelog，版本号遵循语义化版本。

## [Unreleased]

### Added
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

### Fixed
- **挑战记录清理按 challenge token 记账**：裸域与泛域名的 DNS-01 记录同名
  （都是 `_acme-challenge.<域>`），原先用域名做键，第二条挑战会覆盖第一条的记账，
  导致每次签发漏删一条 TXT（真实签发后实测到 2 条残留，已修并加回归用例）。
- 清理改用独立超时上下文：acmez 结束订单后传入的 ctx 可能已取消，原先会静默失败。
- **区域探测**只认 Answer 段且 SOA owner 匹配：原先看权威区段会把
  `_acme-challenge.example.com` 误判成区域，进而向 DNS 服务商要错 zone（生产签发时暴露）。

### Changed
- 从 Site Station 继承 fnOS 平台层、打包脚本与 CI，应用标识改为 `fnsite`。
